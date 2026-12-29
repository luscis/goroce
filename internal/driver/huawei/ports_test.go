package huawei

import (
	"context"
	"slices"
	"testing"

	"github.com/luscis/goroce/internal/driver/model"
)

func TestVRPPortSession(t *testing.T) {
	const port = "GigabitEthernet0/0/11"
	const global = "display current-configuration | include lldp enable"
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
					return "lldp enable\r\n undo lldp enable\r\n<leaf>"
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
