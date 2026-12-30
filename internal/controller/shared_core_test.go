package controller

import (
	"bytes"
	"os/exec"
	"slices"
	"testing"

	"github.com/luscis/goroce/internal/fabric"
)

func TestSharedCoreLab(t *testing.T) {
	raw, err := exec.Command("python3", "../../tests/lab/setup.py", "--profile", "128x8", "--plan-only").Output()
	if err != nil {
		t.Fatal(err)
	}
	p, err := fabric.Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Hosts) != 128 || len(p.Switches) != 38 || len(p.Uplinks) != 1032 {
		t.Fatal("unexpected eight-rail lab size")
	}
	m := newMonitor(nil)
	m.configure(p)
	// Each unordered pair has 4x4 NIC choices in either orientation.
	// A fixed Core port selects one local Spine and either remote Spine.
	const pairs = 128 * 127 / 2
	for _, core := range []string{"core-01", "core-02"} {
		if m.paths.mayForward(core, "Eth1/1", "Eth1/2") || !m.paths.mayForward(core, "Eth1/1", "Eth1/3") {
			t.Fatalf("%s must only forward between planes", core)
		}
		got := m.paths.impact(endpoint{core, "Eth1/1"})
		if got.Pairs != pairs || got.Hosts != 128 || got.Paths != pairs*32*16*2*16 {
			t.Fatalf("%s missing cross-plane paths: %+v", core, got)
		}
	}
	// Simulate removing either Core and its cables. Every A/B Leaf pair
	// must retain four Spine combinations, with no change to same-plane forwarding.
	for _, failed := range []string{"", "core-01", "core-02"} {
		plan := p
		plan.Switches = slices.DeleteFunc(slices.Clone(p.Switches), func(s fabric.Switch) bool { return s.Name == failed })
		plan.Uplinks = slices.DeleteFunc(slices.Clone(p.Uplinks), func(u fabric.Uplink) bool { return u.Spine == failed })
		if err := plan.Validate(); err != nil {
			t.Fatal(err)
		}
		monitor := newMonitor(nil)
		monitor.configure(plan)
		idx := monitor.paths
		for a := range idx.byLeaf {
			for b := range idx.byLeaf {
				want := 2 * 16 * 16
				if a == b {
					want = 1
				} else if idx.switches[a].Plane != idx.switches[b].Plane {
					want = 2 * 2 * 2 * 16 * 16
					if failed != "" {
						want /= 2
					}
				}
				if got := idx.branches(a, b, fabric.Uplink{}); got != want {
					t.Fatalf("failed=%q %s to %s: got %d paths, want %d", failed, a, b, got, want)
				}
			}
		}
	}
	for _, sw := range p.Switches {
		if labelWarning("fakenos", sw.Name) != "" {
			t.Fatalf("invalid enrollment label %q", sw.Name)
		}
	}
}

func TestSharedCore(t *testing.T) {
	p := topologyExample(t, "multirail")
	p.Switches = append(p.Switches, fabric.Switch{Name: "bridge", Role: "core", Plane: fabric.SharedPlane, Naming: "nexus-nxos", Ports: 4})
	p.Uplinks = append(p.Uplinks,
		fabric.Uplink{Leaf: "spine-a", LeafPort: 3, Spine: "bridge", SpinePort: 1},
		fabric.Uplink{Leaf: "spine-b", LeafPort: 3, Spine: "bridge", SpinePort: 2})
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	m := newMonitor(nil)
	m.configure(p)
	idx := m.paths
	if m.expected["bridge"]["Eth1/1"].Plane != "A" || m.expected["bridge"]["Eth1/2"].Plane != "B" {
		t.Fatal("shared Core lost per-port plane")
	}
	if !idx.mayForward("bridge", "Eth1/1", "Eth1/2") || !idx.mayForward("bridge", "Eth1/2", "Eth1/1") {
		t.Fatal("missing inter-plane hop")
	}
	// Each pair of distinct hosts contributes 2x2 paths in each plane
	// orientation. Both gateway links see all six unordered host pairs.
	for _, point := range []endpoint{{"bridge", "Eth1/1"}, {"bridge", "Eth1/2"}, {"spine-a", "Eth1/3"}, {"spine-b", "Eth1/3"}} {
		got := idx.impact(point)
		if got.Pairs != 6 || got.Paths != 48 || got.Hosts != 4 {
			t.Fatalf("%v: %+v", point, got)
		}
	}
	// One local NIC has three same-rail peers and six across the bridge.
	if got := idx.impact(endpoint{"node-001", "enp33s0f0"}); got.Paths != 9 {
		t.Fatalf("unexpected access paths: %+v", got)
	}
	p.Switches[len(p.Switches)-1].Plane = "A"
	if p.Validate() == nil {
		t.Fatal("ordinary Core allowed inter-plane forwarding")
	}
	p.Switches[len(p.Switches)-1].Plane = fabric.SharedPlane
	p.Uplinks = p.Uplinks[:len(p.Uplinks)-1]
	if p.Validate() == nil {
		t.Fatal("shared Core with only one plane")
	}
}
