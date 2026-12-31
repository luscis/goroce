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

func TestGoRoCEPodPlaneOutages(t *testing.T) {
	p := topologyExample(t, "goroce")
	for _, pod := range []string{"pod-01", "pod-02"} {
		for _, side := range []string{"A", "B"} {
			f := hostFault{Pod: pod, Plane: side}
			for _, pair := range [][4]string{
				{"node-001", "node-033", "pod-01", "pod-01"},
				{"node-129", "node-161", "pod-02", "pod-02"},
				{"node-001", "node-129", "pod-01", "pod-02"},
				{"node-129", "node-001", "pod-02", "pod-01"},
			} {
				paths := hostRoutes(p, pair[0], pair[1], f)
				if len(paths) != 16 {
					t.Fatal(pair, len(paths))
				}
				for _, path := range paths {
					src := side != path.Plane || pair[2] != pod
					dst := side != path.Plane || pair[3] != pod
					if path.SourceLearned != src || path.TargetLearned != dst || path.Reachable != (src && dst) ||
						(path.SourceProxy != "") != path.Reachable || (path.TargetProxy != "") != path.Reachable {
						t.Fatalf("outage %s/%s: %+v", pod, side, path)
					}
				}
			}
		}
	}
}

func TestGoRoCENoFabricRailChange(t *testing.T) {
	p := topologyExample(t, "goroce")
	rib := newHostRIB()
	sw := map[string]fabric.Switch{}
	for _, s := range p.Switches {
		sw[s.Name] = s
	}
	idx := newPathIndex(p, sw)
	for _, a := range idx.byHost["node-001"] {
		for _, name := range []string{"node-002", "node-033", "node-129"} {
			for _, b := range idx.byHost[name] {
				if a.rail == b.rail || a.plane != b.plane {
					continue
				}
				x, y := endpoint{a.leaf, a.nic.LeafPort}, endpoint{b.leaf, b.nic.LeafPort}
				rib.learned[x] = hostBinding{Leaf: a.leaf, VRF: a.plane + "-R" + a.rail}
				rib.learned[y] = hostBinding{Leaf: b.leaf, VRF: b.plane + "-R" + b.rail}
				rib.allowed[x], rib.allowed[y] = rib.learned[x], rib.learned[y]
				path := rib.resolve(x, y, idx)
				if idx.compatible(a, b) || path.Reachable || path.SourceProxy != "" || path.TargetProxy != "" {
					t.Fatalf("unexpected cross-rail path: %+v", path)
				}
			}
		}
	}
}
