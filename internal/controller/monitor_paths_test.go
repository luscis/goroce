package controller

import (
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func TestStandaloneLeafCongestion(t *testing.T) {
	const leaf = "leaf-15-1"
	sw := asset{Name: leaf, Driver: "onyx-ssh", Snapshot: &driver.Snapshot{Hostname: "switch-323f82"}}
	env := environment{ID: "lab", Members: []string{leaf, "receiver", "sender2", "sender3", "silent", "earlier"}}
	var devices []asset
	add := func(name, port string) {
		h := asset{Name: name, Driver: "linux-ssh", Snapshot: &driver.Snapshot{Hostname: name + ".example"}}
		link := func(port, nic, card, state string) {
			h.Snapshot.Interfaces = append(h.Snapshot.Interfaces, driver.Interface{Name: nic, Card: card, Bond: "bond" + card, BondMode: "active-backup", MemberState: state})
			h.Snapshot.Neighbors = append(h.Snapshot.Neighbors, driver.Neighbor{Local: nic, Remote: sw.Snapshot.Hostname, Port: port})
			sw.Snapshot.Interfaces = append(sw.Snapshot.Interfaces, driver.Interface{Name: port})
			sw.Snapshot.Neighbors = append(sw.Snapshot.Neighbors, driver.Neighbor{Local: port, Remote: h.Snapshot.Hostname, Port: nic})
		}
		link(port, "eth0", "0", "active")
		if name == "sender2" {
			link("Eth1/3", "eth1", "0", "backup")
			link("Eth1/5", "eth2", "1", "active")
		}
		devices = append(devices, h)
	}
	add("receiver", "Eth1/14")
	add("sender2", "Eth1/11")
	add("sender3", "Eth1/17")
	add("earlier", "Eth1/16")
	add("foreign", "Eth1/19")
	add("silent", "Eth1/20")
	devices[len(devices)-1].Snapshot.Neighbors = nil
	view := inventoryView{Devices: append(devices, sw), Environments: []environment{env, {ID: "other", Members: []string{"foreign"}}}}
	discovered := infer(view.Devices)
	view.Fabric = &discovered
	planned := fabric.Plan{Switches: []fabric.Switch{{Name: "planned"}}}
	// The switch reports activity even on ports that are ineligible for
	// this path. Missing reciprocal LLDP must never become a match.
	rx := map[string]uint64{
		"Eth1/11": 960651284, "Eth1/17": 859026142,
		"Eth1/3": 100, "Eth1/5": 100, "Eth1/19": 100, "Eth1/20": 100,
	}
	for _, plan := range []*fabric.Plan{&planned, nil} {
		m := newMonitor(nil)
		m.partitions = &monitorPartitions{}
		m.repartition(inventory{planned: plan}, view)
		g := m.partitions.byName[leaf]
		rows := g.latest[leaf]
		for i, x := range rows {
			for tick := uint64(0); tick <= 3; tick++ {
				c := map[string]uint64{"rx_bytes": tick * rx[x.Port], "tx_bytes": 0}
				if x.Port == "Eth1/14" {
					c["tx_bytes"], c["tx_ecn_marks"] = tick*1819413209, tick*11237
					if tick == 2 {
						c["tx_bytes"] -= 500000000
					}
				}
				if x.Port == "Eth1/17" && tick == 2 {
					c["rx_bytes"] -= 50000000
				}
				if x.Port == "Eth1/11" && tick == 2 {
					c["rx_bytes"] -= 100000000
				}
				if x.Port == "Eth1/16" {
					// More RX than either candidate, but only in the
					// baseline outside the three-second pre-alert window.
					c["rx_bytes"] = 2000000000
				}
				at := time.Unix(int64(tick), 0)
				nic := portSample(at, c).Interfaces[0]
				nic.Name = x.Port
				x = observePort(x, nic, at, time.Second)
			}
			rows[i] = x
		}
		if !rows[0].Congested {
			t.Fatal("missing ECN alert")
		}
		s := rows[0].freeze()
		g.paths.trace(s, g.latest, leaf, 0)
		earlier := findPort(s.Ports, "Eth1/16")
		if s.AnalysisSeconds != 3 || !earlier.Matched || earlier.RXBytes != 0 {
			t.Fatalf("old traffic leaked into inputs: %+v", earlier)
		}
		if len(s.Options) != 2 || s.Options[0].Port != "Eth1/11" || s.Options[1].Port != "Eth1/17" || s.Options[0].Stop != "nic" || s.Options[1].Stop != "nic" {
			t.Fatalf("unexpected inputs: %+v", s.Options)
		}
		if findPort(s.Ports, "Eth1/19").Peer != "" || findPort(s.Ports, "Eth1/20").Matched {
			t.Fatal("foreign or unverified peer leaked")
		}
		// Input 17 and the exit fall together. Input 11 grows. The
		// earlier burst on port 16 must stay outside both intervals.
		for i, x := range rows {
			for _, key := range []string{"rx_bytes", "tx_bytes"} {
				delta := x.Counters[key] / 6
				if x.Port == "Eth1/11" {
					delta = 3 * rx[x.Port]
				} else if x.Port == "Eth1/16" {
					// A post-only burst must not become a new candidate.
					delta = 3000000000
				}
				x.Counters[key] += delta
			}
			for range 2 {
				x.Time = x.Time.Add(time.Second)
				x.trackTraffic()
			}
			rows[i] = x
		}
		rows[0].Snapshot = s
		final := rows[0].completeTrend()
		g.paths.trace(final, g.latest, leaf, 0)
		if final.AnalysisSeconds != 5 || len(final.Options) != 2 || final.Options[0].Port != "Eth1/17" ||
			final.Options[0].After.RX >= 0 || final.Options[1].After.RX <= 0 || s.Options[0].After != nil {
			t.Fatalf("wrong trend ordering: %+v", final.Options)
		}
		if phases, _ := final.Options[0].agreement(); phases != 2 {
			t.Fatalf("expected both growth and decline: %+v", final.Options[0])
		}
	}
	// A matching name in an explicit plan must prevent inferred wiring.
	planned.Switches[0].Name = leaf
	m := newMonitor(nil)
	m.partitions = &monitorPartitions{}
	m.repartition(inventory{planned: &planned}, view)
	if g := m.partitions.byName[leaf]; len(g.paths.access) != 0 || g.latest[leaf][0].Expected != "" {
		t.Fatal("LLDP overrode the planned switch")
	}
}
