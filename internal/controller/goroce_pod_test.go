package controller

import (
	"testing"

	"github.com/luscis/goroce/internal/fabric"
)

func TestGoRoCEPodBoundary(t *testing.T) {
	p := topologyExample(t, "goroce")
	sw := make(map[string]fabric.Switch)
	for _, s := range p.Switches {
		sw[s.Name] = s
	}
	cards := make(map[string]int)
	for _, host := range p.Hosts {
		pod := sw[host.Connections[0].Leaf].Pod
		seen := make(map[string]bool)
		for _, c := range host.Connections {
			if leaf := sw[c.Leaf]; leaf.Role != "leaf" || leaf.Pod != pod {
				t.Fatalf("%s has nonlocal access via %s", host.Name, c.Leaf)
			}
			seen[c.Card] = true
		}
		if len(seen) != 8 || len(host.Connections) != 16 {
			t.Fatalf("%s must have eight dual-port HCAs", host.Name)
		}
		cards[pod] += len(seen)
	}
	if len(cards) != 2 || cards["pod-01"] != 1024 || cards["pod-02"] != 1024 {
		t.Fatalf("physical HCAs per Pod: %v", cards)
	}

	// Remove every Core link without disturbing either Pod's internal fabric.
	isolated := p
	isolated.Uplinks = nil
	for _, link := range p.Uplinks {
		if sw[link.Spine].Role == "core" {
			continue
		}
		if sw[link.Leaf].Pod != sw[link.Spine].Pod {
			t.Fatalf("direct cross-Pod link: %+v", link)
		}
		isolated.Uplinks = append(isolated.Uplinks, link)
	}
	check := func(plan fabric.Plan, from, to string, want bool) {
		t.Helper()
		paths := hostRoutes(plan, from, to, hostFault{})
		if len(paths) != 16 {
			t.Fatalf("%s to %s: got %d rail/plane pairs", from, to, len(paths))
		}
		for _, path := range paths {
			if !path.SourceLearned || !path.TargetLearned || path.Reachable != want ||
				(path.SourceProxy != "") != want || (path.TargetProxy != "") != want {
				t.Fatalf("%s to %s: want reachable=%v, got %+v", from, to, want, path)
			}
		}
	}
	check(p, "node-001", "node-129", true)
	check(isolated, "node-001", "node-129", false)
	check(isolated, "node-129", "node-001", false)
	check(isolated, "node-001", "node-033", true)
	check(isolated, "node-129", "node-161", true)
}
