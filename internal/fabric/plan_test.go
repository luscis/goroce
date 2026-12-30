package fabric

import (
	"os"
	"strings"
	"testing"
)

func example(t *testing.T, name string) Plan {
	t.Helper()
	f, err := os.Open("../../examples/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRailIsolation(t *testing.T) {
	for want, mutate := range map[string]func(*Plan){
		"cross-plane":   func(p *Plan) { p.Uplinks[0].Spine = "spine-b" },
		"missing rail":  func(p *Plan) { p.Hosts[0].Connections = p.Hosts[0].Connections[:2] },
		"spans rails":   func(p *Plan) { c := p.Hosts[0].Connections; c[2].Card = c[0].Card; c[2].Port = 2 },
		"multiple HCAs": func(p *Plan) { p.Hosts[0].Connections[2].Rail = "0" },
		"changes plane": func(p *Plan) { c := p.Hosts[1].Connections; c[0].Rail, c[1].Rail = "1", "0" },
	} {
		p := example(t, "multirail")
		mutate(&p)
		if err := p.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %s, got %v", want, err)
		}
	}
}

func TestDualPortSingleRail(t *testing.T) {
	p := example(t, "pilot")
	p.Switches = p.Switches[:3]
	p.Uplinks = p.Uplinks[:2]
	for i, h := range p.Hosts {
		c := h.Connections[0]
		second := c
		second.Netdev = "enp65s0f1"
		second.Port = 2
		second.LeafPort += 10
		p.Hosts[i].Connections = []Connection{c, second}
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestLegacyRails(t *testing.T) {
	p := example(t, "pilot")
	for _, h := range p.Hosts {
		for i := range h.Connections {
			h.Connections[i].Rail = ""
		}
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if c := p.Hosts[0].Connections; c[0].Rail != "0" || c[1].Rail != "1" {
		t.Fatal(c)
	}
}

func TestSharedLeafAndSinglePlane(t *testing.T) {
	p := example(t, "multirail")
	// R0 and R2 may share the same Leaf and its physical uplink.
	for i, h := range p.Hosts {
		c := h.Connections
		c[2].Leaf = c[0].Leaf
		c[2].LeafPort = i + 10
		p.Hosts[i].Connections = []Connection{c[0], c[2]}
	}
	p.Switches = p.Switches[:2]
	p.Uplinks = p.Uplinks[:1]
	if e := p.Validate(); e != nil {
		t.Fatal(e)
	}
}

func TestPlannedCapacity(t *testing.T) {
	p := example(t, "lab-32x16")
	if p.ServerDefaults == nil || p.ServerDefaults.HCAs != 2 || p.ServerDefaults.CPUs != 32 || p.ServerDefaults.MemoryGiB != 128 || p.ServerDefaults.DiskGiB != 512 {
		t.Fatalf("lab capacity %+v", p.ServerDefaults)
	}
	p.Hosts[0].Spec = &ServerSpec{HCAs: 1}
	if p.Validate() == nil {
		t.Fatal("fewer physical cards than planned connections")
	}
	p.Hosts[0].Spec = &ServerSpec{HCAs: 4}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Hosts[0].Spec.DiskGiB = -1
	if p.Validate() == nil {
		t.Fatal("negative capacity")
	}
}

func TestRailNetworkValidation(t *testing.T) {
	for name, change := range map[string]func([]RailNetwork){
		"duplicate IP":  func(n []RailNetwork) { n[0].Addresses["node-002"] = n[0].Addresses["node-001"] },
		"wrong subnet":  func(n []RailNetwork) { n[0].Addresses["node-001"] = "10.121.0.1" },
		"network":       func(n []RailNetwork) { n[0].Addresses["node-001"] = "10.120.0.0" },
		"broadcast":     func(n []RailNetwork) { n[0].Addresses["node-001"] = "10.120.0.255" },
		"overlap":       func(n []RailNetwork) { n[1].Subnet = n[0].Subnet },
		"missing host":  func(n []RailNetwork) { delete(n[0].Addresses, "node-004") },
		"duplicate tag": func(n []RailNetwork) { n[0].VLAN = n[1].VLAN },
		"reserved tag":  func(n []RailNetwork) { n[0].VLAN = 4095 },
		"wrong pod":     func(n []RailNetwork) { n[0].Pod = "pod-02" },
		"wrong plane":   func(n []RailNetwork) { n[0].Spines[0] = "spine-b0" },
		"missing rail":  func(n []RailNetwork) { n[1].Rail = "2" },
	} {
		t.Run(name, func(t *testing.T) {
			p := example(t, "lab-32x16")
			change(p.RailNetworks)
			if err := p.Validate(); err == nil {
				t.Fatal("invalid network accepted")
			}
		})
	}
}
