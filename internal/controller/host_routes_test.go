package controller

import "testing"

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
