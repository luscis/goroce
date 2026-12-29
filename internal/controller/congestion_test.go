package controller

import (
	"math"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

func TestCongestionSnapshot(t *testing.T) {
	// The earliest 0.5 s is outside the five-second window. The newest
	// 1.5 s crosses the boundary between the final two display buckets.
	x := metric{Time: time.Unix(10, 0), ECN: 25, reading: reading{Queue: 3, Depth: 96, P99: 85}}
	add := func(age time.Duration, rx, tx, a, b, c uint64) {
		x.history = append(x.history, trafficSample{at: x.Time.Add(-age), rx: rx, tx: tx, paths: map[string]uint64{"A": a, "B": b, "C": c}})
	}
	add(5500*time.Millisecond, 0, 0, 0, 0, 0)
	add(4500*time.Millisecond, 100, 200, 100, 50, 50)
	add(3500*time.Millisecond, 200, 400, 200, 100, 100)
	add(2500*time.Millisecond, 300, 600, 300, 150, 150)
	add(1500*time.Millisecond, 400, 800, 400, 200, 200)
	add(0, 550, 1400, 400, 650, 350)
	bounds := make([]time.Time, 6)
	for k := range bounds {
		bounds[k] = x.Time.Add(time.Duration(k-5) * time.Second)
	}
	s := x.window(bounds, x.Time, true)
	if s.RXBytes != 500 || s.TXBytes != 1300 || len(s.Buckets) != 5 || s.Seconds != 5 ||
		!slices.Equal(s.Ranking, []contribution{{Path: "B", Bytes: 625}, {Path: "A", Bytes: 350}, {Path: "C", Bytes: 325}}) {
		t.Fatalf("unexpected five second window %+v", s)
	}
	for i, n := range []float64{200, 200, 200, 300, 400} {
		if math.Abs(s.Buckets[i].TX*1e9/8-n) > 1e-6 {
			t.Fatalf("bucket %d: %+v", i, s.Buckets[i])
		}
	}
	delete(x.history[3].paths, "A")
	x.history[4].paths["B"] = 0
	if got := x.window(bounds, x.Time, true).Ranking; !slices.Equal(got, []contribution{{Path: "C", Bytes: 325}}) {
		t.Fatalf("missing or reset path counted: %+v", got)
	}
	x.Valid = false
	x.trackTraffic()
	if len(x.history) != 1 {
		t.Fatal("retained invalid interval")
	}
}

func TestPhysicalAlertTrend(t *testing.T) {
	inv, _ := testController(t)
	m := newMonitor(inv.db)
	if _, err := m.routes(fabric.Plan{}, http.NotFoundHandler()); err != nil {
		t.Fatal(err)
	}
	const name = "leaf"
	period, _ := inv.diagnosticTiming("onyx-ssh")
	if period != 2*time.Second {
		t.Fatal(period)
	}
	m.latest[name] = []metric{{Name: name, IsSwitch: true, Physical: &portObservation{}, reading: reading{Port: "eth0"}}}
	read := func(ms int64, bytes, marks uint64) *congestionSnapshot {
		at := time.UnixMilli(100000 + ms).UTC()
		c := map[string]uint64{"rx_bytes": bytes / 2, "tx_bytes": bytes, "tx_ecn_marks": marks, "tx_packets": uint64(ms)}
		prev := m.latest[name]
		x := observePort(prev[0], portSample(at, c).Interfaces[0], at, period)
		m.publish(name, prev, []metric{x}, at)
		return m.latest[name][0].Snapshot
	}
	read(0, 0, 0)
	read(2000, 250000000, 0)
	read(4000, 750000000, 1)
	read(6000, 1500000000, 2)
	s := read(8000, 2500000000, 3)
	if s == nil || !s.PostPending || len(s.Buckets) != 5 || s.Buckets[4].Seconds != 0 || s.Seconds != 6 || !s.ByCycle || s.BucketSeconds != 2 {
		t.Fatalf("initial trend: %+v", s)
	}
	id := m.latest[name][0].EventID
	if id == 0 || !read(9800, 3625000000, 3).PostPending {
		t.Fatal("alert delayed or post interval prematurely closed")
	}
	// Post cycles are 1.8 and 2 seconds. Do not wait for a third read.
	done := read(11800, 4875000000, 3)
	if done.PostPending || done.Seconds != 9.8 || done.TXBytes != 4625000000 || done.RXBytes != 2312500000 || done.AnalysisSeconds != 9.8 {
		t.Fatalf("completed trend: %+v", done)
	}
	port := done.Ports[0]
	if !done.AnalysisAt.Equal(s.At.Add(3800*time.Millisecond)) || port.TXBytes != 4625000000 || len(port.Buckets) != 5 || math.Abs(port.Buckets[0].TX-2) > 1e-6 || math.Abs(port.Buckets[4].TX-5) > 1e-6 {
		t.Fatalf("trigger intervals: %+v", port)
	}
	if !s.PostPending || s.Buckets[4].Seconds != 0 || s.TXBytes != 2250000000 {
		t.Fatal("modified previously published snapshot")
	}
	read(13800, 5000000000, 3)
	event, err := m.readEvent(inv.db.QueryRow(eventQuery+" WHERE e.id=?", id))
	if err != nil || event.CongestionState != "recovered" || event.Snapshot.PostPending || !event.Time.Equal(s.At) || event.Snapshot.TXBytes != done.TXBytes {
		t.Fatal(err, event)
	}
	for i, b := range event.Snapshot.Buckets {
		if math.Abs(b.TX-[]float64{2, 3, 4, 5, 5}[i]) > 1e-6 || b.Seconds != []float64{2, 2, 2, 1.8, 2}[i] {
			t.Fatalf("bucket %d: %+v", i, b)
		}
	}
}

func TestPhysicalTrendGap(t *testing.T) {
	x := metric{Physical: &portObservation{Bytes: true}, Valid: true, reading: reading{Counters: map[string]uint64{}}}
	for i := 0; i <= 3; i++ {
		x.Time = time.Unix(int64(2*i), 0)
		x.trackTraffic()
	}
	x.Snapshot = x.freeze()
	x.Time = x.Time.Add(4 * time.Second)
	x.Valid = false
	x.trackTraffic()
	s := x.completeTrend()
	if s.PostPending || s.Seconds != 6 || s.Buckets[0].Seconds != 2 || s.Buckets[4].Seconds != 0 || s.Buckets[3].Seconds != 0 {
		t.Fatalf("invalid coverage: %+v", s)
	}
}

func TestPhysicalCounterSourceChange(t *testing.T) {
	x := metric{Physical: &portObservation{}}
	for i, n := range []uint64{10, 100000, 200000, 300000} {
		c := map[string]uint64{"rx_bytes": n, "tx_bytes": n, "rx_packets": n, "tx_packets": n, "np_ecn_marked_roce_packets": uint64(i) * 1000}
		if i == 1 || i == 2 {
			c["rx_bytes_phy"], c["tx_bytes_phy"] = n, n
			c["rx_packets_phy"], c["tx_packets_phy"] = n, n
		}
		at := time.Unix(int64(i*2), 0)
		x = observePort(x, portSample(at, c).Interfaces[0], at, 2*time.Second)
		if x.Physical.Bytes != (i == 2) || x.Physical.Packets != (i == 2) || x.Physical.ECNKnown != (i == 2) || (i == 2 && x.ECN != 1) {
			t.Fatalf("sample %d: %+v", i, x.Physical)
		}
	}
}
