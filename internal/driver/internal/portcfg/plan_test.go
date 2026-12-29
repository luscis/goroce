package portcfg

import (
	"slices"
	"testing"

	"github.com/luscis/goroce/internal/driver/model"
)

func TestValidateBeforeRead(t *testing.T) {
	s := Session{Valid: func(name string) bool { return name == "p1" },
		Read: func(string, []string) (model.PortPlan, error) {
			t.Fatal("unexpected read")
			return model.PortPlan{}, nil
		}}
	for _, req := range []model.PortRequest{
		{Feature: "bogus", Ports: []string{"p1"}},
		{Feature: "lacp", Ports: []string{"p1"}, Targets: map[string]model.PortSettings{"p1": {LACP: "off"}}},
		{Feature: "lacp", Ports: []string{"p1"}, Digest: "confirm"},
		{Feature: "vlan", Ports: []string{"p1"}, Targets: map[string]model.PortSettings{"p1": {Mode: "access", VLANs: "10", Group: 1}}},
		{Feature: "lldp", Ports: []string{"p1\nexit"}},
		{Feature: "lldp", Ports: []string{"p1", "p1"}},
		{Feature: "lldp", Ports: []string{"p1"}, Digest: "confirm"},
		{Feature: "lldp", Ports: []string{"p1"}, Targets: map[string]model.PortSettings{"p1": {LLDP: "invalid"}}},
		{Feature: "lldp", Ports: []string{"p1"}, Targets: map[string]model.PortSettings{"p2": {LLDP: "on"}}},
		{Feature: "vlan", Ports: []string{"p1"}, Targets: map[string]model.PortSettings{"p1": {Mode: "trunk", VLANs: "10\nexit"}}},
		{Feature: "vlan", Ports: []string{"p1"}, Targets: map[string]model.PortSettings{"p1": {Mode: "access", VLANs: "20", LLDP: "on"}}},
	} {
		if _, err := s.Run(req); err == nil {
			t.Fatal(req)
		}
	}
}

func TestWholeSelectionBoundToPreview(t *testing.T) {
	vlan := func(tags string) model.PortSettings { return model.PortSettings{Mode: "access", VLANs: tags} }
	state := map[string]model.PortSettings{"p1": vlan("1"), "p2": vlan("20")}
	req := model.PortRequest{Feature: "vlan", Ports: []string{"p2", "p1"}, Targets: map[string]model.PortSettings{"p1": vlan("20"), "p2": vlan("20")}}
	writes := 0
	s := Session{Host: "leaf", Enter: "start", Leave: "end", Valid: func(string) bool { return true },
		Read: func(_ string, ports []string) (model.PortPlan, error) {
			if !slices.Equal(ports, []string{"p1", "p2"}) {
				t.Fatal(ports)
			}
			return model.PortPlan{Ports: state}, nil
		},
		Changes: func(name string, _, to model.PortSettings) ([]string, error) {
			return []string{name + " " + to.VLANs}, nil
		},
		Apply: func(commands []string) error { writes++; state["p1"] = vlan("20"); return nil },
	}
	plan, err := s.Run(req)
	if err != nil || writes != 0 || !slices.Equal(plan.Commands, []string{"start", "p1 20", "end"}) {
		t.Fatal(plan, err)
	}
	req.Digest = plan.Digest
	state["p2"] = vlan("30")
	if _, err = s.Run(req); err == nil || writes != 0 {
		t.Fatal("ignored drift on matched port")
	}
	state["p2"] = vlan("20")
	s.Host = "other-leaf"
	if _, err = s.Run(req); err == nil || writes != 0 {
		t.Fatal("ignored switch change")
	}
	s.Host = "leaf"
	if _, err = s.Run(req); err != nil || writes != 1 {
		t.Fatal(err, writes)
	}
	if _, err = s.Run(req); err == nil || writes != 1 {
		t.Fatal("replayed confirmation")
	}
}

func TestInterfaceReadback(t *testing.T) {
	for _, raw := range []string{"show running-config interface Eth1/1", "interface Eth1/2", "interface Eth1/1\ninterface Eth1/2", "interface Eth1/1\n% Error"} {
		if _, err := InterfaceLines(raw, "Eth1/1"); err == nil {
			t.Fatal(raw)
		}
	}
	for _, line := range []string{"no switchport", "channel-group 10 mode active", "switchport mode hybrid", "switchport access vlan 10 20"} {
		if _, err := ParseSwitchport([]string{line}, "all"); err == nil {
			t.Fatal(line)
		}
	}
	state, err := ParseSwitchport([]string{"switchport mode trunk", "switchport trunk allowed vlan remove 2-4093"}, "all")
	if err != nil || state.VLANs != "1,4094" {
		t.Fatal(state, err)
	}
}

func TestAggregation(t *testing.T) {
	for line, want := range map[string]model.PortSettings{
		"switchport mode trunk":              {LACP: "off"},
		"channel-group 10 force mode active": {LACP: "active", Group: 10},
		"channel-group 10 mode on":           {LACP: "static", Group: 10},
		"link-aggregation 9 manual":          {LACP: "static", Group: 9},
		"link-aggregation 14 passive":        {LACP: "passive", Group: 14},
	} {
		if got, err := Aggregation([]string{line}); err != nil || got != want {
			t.Fatal(line, got, err)
		}
	}
	for _, lines := range [][]string{{"channel-group x mode active"}, {"channel-group 1 mode unknown"}, {"link-aggregation 2 passive", "link-aggregation 2 active"}} {
		if _, err := Aggregation(lines); err == nil {
			t.Fatal(lines)
		}
	}
}

func TestPortTargetsAndReadback(t *testing.T) {
	const port = "p1"
	var commands []string
	set := model.PortSettings{Mode: "trunk", VLANs: "1,10", PVID: 10}
	s := Session{PVID: true, LACP: true, Valid: func(n string) bool { return n == port },
		Read: func(string, []string) (model.PortPlan, error) {
			return model.PortPlan{Global: true, Ports: map[string]model.PortSettings{port: set}}, nil
		},
		Changes: func(_ string, from, to model.PortSettings) ([]string, error) {
			return PVIDCommands(from, to, "pvid ", "reset")
		},
		Apply: func(c []string) error { commands = c; set.PVID = 0; return nil }}
	req := model.PortRequest{Feature: "vlan", Ports: []string{port}, Targets: map[string]model.PortSettings{}}
	for _, bad := range []model.PortSettings{
		{Mode: "trunk", VLANs: "1"}, {Mode: "trunk", VLANs: "1,10", PVID: 3},
		{Mode: "access", VLANs: "1", PVID: 1}, {Mode: "trunk", VLANs: "1,10", PVID: 4095},
	} {
		req.Targets[port] = bad
		if _, err := s.Run(req); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	req.Targets[port] = model.PortSettings{Mode: "trunk", VLANs: "1,10", PVID: 1}
	plan, err := s.Run(req)
	if err != nil || len(commands) != 0 || len(plan.Commands) != 3 || plan.Commands[1] != "reset" {
		t.Fatal(plan, err)
	}
	req.Digest = plan.Digest
	set.PVID = 0
	if _, err = s.Run(req); err == nil || len(commands) > 0 {
		t.Fatal("stale preview applied")
	}
	set.PVID = 10
	if _, err = s.Run(req); err != nil || len(commands) != 1 || set.PVID != 0 {
		t.Fatal(commands, err)
	}
}

func TestGroupCreationOnceAndVerification(t *testing.T) {
	ports := []string{"p1", "p2"}
	before := map[string]model.PortSettings{"p1": {LACP: "off"}, "p2": {LACP: "off"}}
	targets := map[string]model.PortSettings{"p1": {LACP: "active", Group: 9}, "p2": {LACP: "active", Group: 9}}
	req := model.PortRequest{Feature: "lacp", Ports: ports, Targets: targets}
	s := Session{LACP: true, Aggregate: "Bridge-Aggregation", Valid: func(n string) bool { return true },
		PrepareGroup: func(int, string) ([]string, error) { return []string{"create group"}, nil },
		Read:         func(string, []string) (model.PortPlan, error) { return model.PortPlan{Ports: before}, nil },
		Changes:      func(name string, from, to model.PortSettings) ([]string, error) { return []string{"join " + name}, nil },
		Apply: func(c []string) error {
			for _, p := range ports {
				v := targets[p]
				v.Aggregate = "Bridge-Aggregation"
				before[p] = v
			}
			return nil
		}}
	plan, err := s.Run(req)
	if err != nil || len(plan.Commands) != 5 || plan.Commands[1] != "create group" {
		t.Fatal(plan, err)
	}
	req.Digest = plan.Digest
	if _, err = s.Run(req); err != nil {
		t.Fatal(err)
	}
}
