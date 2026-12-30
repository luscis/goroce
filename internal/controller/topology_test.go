package controller

import (
	"cmp"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"github.com/luscis/goroce/internal/probe"
)

// Expose only physical interfaces and LLDP reports to infer. Roles, planes,
// rails and HCA port numbers must be reconstructed from the observations.
func topologySnapshots(p fabric.Plan) []asset {
	var devices []asset
	snapshots := map[string]*driver.Snapshot{}
	add := func(name, mode string) *driver.Snapshot {
		s := &driver.Snapshot{Target: name}
		snapshots[name] = s
		devices = append(devices, asset{Name: name, Driver: mode, Snapshot: s})
		return s
	}
	link := func(a, ap, b, bp string) {
		snapshots[a].Neighbors = append(snapshots[a].Neighbors, driver.Neighbor{Local: ap, Remote: b, Port: bp})
		snapshots[b].Neighbors = append(snapshots[b].Neighbors, driver.Neighbor{Local: bp, Remote: a, Port: ap})
	}
	port := func(n int) string { return fmt.Sprintf("Eth1/%d", n) }
	for _, sw := range p.Switches {
		s := add(sw.Name, "fakenos")
		for i := 1; i <= sw.Ports; i++ {
			s.Interfaces = append(s.Interfaces, driver.Interface{Name: port(i)})
		}
	}
	for _, u := range p.Uplinks {
		link(u.Leaf, port(u.LeafPort), u.Spine, port(u.SpinePort))
	}
	for _, h := range p.Hosts {
		s := add(h.Name, "linux-ssh")
		for i, c := range h.Connections {
			s.Interfaces = append(s.Interfaces, driver.Interface{
				Name: c.Netdev, Card: c.Card, RDMA: &probe.Port{Device: fmt.Sprintf("mlx5_%d", i)},
				Bond: c.Bond, BondMode: c.BondMode, MemberState: c.MemberState,
			})
			link(h.Name, c.Netdev, c.Leaf, port(c.LeafPort))
		}
	}
	return devices
}

func topologyExample(t *testing.T, name string) fabric.Plan {
	t.Helper()
	f, err := os.Open("../../examples/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want, err := fabric.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	return want
}

func TestTopologyFromExamples(t *testing.T) {
	for _, name := range []string{"pilot", "multirail", "lab-32x16", "hca-512"} {
		t.Run(name, func(t *testing.T) {
			want := topologyExample(t, name)
			devices := topologySnapshots(want)
			slices.Reverse(devices)
			for _, d := range devices {
				slices.Reverse(d.Snapshot.Neighbors)
			}
			got := infer(devices)
			if len(got.Issues) != 0 {
				t.Fatalf("%d unexpected issues, first: %s", len(got.Issues), got.Issues[0])
			}
			if len(got.Hosts) != len(want.Hosts) || len(got.Switches) != len(want.Switches) || len(got.Uplinks) != len(want.Uplinks) {
				t.Fatalf("hosts/switches/uplinks: got %d/%d/%d, want %d/%d/%d", len(got.Hosts), len(got.Switches), len(got.Uplinks), len(want.Hosts), len(want.Switches), len(want.Uplinks))
			}
			slices.SortFunc(want.Switches, func(a, b fabric.Switch) int { return cmp.Compare(a.Name, b.Name) })
			slices.SortFunc(want.Uplinks, func(a, b fabric.Uplink) int {
				return cmp.Or(cmp.Compare(a.Leaf, b.Leaf), cmp.Compare(a.LeafPort, b.LeafPort))
			})
			for i, sw := range got.Switches {
				want.Switches[i].Pod = "" // LLDP cannot infer planned Pod boundaries.
				if !reflect.DeepEqual(sw, want.Switches[i]) {
					t.Errorf("switch: got %+v, want %+v", sw, want.Switches[i])
				}
			}
			for i, u := range got.Uplinks {
				if u != want.Uplinks[i] {
					t.Errorf("uplink: got %+v, want %+v", u, want.Uplinks[i])
				}
			}
			byName := func(a, b fabric.Host) int { return cmp.Compare(a.Name, b.Name) }
			slices.SortFunc(got.Hosts, byName)
			slices.SortFunc(want.Hosts, byName)
			for i, h := range got.Hosts {
				wantHost := want.Hosts[i]
				if h.Name != wantHost.Name || !slices.Equal(h.Connections, wantHost.Connections) {
					t.Errorf("host: got %+v, want %+v", h, wantHost)
				}
			}
			if err := got.Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func fixtureAssets(devices map[string]*fixtureDevice) []asset {
	var list []asset
	for _, name := range keys(devices) {
		d := devices[name]
		list = append(list, asset{Name: name, Driver: d.mode, Snapshot: &d.snap})
	}
	return list
}

func TestTopologyLLDP(t *testing.T) {
	t.Run("unlisted switch ports cannot merge planes", func(t *testing.T) {
		devices := scenario{cards: 2}.fixtures()
		list := fixtureAssets(devices)
		before := infer(list)
		for _, port := range []string{"Eth1/99", "te0/2"} {
			for name, peer := range map[string]string{"spine-a0": "spine-b0", "spine-b0": "spine-a0"} {
				d := &devices[name].snap
				d.Neighbors = append(d.Neighbors, driver.Neighbor{Local: port, Remote: peer, Port: port})
			}
			if got := infer(list); !reflect.DeepEqual(got, before) {
				t.Fatalf("unlisted %s changed the physical topology: %+v", port, got)
			}
		}
	})
	t.Run("exclude virtual functions", func(t *testing.T) {
		devices := scenario{cards: 2}.fixtures()
		devices["node-1"].snap.Interfaces[0].VirtualFunction = true
		p := infer(fixtureAssets(devices))
		if len(p.Hosts) != 2 || len(p.Hosts[0].Connections) != 1 || p.Hosts[0].Connections[0].Leaf != "leaf-b0" {
			t.Fatalf("virtual function inferred as an HCA: %+v", p.Hosts)
		}
	})

	t.Run("one-way uplink and recovery", func(t *testing.T) {
		devices := scenario{cards: 2}.fixtures()
		list := fixtureAssets(devices)
		before := infer(list)
		spine := &devices["spine-b0"].snap
		reports := spine.Neighbors
		spine.Neighbors = nil
		partial := infer(list)
		if len(partial.Switches) != 2 || len(partial.Uplinks) != 1 || partial.Uplinks[0].Spine != "spine-a0" || len(partial.Hosts) != 2 || len(partial.Issues) != 4 {
			t.Fatalf("unexpected partial topology: %+v", partial)
		}
		for _, h := range partial.Hosts {
			if len(h.Connections) != 1 || h.Connections[0].Leaf != "leaf-a0" {
				t.Fatalf("unconfirmed plane included: %+v", h)
			}
		}
		spine.Neighbors = append(reports, reports[0])
		restored := infer(list)
		if !reflect.DeepEqual(restored, before) || len(restored.Uplinks) != 2 {
			t.Fatalf("duplicate report after recovery: %+v", restored)
		}
		if err := restored.Validate(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("ambiguous standby", func(t *testing.T) {
		devices := scenario{cards: 2, bond: "active-backup"}.fixtures()
		leaf := &devices["leaf-b0"].snap
		leaf.Neighbors = append(leaf.Neighbors, driver.Neighbor{Local: "Eth1/5", Remote: "node-1", Port: "enp1s0f1"})
		list := fixtureAssets(devices)
		p := infer(list)
		if len(p.Issues) != 1 || !strings.Contains(p.Issues[0], "node-1 / enp1s0f1") || len(p.Hosts) != 2 || len(p.Hosts[0].Connections) != 3 || len(p.Hosts[1].Connections) != 4 {
			t.Fatalf("unexpected standby resolution: %+v", p)
		}
		for _, c := range p.Hosts[0].Connections {
			if c.Netdev == "enp1s0f1" {
				t.Fatalf("guessed standby peer: %+v", c)
			}
		}
	})
}
