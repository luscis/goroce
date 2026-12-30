package controller

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

// Read the same NIC and port targets that setup.py writes to the simulators.
// Test the VLAN at both ends of each cable, independently of UI path labels.
func TestLabVLANPaths(t *testing.T) {
	for _, tc := range []struct {
		profile                                 string
		hosts, rails, perLeaf, spines, parallel int
	}{
		{"32x2", 32, 2, 8, 4, 2},
		{"128x8", 128, 8, 32, 2, 16},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			raw, err := exec.Command("python3", "../../tests/lab/setup.py", "--profile", tc.profile, "--model-only").Output()
			if err != nil {
				t.Fatal(err)
			}
			var model struct {
				Plan     json.RawMessage
				Networks map[string][]driver.Network
				Ports    map[string]map[string]struct {
					Mode, VLANs, LACP string
					Group             int
				}
			}
			if err = json.Unmarshal(raw, &model); err != nil {
				t.Fatal(err)
			}
			p, err := fabric.Parse(bytes.NewReader(model.Plan))
			if err != nil {
				t.Fatal(err)
			}
			if len(p.RailNetworks) != tc.rails || len(p.Hosts) != tc.hosts {
				t.Fatal("wrong network count")
			}
			if tc.rails == 2 && !reflect.DeepEqual(p, topologyExample(t, "lab-32x16")) {
				t.Fatal("example differs from generated plan")
			}
			type nic struct {
				leaf string
				tag  int
				ip   netip.Prefix
			}
			ports := map[string][]nic{}
			tag := func(name string, n int) int {
				settings := model.Ports[name][fmt.Sprintf("Eth1/%d", n)]
				if settings.Mode != "trunk" {
					return 0
				}
				v, _ := strconv.Atoi(settings.VLANs)
				return v
			}
			for i, h := range p.Hosts {
				nets := model.Networks[h.Name]
				if len(nets) != tc.rails {
					t.Fatal(h.Name, "wrong interface count")
				}
				for r, n := range nets {
					net := p.RailNetworks[r]
					if n.VLAN != 120+r || net.VLAN != n.VLAN || net.Rail != strconv.Itoa(r) || len(n.Addresses) != 1 || n.Up == nil || !*n.Up || n.MTU != 9000 {
						t.Fatal(h.Name, n)
					}
					ip := netip.MustParsePrefix(n.Addresses[0])
					if ip.Masked().String() != net.Subnet || ip.Addr().String() != net.Addresses[h.Name] || ip.String() != fmt.Sprintf("10.%d.0.%d/24", 120+r, i+1) {
						t.Fatal(h.Name, ip)
					}
					var leaf string
					for _, c := range h.Connections {
						if c.Rail != net.Rail {
							continue
						}
						dev := c.Netdev
						if c.Bond != "" {
							dev = c.Bond
							s := model.Ports[c.Leaf][fmt.Sprintf("Eth1/%d", c.LeafPort)]
							if s.LACP != "active" || s.Group != 10 {
								t.Fatal("LACP member missing", c)
							}
						}
						if dev != n.Interface || tag(c.Leaf, c.LeafPort) != n.VLAN || leaf != "" && c.Leaf != leaf {
							t.Fatal("access mismatch", h.Name, c)
						}
						leaf = c.Leaf
					}
					if leaf == "" {
						t.Fatal(h.Name, "unconnected rail", r)
					}
					ports[h.Name] = append(ports[h.Name], nic{leaf, n.VLAN, ip})
				}
			}
			// Each entry counts parallel cables with matching trunk tags.
			up := map[string]map[string]int{}
			for _, u := range p.Uplinks {
				a, b := tag(u.Leaf, u.LeafPort), tag(u.Spine, u.SpinePort)
				if a != b {
					t.Fatal("one-sided trunk", u)
				}
				if a == 0 {
					continue
				}
				if up[u.Leaf] == nil {
					up[u.Leaf] = map[string]int{}
				}
				up[u.Leaf][u.Spine]++
				if a != tag(u.Leaf, 1) {
					t.Fatal("wrong uplink tag or leak to Core", u)
				}
			}
			paths := func(a, b nic) int {
				if a.tag != b.tag || !a.ip.Contains(b.ip.Addr()) {
					return 0
				}
				if a.leaf == b.leaf {
					return 1
				}
				total := 0
				for spine, n := range up[a.leaf] {
					total += n * up[b.leaf][spine]
				}
				return total
			}
			local, remote, isolated := 0, 0, 0
			for src, ns := range ports {
				for dst, ds := range ports {
					if src == dst {
						continue
					}
					for r, a := range ns {
						for s, b := range ds {
							got := paths(a, b)
							want := 0
							switch {
							case r != s:
								isolated++
							case a.leaf == b.leaf:
								local++
								want = 1
							default:
								remote++
								want = tc.spines * tc.parallel * tc.parallel
							}
							if got != want {
								t.Fatalf("%s R%d to %s R%d: %d paths, want %d", src, r, dst, s, got, want)
							}
						}
					}
				}
			}
			if local != tc.hosts*(tc.perLeaf-1)*tc.rails || remote != tc.hosts*(tc.hosts-tc.perLeaf)*tc.rails {
				t.Fatal(local, remote)
			}
			t.Logf("directed checks: same Leaf %d, across Leaves %d, isolated rail pairs %d", local, remote, isolated)
			a := ports["node-001"][0]
			b := ports[fmt.Sprintf("node-%03d", tc.perLeaf+1)][0]
			delete(up, b.leaf)
			if paths(a, b) != 0 || paths(b, a) != 0 || paths(a, ports["node-002"][0]) != 1 {
				t.Fatal("trunk isolation failed")
			}
			if tc.rails == 2 && os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
				db, err := sql.Open("sqlite", ":memory:")
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				ui, err := inventoryHandler(db, handler(p), scenarioToken)
				if err != nil {
					t.Fatal(err)
				}
				scenarioBrowser(t, ui, "dual-vlan", "2", "1")
			}
		})
	}
}

func TestHCAEnvironments(t *testing.T) {
	for _, tc := range []struct{ total, hosts, switches, uplinks, networks int }{
		{512, 256, 48, 512, 2}, {2048, 256, 96, 2048, 8}, {4096, 512, 194, 4224, 16},
	} {
		plan := topologyExample(t, fmt.Sprintf("hca-%d", tc.total))
		if len(plan.Hosts) != tc.hosts || len(plan.Switches) != tc.switches || len(plan.Uplinks) != tc.uplinks || len(plan.RailNetworks) != tc.networks {
			t.Fatalf("%d: inconsistent plan", tc.total)
		}
		m := newMonitor(nil)
		m.configure(plan)
		idx := m.paths
		for _, h := range plan.Hosts {
			if len(h.Connections) != tc.total/tc.hosts {
				t.Fatal(h.Name)
			}
		}
		for r, c := range plan.Hosts[0].Connections {
			for _, check := range []struct{ dst, want int }{{1, 1}, {32, 64}, {256, 2048}} {
				if check.dst >= tc.hosts {
					continue
				}
				d := plan.Hosts[check.dst].Connections[r]
				if got := idx.branches(c.Leaf, d.Leaf, fabric.Uplink{}); got != check.want {
					t.Fatalf("%d R%d to %s: %d", tc.total, r, d.Leaf, got)
				}
			}
		}
		if tc.total != 4096 {
			continue
		}
		// Both Cores independently serve the same four Pod/plane banks.
		for _, core := range []string{"core-01", "core-02"} {
			for i := 1; i <= 64; i++ {
				for j := 1; j <= 64; j++ {
					want := (i-1)/32 != (j-1)/32 && (i-1)/16%2 == (j-1)/16%2
					if idx.mayForward(core, fmt.Sprintf("Eth1/%d", i), fmt.Sprintf("Eth1/%d", j)) != want {
						t.Fatalf("unexpected %s forwarding %d to %d", core, i, j)
					}
				}
			}
		}
		// Exercise either single failure and complete loss of inter-Pod routing.
		for _, surviving := range []string{"core-01", "core-02", ""} {
			cut := plan
			cut.Uplinks, cut.Switches = nil, nil
			for _, sw := range plan.Switches {
				if sw.Role != "core" || sw.Name == surviving {
					cut.Switches = append(cut.Switches, sw)
				}
			}
			for _, u := range plan.Uplinks {
				if idx.switches[u.Spine].Role != "core" || u.Spine == surviving {
					cut.Uplinks = append(cut.Uplinks, u)
				}
			}
			if err := cut.Validate(); err != nil {
				t.Fatal(err)
			}
			m = newMonitor(nil)
			m.configure(cut)
			want := 1024
			if surviving == "" {
				want = 0
			}
			for rail, c := range cut.Hosts[0].Connections {
				for _, pair := range []struct{ dst, paths int }{{32, 64}, {256, want}} {
					dst := cut.Hosts[pair.dst].Connections[rail].Leaf
					if got := m.paths.branches(c.Leaf, dst, fabric.Uplink{}); got != pair.paths {
						t.Fatalf("surviving Core %q R%d %s to %s: %d paths, want %d", surviving, rail, c.Leaf, dst, got, pair.paths)
					}
				}
			}
		}
		for i := range plan.Switches {
			plan.Switches[i].Pod = ""
		}
		plan.RailNetworks = nil
		m = newMonitor(nil)
		m.configure(plan)
		if m.paths.mayForward("core-01", "Eth1/1", "Eth1/33") || m.paths.branches("leaf-a101", "leaf-a201", fabric.Uplink{}) != 0 {
			t.Fatal("core transit without known Pod boundaries")
		}
	}
	raw, err := exec.Command("python3", "../../examples/hca-plans.py", "--combined").Output()
	if err != nil {
		t.Fatal(err)
	}
	p, err := fabric.Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	groups := environments(nil, &p, nil)
	sizes := map[int]bool{304: true, 352: true, 706: true}
	for _, g := range groups {
		if !sizes[len(g.Members)] {
			t.Fatal(g.ID, len(g.Members))
		}
		delete(sizes, len(g.Members))
	}
	if len(sizes) != 0 {
		t.Fatal(sizes)
	}
	if os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
		db, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		ui, err := (inventory{db: db, planned: &p}).handler(handler(p), scenarioToken)
		if err != nil {
			t.Fatal(err)
		}
		scenarioBrowser(t, ui, "hca-examples", "8", "1")
	}
}
