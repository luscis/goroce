package controller

import (
	"bytes"
	"database/sql"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

func TestSinglePodLab(t *testing.T) {
	raw, err := exec.Command("python3", "../../tests/lab/setup.py", "--profile", "128x8", "--plan-only").Output()
	if err != nil {
		t.Fatal(err)
	}
	p, err := fabric.Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Hosts) != 128 || len(p.Switches) != 36 || len(p.Uplinks) != 1024 {
		t.Fatal("unexpected eight-rail lab size")
	}
	if os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
		t.Run("3D topology", func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ui, err := inventoryHandler(db, handler(p), scenarioToken)
			if err != nil {
				t.Fatal(err)
			}
			scenarioBrowser(t, ui, "single-pod", "8", "1")
		})
	}
	m := newMonitor(nil)
	m.configure(p)
	t.Run("dense trace", func(t *testing.T) {
		// Simultaneous activity on every cable would otherwise generate
		// a separate branch for every combination of parallel uplinks.
		start := time.Unix(100, 0)
		end := start.Add(time.Second)
		for _, rows := range m.latest {
			for i := range rows {
				x := &rows[i]
				x.Peer, x.Remote, _ = strings.Cut(x.Expected, " ")
				x.Time = end
				x.history = []trafficSample{{at: start, matched: true}, {at: end, matched: true, rx: 100, tx: 100}}
			}
		}
		leaf := p.Hosts[0].Connections[0].Leaf
		s := &congestionSnapshot{At: end, bounds: []time.Time{start, end}, BucketSeconds: 1}
		m.paths.trace(s, m.latest, leaf, 0)
		var count, limited int
		var visit func([]ingressOption)
		visit = func(options []ingressOption) {
			count += len(options)
			for _, o := range options {
				if o.Stop == "limit" {
					limited++
				}
				visit(o.Upstream)
			}
		}
		visit(s.Options)
		// Equal totals on all 32 uplinks and 32 access ports force every
		// access RX byte up. Only the uplinks can feed the alert exit.
		for _, o := range s.Options {
			if _, ok := m.paths.uplinks[endpoint{leaf, o.Port}]; !ok {
				t.Fatalf("unexpected local input %s", o.Port)
			}
		}
		if !s.TraceLimited || limited == 0 || count > maxTraceOptions || len(s.Options) != 32 {
			t.Fatalf("root=%d total=%d limited=%d", len(s.Options), count, limited)
		}
	})
	for a := range m.paths.byLeaf {
		for b := range m.paths.byLeaf {
			want := 2 * 16 * 16
			if a == b {
				want = 1
			} else if m.paths.switches[a].Plane != m.paths.switches[b].Plane {
				want = 0
			}
			if got := m.paths.branches(a, b, fabric.Uplink{}); got != want {
				t.Fatalf("%s to %s: got %d paths, want %d", a, b, got, want)
			}
		}
	}
	for _, sw := range p.Switches {
		if sw.Role == "core" || sw.Pod != "pod-01" || sw.Role == "spine" && sw.Ports != 256 {
			t.Fatalf("unexpected switch in single Pod: %+v", sw)
		}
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
	if idx.mayForward("bridge", "Eth1/1", "Eth1/2") || idx.mayForward("bridge", "Eth1/2", "Eth1/1") {
		t.Fatal("unexpected inter-plane hop")
	}
	for _, point := range []endpoint{{"bridge", "Eth1/1"}, {"bridge", "Eth1/2"}, {"spine-a", "Eth1/3"}, {"spine-b", "Eth1/3"}} {
		got := idx.impact(point)
		if got.Pairs != 0 || got.Paths != 0 || got.Hosts != 0 {
			t.Fatalf("%v: %+v", point, got)
		}
	}
	// One local NIC has three same-rail peers.
	if got := idx.impact(endpoint{"node-001", "enp33s0f0"}); got.Paths != 3 {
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
