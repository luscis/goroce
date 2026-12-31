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

func TestGoRoCECoreModels(t *testing.T) {
	for _, model := range []string{"goroce", "goroce-core-spine"} {
		t.Run(model, func(t *testing.T) {
			plan := topologyExample(t, model)
			sw := map[string]fabric.Switch{}
			for _, s := range plan.Switches {
				sw[s.Name] = s
			}
			cut := plan
			cut.Uplinks = nil
			var cross []fabric.Uplink
			for _, u := range plan.Uplinks {
				a, b := sw[u.Leaf], sw[u.Spine]
				if a.Pod == b.Pod {
					cut.Uplinks = append(cut.Uplinks, u)
					continue
				}
				if !a.AcrossPods(b) || b.Role != "core" || u.LinkGbps != 400 ||
					(model == "goroce" && a.Role != "core") ||
					(model != "goroce" && (a.Role != "spine" || b.Pod != "pod-01" || a.Pod != b.RemotePod)) {
					t.Fatal("unexpected inter-Pod link", u)
				}
				cross = append(cross, u)
			}
			if len(cross) != 256 {
				t.Fatal(len(cross))
			}
			for _, pair := range [][2]string{{"node-001", "node-129"}, {"node-129", "node-001"}} {
				for _, tc := range []struct {
					p     fabric.Plan
					fault hostFault
					want  int
				}{
					{plan, hostFault{}, 16}, {cut, hostFault{}, 0},
					{plan, hostFault{Device: "core-a01"}, 16},
					{plan, hostFault{Pod: "pod-02", Plane: "A"}, 8},
				} {
					got := 0
					for _, path := range hostRoutes(tc.p, pair[0], pair[1], tc.fault) {
						if path.Reachable {
							got++
						}
					}
					if got != tc.want {
						t.Fatal(pair, tc.fault, got, tc.want)
					}
				}
			}
			if model != "goroce" {
				return
			}
			idx := newPathIndex(plan, sw)
			for _, pair := range [][2]string{{"leaf-a101", "leaf-a201"}, {"leaf-a201", "leaf-a101"}} {
				if got := idx.branches(pair[0], pair[1], cross[0]); got != 32*32 {
					t.Fatal("one fixed peer link", got)
				}
			}
			bad := plan
			bad.Uplinks = append([]fabric.Uplink(nil), plan.Uplinks...)
			// Exchange destinations, keeping valid port numbers and rates.
			for i, u := range bad.Uplinks {
				if u.Leaf == "spine-a101" && u.Spine == "core-a01" {
					for j, v := range bad.Uplinks {
						if v.Leaf == "spine-a201" && v.Spine == "core-a05" {
							bad.Uplinks[i].Spine, bad.Uplinks[j].Spine = v.Spine, u.Spine
						}
					}
				}
			}
			if bad.Validate() == nil {
				t.Fatal("accepted a remote Spine bypass")
			}
		})
	}
}
