package controller

import (
	"database/sql"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

// Each host has one HCA per plane. Both tiers have the same aggregate
// capacity, including the 96-switch design with two links per Leaf/Spine pair.
type scaleFabric struct{ leaves, spines, parallel int }

func (f scaleFabric) plan() fabric.Plan {
	n := f.spines * f.parallel
	p := fabric.Plan{Name: "scale"}
	for i := 0; i < f.leaves*n; i++ {
		p.Hosts = append(p.Hosts, fabric.Host{Name: fmt.Sprintf("node-%04d", i+1)})
	}
	for rail, plane := range []string{"A", "B"} {
		add := func(role string, i, ports int) string {
			name := fmt.Sprintf("%s-%s%02d", role, plane, i)
			p.Switches = append(p.Switches, fabric.Switch{Name: name, Ports: ports, Naming: "nexus-nxos", Plane: plane, Role: role})
			return name
		}
		var spines []string
		for s := 0; s < f.spines; s++ {
			spines = append(spines, add("spine", s, f.leaves*f.parallel))
		}
		for l := 0; l < f.leaves; l++ {
			leaf := add("leaf", l, 2*n)
			for i := 0; i < n; i++ {
				h := &p.Hosts[l*n+i]
				h.Connections = append(h.Connections, fabric.Connection{Card: fmt.Sprintf("hca%d", rail), Netdev: fmt.Sprintf("eth%d", rail), Port: 1, Rail: strconv.Itoa(rail), Leaf: leaf, LeafPort: i + 1})
				p.Uplinks = append(p.Uplinks, fabric.Uplink{Leaf: leaf, LeafPort: n + i + 1, Spine: spines[i/f.parallel], SpinePort: l*f.parallel + i%f.parallel + 1})
			}
		}
	}
	return p
}

// Replay full device batches through the actual monitor. Alert ports at
// different hops on the same flow must keep independent frozen analyses.
func TestCongestionScale(t *testing.T) {
	for _, f := range []scaleFabric{{8, 8, 1}, {16, 16, 1}, {32, 16, 2}, {32, 32, 1}} {
		p := f.plan()
		t.Run(fmt.Sprintf("%d-switches-%d-HCAs", len(p.Switches), 2*len(p.Hosts)), func(t *testing.T) {
			if err := p.Validate(); err != nil {
				t.Fatal(err)
			}
			assets := topologySnapshots(p)
			start := time.Now()
			got := infer(assets)
			elapsed := time.Since(start)
			if err := got.Validate(); err != nil {
				t.Fatal(err)
			}
			if len(got.Issues) != 0 || !reflect.DeepEqual(p.Hosts, got.Hosts) || !slices.Equal(p.Uplinks, got.Uplinks) {
				t.Fatal("LLDP cabling differs", got.Issues)
			}
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			m := &monitor{db: db, expected: map[string]map[string]metric{}, latest: map[string][]metric{}, endpoints: map[string]int{}}
			for _, a := range assets {
				m.endpoints[a.Name] = 1
			}
			if _, err = m.routes(got, http.NotFoundHandler()); err != nil {
				t.Fatal(err)
			}
			for _, s := range p.Switches {
				if !reflect.DeepEqual(m.paths.switches[s.Name], s) {
					t.Fatal("wrong switch", s.Name)
				}
			}
			n := f.spines * f.parallel
			hosts := len(p.Hosts)
			alternatives := f.spines * f.parallel * f.parallel
			all := 0
			leaves := keys(m.paths.byLeaf)
			for i, a := range leaves {
				x := len(m.paths.byLeaf[a])
				all += x * (x - 1) / 2
				for _, b := range leaves[i+1:] {
					all += x * len(m.paths.byLeaf[b]) * m.paths.branches(a, b, fabric.Uplink{})
				}
			}
			if all != hosts*(n-1+(hosts-n)*alternatives) {
				t.Fatal("unexpected path count", all)
			}
			t.Logf("LLDP=%s hosts=%d cables=%d paths=%d", elapsed, hosts, len(p.Uplinks)+hosts*2, all)
			f.alerts(t, m)
		})
	}
}

func (f scaleFabric) alerts(t *testing.T, m *monitor) {
	n := f.spines * f.parallel
	// A directed transmission also supplies RX on the exact opposite port.
	rates := map[endpoint]uint64{}
	send := func(name string, port int, gbps uint64) endpoint {
		e := endpoint{name, fmt.Sprintf("Eth1/%d", port)}
		rates[e] = gbps
		return e
	}
	type alert struct {
		point  endpoint
		depth  int
		source string
	}
	var levels [4][]alert
	for _, plane := range []string{"A", "B"} {
		for i := 0; i < 2; i++ {
			a, b := 2*i, 2*i+1
			src, dst := fmt.Sprintf("leaf-%s%02d", plane, a), fmt.Sprintf("leaf-%s%02d", plane, b)
			sp := fmt.Sprintf("spine-%s%02d", plane, i)
			up := n + i*f.parallel + 1
			for j, v := range []uint64{55, 20} {
				nic := m.paths.access[endpoint{src, fmt.Sprintf("Eth1/%d", j+1)}]
				rates[endpoint{nic.host, nic.nic.Netdev}] = v
			}
			leaf := send(src, up, 75)
			spine := send(sp, b*f.parallel+1, 75)
			down := send(dst, 1, 75)
			// 1 Gbit/s reverse traffic provides packets on both sides of the alert.
			nic := m.paths.access[down]
			rates[endpoint{nic.host, nic.nic.Netdev}] = 1
			send(dst, up, 1)
			send(sp, a*f.parallel+1, 1)
			send(src, 3, 1)
			levels[3*i] = append(levels[3*i], alert{leaf, 1, src})
			if i == 0 {
				levels[1] = append(levels[1], alert{spine, 2, src})
				levels[2] = append(levels[2], alert{down, 3, src})
			}
		}
	}
	points := slices.Concat(levels[:]...)
	names := keys(m.expected)
	ids := map[int64]bool{}
	tick := 0
	for _, count := range []int{2, 4, 8} {
		hot := map[endpoint]bool{}
		for _, v := range points[:count] {
			hot[v.point] = true
		}
		for k := 0; k <= 8; k++ {
			tick++
			now := time.Unix(int64(tick), 0)
			start := time.Now()
			for _, name := range names {
				batch := sample{Name: name, Simulated: true}
				for _, old := range m.latest[name] {
					p := endpoint{name, old.Port}
					peer, remote, _ := strings.Cut(old.Expected, " ")
					rx, tx := rates[endpoint{peer, remote}], rates[p]
					r := reading{Port: p.port, Peer: peer, Remote: remote, LinkGbps: 100, Queue: 3}
					marks := old.Counters["ecn_marks"]
					if hot[p] && k >= 3 && k <= 5 {
						marks += rx * 25000
						r.Depth = 96
					}
					r.Counters = map[string]uint64{"rx_bytes": rx * 125000000 * uint64(tick), "tx_bytes": tx * 125000000 * uint64(tick), "rx_packets": rx * 125000 * uint64(tick), "ecn_marks": marks, "queue_drops": 0, "pfc_frames": 0}
					batch.Ports = append(batch.Ports, r)
				}
				m.record(name, batch, now)
			}
			elapsed := time.Since(start)
			busy := 0
			for _, ports := range m.latest {
				for _, x := range ports {
					if !x.Congested {
						continue
					}
					busy++
					if !hot[endpoint{x.Name, x.Port}] {
						t.Fatal("spurious alert", x.Name, x.Port)
					}
				}
			}
			want := 0
			if k >= 5 && k <= 7 {
				want = count
			}
			if busy != want {
				t.Fatalf("tick %d got %d alerts want %d", k, busy, want)
			}
			if k != 5 {
				continue
			}
			t.Logf("alerts=%d full batch=%s", count, elapsed)
			for _, a := range points[:count] {
				ports := m.latest[a.point.name]
				pos := slices.IndexFunc(ports, func(x metric) bool { return x.Port == a.point.port })
				if pos < 0 {
					t.Fatal(a)
				}
				x := ports[pos]
				if x.EventID == 0 || ids[x.EventID] || x.Snapshot == nil || x.Impact == nil {
					t.Fatal("missing independent snapshot", a)
				}
				ids[x.EventID] = true
				wantPaths := n * (f.leaves - 1) * n * f.parallel
				if a.depth == 3 {
					wantPaths = n - 1 + (f.leaves-1)*n*f.spines*f.parallel*f.parallel
				}
				if x.Impact.Paths != wantPaths {
					t.Fatalf("%v impact %d want %d", a, x.Impact.Paths, wantPaths)
				}
				opts, rows := x.Snapshot.Options, x.Snapshot.Ports
				for j := 1; j < a.depth; j++ {
					if len(opts) != 1 {
						t.Fatal("wrong upstream", a, j, len(opts))
					}
					in := findPort(rows, opts[0].Port)
					rows, opts = x.Snapshot.Devices[in.Peer], opts[0].Upstream
				}
				if len(opts) != 2 {
					t.Fatal("wrong NIC count", a, len(opts))
				}
				for j, gbps := range []uint64{55, 20} {
					o := opts[j]
					nic := m.paths.access[endpoint{a.source, fmt.Sprintf("Eth1/%d", j+1)}]
					in := findPort(rows, o.Port)
					bytes := uint64(x.Snapshot.AnalysisSeconds*125000000) * gbps
					if o.Stop != "nic" || in == nil || in.Peer != nic.host || in.Remote != nic.nic.Netdev || o.Range == nil || *o.Range != (byteRange{bytes, bytes}) {
						t.Fatalf("%v wrong contribution %+v", a, o)
					}
				}
			}
		}
	}
}

// Every port is active. A cyclic permutation between leaves via each
// spine realizes these margins. The monitor only receives the counters.
// Use -benchtime=1x to measure one batch of two simultaneous alerts.
func BenchmarkDenseCongestion(b *testing.B) {
	for _, f := range []scaleFabric{{8, 8, 1}, {16, 16, 1}, {32, 16, 2}, {32, 32, 1}} {
		p := f.plan()
		b.Run(fmt.Sprintf("%d-switches", len(p.Switches)), func(b *testing.B) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			m := &monitor{db: db, expected: map[string]map[string]metric{}, latest: map[string][]metric{}, endpoints: map[string]int{}}
			assets := topologySnapshots(p)
			for _, a := range assets {
				m.endpoints[a.Name] = 1
			}
			if _, err = m.routes(infer(assets), http.NotFoundHandler()); err != nil {
				b.Fatal(err)
			}
			names := keys(m.expected)
			// Both destination Leafs receive the final sample after their peers.
			targets := []string{"leaf-A01", "leaf-B01"}
			names = append(slices.DeleteFunc(names, func(n string) bool { return slices.Contains(targets, n) }), targets...)
			n := f.spines * f.parallel
			b.ResetTimer()
			for round := 0; round < b.N; round++ {
				b.StopTimer()
				for k := 0; k <= 5; k++ {
					tick := uint64(round*6 + k + 1)
					if k == 5 {
						b.StartTimer()
					}
					for _, name := range names {
						batch := sample{Name: name, Simulated: true}
						for _, x := range m.latest[name] {
							peer, remote, _ := strings.Cut(x.Expected, " ")
							r := reading{Port: x.Port, Peer: peer, Remote: remote, LinkGbps: 100, Queue: 3}
							marks := x.Counters["ecn_marks"]
							if slices.Contains(targets, name) && x.Port == "Eth1/1" && k >= 3 {
								r.Depth = 96
								marks += 25000
							}
							r.Counters = map[string]uint64{"rx_bytes": tick * 125000000, "tx_bytes": tick * 125000000, "rx_packets": tick * 125000, "ecn_marks": marks, "queue_drops": 0, "pfc_frames": 0}
							batch.Ports = append(batch.Ports, r)
						}
						m.record(name, batch, time.Unix(int64(tick), 0))
					}
				}
				b.StopTimer()
				for _, name := range targets {
					ports := m.latest[name]
					at := slices.IndexFunc(ports, func(x metric) bool { return x.Port == "Eth1/1" })
					x := ports[at]
					if x.Snapshot == nil || x.EventID == 0 {
						b.Fatal("missing event")
					}
					leaves := 0
					for _, up := range x.Snapshot.Options {
						for _, sp := range up.Upstream {
							leaves += len(sp.Upstream)
						}
					}
					if leaves != n*(f.leaves-1)*f.parallel*n {
						b.Fatal("unexpected number of NIC branches", leaves)
					}
					b.ReportMetric(float64(leaves), "branches/alert")
				}
			}
		})
	}
}
