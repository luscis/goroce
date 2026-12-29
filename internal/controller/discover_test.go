package controller

import (
	"testing"

	"github.com/luscis/goroce/internal/driver"
)

func TestDiscoverBond(t *testing.T) {
	for _, mode := range []string{"802.3ad", "active-backup"} {
		t.Run(mode, func(t *testing.T) {
			second := "active"
			if mode == "active-backup" {
				second = "backup"
			}
			host := asset{Name: "host", Driver: "linux-ssh", Snapshot: &driver.Snapshot{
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

func TestDiscoverOnyxLabels(t *testing.T) {
	host := asset{Name: "node-15-3", Driver: "linux-ssh", Snapshot: &driver.Snapshot{Hostname: "node-3.example",
		Interfaces: []driver.Interface{{Name: "eth0", Bond: "bond1", Card: "nic1"}},
		Neighbors:  []driver.Neighbor{{Local: "eth0", Remote: "switch-323f82", Port: "Eth1/17"}}}}
	leaf := asset{Name: "leaf-15", Driver: "onyx-ssh", Snapshot: &driver.Snapshot{Hostname: "switch-323f82",
		Interfaces: []driver.Interface{{Name: "Eth1/17"}, {Name: "Eth1/22"}},
		Neighbors:  []driver.Neighbor{{Local: "Eth1/17", Remote: "node-3.example", Port: "eth0"}, {Local: "Eth1/22", Remote: "spine-1", Port: "Eth1/1"}}}}
	spine := asset{Name: "spine-1", Driver: "onyx-ssh", Snapshot: &driver.Snapshot{
		Interfaces: []driver.Interface{{Name: "Eth1/1"}},
		Neighbors:  []driver.Neighbor{{Local: "Eth1/1", Remote: "switch-323f82", Port: "Eth1/22"}}}}
	p := infer([]asset{host, leaf, spine})
	if len(p.Switches) != 2 || p.Switches[0].Naming != "nvidia-onyx" || len(p.Hosts) != 1 || p.Hosts[0].Connections[0].Leaf != leaf.Name || len(p.Uplinks) != 1 {
		t.Fatal(p)
	}
	other := asset{Name: "leaf-16", Driver: "onyx-ssh", Snapshot: &driver.Snapshot{Hostname: "switch-323f82"}}
	if p := infer([]asset{host, leaf, spine, other}); len(p.Uplinks) != 0 {
		t.Fatal("ambiguous hostname created link", p)
	}
}

func TestMaipuUplink(t *testing.T) {
	leaf := asset{Name: "leaf-a0", Driver: driver.MaipuNSS5820, Snapshot: &driver.Snapshot{
		Interfaces: []driver.Interface{{Name: "te0/1"}, {Name: "100ge0/54"}},
		Neighbors:  []driver.Neighbor{{Local: "te0/1", Remote: "node-1", Port: "enp1s0"}, {Local: "100ge0/54", Remote: "spine-a0", Port: "Eth1/3"}}}}
	spine := asset{Name: "spine-a0", Driver: driver.Cisco93180, Snapshot: &driver.Snapshot{
		Interfaces: []driver.Interface{{Name: "Eth1/3"}}, Neighbors: []driver.Neighbor{{Local: "Eth1/3", Remote: "leaf-a0", Port: "100ge0/54"}}}}
	host := asset{Name: "node-1", Driver: driver.LinuxSSH, Snapshot: &driver.Snapshot{
		Interfaces: []driver.Interface{{Name: "enp1s0", Card: "hca", Bond: "bond0"}},
		Neighbors:  []driver.Neighbor{{Local: "enp1s0", Remote: "leaf-a0", Port: "te0/1"}}}}
	p := infer([]asset{host, leaf, spine})
	if len(p.Uplinks) != 1 || p.Uplinks[0].LeafPort != 54 || len(p.Hosts) != 1 || len(p.Switches) != 2 {
		t.Fatal(p)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	for n, name := range map[int]string{1: "te0/1", 48: "te0/48", 49: "40ge0/49", 50: "40ge0/50", 51: "100ge0/51", 54: "100ge0/54"} {
		if p.Switches[0].PortName(n) != name || portNumber(name) != n {
			t.Fatal(n, name)
		}
	}
}

func TestDiscoverComwareSlots(t *testing.T) {
	const ge = "GigabitEthernet1/0/1"
	const xge = "Ten-GigabitEthernet2/0/1"
	leaf := asset{Name: "leaf-1", Driver: driver.H3CComware, Snapshot: &driver.Snapshot{ProductModel: "S7503E-M", Interfaces: []driver.Interface{{Name: ge}, {Name: xge}},
		Neighbors: []driver.Neighbor{{Local: ge, Remote: "node-1", Port: "eth0"}, {Local: xge, Remote: "spine-1", Port: "eth-0-40"}}}}
	spine := asset{Name: "spine-1", Driver: driver.NetworkOSE550, Snapshot: &driver.Snapshot{Interfaces: []driver.Interface{{Name: "eth-0-40"}},
		Neighbors: []driver.Neighbor{{Local: "eth-0-40", Remote: "leaf-1", Port: xge}}}}
	host := asset{Name: "node-1", Driver: driver.LinuxSSH, Snapshot: &driver.Snapshot{Interfaces: []driver.Interface{{Name: "eth0", Bond: "bond1", Card: "nic1"}},
		Neighbors: []driver.Neighbor{{Local: "eth0", Remote: "leaf-1", Port: ge}}}}
	p := infer([]asset{host, leaf, spine})
	if len(p.Uplinks) != 1 || p.Uplinks[0].LeafPort != 2 || p.Uplinks[0].SpinePort != 40 || len(p.Hosts) != 1 || len(p.Switches) != 2 {
		t.Fatal(p)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if p.Switches[0].PortName(1) != ge || p.Switches[0].PortName(2) != xge || p.Switches[1].PortName(40) != "eth-0-40" {
		t.Fatal(p)
	}
	for _, m := range []string{"MSR36-40", "WX2510H"} {
		leaf.Snapshot.ProductModel = m
		if p = infer([]asset{host, leaf, spine}); len(p.Uplinks) != 0 || len(p.Switches) != 0 {
			t.Fatal("non-fabric device promoted to leaf", p)
		}
	}
}
