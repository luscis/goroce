package main

import (
	"github.com/luscis/goroce/internal/driver"
	"testing"
)

func TestDiscoverBond(t *testing.T) {
	for _, mode := range []string{"802.3ad", "active-backup"} {
		t.Run(mode, func(t *testing.T) {
			second := "active"
			if mode == "active-backup" {
				second = "backup"
			}
			host := asset{Name: "host", Driver: "linux-inventory", Snapshot: &driver.Snapshot{
				Interfaces: []driver.Interface{
					{Name: "enp1s0f0", PCI: "0000:01:00.0", Bond: "bond0", BondMode: mode, MemberState: "active"},
					{Name: "enp1s0f1", PCI: "0000:01:00.1", Bond: "bond0", BondMode: mode, MemberState: second}},
				Neighbors: []driver.Neighbor{{Local: "enp1s0f0", Remote: "s1", Port: "Eth1/1"}}}}
			if p := infer([]asset{host}); len(p.Hosts) != 0 || len(p.Switches) != 0 || len(p.Issues) != 2 {
				t.Fatal("premature inference", p)
			}
			leaf := asset{Name: "s1", Driver: "fakenos", Snapshot: &driver.Snapshot{
				Interfaces: []driver.Interface{{Name: "Eth1/1"}, {Name: "Eth1/2"}, {Name: "Eth1/3"}},
				Neighbors: []driver.Neighbor{
					{Local: "Eth1/1", Remote: "host", Port: "enp1s0f0"},
					{Local: "Eth1/2", Remote: "host", Port: "enp1s0f1"},
					{Local: "Eth1/3", Remote: "s2", Port: "Eth1/1"}}}}
			spine := asset{Name: "s2", Driver: "fakenos", Snapshot: &driver.Snapshot{
				Interfaces: []driver.Interface{{Name: "Eth1/1"}},
				Neighbors:  []driver.Neighbor{{Local: "Eth1/1", Remote: "s1", Port: "Eth1/3"}}}}
			p := infer([]asset{spine, host, leaf})
			if len(p.Hosts) != 1 || len(p.Uplinks) != 1 || len(p.Issues) > 0 {
				t.Fatal(p)
			}
			c := p.Hosts[0].Connections
			if len(c) != 2 || c[0].Card != c[1].Card || c[0].Rail != c[1].Rail || c[1].MemberState != second || c[1].BondMode != mode {
				t.Fatal(c)
			}
			if e := p.Validate(); e != nil {
				t.Fatal(e)
			}
			leaf.Snapshot.Neighbors = leaf.Snapshot.Neighbors[2:]
			p = infer([]asset{spine, host, leaf})
			if len(p.Hosts[0].Connections) != 1 || len(p.Issues) != 1 {
				t.Fatal("invented standby wiring", p)
			}
		})
	}
}
