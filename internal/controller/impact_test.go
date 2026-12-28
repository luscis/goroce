package controller

import (
	"database/sql"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

func TestCongestionImpact(t *testing.T) {
	p := infer(topologySnapshots(topologyExample(t, "lab-32x16")))
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := &monitor{db: db, endpoints: map[string]int{}, expected: map[string]map[string]metric{}, latest: map[string][]metric{}}
	for _, sw := range p.Switches {
		m.endpoints[sw.Name] = 1
	}
	for _, h := range p.Hosts {
		m.endpoints[h.Name] = 1
	}
	api, err := m.routes(p, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	const leaf, port = "leaf-a0", "Eth1/33"
	// Nine active NICs (eight hosts including a dual-member LACP bond)
	// reach 24 other hosts over two remote links each at the fixed Spine.
	want := m.paths.impact(endpoint{"spine-a0", "Eth1/1"})
	if want.Paths != 9*24*2 || want.Pairs != 8*24 || want.Hosts != 32 || len(want.Examples) != 5 {
		t.Fatalf("uplink impact: %+v", want)
	}
	for _, pair := range want.Examples {
		if pair.A != "node-001" || pair.B < "node-009" || pair.Paths != 2 || pair.PlanePaths != 16 {
			t.Fatalf("unexpected host pair: %+v", pair)
		}
	}
	var tick, marks uint64
	step := func(delta uint64, depth int, status string) {
		t.Helper()
		tick++
		marks += delta
		r := reading{LinkGbps: 200, PathTX: map[string]uint64{"node-001 → node-009": tick * 15000, "node-002 → node-017": tick * 5000}, Port: port, Peer: "spine-a0", Remote: "Eth1/1", Queue: 3, Depth: depth,
			Counters: map[string]uint64{"rx_packets": 100 * tick, "ecn_marks": marks, "rx_bytes": tick * 10000, "tx_bytes": tick * 20000, "pfc_frames": 0, "queue_drops": 0}}
		s := sample{Name: leaf, Simulated: true, Ports: []reading{r}}
		m.record(leaf, s, time.Unix(int64(tick), 0))
		var latest map[string][]metric
		scenarioCall(t, api, "GET", "performance", nil, &latest)
		found := false
		for _, x := range latest[leaf] {
			if x.Port != port {
				if x.Impact != nil {
					t.Fatalf("unrelated port: %+v", x)
				}
				continue
			}
			found = true
			if status == "持续拥塞" {
				if x.Snapshot == nil || x.Snapshot.At.Unix() != 10 || x.Snapshot.ECN != 10 || x.Snapshot.Depth != 1 || x.EventID == 0 ||
					x.Snapshot.LinkGbps != 200 || x.Snapshot.RXGbps != 0.00008 || x.Snapshot.TXGbps != 0.00016 {
					t.Fatalf("snapshot changed during congestion: %+v", x.Snapshot)
				}
			} else if x.Snapshot != nil {
				t.Fatal("stale snapshot")
			}
			if x.Status != status || (status == "持续拥塞" && !reflect.DeepEqual(x.Impact, want)) || (status != "持续拥塞" && x.Impact != nil) {
				t.Fatalf("tick %d: status %s, impact %+v, want %s", tick, x.Status, x.Impact, status)
			}
		}
		if !found {
			t.Fatal("missing congested port")
		}
	}
	step(0, 0, "未知")
	step(10, 1, "正常")
	step(10, 1, "正常")
	step(9, 1, "正常")
	step(10, 1, "正常")
	step(10, 1, "正常")
	step(20, 0, "正常")
	step(10, 1, "正常")
	step(10, 1, "正常")
	step(10, 1, "持续拥塞")
	step(0, 0, "持续拥塞")
	step(0, 0, "持续拥塞")
	step(0, 0, "正常")

	var events []metric
	scenarioCall(t, api, "GET", "events", nil, &events)
	if len(events) != 3 || events[0].Impact != nil || !reflect.DeepEqual(events[1].Impact, want) || events[2].Impact != nil {
		t.Fatalf("expected one archived congestion event between healthy transitions: %+v", events)
	}
	var replay metric
	scenarioCall(t, api, "GET", fmt.Sprintf("events/%d", events[1].EventID), nil, &replay)
	if replay.Snapshot == nil || !reflect.DeepEqual(replay.Snapshot, events[1].Snapshot) ||
		!slices.Equal(replay.Snapshot.Ranking, []contribution{{Path: "node-001 → node-009", Bytes: 75000}, {Path: "node-002 → node-017", Bytes: 25000}}) {
		t.Fatalf("lost congestion snapshot after recovery: %+v", replay.Snapshot)
	}
	// A status change can carry the same frozen snapshot. Neither this
	// duplicate nor a burst of healthy events should hide the original.
	if _, err := db.Exec(`INSERT INTO events(at,device,port,status,data)
		SELECT '2026-01-01T00:00:00Z',device,port,'无损队列丢弃',data FROM events WHERE id=?`, events[1].EventID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<101)
		INSERT INTO events(at,device,port,status,data)
		SELECT at,device,port,status,data FROM events,seq WHERE id=?`, events[0].EventID); err != nil {
		t.Fatal(err)
	}
	var alerts []metric
	scenarioCall(t, api, "GET", "events?type=congestion", nil, &alerts)
	if len(alerts) != 1 || alerts[0].EventID != events[1].EventID {
		t.Fatalf("expected only congestion onset %d, got %+v", events[1].EventID, alerts)
	}
}

func TestCongestionSummary(t *testing.T) {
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
	m.latest["leaf"] = []metric{{Valid: true, Congested: true, Drop: true}, {Valid: true, Drop: true}}
	m.latest["spine"] = []metric{{Congested: true, Valid: false}}
	var counts struct{ Active, Valid, Total int }
	scenarioCall(t, api, "GET", "performance/congestion", nil, &counts)
	if counts.Active != 2 || counts.Valid != 2 || counts.Total != 3 {
		t.Fatalf("unexpected congestion counts with overlapping drops and a missing sample: %+v", counts)
	}
}

func TestCongestionBranches(t *testing.T) {
	p := topologyExample(t, "lab-32x16")
	sw := map[string]fabric.Switch{}
	for _, s := range p.Switches {
		sw[s.Name] = s
	}
	idx := newPathIndex(p, sw)
	// Eight local peer ports plus 24 hosts via four Spines and two links per side.
	got := idx.impact(endpoint{"node-001", "enp65s0f0"})
	if got.Paths != 8+24*4*2*2 || got.Pairs != 31 || got.Hosts != 32 ||
		!slices.Contains(got.Examples, pairImpact{"node-001", "node-004", 2, 2}) {
		t.Fatalf("unexpected access impact: %+v", got)
	}
	if !reflect.DeepEqual(got, idx.impact(endpoint{"leaf-a0", "Eth1/1"})) {
		t.Fatal("the two endpoints of a cable disagree")
	}
	p.Hosts[3].Connections[1].MemberState = "inactive"
	idx = newPathIndex(p, sw)
	if x := idx.impact(endpoint{"leaf-a0", "Eth1/9"}); x.Paths != 0 || x.Pairs != 0 || x.Hosts != 0 {
		t.Fatalf("inactive bond member counted: %+v", x)
	}
	if x := idx.impact(endpoint{"leaf-a0", "Eth1/33"}); x.Paths != 8*24*2 || x.Pairs != 8*24 {
		t.Fatalf("inactive member changed host pairs: %+v", x)
	}
}

func TestSnapshotNICs(t *testing.T) {
	p := topologyExample(t, "lab-32x16")
	switches := map[string]fabric.Switch{}
	for _, sw := range p.Switches {
		switches[sw.Name] = sw
	}
	idx := newPathIndex(p, switches)
	s := &congestionSnapshot{Ranking: []contribution{
		{Path: "node-001 → leaf-a0 → spine-a0:3 → leaf-a1 → node-009"},
		{Path: "node-004 → leaf-a0 → spine-a0:3 → leaf-a1 → node-009"},
		{Path: "node-001 → leaf-b0 → spine-b0:3 → leaf-b1 → node-009"},
	}}
	idx.resolveNICs(s, "A", "snapshot")
	a, b, c := s.Ranking[0], s.Ranking[1], s.Ranking[2]
	for _, nic := range []*pathNIC{a.SourceNIC, a.DestinationNIC, b.DestinationNIC} {
		if nic == nil || nic.Netdev != "enp65s0f0" || nic.LeafPort != "Eth1/1" || nic.Card != "hca-0" {
			t.Fatalf("wrong endpoint %+v", nic)
		}
	}
	if b.SourceNIC != nil || c.SourceNIC != nil || c.DestinationNIC != nil {
		t.Fatal("inferred ambiguous LACP member or crossed planes")
	}
	idx.resolveNICs(s, "B", "current")
	if s.NICSource != "snapshot" || s.Ranking[0].SourceNIC == nil || s.Ranking[2].SourceNIC != nil {
		t.Fatal("current topology replaced frozen NICs")
	}
}
