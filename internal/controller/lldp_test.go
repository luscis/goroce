package controller

import (
	"testing"

	"github.com/luscis/goroce/internal/driver"
)

func TestLLDPHostnames(t *testing.T) {
	list := []asset{
		{Name: "NODE-15-2", Snapshot: &driver.Snapshot{Hardware: &driver.Hardware{Hostname: "node-2.domain.tld"}}},
		{Name: "NODE-15-3", Hostname: "node-3"},
		{Name: "node-2.domain.tld", Hostname: "other.domain.tld"},
		{Name: "leaf-a0"},
	}
	resolve := lldpCandidates(list).unique
	for raw, want := range map[string][2]string{
		" NODE-2.DOMAIN.TLD. ": {"NODE-15-2", "hostname"},
		"node-2":               {"NODE-15-2", "short"},
		"node-2.other.tld":     {"", "unknown"},
		"node-3":               {"NODE-15-3", "hostname"},
		"node-3.domain.tld":    {"NODE-15-3", "short"},
		"NODE-15-2":            {"", "unknown"},
		"leaf-a0":              {"leaf-a0", "label"},
		"unknown":              {"", "unknown"},
		"":                     {"", "missing"},
	} {
		name, match := resolve(raw)
		if got := [2]string{name, match}; got != want {
			t.Errorf("resolve %q = %q, want %q", raw, got, want)
		}
	}
	list = append(list, asset{Name: "NODE-16-2", Hostname: "node-2.other.tld"})
	resolve = lldpCandidates(list).unique
	short, match := resolve("node-2")
	full, _ := resolve("node-2.domain.tld")
	if short != "" || match != "ambiguous" || full != "NODE-15-2" {
		t.Fatal("ambiguous short name or lost FQDN")
	}
	list = append(list, asset{Name: "NODE-17-2", Hostname: "NODE-2.DOMAIN.TLD."})
	if name, match := lldpCandidates(list).unique("node-2.domain.tld"); name != "" || match != "ambiguous" {
		t.Fatal("duplicate host resolved via inventory label")
	}
}

func TestLLDPUnresolvedEvidence(t *testing.T) {
	const mac = "02:00:00:00:00:01"
	list := []asset{
		{Name: "leaf", Snapshot: &driver.Snapshot{Neighbors: []driver.Neighbor{
			{Local: "p1", Remote: mac, Port: "eth0"},
			{Local: "p2", Remote: "worker", Port: "eth0"},
		}}},
		{Name: "node-a", Snapshot: &driver.Snapshot{Hostname: "worker.a", Interfaces: []driver.Interface{{Name: "eth0", MAC: mac}}}},
		{Name: "node-b", Hostname: "worker.b"},
	}
	annotateLLDP(list)
	for port, want := range map[string]string{"p1": "unknown", "p2": "ambiguous"} {
		got := list[0].LLDPPeers[port]
		if got.Name != "" || got.Reciprocal || got.Match != want {
			t.Errorf("%s: got %+v, want unresolved (%s)", port, got, want)
		}
	}
}

func TestLLDPOutsidePlan(t *testing.T) {
	// A single switch, no spine, and both a bond member and an ordinary NIC.
	list := []asset{
		{Name: "LEAF-15-1", Driver: "onyx-ssh", Snapshot: &driver.Snapshot{Hostname: "switch-323f82", Neighbors: []driver.Neighbor{
			{Local: "Eth1/3", Remote: "NODE-2.DOMAIN.TLD.", Port: "enp1s0f1np1"},
			{Local: "Eth1/7", Remote: "node-2", Port: "enp129s0f0"},
		}}},
		{Name: "NODE-15-2", Driver: "linux-ssh", Snapshot: &driver.Snapshot{Hardware: &driver.Hardware{Hostname: "node-2.domain.tld"}, Neighbors: []driver.Neighbor{
			{Local: "enp1s0f1np1", Remote: "switch-323f82", Port: "Eth1/3"},
			{Local: "enp129s0f0", Remote: "switch-323f82", Port: "Eth1/7"},
		}}},
	}
	annotateLLDP(list)
	if list[0].LLDPPeers["Eth1/3"].Match != "hostname" || list[0].LLDPPeers["Eth1/7"].Match != "short" {
		t.Fatal("missing match method", list[0].LLDPPeers)
	}
	for i, d := range list {
		for _, n := range d.Snapshot.Neighbors {
			if got := d.LLDPPeers[n.Local]; got.Name != list[1-i].Name || !got.Reciprocal || got.Conflict {
				t.Fatal(d.Name, n, got)
			}
		}
	}
	if list[0].Snapshot.Neighbors[0].Remote != "NODE-2.DOMAIN.TLD." {
		t.Fatal("altered original LLDP data")
	}
	list[1].Snapshot.Neighbors[0].Port = "Eth1/4"
	list[1].Snapshot.Neighbors = list[1].Snapshot.Neighbors[:1]
	annotateLLDP(list)
	if got := list[0].LLDPPeers["Eth1/3"]; !got.Conflict || got.Reciprocal {
		t.Fatal("mismatched reverse port", got)
	}
	if got := list[0].LLDPPeers["Eth1/7"]; got.Conflict || got.Reciprocal || got.Name != "NODE-15-2" {
		t.Fatal("missing reverse report", got)
	}
	list[1].Snapshot.Neighbors[0].Port = "Eth1/3"
	list[0].Snapshot.Neighbors = append(list[0].Snapshot.Neighbors, driver.Neighbor{Local: "Eth1/5", Remote: "node-2", Port: "enp1s0f1np1"})
	annotateLLDP(list)
	for _, p := range []string{"Eth1/3", "Eth1/5"} {
		if got := list[0].LLDPPeers[p]; !got.Conflict || got.Reciprocal {
			t.Fatal("two switch ports claim one NIC", got)
		}
	}
}

func TestLLDPDuplicateServers(t *testing.T) {
	server := func(name, nic, uplink string) asset {
		return asset{Name: name, Driver: driver.LinuxSSH, Snapshot: &driver.Snapshot{
			Hostname:   "node-1.example",
			Interfaces: []driver.Interface{{Name: nic}, {Name: "eth0"}},
			Neighbors:  []driver.Neighbor{{Local: "eth0", Remote: "switch", Port: uplink}},
		}}
	}
	list := []asset{
		{Name: "leaf", Driver: "onyx-ssh", Snapshot: &driver.Snapshot{Hostname: "switch", Neighbors: []driver.Neighbor{
			{Local: "Eth1/1", Remote: "NODE-1.EXAMPLE.", Port: "enp129s0f1"},
			{Local: "Eth1/2", Remote: "node-1.example", Port: "eno1"},
			{Local: "Eth1/3", Remote: "node-1.example", Port: "eth0"},
			{Local: "Eth1/4", Remote: "node-1", Port: "eth0"},
		}}},
		server("node-15-1", "enp129s0f1", "Eth1/3"),
		server("node-3-21", "eno1", "Eth1/4"),
	}
	list[1].Snapshot.Neighbors = append(list[1].Snapshot.Neighbors, driver.Neighbor{
		Local: "enp129s0f1", Remote: "switch", Port: "Eth1/1",
	})
	for range 2 {
		annotateLLDP(list)
		for port, want := range map[string]lldpPeer{
			"Eth1/1": {Name: "node-15-1", Match: "interface", Reciprocal: true},
			"Eth1/2": {Name: "node-3-21", Match: "interface"},
			"Eth1/3": {Name: "node-15-1", Match: "reverse", Reciprocal: true},
			"Eth1/4": {Name: "node-3-21", Match: "reverse", Reciprocal: true},
		} {
			if got := list[0].LLDPPeers[port]; got != want {
				t.Errorf("%s: got %+v, want %+v", port, got, want)
			}
		}
		for _, host := range list[1:] {
			for _, n := range host.Snapshot.Neighbors {
				if peer := host.LLDPPeers[n.Local]; peer.Name != "leaf" || !peer.Reciprocal || peer.Conflict {
					t.Errorf("%s %s: %+v", host.Name, n.Local, peer)
				}
			}
		}
		list[1], list[2] = list[2], list[1]
	}
}

func TestLLDPDuplicateServerConflicts(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		firstNIC, otherNIC   string
		firstBack, otherBack string
		want                 string
	}{
		{"shared NIC without reverse", "eth0", "eth0", "", "", "ambiguous"},
		{"wrong reverse port", "eth0", "eth0", "p2", "", "ambiguous"},
		{"both claim the same switch port", "eth0", "eth0", "p1", "p1", "conflict"},
		{"reverse contradicts inventory", "eth0", "eth1", "", "p1", "conflict"},
		{"missing inventory", "eth0", "", "", "", "ambiguous"},
		{"missing NIC on both", "eth2", "eth1", "", "", "ambiguous"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := func(name, nic, back string) asset {
				s := &driver.Snapshot{Hostname: "worker"}
				if nic != "" {
					s.Interfaces = []driver.Interface{{Name: nic}}
				}
				if back != "" {
					s.Neighbors = []driver.Neighbor{{Local: "eth0", Remote: "leaf", Port: back}}
				}
				return asset{Name: name, Driver: driver.LinuxSSH, Snapshot: s}
			}
			list := []asset{
				{Name: "leaf", Snapshot: &driver.Snapshot{Neighbors: []driver.Neighbor{{Local: "p1", Remote: "worker", Port: "eth0"}}}},
				host("one", tc.firstNIC, tc.firstBack), host("two", tc.otherNIC, tc.otherBack),
			}
			annotateLLDP(list)
			if peer := list[0].LLDPPeers["p1"]; peer.Name != "" || peer.Reciprocal || !peer.Conflict || peer.Match != tc.want {
				t.Fatal(peer)
			}
		})
	}
}
