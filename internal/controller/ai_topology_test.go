package controller

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/fabric"
)

func TestAIExamples(t *testing.T) {
	for _, tc := range []struct {
		name                                 string
		hosts, planes, leaves, spines, cores int
	}{
		{"rail-only", 64, 1, 8, 0, 0},
		{"roft", 128, 1, 32, 32, 0},
		{"hpn", 128, 2, 64, 64, 0},
		{"dual-pod-ha", 512, 2, 256, 128, 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			raw, err := exec.Command("python3", "../../examples/ai-topologies.py", "--profile", tc.name, "--csv-dir", dir).Output()
			if err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile("../../examples/" + tc.name + ".yaml")
			if err != nil || !bytes.Equal(raw, saved) {
				t.Fatal("regenerate examples/ai-topologies.py", err)
			}
			p := topologyExample(t, tc.name)
			fanout := min(tc.spines, 32)
			if len(p.Hosts) != tc.hosts || len(p.RailNetworks) != tc.leaves ||
				len(p.Switches) != tc.leaves+tc.spines+tc.cores || len(p.Uplinks) != fanout*tc.leaves+48*tc.cores {
				t.Fatal("unexpected topology size")
			}
			sw := map[string]fabric.Switch{}
			for _, s := range p.Switches {
				sw[s.Name] = s
			}
			if tc.cores > 0 {
				checkHAFailover(t, p, filepath.Join(dir, tc.name+"-failover.csv"))
				for _, link := range p.Uplinks {
					want := 100
					if sw[link.Spine].Role == "core" {
						want = 400
					}
					if link.LinkGbps != want {
						t.Fatalf("expected %dG on %+v", want, link)
					}
				}
			}
			idx := newPathIndex(p, sw)
			for _, h := range p.Hosts {
				if len(h.Connections) != tc.planes*8 {
					t.Fatal(h.Name)
				}
				for i, c := range h.Connections {
					if tc.cores > 0 && c.LinkGbps != 100 {
						t.Fatalf("expected 100G on %s/%s", h.Name, c.Netdev)
					}
					first := p.Hosts[0].Connections[i]
					if c.Card != first.Card || c.Rail != first.Rail || c.Port != first.Port {
						t.Fatal("rail alignment", h.Name, c)
					}
					if len(idx.byLeaf[c.Leaf]) != tc.hosts*8*tc.planes/tc.leaves || len(idx.parallel[c.Leaf]) != fanout {
						t.Fatal("fan-out", c.Leaf)
					}
				}
			}
			for _, a := range idx.byHost["node-001"] {
				for _, b := range idx.byHost["node-033"] {
					if idx.compatible(a, b) != (a.nic.Card == b.nic.Card && a.plane == b.plane) {
						t.Fatal("unexpected rail or plane crossing", a, b)
					}
				}
				for target, want := range map[string]int{"node-002": 1, "node-033": 32, "node-257": 4 * 32 * 32 * 32} {
					if target == "node-257" && tc.cores == 0 {
						continue
					}
					if tc.spines == 0 {
						want = 1
					}
					got := 0
					for _, b := range idx.byHost[target] {
						if idx.compatible(a, b) {
							got += idx.branches(a.leaf, b.leaf, fabric.Uplink{})
						}
					}
					if got != want {
						t.Fatalf("%s R%s/%s got %d paths, want %d", target, a.rail, a.plane, got, want)
					}
				}
			}
			if os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
				db, err := sql.Open("sqlite", ":memory:")
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				ui, err := inventoryHandler(db, handler(p), scenarioToken)
				if err != nil {
					t.Fatal(err)
				}
				scenarioBrowser(t, ui, tc.name, "8", "1")
			}
		})
	}
}

func TestAICombined(t *testing.T) {
	for _, flag := range []string{"--combined", "--showcase"} {
		t.Run(flag, func(t *testing.T) { checkAIEnvironments(t, flag) })
	}
}

func checkAIEnvironments(t *testing.T, flag string) {
	raw, err := exec.Command("python3", "../../examples/ai-topologies.py", flag).Output()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src, db := filepath.Join(dir, "combined.yaml"), filepath.Join(dir, "examples.db")
	if err := os.WriteFile(src, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := load(db, src); err != nil {
		t.Fatal(err)
	}
	p, err := load(db, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"core-ha-a01": 912, "leaf-roft-a101": 192,
		"leaf-hpn-a101": 256, "leaf-rail-01": 72,
	}
	if flag == "--combined" {
		want["leaf-a51201"], want["leaf-a204801"], want["core-01"] = 304, 352, 706
	} else {
		delete(want, "core-ha-a01")
		want["core-g1-a01"], want["core-g2-a01"], want["core-g3-a01"], want["leaf-rail-01"] = 528, 520, 520, 136
		if len(p.Hosts) != 1152 || len(p.Switches) != 1000 || len(p.Uplinks) != 17152 {
			t.Fatal("unexpected showcase size")
		}
		perPod := map[string]int{}
		leafPod := map[string]string{}
		for _, s := range p.Switches {
			leafPod[s.Name] = s.Pod
		}
		for _, h := range p.Hosts {
			perPod[leafPod[h.Connections[0].Leaf]] += h.Spec.HCAs
		}
		if len(perPod) != 9 {
			t.Fatal(perPod)
		}
		for _, n := range perPod {
			if n != 1024 {
				t.Fatal(perPod)
			}
		}
	}
	for _, g := range environments(nil, &p, nil) {
		key := strings.TrimPrefix(g.ID, "plan:hca-examples/")
		if count, ok := want[key]; !ok || count != len(g.Members) {
			t.Fatalf("unexpected environment %s (%d members)", g.ID, len(g.Members))
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Fatalf("missing environments %v", want)
	}
}

func checkHAFailover(t *testing.T, p fabric.Plan, path string) {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 4097 || len(rows[0]) != 18 {
		t.Fatal("invalid paired address export", err)
	}
	nets := map[string]fabric.RailNetwork{}
	for _, n := range p.RailNetworks {
		nets[n.Leaf] = n
	}
	type endpoint struct{ host, dev string }
	expected := map[endpoint]fabric.Connection{}
	for _, h := range p.Hosts {
		for _, c := range h.Connections {
			expected[endpoint{h.Name, c.Netdev}] = c
		}
	}
	for index, row := range rows[1:] {
		for side, off := range []int{3, 9} {
			key := endpoint{row[0], row[off]}
			c := expected[key]
			delete(expected, key)
			n := nets[c.Leaf]
			local := netip.MustParsePrefix(row[off+4])
			remote := netip.MustParsePrefix(row[off+5])
			if row[15] != c.ServiceIP+"/32" || c.Port != side+1 || c.Rail != row[1] || c.Card != row[2] || n.Addresses[key.host] != row[off+1] || n.Gateway != row[off+2] || c.Leaf != row[off+3] ||
				local.Bits() != 22 || remote.Bits() != 22 || !local.Contains(netip.MustParseAddr(row[off+1])) || local.Overlaps(remote) {
				t.Fatalf("invalid binding %v", row)
			}
			peer := p.Hosts[(index/8+256)%512]
			opposite := nets[peer.Connections[index%8*2+side].Leaf]
			if !remote.Contains(netip.MustParseAddr(opposite.Addresses[peer.Name])) {
				t.Fatalf("invalid peer subnet %v", row)
			}
		}
	}
	if len(expected) != 0 {
		t.Fatalf("missing %d ports", len(expected))
	}
}

func TestGoRoCEDeviceRouting(t *testing.T) {
	if os.Getenv("GOROCE_TEST_BROWSER_WS") == "" {
		t.Skip("requires browser")
	}
	for _, mode := range []string{"goroce1", "goroce2", "goroce3", "showcase"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			args := []string{"../../examples/ai-topologies.py", "--csv-dir", dir}
			if mode == "showcase" {
				args = append(args, "--showcase")
			} else {
				args = append(args, "--profile", mode)
			}
			raw, err := exec.Command("python3", args...).Output()
			if err != nil {
				t.Fatal(err)
			}
			plan, err := fabric.Parse(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ui, err := (inventory{db: db, planned: &plan}).handler(handler(plan), scenarioToken)
			if err != nil {
				t.Fatal(err)
			}
			scenarioBrowser(t, ui, "device-routing", mode, dir)
		})
	}
}
