package controller

import (
	"context"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func TestLinkRate(t *testing.T) {
	for input, want := range map[string]float64{"25G": 25, "2.5 Gbps": 2.5, "1000Mbps": 1, "1T": 1000, "100Gx4": 0, "auto": 0, "": 0} {
		if got := linkGbps(input); got != want {
			t.Fatalf("speed %q => %g", input, got)
		}
	}
	if checkRate(25, 25, 25).exceeded() || checkRate(37.56, 0, 0).exceeded() || !checkRate(25.01, 0, 25).RXOverLimit {
		t.Fatal("limits must apply independently to each known direction")
	}
}

// Replay the five measured intervals of Onyx incident 104808. The final
// 1.547-second read cannot carry the reported bytes on a 25 Gbit/s link.
func TestOnyxRateWindow(t *testing.T) {
	inv, _ := testController(t)
	m := newMonitor(inv.db)
	if _, err := m.routes(fabric.Plan{}, http.NotFoundHandler()); err != nil {
		t.Fatal(err)
	}
	const name = "leaf"
	rows := []metric{{Name: name, IsSwitch: true, Physical: &portObservation{Speed: "25G"}, reading: reading{Port: "eth0"}}}
	at := time.Unix(100, 0).UTC()
	var rx, tx uint64
	for i, d := range []time.Duration{0, 1998579127, 2034212131, 2026440570, 2158227171, 1546735549} {
		at = at.Add(d)
		rx += uint64(math.Round(0.09892 * float64(d) / 8))
		tx += uint64(math.Round([]float64{0, 18.76416, 24.69180, 24.69699, 16.49832, 37.55966}[i] * float64(d) / 8))
		rows = m.publishDiagnostic(name, rows, portSample(at, map[string]uint64{"rx_bytes": rx, "tx_bytes": tx, "tx_ecn_marks": uint64(i), "tx_packets": 100 * uint64(i)}), 2*time.Second)
	}
	x := rows[0]
	s := x.Snapshot
	if !x.Physical.TXOverLimit || x.Physical.RXOverLimit || !x.Congested || s == nil || s.PostPending || s.LinkGbps != 25 || len(s.Buckets) != 5 {
		t.Fatalf("unexpected sample %+v", x)
	}
	if !s.Buckets[4].TXOverLimit || s.Buckets[4].RXOverLimit || exceedsLink(s.Buckets[:4]) || !s.AnalysisAt.Equal(s.At) || s.TXBytes != tx || math.Abs(s.Buckets[4].RX-0.09892) > 1e-6 {
		t.Fatalf("bad rate or attribution %+v", s)
	}
	var aggregate trafficPoint
	aggregate.add(&x)
	if aggregate.Switches.Valid != 0 || aggregate.Switches.Total != 1 {
		t.Fatal("invalid sample reached dashboard")
	}
	// Legacy snapshots recorded the speed as text and saved no rate flags.
	if _, err := m.db.Exec(`UPDATE events SET data=json_remove(CAST(data AS TEXT),'$.LinkGbps','$.Snapshot.LinkGbps','$.Snapshot.Buckets[4].TXOverLimit') WHERE id=?`, x.EventID); err != nil {
		t.Fatal(err)
	}
	e, err := m.readEvent(inv.db.QueryRow(eventQuery+" WHERE e.id=?", x.EventID))
	if err != nil || e.Snapshot.LinkGbps != 25 || !e.Snapshot.Buckets[4].TXOverLimit || e.Snapshot.TXBytes != tx {
		t.Fatal("legacy event failed", err)
	}
	at = at.Add(2 * time.Second)
	rows = m.publishDiagnostic(name, rows, portSample(at, map[string]uint64{"rx_bytes": rx, "tx_bytes": tx + 6250000000, "tx_ecn_marks": 6, "tx_packets": 600}), 2*time.Second)
	if rows[0].Physical.exceeded() || rows[0].TX != 25 {
		t.Fatalf("did not recover %+v", rows[0])
	}
}

func TestCounterRequestTimestamp(t *testing.T) {
	p := newDiagnosticPool()
	defer p.close()
	at := time.Now().UTC().Add(-400 * time.Millisecond)
	p.open = func(context.Context, driver.Driver) (func() (driver.Snapshot, error), error) {
		return func() (driver.Snapshot, error) {
			return driver.Snapshot{Time: at.Add(-time.Second), CounterTime: at}, nil
		}, nil
	}
	s, err := p.sample(context.Background(), asset{ID: 1, Driver: "onyx-ssh"}, nil, 2*time.Second, time.Second)
	if err != nil || !s.Time.Equal(at) {
		t.Fatalf("counter time lost: %v %v", s.Time, err)
	}
}

func TestRateLimitBeforeAlignment(t *testing.T) {
	// 30 Gbps followed by 10 Gbps would look valid at 20 Gbps on the
	// alert grid. The original first read still exceeds 25 Gbps.
	start := time.Unix(10, 0)
	end := start.Add(4 * time.Second)
	x := metric{Time: end, Physical: &portObservation{Speed: "25G"}, reading: reading{LinkGbps: 25}, history: []trafficSample{
		{at: start, matched: true}, {at: start.Add(2 * time.Second), matched: true, tx: 7500000000}, {at: end, matched: true, tx: 10000000000},
	}}
	a := traceAnalysis{s: &congestionSnapshot{bounds: []time.Time{start, end}, AnalysisAt: end, AnalysisSeconds: 4}, batch: map[string][]metric{"leaf": {x}}}
	if got := a.capture("leaf")[0]; got.Valid || got.Matched || got.TXBytes != 0 {
		t.Fatal(got)
	}
}
