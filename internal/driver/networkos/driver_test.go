package networkos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/model"
)

func TestNetworkOSSSH(t *testing.T) {
	const script = `#!/bin/sh
case " $* " in *" -oPreferredAuthentications=publickey "*) ;; *) exit 2;; esac
printf 'Switch# '
while IFS= read -r cmd;do
 echo "$cmd"
 case "$cmd" in
 'terminal length 0') ;;
 'show version') echo 'NetworkOS Software, E550, Version 7.2.5.r1';echo "Hardware Type is ${HW:-24T16X}";;
 'show interface')
  i=1
  while [ "$i" -le 40 ];do
   echo "Interface eth-0-$i"
   echo '  Interface current state: UP'
   echo '  Hardware is Ethernet, address is 0200.0000.00ff (bia 0200.0000.00ff)'
   echo '  Speed - 1000Mb/s , Duplex - Full'
   echo '    5 minute input rate 331 bits/sec, 0 packets/sec'
   echo '    3496448 packets input, 383145604 bytes'
   echo '    0 runts, 0 giants, 1 input errors, 2 CRC'
   echo '    0 frame, 0 overrun, 3 pause input'
   echo '    268288816 packets output, 48678339021 bytes'
   echo '    0 underruns, 4 output errors, 5 pause output'
   echo '    6 output discard'
   i=$((i+1))
  done
  echo 'Interface vlan50'
  echo '  Interface current state: DOWN';;
 'show interface switchport')
  echo ' Interface name          : eth-0-1'
  echo ' Switchport mode         : trunk'
  echo ' Default Vlan            : 1200'
  echo ' Configured Vlans        : 1-4006'
  echo ' Interface name          : eth-0-17'
  echo ' Switchport mode         : access'
  echo ' Default Vlan            : 99'
  echo ' Configured Vlans        : 1,99';;
 'show lldp local config') echo "LLDP function global enabled : ${GLOBAL:-NO}";;
 'show lldp local config interface eth-0-1')
  echo 'LLDP configuration on interface eth-0-1 :'
  echo 'LLDP admin status : TXRX';;
 'show channel-group summary')
  echo 'Aggregator Name  Mode      Protocol     Ports'
  echo '----------------+---------+--------------+---------------------------------------------';;
 *) exit 2;;
 esac
 printf 'Switch# '
done
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	d := device{address: "networkos"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := d.Snapshot(ctx)
	if err != nil || s.ProductVersion != "7.2.5.r1" || s.LLDP != "disabled" || len(s.Interfaces) != 40 {
		t.Fatal(s.ProductVersion, s.LLDP, err)
	}
	if v := s.Interfaces[0].Switch; v == nil || v.LLDP != "off" || v.PVID != 1200 {
		t.Fatal(v)
	}
	p := s.Interfaces[39]
	if p.Name != "eth-0-40" || p.MAC != "02:00:00:00:00:ff" || p.State != "up" || p.Speed != "1000M" {
		t.Fatal(p)
	}
	for k, n := range map[string]uint64{"rx_packets": 3496448, "tx_bytes": 48678339021, "rx_errors": 1, "rx_crc_errors": 2, "rx_pause_packets": 3, "tx_errors": 4, "tx_pause_packets": 5, "tx_dropped": 6} {
		if c := p.Counters[k]; c == nil || *c != n {
			t.Fatal(k, c)
		}
	}
	req := model.PortRequest{Feature: "vlan", Ports: []string{"eth-0-1", "eth-0-17"}}
	plan, err := d.SwitchPorts(ctx, req)
	if err != nil || plan.Ports["eth-0-1"].PVID != 1200 || plan.Ports["eth-0-17"].Allowed != "1,99" || plan.Ports["eth-0-17"].VLANs != "99" {
		t.Fatal(plan, err)
	}
	req.Feature = "lacp"
	if r, e := d.SwitchPorts(ctx, req); e != nil || r.Ports["eth-0-1"].LACP != "off" {
		t.Fatal(r, e)
	}
	req.Feature = "lldp"
	req.Ports = req.Ports[:1]
	if r, e := d.SwitchPorts(ctx, req); e != nil || r.Global || len(r.Ports) != 0 {
		t.Fatal(r, e)
	}
	t.Setenv("GLOBAL", "YES")
	if r, e := d.SwitchPorts(ctx, req); e != nil || !r.Global || r.Ports["eth-0-1"].LLDP != "on" {
		t.Fatal(r, e)
	}
	req.Targets = map[string]model.PortSettings{"eth-0-1": {LLDP: "on"}}
	if _, err = d.SwitchPorts(ctx, req); err == nil {
		t.Fatal("accepted a write")
	}
	t.Setenv("HW", "other")
	var mismatch *model.ModelMismatch
	if _, err = d.Snapshot(ctx); !errors.As(err, &mismatch) || mismatch.ProductModel != "E550 other" || mismatch.ProductVersion != "7.2.5.r1" {
		t.Fatal("incorrect NetworkOS hardware mismatch", err)
	}
}

func TestNetworkOSIncompleteOutput(t *testing.T) {
	if _, err := ports("Interface eth-0-1\nInterface current state: UP"); err == nil {
		t.Fatal("partial table")
	}
	if _, state := neighbors("Local Port eth-0-1 has 1 neighbor(s)"); state != "unavailable" {
		t.Fatal(state)
	}
	peers, state := neighbors("Local Port eth-0-1 has 1 neighbor(s)\nPort ID : eth0\nSystem Name : host\nLocal Port eth-0-2 has 0 neighbor(s)")
	if state != "networkos" || len(peers) != 1 || peers[0].Local != "eth-0-1" {
		t.Fatal(state, peers)
	}
}
