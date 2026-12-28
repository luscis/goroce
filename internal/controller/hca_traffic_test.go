package controller

import (
	"net/http"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

func TestMixedHCAAlerts(t *testing.T) {
	inv, _ := testController(t)
	m := newMonitor(inv.db)
	if _, err := m.routes(fabric.Plan{}, http.NotFoundHandler()); err != nil {
		t.Fatal(err)
	}
	const name = "hca-test"
	m.latest[name] = []metric{{Name: name, Physical: &portObservation{}, reading: reading{Port: "eth0"}}}
	var tick, bytes, rdma uint64
	read := func(gap uint64, missing bool) *portObservation {
		tick++
		bytes += 250000000 + gap
		rdma += 250000000
		counters := map[string]uint64{
			"rx_bytes": bytes, "rx_bytes_phy": bytes, "rx_rdma_bytes": rdma,
			"tx_bytes": 0, "tx_bytes_phy": 0, "tx_rdma_bytes": 0,
			"np_ecn_marked_roce_packets": tick, "rx_packets": tick * 100,
		}
		if missing {
			delete(counters, "rx_rdma_bytes")
		}
		at := time.Unix(int64(2*tick), 0).UTC()
		prev := m.latest[name]
		x := observePort(prev[0], portSample(at, counters).Interfaces[0], at, 2*time.Second)
		m.publish(name, prev, []metric{x}, at)
		return x.Physical
	}
	read(0, false)
	for i := 0; i < 4; i++ {
		if read(10000000, false).mixed() {
			t.Fatal("framing overhead caused an alert")
		}
	}
	for i := 1; i <= 4; i++ {
		o := read(250000000, false)
		if o.mixed() != (i >= 3) || o.RXTraffic.RDMAPercent != 50 || o.TXTraffic.Mixed {
			t.Fatalf("mixed RX interval %d: %+v", i, o)
		}
	}
	if !read(0, true).mixed() || !read(0, false).mixed() {
		t.Fatal("missing counter cleared an alert")
	}
	for i := 1; i <= 3; i++ {
		if read(0, false).mixed() != (i < 3) {
			t.Fatal("recovery interval", i)
		}
	}
	for _, status := range []string{"疑似网卡混用", "网卡混用已恢复", "持续拥塞"} {
		var count int
		if err := inv.db.QueryRow("SELECT count(*) FROM events WHERE device=? AND status=?", name, status).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s count=%d err=%v", status, count, err)
		}
	}
}
