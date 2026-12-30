package controller

import (
	"database/sql"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

func TestCongestionHistoryState(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := &monitor{db: db, latest: map[string][]metric{}}
	api, err := m.routes(fabric.Plan{}, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	const device, port = "leaf", "Eth1/1"
	m.latest[device] = []metric{{Name: device, Expected: "node eth0", reading: reading{Port: port}}}
	var marks uint64
	sampleAt := func(i uint64, depth int) {
		s := sample{}
		if depth > 0 {
			marks += 20
		}
		if depth >= 0 {
			s.Ports = []reading{{Port: port, Peer: "node", Remote: "eth0", Depth: depth, Queue: 3,
				Counters: map[string]uint64{"rx_bytes": i * 100, "tx_bytes": i * 100, "rx_packets": i * 100, "ecn_marks": marks, "queue_drops": i, "pfc_frames": 0}}}
		}
		m.record(device, s, time.Unix(int64(i), 0).UTC())
	}
	// Drops mask both changes of the congestion flag in the status string.
	for i := uint64(0); i <= 3; i++ {
		sampleAt(i, 1)
	}
	first := m.latest[device][0].EventID
	check := func(want string, cleared int64) {
		t.Helper()
		var x archivedEvent
		scenarioCall(t, api, "GET", fmt.Sprintf("events/%d", first), nil, &x)
		if x.CongestionState != want || x.Status != "无损队列丢弃" || x.Snapshot == nil || x.Snapshot.At.Unix() != 1 || x.CongestionLevel != 3 {
			t.Fatalf("state %q, original sample %s, want %s", x.CongestionState, x.Status, want)
		}
		if cleared == 0 && x.RecoveredAt != "" || cleared > 0 && x.RecoveredAt != time.Unix(cleared, 0).UTC().Format(time.RFC3339Nano) {
			t.Fatalf("unexpected recovery %q", x.RecoveredAt)
		}
	}
	check("active", 0)
	sampleAt(4, -1)
	check("unknown", 0)
	for i := uint64(5); i <= 7; i++ {
		sampleAt(i, 0)
	}
	check("active", 0)
	sampleAt(8, 0)
	check("recovered", 8)
	for i := uint64(9); i <= 11; i++ {
		sampleAt(i, 1)
	}
	var alerts []archivedEvent
	scenarioCall(t, api, "GET", "events?type=congestion", nil, &alerts)
	if len(alerts) != 2 || alerts[0].CongestionState != "active" || alerts[1].CongestionState != "recovered" {
		t.Fatalf("unexpected incident history %+v", alerts)
	}
	check("recovered", 8)
	// A later incident's recovery must not resolve a gap in the archive.
	if _, err := db.Exec("DELETE FROM events WHERE at=?", time.Unix(8, 0).UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	for i := uint64(12); i <= 14; i++ {
		sampleAt(i, 0)
	}
	check("unknown", 0)
	// Recreate a controller that lost its in-memory sampling window.
	for i := uint64(15); i <= 17; i++ {
		sampleAt(i, 1)
	}
	first = m.latest[device][0].EventID
	checkRestart := func() {
		var x archivedEvent
		scenarioCall(t, api, "GET", fmt.Sprintf("events/%d", first), nil, &x)
		if x.CongestionState != "unknown" || x.RecoveredAt != "" {
			t.Fatalf("startup observation closed an old alert: %+v", x)
		}
	}
	m.latest[device] = []metric{{Name: device, Expected: "node eth0", reading: reading{Port: port}}}
	sampleAt(18, 0)
	sampleAt(19, 0)
	checkRestart()
}
