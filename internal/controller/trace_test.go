package controller

import (
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

// Two Leafs share spine-x. The third is reachable via core and spine-y.
// Use reciprocal LLDP observations, not switch names, to recover the tiers.
func tracePlan(t *testing.T) fabric.Plan {
	t.Helper()
	p := fabric.Plan{Name: "three tiers"}
	for _, name := range []string{"leaf-a", "leaf-b", "leaf-c", "spine-x", "spine-y", "core"} {
		role, _, _ := strings.Cut(name, "-")
		p.Switches = append(p.Switches, fabric.Switch{Name: name, Role: role, Plane: "A", Naming: "nexus-nxos", Ports: 8})
	}
	for _, h := range []struct {
		name, leaf string
		port       int
	}{
		{"one", "leaf-a", 1}, {"two", "leaf-a", 2}, {"three", "leaf-b", 1}, {"four", "leaf-c", 1},
	} {
		p.Hosts = append(p.Hosts, fabric.Host{Name: h.name, Connections: []fabric.Connection{{Card: "hca", Port: 1, Netdev: "eth0", Leaf: h.leaf, LeafPort: h.port, Rail: "0"}}})
	}
	p.Uplinks = []fabric.Uplink{
		{Leaf: "leaf-a", LeafPort: 8, Spine: "spine-x", SpinePort: 1},
		{Leaf: "leaf-b", LeafPort: 8, Spine: "spine-x", SpinePort: 2},
		{Leaf: "leaf-c", LeafPort: 8, Spine: "spine-y", SpinePort: 1},
		{Leaf: "spine-x", LeafPort: 8, Spine: "core", SpinePort: 1},
		{Leaf: "spine-y", LeafPort: 8, Spine: "core", SpinePort: 2},
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	got := infer(topologySnapshots(p))
	if len(got.Uplinks) != 5 || got.Switches[0].Role != "core" {
		t.Fatalf("third tier missing: %+v", got)
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	return got
}

// The fixture sends one unicast flow. Only the alert port reports queue
// counters. The other ports provide RX/TX and peer data alone.
func replayTrace(t *testing.T, route []string, alert endpoint, adjust func(string, int, *reading)) metric {
	t.Helper()
	p := tracePlan(t)
	if alert.name == "leaf-c" {
		// A shorter physical alternative exists, but only the Core path
		// carries traffic. Both should be visible during path inspection.
		p.Uplinks = append(p.Uplinks, fabric.Uplink{Leaf: "leaf-c", LeafPort: 7, Spine: "spine-x", SpinePort: 3})
		if err := p.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	return replayTracePlan(t, p, route, alert, adjust)
}

func replayTracePlan(t *testing.T, p fabric.Plan, route []string, alert endpoint, adjust func(string, int, *reading)) metric {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := &monitor{db: db, expected: map[string]map[string]metric{}, latest: map[string][]metric{}, endpoints: map[string]int{}}
	for _, sw := range p.Switches {
		m.endpoints[sw.Name] = 1
	}
	for _, host := range p.Hosts {
		m.endpoints[host.Name] = 1
	}
	h, err := m.routes(p, web(p, true))
	if err != nil {
		t.Fatal(err)
	}
	order := keys(m.expected)
	pos := slices.Index(order, alert.name)
	order = append(slices.Delete(order, pos, pos+1), alert.name)
	var first metric
	for tick := 0; tick <= 8; tick++ {
		for _, name := range order {
			lag := time.Duration(0)
			if name != alert.name {
				lag = 250 * time.Millisecond
			}
			now := time.Unix(int64(2*tick+10), 0).Add(-lag)
			s := sample{Name: name, Simulated: true, period: 2 * time.Second}
			for port, x := range m.expected[name] {
				r := reading{Port: port, Queue: 3, Counters: map[string]uint64{"rx_bytes": 0, "tx_bytes": 0}}
				fmt.Sscan(x.Expected, &r.Peer, &r.Remote)
				at := slices.Index(route, name)
				if at > 0 && route[at-1] == r.Peer {
					r.Counters["rx_bytes"] = uint64(now.UnixMilli()) * 100
				}
				if at >= 0 && at+1 < len(route) && route[at+1] == r.Peer {
					r.Counters["tx_bytes"] = uint64(now.UnixMilli()) * 100
				}
				if (endpoint{name, port}) == alert {
					r.Counters["rx_packets"] = uint64(tick) * 100
					r.Counters["ecn_marks"] = 0
					r.Counters["queue_drops"] = 0
					r.Counters["pfc_frames"] = 0
					if tick >= 5 {
						r.Counters["ecn_marks"] = 20
					}
					if tick == 5 {
						r.Depth = 10
					}
				}
				if adjust != nil {
					adjust(name, tick, &r)
				}
				s.Ports = append(s.Ports, r)
			}
			m.record(name, s, now)
		}
		if tick == 5 {
			for _, x := range m.latest[alert.name] {
				if x.Port == alert.port {
					first = x
				}
			}
		}
	}
	if first.EventID == 0 || !first.Congested || first.Snapshot == nil {
		t.Fatal("missing alert")
	}
	var replay metric
	scenarioCall(t, h, "GET", fmt.Sprintf("events/%d", first.EventID), nil, &replay)
	if !first.Snapshot.PostPending || first.Snapshot.Seconds != 6 || replay.Snapshot.PostPending || !reflect.DeepEqual(first.Snapshot.Buckets[:3], replay.Snapshot.Buckets[:3]) {
		t.Fatal("post-alert update changed the initial three cycles")
	}
	if (alert.name == "core" || alert.name == "leaf-c" && adjust == nil) && os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
		ui, err := inventoryHandler(db, h, scenarioToken)
		if err != nil {
			t.Fatal(err)
		}
		scenario := "trace"
		if alert.name == "leaf-c" {
			scenario = "trace-deep"
		}
		scenarioBrowser(t, ui, scenario, fmt.Sprint(first.EventID), "0")
	}
	return replay
}

func TestCongestionTraceLocations(t *testing.T) {
	local := []string{"one", "leaf-a", "two"}
	cross := []string{"one", "leaf-a", "spine-x", "leaf-b", "three"}
	core := []string{"one", "leaf-a", "spine-x", "core", "spine-y", "leaf-c", "four"}
	for _, tc := range []struct {
		name  string
		route []string
		hot   endpoint
		depth int
		stop  string
	}{
		{"NIC", local, endpoint{"one", "eth0"}, 0, ""},
		{"LeafUplink", cross, endpoint{"leaf-a", "Eth1/8"}, 1, "nic"},
		{"Spine", cross, endpoint{"spine-x", "Eth1/2"}, 2, "nic"},
		{"LeafDownlinkLocal", local, endpoint{"leaf-a", "Eth1/2"}, 1, "nic"},
		{"LeafDownlinkRemote", cross, endpoint{"leaf-b", "Eth1/1"}, 3, "nic"},
		{"Core", core, endpoint{"core", "Eth1/2"}, 3, "nic"},
		{"SpineAcrossCore", core, endpoint{"spine-y", "Eth1/1"}, 4, "nic"},
		{"LeafAcrossCore", core, endpoint{"leaf-c", "Eth1/1"}, 5, "nic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := replayTrace(t, tc.route, tc.hot, nil)
			s := x.Snapshot
			if x.Impact.Paths == 0 {
				t.Fatal("missing topology candidates")
			}
			if s.Seconds != 10 || s.BucketSeconds != 2 || !s.ByCycle || (tc.depth > 0 && (s.AnalysisSeconds != 9.75 || s.AnalysisAt.Sub(s.At) != 3750*time.Millisecond)) {
				t.Fatalf("window %v / %v", s.Seconds, s.AnalysisSeconds)
			}
			ports, options := s.Ports, s.Options
			if len(ports) == 0 || len(s.Devices) != max(0, tc.depth-1) {
				t.Fatalf("device coverage %v", s.Devices)
			}
			for i := 1; i <= tc.depth; i++ {
				if len(options) != 1 {
					t.Fatalf("level %d options %+v", i, options)
				}
				o := options[0]
				p := findPort(ports, o.Port)
				want := tc.route[slices.Index(tc.route, tc.hot.name)-i]
				if p == nil || p.Peer != want || p.RXBytes != 975000 || o.Overlap != 9.75 {
					t.Fatalf("level %d port %+v option %+v", i, p, o)
				}
				if o.Range == nil || *o.Range != (byteRange{975000, 975000}) {
					t.Fatalf("wrong conditional range %+v", o.Range)
				}
				if i == tc.depth && (o.Stop != tc.stop || tc.stop == "nic" && (p.Remote != "eth0" || o.PeerTXBytes == nil)) {
					t.Fatalf("termination %+v", o)
				}
				ports, options = s.Devices[p.Peer], o.Upstream
			}
			if len(options) != 0 {
				t.Fatal("continued past terminal endpoint")
			}
		})
	}
}

func TestCongestionTraceEvidence(t *testing.T) {
	for _, fault := range []string{"missing", "peer", "disjoint", "unbalanced"} {
		t.Run(fault, func(t *testing.T) {
			x := replayTrace(t, []string{"one", "leaf-a", "spine-x", "leaf-b", "three"}, endpoint{"spine-x", "Eth1/2"}, func(name string, tick int, r *reading) {
				if name != "leaf-a" || r.Port != "Eth1/8" {
					return
				}
				switch fault {
				case "missing":
					if tick == 3 {
						r.Counters = nil
					}
				case "peer":
					if tick == 3 {
						r.Remote = "Eth1/7"
					}
				case "disjoint":
					r.Counters["tx_bytes"] = 0
				case "unbalanced":
					r.Counters["tx_bytes"] *= 2
				}
			})
			o := x.Snapshot.Options[0]
			if fault == "unbalanced" {
				if o.Range != nil || len(o.Upstream) != 1 || o.Upstream[0].Range != nil {
					t.Fatal("propagated an inconsistent range")
				}
			} else if o.Stop != fault || len(o.Upstream) != 0 {
				t.Fatalf("bad stop %+v", o)
			}
		})
	}
}

// The Spine input and the Leaf output both transmit throughout the window.
// The alert exit is active only at the end, while the source NIC sent only
// at the beginning. Local overlaps alone must not produce a complete path.
func TestTraceRequiresCommonActivity(t *testing.T) {
	x := replayTrace(t, []string{"one", "leaf-a", "spine-x", "leaf-b", "three"}, endpoint{"spine-x", "Eth1/2"}, func(name string, tick int, r *reading) {
		switch {
		case name == "spine-x" && r.Port == "Eth1/2":
			r.Counters["tx_bytes"] = uint64(max(0, tick-4)) * 100
		case name == "leaf-a" && r.Port == "Eth1/1":
			r.Counters["rx_bytes"] = uint64(min(tick, 1)) * 100
		}
	})
	if options := x.Snapshot.Options; len(options) != 1 || options[0].Stop != "noInput" || len(options[0].Upstream) > 0 {
		t.Fatalf("joined disjoint observations: %+v", options)
	}
}

func TestTraceCoreCabling(t *testing.T) {
	p := tracePlan(t)
	list := topologySnapshots(p)
	for _, a := range list {
		if a.Name == "core" {
			a.Snapshot.Neighbors = a.Snapshot.Neighbors[:1]
		}
	}
	for _, s := range infer(list).Switches {
		if s.Role == "core" {
			t.Fatal("inferred core from a single verified spine")
		}
	}
	p.Uplinks[0].Spine = "core"
	p.Uplinks[0].SpinePort = 3
	if p.Validate() == nil {
		t.Fatal("accepted direct Leaf to Core link")
	}
}

func TestTraceBranchStops(t *testing.T) {
	idx := pathIndex{access: map[endpoint]pathAccess{}}
	a := traceAnalysis{idx: &idx}
	var option ingressOption
	a.follow(&option, endpoint{"spine", "Eth1/1"}, portTraffic{Peer: "leaf"}, []string{"leaf", "spine"}, 1)
	if option.Stop != "cycle" || option.Upstream != nil {
		t.Fatal(option)
	}
}

func TestTraceSharedCore(t *testing.T) {
	p := tracePlan(t)
	for i, sw := range p.Switches {
		switch sw.Name {
		case "leaf-c", "spine-y":
			p.Switches[i].Plane = "B"
		case "core":
			p.Switches[i].Plane = fabric.SharedPlane
		}
	}
	// Every host has one HCA in each plane. Only one A → B flow is active.
	for i := range p.Hosts {
		h := &p.Hosts[i]
		other := fabric.Connection{Card: "second", Port: 1, Netdev: "eth1", Leaf: "leaf-c", LeafPort: i + 2, Rail: "1"}
		if h.Name == "four" {
			h.Connections[0].Rail = "1"
			other.Leaf, other.Rail = "leaf-a", "0"
		}
		h.Connections = append(h.Connections, other)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	route := []string{"one", "leaf-a", "spine-x", "core", "spine-y", "leaf-c", "four"}
	for _, broken := range []bool{false, true} {
		x := replayTracePlan(t, p, route, endpoint{"leaf-c", "Eth1/1"}, func(name string, tick int, r *reading) {
			if broken && name == "leaf-a" && r.Port == "Eth1/8" {
				r.Counters["tx_bytes"] = 0
			}
		})
		s := x.Snapshot
		opts, ports := s.Options, s.Ports
		for i := 4; i >= 0; i-- {
			if len(opts) != 1 {
				t.Fatalf("expected one branch to %s, got %d", route[i], len(opts))
			}
			o := opts[0]
			port := findPort(ports, o.Port)
			if port == nil || port.Peer != route[i] {
				t.Fatalf("expected peer %s, got %+v", route[i], port)
			}
			if broken && i == 1 {
				if o.Stop != "disjoint" || o.Range != nil || len(o.Upstream) != 0 {
					t.Fatalf("traced through missing upstream activity: %+v", o)
				}
				break
			}
			if o.Range == nil || *o.Range != (byteRange{975000, 975000}) || i == 0 && o.Stop != "nic" {
				t.Fatalf("incorrect shared Core inference at %s: %+v", route[i], o)
			}
			opts, ports = o.Upstream, s.Devices[port.Peer]
		}
	}
}

func TestTraceCommonEndRequiresReciprocalPeer(t *testing.T) {
	m := newMonitor(nil)
	m.configure(tracePlan(t))
	now := time.Unix(100, 0)
	a := traceAnalysis{idx: m.paths, s: &congestionSnapshot{At: now, BucketSeconds: 2}, batch: m.latest, end: now}
	for _, rows := range m.latest {
		for i := range rows {
			x := &rows[i]
			x.Peer, x.Remote, _ = strings.Cut(x.Expected, " ")
			x.Time, x.history = now, make([]trafficSample, 2)
		}
	}
	src := &m.latest["one"][0]
	src.Time = now.Add(-time.Second)
	alert := endpoint{"leaf-c", "Eth1/1"}
	if got := a.commonEnd(alert); got != src.Time {
		t.Fatalf("missing fifth switch's NIC when aligning samples: %v", got)
	}
	src.Remote = "Eth1/7"
	if got := a.commonEnd(alert); got != now {
		t.Fatalf("unconfirmed peer shortened the window: %v", got)
	}
}
