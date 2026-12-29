package maipu

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/model"
)

// A strict OpenSSH stand-in exercises both the pager and the command
// sequence. The second sample reuses the already verified terminal.
func TestSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	const script = `#!/bin/sh
set -eu
expect() {
  read -r command
  [ "$command" = "$1" ] || exit 1
  printf '%s\r\n' "$command"
}
prompt() { printf '\r\nswitch#'; }
prompt
expect 'show version'
printf 'Hardware Model : %s\r\nSoftware Version : 9.7.1.11(integrity)' "$MODEL"
prompt
[ "$MODEL" = 'NSS5820-54XQFP(V1)' ] || exit 1
for n in 1 2; do
 expect 'show interface switchport brief'
 printf 'Interface Status  Link ActSpeed ActDuplex Type Pvid Desc\r\nte0/1     Enabled Up   10000    Full      Nni  1\r\n---MORE---'
 [ "$(dd bs=1 count=1 2>/dev/null)" = " " ] || exit 1
 printf '\r             100ge0/54 Enabled Down Unknown  Unknown   Nni  1'
 prompt
 expect 'show interface switchport statistics'
 printf '100ge0/54 statistics information:\r\nRxOctets : 0\r\nTxOctets : 5\r\n---MORE---'
 [ "$(dd bs=1 count=16 2>/dev/null | wc -c)" -eq 16 ] || exit 1
 printf '\r             tengigabitethernet0/1 statistics information:\r\nRxOctets : 9007199254740993\r\nTxOctets : %s\r\nRxUcastPkts : 75\r\nRxMulticastPkts : 5\r\nRxBroadcastPkts : 3\r\nTxErrorPkts : 2\r\nRxDiscardPkts : 0\r\nTotalCRCErrors : 1' "$n"
 prompt
 if [ "$FULL" = yes ]; then
  expect 'show lldp'
  printf 'Global status of LLDP : Disable'
  prompt
  expect 'show priority-flow-control'
  printf 'Interface cos0 cos1 cos2 cos3 cos4 cos5 cos6 cos7'
  prompt
  expect 'show ecn'
  printf ' ecn disenable'
  prompt
  expect 'show interface switchport'
  printf 'tengigabitethernet0/1 is UP\r\n Hardware is Ethernet, address is 0011.2233.4455'
  prompt
  expect 'show running-config interface switchport'
  printf 'Building Configuration...\r\ninterface tengigabitethernet0/1\r\n switchport mode trunk\r\n switchport trunk allowed vlan add 1,500\r\n switchport trunk pvid vlan 1\r\nexit'
  prompt
  exit
 fi
done
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	d := device{address: "leaf"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t.Setenv("MODEL", "NSS5820-54XQFP(V2)")
	var wrong model.UnsupportedModel
	var actual *model.ModelMismatch
	if _, err := d.Snapshot(ctx); !errors.As(err, &wrong) || !errors.As(err, &actual) || actual.ProductModel != "NSS5820-54XQFP(V2)" || actual.ProductVersion != "9.7.1.11(integrity)" {
		t.Fatal("incorrect MyPower hardware mismatch", err)
	}
	if _, err := d.ReadQoS(ctx); !errors.As(err, &wrong) {
		t.Fatal("unchecked QoS read", err)
	}
	if _, err := d.CheckQoS(ctx, nil); !errors.As(err, &wrong) {
		t.Fatal("unchecked verification commands", err)
	}
	t.Setenv("MODEL", chassis)
	t.Setenv("FULL", "yes")
	s, err := d.Snapshot(ctx)
	if err != nil || s.ProductModel != chassis || s.ProductVersion != "9.7.1.11(integrity)" || s.Hostname != "switch" || s.LLDP != "disabled" || len(s.Interfaces) != 2 {
		t.Fatal(s, err)
	}
	p := s.Interfaces[0]
	if p.Switch == nil || p.Switch.LLDP != "off" || p.Switch.Mode != "trunk" || p.Switch.VLANs != "1,500" || s.Interfaces[1].Switch == nil || s.Interfaces[1].Switch.Mode != "access" || s.Interfaces[1].Switch.VLANs != "1" {
		t.Fatal("incorrect scanned VLANs", p.Switch, s.Interfaces[1].Switch)
	}
	if p.Name != "te0/1" || p.MAC != "00:11:22:33:44:55" || p.Speed != "10G" || p.State != "up" || p.QoS == nil || p.QoS.PFC != nil || p.QoS.Marking == nil || *p.QoS.Marking || s.Interfaces[1].Speed != "" {
		t.Fatal(p)
	}
	for k, want := range map[string]uint64{"rx_bytes": 9007199254740993, "tx_bytes": 1, "rx_packets": 83, "rx_dropped": 0, "tx_errors": 2, "rx_crc_errors": 1} {
		if v := p.Counters[k]; v == nil || *v != want {
			t.Fatal(k, v)
		}
	}
	if p.Counters["tx_packets"] != nil {
		t.Fatal("invented missing packet count")
	}
	t.Setenv("FULL", "no")
	sample, err := d.OpenInterfaceSampler(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 2; n++ {
		s, err = sample()
		if err != nil || s.CounterTime.IsZero() || s.CounterEnd.Before(s.CounterTime) || len(s.Interfaces) != 2 || *s.Interfaces[0].Counters["tx_bytes"] != uint64(n) || s.Interfaces[0].QoS != nil || s.Interfaces[0].Switch != nil {
			t.Fatal(s, err)
		}
	}
}

func TestPartialData(t *testing.T) {
	for _, raw := range []string{"% Invalid input", "te0/1 Enabled Up 10000\nte0/1 Enabled Up 10000"} {
		if _, err := ports(raw); err == nil {
			t.Fatal(raw)
		}
	}
	p, err := ports("40ge0/49 Enabled Up 40000 Full\n100ge0/51 Enabled Up 100000 Full")
	if err != nil || len(p) != 2 || p[0].Speed != "40G" || p[1].Speed != "100G" {
		t.Fatal(p, err)
	}
	if addCounters(p, "40ge0/49 statistics information:\nRxOctets: 7\nTxOctets: 9") == nil {
		t.Fatal("accepted incomplete table")
	}
	addQoS(p, "Interface cos0 cos1 cos2 cos3 cos4 cos5 cos6 cos7\n40ge0/49 off off off on off off off off", "ecn enable")
	if p[0].QoS == nil || p[0].QoS.PFC == nil || !*p[0].QoS.PFC || p[0].QoS.Marking != nil || p[1].QoS != nil {
		t.Fatal(p)
	}
	if _, err := (device{}).CheckQoS(context.Background(), []string{"te0/1\nexit"}); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatal(err)
	}
}

func TestNeighborTable(t *testing.T) {
	const row = "%-13s%-21s%-11s%-15s%-33s%s\n"
	header := fmt.Sprintf(row, "Index", "Local Intf", "Hold-time", "Capability", "Peer Intf", "Device ID")
	data := header + fmt.Sprintf(row, "1", "te0/2", "120", "B R", "Ethernet1/14", "spine-a0") + fmt.Sprintf(row, "2", "100ge0/54", "90", "", "enp1s0", "node-1")
	if ns, ok := neighbors(data + "Total entries displayed: 2"); !ok || len(ns) != 2 || ns[0].Port != "Eth1/14" || ns[1].Remote != "node-1" {
		t.Fatal(ns)
	}
	if _, ok := neighbors(data + "Total entries displayed: 3"); ok {
		t.Fatal("truncated LLDP table")
	}
	if ns, ok := neighbors(header + "Total entries displayed: 0"); !ok || len(ns) != 0 {
		t.Fatal(ns)
	}
}
