package huawei

import (
	"context"
	"slices"
	"testing"

	"github.com/luscis/goroce/internal/driver/model"
)

func TestVRPPortSession(t *testing.T) {
	const port = "GigabitEthernet0/0/11"
	const global = "display lldp local"
	const show = "display current-configuration interface " + port
	const enter = "interface " + port
	for _, tc := range []struct {
		feature, before, after string
		target                 model.PortSettings
		commands               []string
	}{
		{"lldp", " undo lldp enable", " lldp admin-status txrx", model.PortSettings{LLDP: "on"}, []string{"lldp enable", "lldp admin-status txrx"}},
		{"vlan", " port link-type trunk\n port trunk allow-pass vlan 10 to 13", " port link-type trunk\n undo port trunk allow-pass vlan 1\n port trunk allow-pass vlan 11 to 15", model.PortSettings{Mode: "trunk", VLANs: "11-15"}, []string{"port trunk allow-pass vlan 14 to 15", "undo port trunk allow-pass vlan 1 10"}},
		{"vlan", "", " port link-type access\n port default vlan 101", model.PortSettings{Mode: "access", VLANs: "101"}, []string{"port link-type access", "port default vlan 101"}},
	} {
		t.Run(tc.feature, func(t *testing.T) {
			read := []string{show}
			if tc.feature == "lldp" {
				read = []string{global, show}
			}
			plan := append([]string{"system-view", enter}, tc.commands...)
			plan = append(plan, "quit", "return")
			sequence := slices.Concat([]string{"screen-length 0 temporary"}, read, read, plan, read)
			current := tc.before
			d := scriptedTerminal(t, chassis, func(cmd string) string {
				switch cmd {
				case "screen-length 0 temporary":
					return "<leaf>"
				case global:
					return "LLDP Status    :enabled (default is enabled)\r\n<leaf>"
				case show:
					return "#\r\n" + enter + "\r\n" + current + "\r\n#\r\nreturn\r\n<leaf>"
				case "system-view":
					return "Enter system view, return user view with Ctrl+Z.\r\n[leaf]"
				case "quit":
					return "[leaf]"
				case "return":
					current = tc.after
					return "<leaf>"
				default:
					return "[leaf-GE0/0/11]"
				}
			}, sequence...)
			s, err := d.connect(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			req := model.PortRequest{Feature: tc.feature, Ports: []string{port}, Targets: map[string]model.PortSettings{port: tc.target}}
			preview, err := d.portSession(s).Run(req)
			if err != nil || !slices.Equal(preview.Commands, plan) {
				t.Fatal(preview, err)
			}
			req.Digest = preview.Digest
			after, err := d.portSession(s).Run(req)
			if err != nil || after.Ports[port] != tc.target {
				t.Fatal(after, err)
			}
		})
	}
}

func TestVRPSpecialPort(t *testing.T) {
	for _, line := range []string{"eth-trunk 1", "undo portswitch", "port hybrid tagged vlan 10", "port trunk pvid vlan 100"} {
		if _, err := portSettings("vlan", []string{line}); err == nil {
			t.Fatal(line)
		}
	}
}

func TestReadEthTrunk(t *testing.T) {
	const prefix = "display current-configuration interface "
	const a, b, c = "GigabitEthernet0/0/1", "GigabitEthernet0/0/2", "GigabitEthernet0/0/3"
	d := scriptedTerminal(t, chassis, func(cmd string) string {
		switch cmd {
		case prefix + a, prefix + b:
			return "#\r\ninterface " + cmd[len(prefix):] + "\r\n eth-trunk 0\r\n#\r\n<leaf>"
		case prefix + "Eth-Trunk0":
			return "#\r\ninterface Eth-Trunk0\r\n mode lacp-static\r\n#\r\n<leaf>"
		case prefix + c:
			return "#\r\ninterface " + c + "\r\n#\r\n<leaf>"
		}
		return "<leaf>"
	}, "screen-length 0 temporary", prefix+a, prefix+"Eth-Trunk0", prefix+b, prefix+c)
	plan, err := d.SwitchPorts(context.Background(), model.PortRequest{Feature: "lacp", Ports: []string{c, a, b}})
	if err != nil || plan.Ports[a] != (model.PortSettings{LACP: "lacp-static", Group: 0}) || plan.Ports[b] != plan.Ports[a] || plan.Ports[c].LACP != "off" || len(plan.Commands) > 0 {
		t.Fatal(plan, err)
	}
}

func TestVRPEnableGlobalLLDP(t *testing.T) {
	const port = "GigabitEthernet0/0/11"
	const global = "display lldp local"
	const show = "display current-configuration interface " + port
	const enter = "interface " + port
	plan := []string{"system-view", "lldp enable", enter, "lldp enable", "lldp admin-status txrx", "quit", "return"}
	sequence := slices.Concat([]string{"screen-length 0 temporary", global, global}, plan, []string{global, show})
	enabled := false
	d := scriptedTerminal(t, chassis, func(cmd string) string {
		switch cmd {
		case "screen-length 0 temporary", "return":
			return "<leaf>"
		case global:
			if !enabled {
				return "LLDP Status :disabled\r\nLLDP Enable Status :enabled\r\n<leaf>"
			}
			return "LLDP Status :enabled\r\n<leaf>"
		case show:
			return "#\r\n" + enter + "\r\n lldp admin-status txrx\r\n#\r\nreturn\r\n<leaf>"
		case "system-view", "quit":
			return "[leaf]"
		case "lldp enable":
			if !enabled {
				enabled = true
				return "[leaf]"
			}
		}
		return "[leaf-GE0/0/11]"
	}, sequence...)
	s, err := d.connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	req := model.PortRequest{Feature: "lldp", Ports: []string{port}, Targets: map[string]model.PortSettings{port: {LLDP: "on"}}}
	preview, err := d.portSession(s).Run(req)
	if err != nil || preview.Global || !slices.Equal(preview.Commands, plan) {
		t.Fatal(preview, err)
	}
	req.Digest = preview.Digest
	after, err := d.portSession(s).Run(req)
	if err != nil || !after.Global || after.Ports[port].LLDP != "on" {
		t.Fatal(after, err)
	}
}

func TestVRPCustomPVIDProtectModeChange(t *testing.T) {
	const port = "GigabitEthernet0/0/11"
	const show = "display current-configuration interface " + port
	d := scriptedTerminal(t, chassis, func(cmd string) string {
		if cmd == show {
			return "interface " + port + "\r\n port link-type trunk\r\n port trunk pvid vlan 1015\r\n port trunk allow-pass vlan 99 1015 1030\r\n#\r\n<leaf>"
		}
		return "<leaf>"
	}, "screen-length 0 temporary", show, show)
	s, err := d.connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	req := model.PortRequest{Feature: "vlan", Ports: []string{port}}
	plan, err := d.portSession(s).Run(req)
	if v := plan.Ports[port]; err != nil || v.PVID != 1015 || v.ReadOnly || v.VLANs != "1,99,1015,1030" {
		t.Fatal(v, err)
	}
	req.Targets = map[string]model.PortSettings{port: {Mode: "access", VLANs: "99"}}
	if preview, err := d.portSession(s).Run(req); err == nil || len(preview.Commands) != 0 {
		t.Fatal("preview accepted on read-only port", preview)
	}
}

func TestS5720SLACP(t *testing.T) {
	const port = "GigabitEthernet0/0/1"
	const state = "display eth-trunk 9"
	const show = "display current-configuration interface " + port
	const group = "display current-configuration interface Eth-Trunk9"
	for _, tc := range []struct {
		name, reply, extra string
		reject             bool
	}{
		{"empty", "Error: The trunk port does not exist.", "", false},
		{"access", "Error: The trunk port does not exist.", " port link-type access\r\n port default vlan 99\r\n", true},
		{"denied", "Error: Permission denied.", "", true},
		{"other", "Eth-Trunk10's state information is:", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmds := []string{"screen-length 0 temporary", show, state}
			if tc.name == "empty" || tc.name == "access" {
				cmds = append(cmds, show)
			}
			d := scriptedTerminal(t, chassis, func(cmd string) string {
				switch cmd {
				case state:
					return tc.reply + "\r\n<leaf>"
				case show:
					return "#\r\ninterface " + port + "\r\n" + tc.extra + "#\r\nreturn\r\n<leaf>"
				}
				return "<leaf>"
			}, cmds...)
			req := model.PortRequest{Feature: "lacp", Ports: []string{port}, Targets: map[string]model.PortSettings{port: {LACP: "lacp", Group: 9}}}
			got, err := d.SwitchPorts(context.Background(), req)
			if (err != nil) != tc.reject {
				t.Fatal(got, err)
			}
			if err == nil && !slices.Equal(got.Commands, []string{"system-view", "interface Eth-Trunk9", "mode lacp", "quit", "interface " + port, "eth-trunk 9", "quit", "return"}) {
				t.Fatal(got.Commands)
			}
		})
	}
	d := scriptedTerminal(t, chassis, func(cmd string) string {
		switch cmd {
		case state:
			return "Eth-Trunk9's state information is:\r\n<leaf>"
		case group:
			return "#\r\ninterface Eth-Trunk9\r\n mode lacp\r\n#\r\nreturn\r\n<leaf>"
		}
		return "<leaf>"
	}, "screen-length 0 temporary", state, group, group)
	s, err := d.connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.prepareGroup(9, "lacp-dynamic"); err == nil {
		t.Fatal("accepted unsupported mode")
	}
	if cmds, err := s.prepareGroup(9, "lacp"); err != nil || len(cmds) != 0 {
		t.Fatal(cmds, err)
	}
	if v, err := s.readAggregation([]string{"eth-trunk 9"}, map[int]string{}); err != nil || v.LACP != "lacp" || v.Group != 9 {
		t.Fatal(v, err)
	}
}

func TestMoveTrunkToEthTrunk(t *testing.T) {
	const p = "GigabitEthernet0/0/5"
	const show = "display current-configuration interface " + p
	const check = "display interface " + p
	const group = "display eth-trunk 13"
	const cfg = " undo negotiation auto\r\n port link-type trunk\r\n port trunk pvid vlan 888\r\n port trunk allow-pass vlan 99 888 1000 to 1020\r\n"
	for _, tc := range []struct {
		state, extra string
		accept       bool
	}{
		{"DOWN", "", true}, {"UP", "", false}, {"DOWN", " loopback-detect enable\r\n", false},
	} {
		sequence := []string{"screen-length 0 temporary", show, check}
		if tc.state == "DOWN" {
			sequence = append(sequence, group, show)
		}
		d := scriptedTerminal(t, chassis, func(cmd string) string {
			switch cmd {
			case show:
				return "#\r\ninterface " + p + "\r\n" + cfg + tc.extra + "#\r\nreturn\r\n<leaf>"
			case check:
				return p + " current state : " + tc.state + "\r\n<leaf>"
			case group:
				return "Error: The trunk port does not exist.\r\n<leaf>"
			}
			return "<leaf>"
		}, sequence...)
		req := model.PortRequest{Feature: "lacp", MigrateVLAN: true, Ports: []string{p}, Targets: map[string]model.PortSettings{p: {LACP: "lacp", Group: 13}}}
		got, err := d.SwitchPorts(context.Background(), req)
		if (err == nil) != tc.accept {
			t.Fatal(got, err)
		}
		if !tc.accept {
			continue
		}
		want := []string{"system-view", "interface Eth-Trunk13", "mode lacp", "quit", "interface Eth-Trunk13", "port link-type trunk", "port trunk allow-pass vlan 99 888 1000 to 1020", "port trunk pvid vlan 888", "quit", "interface " + p, "undo port trunk pvid vlan", "undo port trunk allow-pass vlan 99 888 1000 to 1020", "undo port link-type", "eth-trunk 13", "quit", "return"}
		if !slices.Equal(got.Commands, want) || got.GroupVLAN == nil || got.GroupVLAN.PVID != 888 || got.GroupVLAN.VLANs != "1,99,888,1000-1020" {
			t.Fatal(got)
		}
	}
}
