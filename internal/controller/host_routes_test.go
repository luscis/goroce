package controller

import (
	"bytes"
	"os/exec"
	"reflect"
	"testing"

	"github.com/luscis/goroce/internal/fabric"
)

func TestHostRoutes(t *testing.T) {
	p := topologyExample(t, "hpn")
	a, b := "node-001", "node-033"
	paths := hostRoutes(p, a, b, hostFault{})
	if len(paths) != 16 || !paths[0].Reachable || !paths[1].Reachable || paths[0].Target.Prefix != paths[1].Target.Prefix ||
		paths[0].TargetProxy == paths[1].TargetProxy {
		t.Fatal(paths)
	}
	for _, f := range []hostFault{{Host: b, Neighbor: "enp17s0f0"}, {Host: b, Port: "enp17s0f0"}, {Device: "leaf-a102"}, {Plane: "A"}} {
		state := hostRoutes(p, a, b, f)
		if state[0].TargetLearned || state[0].Reachable || state[0].SourceProxy != "" || !state[1].Reachable ||
			state[1].Target.Prefix != paths[0].Target.Prefix {
			t.Fatal(f, state[:2])
		}
	}
	same := hostRoutes(p, a, "node-002", hostFault{})
	if same[0].SourceProxy == "" || same[0].SourceProxy != same[0].TargetProxy {
		t.Fatal(same[0])
	}
	card := hostRoutes(p, a, b, hostFault{Host: a, Card: "hca-0"})
	if card[0].Reachable || card[1].Reachable || !card[2].Reachable {
		t.Fatal(card[:3])
	}
	rib := newHostRIB()
	port := endpoint{"leaf-a101", "Eth1/1"}
	rib.allowed[port] = paths[0].Source
	if rib.learn(port, "10.1.2.3") || !rib.learn(port, p.Hosts[0].Connections[0].ServiceIP) {
		t.Fatal("invalid learn")
	}
	rib.withdraw(port)
	if len(rib.learned) != 0 || !rib.learn(port, p.Hosts[0].Connections[0].ServiceIP) {
		t.Fatal("invalid relearn")
	}
}

func TestGoRoCEHostBGP(t *testing.T) {
	raw, err := exec.Command("python3", "../../examples/ai-topologies.py", "--profile", "goroce3").Output()
	if err != nil {
		t.Fatal(err)
	}
	p, err := fabric.Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	base := topologyExample(t, "goroce-core-spine")
	if !reflect.DeepEqual(p.Uplinks, base.Uplinks) || !reflect.DeepEqual(p.RailNetworks, base.RailNetworks) || len(p.Hosts) != len(base.Hosts) {
		t.Fatal("CE3 must retain CE2 wiring and addressing")
	}
	for i, h := range p.Hosts {
		if h.BGPASN != 4200000001+uint32(i) || !h.BFD || !reflect.DeepEqual(h.Connections, base.Hosts[i].Connections) {
			t.Fatalf("wrong CE3 host plan for %s", h.Name)
		}
	}
	paths := hostRoutes(p, "node-001", "node-129", hostFault{})
	if len(paths) != 16 || paths[0].SourceNextHop != "10.160.0.1" || paths[0].TargetNextHop != "10.160.64.1" {
		t.Fatal(paths)
	}
	for _, v := range paths {
		if !v.Reachable || v.SourceProxy != "" || v.TargetProxy != "" || v.Source.ASN != 4200000001 || v.Target.ASN != 4200000129 || !v.Source.BFD {
			t.Fatal(v)
		}
	}
	fault := hostFault{Host: "node-129", Neighbor: "enp17s0f0"}
	down := hostRoutes(p, "node-001", "node-129", fault)
	if down[0].Reachable || down[0].SourceNextHop != "" || down[0].TargetLearned || !down[0].SourceLearned ||
		!down[1].Reachable || down[1].SourceNextHop != "10.160.32.1" || down[1].Target.Prefix != paths[0].Target.Prefix {
		t.Fatal(down[:2])
	}
	// Fabric failures preserve both access sessions, even with no viable path.
	cut := hostFault{LeafUplinks: "leaf-a201"}
	for _, tc := range []struct {
		from, to string
		fault    hostFault
		a, b     int
	}{
		{"001", "129", hostFault{Device: "spine-a201"}, 8, 8},
		{"001", "129", hostFault{Device: "core-a01"}, 8, 8},
		{"001", "129", cut, 7, 8},
		{"129", "001", cut, 7, 8},
		{"001", "161", cut, 8, 8},
		{"129", "130", cut, 8, 8},
		{"129", "161", cut, 7, 8},
		{"001", "129", hostFault{Egress: "A"}, 0, 8},
		{"129", "001", hostFault{Egress: "B"}, 8, 0},
		{"001", "129", hostFault{Egress: "AB"}, 0, 0},
		{"129", "161", hostFault{Egress: "AB"}, 8, 8},
	} {
		state := hostRoutes(p, "node-"+tc.from, "node-"+tc.to, tc.fault)
		count := map[string]int{}
		for _, path := range state {
			if !path.SourceLearned || !path.TargetLearned ||
				path.Reachable != (path.SourceNextHop != "") || path.Reachable != (path.TargetNextHop != "") {
				t.Fatal(tc, path)
			}
			if path.Reachable {
				count[path.Plane]++
			}
		}
		if len(state) != 16 || count["A"] != tc.a || count["B"] != tc.b || state[0].Reachable != (tc.a == 8) {
			t.Fatal(tc, count)
		}
	}
	for _, asn := range []uint32{0, 65011, 4200000002} {
		p.Hosts[0].BGPASN = asn
		if p.Validate() == nil {
			t.Fatalf("accepted invalid host ASN %d", asn)
		}
	}
	p.Hosts[0].BGPASN = 4200000001
	for i, sw := range p.Switches {
		if sw.Role == "leaf" {
			p.Switches[i].ProxyMAC = "02:47:02:00:00:01"
			break
		}
	}
	if p.Validate() == nil {
		t.Fatal("accepted proxy ARP on a Per-Node BGP Leaf")
	}
}
