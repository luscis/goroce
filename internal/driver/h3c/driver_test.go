package h3c

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/model"
)

// A new SSH terminal always starts in user view. Only a confirmed request
// can change the simulated running state within that terminal.
func fakeSSH(t *testing.T) device {
	t.Helper()
	dir := t.TempDir()
	const script = `#!/bin/sh
case " $* " in *" -oPreferredAuthentications=publickey "*) ;; *) exit 2;; esac
prompt='<lab_1>'
vlan=11
global=Disable
printf 'banner\r\n\000%s' "$prompt"
while IFS= read -r cmd; do
 printf '%s\r\n' "$cmd"
 case "$cmd" in
 'screen-length disable') ;;
 'display version')
  echo "H3C Comware Software, Version ${VER:-7.1.070}, Release 1110P01"
  echo "H3C $MODEL uptime is 5 days";;
 'display interface'*)
  echo "$PORT"
  echo 'Current state: UP'
  echo 'Description: Test lab <rack-1>'
  echo 'IP packet frame type: Ethernet II, hardware address: 0200-0000-0011'
  echo '1000Mbps-speed mode, full-duplex mode'
  echo ' Input (total):  11 packets, 13333333333333 bytes'
  echo '    12 multicasts, 9 pauses'
  echo ' Input (normal):  1 packets, 10 bytes'
  echo ' Input:  2 input errors, 0 runts'
  echo '   1 CRC, - frame, 0 overruns'
  echo ' Output (total): 4 packets, 543 bytes'
  echo '   0 multicasts, 3 pauses'
  echo ' Output: 0 output errors, - underruns'
  echo 'Vlan-interface50'
  echo 'Current state: UP'
  echo ' Input (total): 0 packets, 0 bytes';;
 'display lldp neighbor-information verbose')
  echo "LLDP neighbor-information of port 1[$PORT]:"
  echo 'LLDP neighbor index : 1'
  echo 'Port ID type : MAC address'
  echo 'Port ID : 0200-0000-0012'
  echo 'Port description : ens1f0'
  echo 'System name : node-1';;
 'display lldp status')
  echo "Global status of LLDP: $global"
  echo "LLDP status information of port 1 [$PORT]:"
  echo 'LLDP agent  nearest-bridge:'
  echo ' Port status of LLDP: Enable'
  echo ' Admin status: Tx_Rx'
  echo 'LLDP agent nearest-customer-bridge:'
  echo ' Port status of LLDP: Disable';;
 'display current-configuration interface Bridge-Aggregation 3')
  echo 'interface Bridge-Aggregation3'
  echo ' link-aggregation mode dynamic';;
 'display current-configuration interface GigabitEthernet'|'display current-configuration interface Ten-GigabitEthernet')
  echo "interface $PORT"
  echo " port access vlan $vlan"
  if [ -n "$MEMBER" ]; then echo ' port link-aggregation group 3'; echo ' lacp mode passive'; fi
  echo '#';;
 'system-view') prompt='[lab_1]'; echo 'System View: return to User View with Ctrl+Z.';;
 'lldp global enable') global=Enable;;
 'lldp enable'|'lldp admin-status txrx') ;;
 "interface $PORT") prompt="[lab_1-$PORT]";;
 'port access vlan 50') vlan=50;;
 'quit') prompt='[lab_1]';;
 'return') prompt='<lab_1>';;
 *) echo '% Unknown command';;
 esac
 printf '\000%s' "$prompt"
done
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("MODEL", S5560)
	t.Setenv("PORT", "GigabitEthernet1/0/1")
	return device{address: "lab"}
}

func TestChassis(t *testing.T) {
	d := fakeSSH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, tc := range []struct{ model, port string }{
		{S6520, "Ten-GigabitEthernet1/0/24"}, {S7503, "GigabitEthernet2/0/1"}, {S5560, "Ten-GigabitEthernet1/0/52"}, {MSR3640, "GigabitEthernet0/0"}, {WX2510H, "GigabitEthernet1/0/5"},
	} {
		t.Setenv("MODEL", tc.model)
		t.Setenv("PORT", tc.port)
		s, err := d.Snapshot(ctx)
		if err != nil || s.ProductModel != tc.model || s.Hostname != "lab_1" || len(s.Interfaces) != 1 || len(s.Neighbors) != 1 || s.Neighbors[0].Port != "ens1f0" {
			t.Fatal(tc, s, err)
		}
		p := s.Interfaces[0]
		if p.Switch == nil || p.Switch.LLDP != "off" || (tc.model == MSR3640 && p.Switch.Mode != "") || (tc.model == S5560 && p.Switch.VLANs != "11") {
			t.Fatal(tc, p.Switch)
		}
		if p.Description != "Test lab <rack-1>" || p.Name != tc.port || p.MAC != "02:00:00:00:00:11" || p.State != "up" || p.Speed != "1000M" {
			t.Fatal(p)
		}
		for k, want := range map[string]uint64{"rx_bytes": 13333333333333, "tx_bytes": 543, "rx_pause_packets": 9, "tx_pause_packets": 3, "rx_crc_errors": 1, "rx_errors": 2} {
			if v := p.Counters[k]; v == nil || *v != want {
				t.Fatal(tc, k, v)
			}
		}
		if ReadOnly(tc.model) {
			_, err = d.SwitchPorts(ctx, model.PortRequest{Feature: "lldp", Ports: []string{tc.port}, Targets: map[string]model.PortSettings{tc.port: {LLDP: "on"}}})
			if err == nil {
				t.Fatal("accepted a write on", tc.model)
			}
		}
	}
	t.Setenv("MODEL", "S7503E-M-unknown")
	var mismatch *model.ModelMismatch
	if _, err := d.Snapshot(ctx); !errors.As(err, &mismatch) || mismatch.ProductModel != "S7503E-M-unknown" || mismatch.ProductVersion != "7.1.070, Release 1110P01" || strings.Contains(err.Error(), "S7503E-M-unknown") {
		t.Fatal("missing parsed identity or leaked device data in error", err)
	}
	t.Setenv("MODEL", S7503)
	t.Setenv("VER", "5.2")
	if _, err := d.Snapshot(ctx); !errors.As(err, &mismatch) || mismatch.ProductModel != S7503 || mismatch.ProductVersion != "5.2, Release 1110P01" {
		t.Fatal("unsupported OS version was not reported", err)
	}
}

func TestPortSession(t *testing.T) {
	d := fakeSSH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	port := os.Getenv("PORT")
	for feature, target := range map[string]model.PortSettings{"lldp": {LLDP: "on"}, "vlan": {Mode: "access", VLANs: "50"}} {
		req := model.PortRequest{Feature: feature, Ports: []string{port}, Targets: map[string]model.PortSettings{port: target}}
		preview, err := d.SwitchPorts(ctx, req)
		if err != nil || preview.Digest == "" || !slices.Contains(preview.Commands, "interface "+port) || feature == "lldp" && !slices.Contains(preview.Commands, "lldp global enable") {
			t.Fatal(preview, err)
		}
		req.Digest = "invalid"
		if _, err = d.SwitchPorts(ctx, req); err == nil {
			t.Fatal("accepted stale preview")
		}
		req.Digest = preview.Digest
		after, err := d.SwitchPorts(ctx, req)
		if err != nil || after.Ports[port] != target {
			t.Fatal(after, err)
		}
	}
	t.Setenv("MEMBER", "1")
	plan, err := d.SwitchPorts(ctx, model.PortRequest{Feature: "lacp", Ports: []string{port}})
	if err != nil || plan.Ports[port] != (model.PortSettings{Aggregate: "Bridge-Aggregation", LACP: "passive", Group: 3}) {
		t.Fatal(plan, err)
	}
}

func TestVLANProtection(t *testing.T) {
	v, err := vlan([]string{"port link-type hybrid", "port hybrid vlan 1100 to 1200 tagged", "port hybrid vlan 1 99 untagged", "port hybrid pvid vlan 1200"})
	if err != nil || !v.ReadOnly || v.Tagged != "1100-1200" || v.Untagged != "1,99" || v.PVID != 1200 {
		t.Fatal(v, err)
	}
	if _, err = changes("port", v, model.PortSettings{Mode: "access", VLANs: "1"}); err == nil {
		t.Fatal("overwrote hybrid port")
	}
	v, err = vlan([]string{"port link-type trunk", "undo port trunk permit vlan 1", "port trunk permit vlan 2 to 4094", "port trunk pvid vlan 11"})
	if err != nil || v.VLANs != "2-4094" || v.PVID != 11 {
		t.Fatal(v, err)
	}
	if _, err = changes("port", v, model.PortSettings{Mode: "trunk", VLANs: "12"}); err == nil {
		t.Fatal("removed PVID")
	}
	cmd, err := changes("port", v, model.PortSettings{Mode: "trunk", VLANs: "1-11"})
	if err != nil || strings.Join(cmd, "\n") != "interface port\nport trunk permit vlan 1\nundo port trunk permit vlan 12 to 4094\nquit" {
		t.Fatal(cmd, err)
	}
}

func TestTrunkPVIDAndPortRemoval(t *testing.T) {
	name := "GigabitEthernet1/0/1"
	for _, tc := range []struct {
		from, to model.PortSettings
		want     string
	}{
		{model.PortSettings{Mode: "trunk", VLANs: "1,10", PVID: 10}, model.PortSettings{Mode: "trunk", VLANs: "1,11", PVID: 11}, "port trunk permit vlan 11|port trunk pvid vlan 11|undo port trunk permit vlan 10"},
		{model.PortSettings{Mode: "trunk", VLANs: "1,11", PVID: 11}, model.PortSettings{Mode: "trunk", VLANs: "1", PVID: 1}, "port trunk pvid vlan 1|undo port trunk permit vlan 11"},
		{model.PortSettings{Mode: "access", VLANs: "10"}, model.PortSettings{Mode: "access", VLANs: "1"}, "undo port access vlan"},
		{model.PortSettings{LLDP: "on"}, model.PortSettings{LLDP: "off"}, "undo lldp enable"},
		{model.PortSettings{LACP: "off"}, model.PortSettings{LACP: "active", Group: 9}, "port link-aggregation group 9"},
		{model.PortSettings{LACP: "active", Group: 9}, model.PortSettings{LACP: "passive", Group: 9}, "lacp mode passive"},
		{model.PortSettings{LACP: "active", Group: 9}, model.PortSettings{LACP: "off"}, "undo port link-aggregation group"},
	} {
		lines, err := changes(name, tc.from, tc.to)
		if err != nil || strings.Join(lines, "|") != "interface "+name+"|"+tc.want+"|quit" {
			t.Fatal(tc, lines, err)
		}
	}
}

func TestMemberCleanup(t *testing.T) {
	v := model.PortSettings{Mode: "trunk", VLANs: "99,200", PVID: 99}
	got, err := migrateMember("p1", v, model.PortSettings{LACP: "passive", Group: 12})
	want := []string{"interface p1", "port trunk permit vlan 1", "port trunk pvid vlan 1", "undo port trunk permit vlan 99 200", "port link-type access", "port link-aggregation group 12", "lacp mode passive", "quit"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}
