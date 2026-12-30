package huawei

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

const counters = `GigabitEthernet0/0/11 current state : UP
Line protocol current state : UP
IP Sending Frames' Format is PKTFMT_ETHNT_2, Hardware address is 0025-9e03-cba1
Speed : 1000,   Loopback: NONE
Input:  4475973081 packets, 9007199254740993 bytes
  Discard: 0,  Pause: 1
  Total Error: 2
  CRC: 1, Giants: 0
Output:  3899614066 packets, 2244315741763 bytes
  Discard: 3510, Pause: 3
  Total Error: 4
GigabitEthernet0/0/28 current state : Administratively DOWN
Speed : 100, Loopback: NONE
Input:  0 packets, 0 bytes
Output:  0 packets, 0 bytes
MEth0/0/1 current state : DOWN
Vlanif500 current state : UP
Input:  20 packets, 300 bytes
`
const lldp = `GigabitEthernet0/0/11 has 2 neighbor(s):
Neighbor index :1
Port ID type :MAC address
Port ID :aabb-ccdd-eeff
Port description :enp1s0
System name :node-1.example
Neighbor index :2
Port ID type :Interface name
Port ID :Eth1/1
Port description :ignored
System name :leaf
MEth0/0/1 has 1 neighbor(s):
Neighbor index :1
Port ID :ens3
System name :mgmt
`

// Exercise negotiation interleaved with login, session reuse and close on cancel.
func terminal(t *testing.T, modelName string, commands ...string) device {
	t.Helper()
	return scriptedTerminal(t, modelName, func(cmd string) string {
		return map[string]string{"display interface": counters, "display lldp neighbor": lldp,
			"display lldp local": "LLDP Status   :enabled  (default is enabled)\r\n",
			"display current-configuration interface GigabitEthernet": "interface GigabitEthernet0/0/11\r\n port link-type trunk\r\n port trunk pvid vlan 1015\r\n port trunk allow-pass vlan 99 1015 1030\r\n#\r\ninterface GigabitEthernet0/0/28\r\n undo lldp enable\r\n#\r\n"}[cmd] + "<leaf>"
	}, commands...)
}

func scriptedTerminal(t *testing.T, modelName string, reply func(string) string, commands ...string) device {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { ln.Close(); <-done })
	go func() {
		defer close(done)
		c, err := ln.Accept()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		r := bufio.NewReader(c)
		expect := func(want string) {
			t.Helper()
			got, err := r.ReadString('\n')
			if err != nil || got != want+"\r\n" {
				t.Errorf("unexpected Telnet request %q, err %v", got, err)
			}
		}
		io.WriteString(c, "Login authentication\r\nUser\xff")
		io.WriteString(c, "\xfb\x01\xff\xfd\x18\xff\xfa\x18\x01\xff\xf0name:")
		expect("\xff\xfd\x01\xff\xfc\x18collector")
		io.WriteString(c, "collector\r\nPassword:")
		expect("example")
		if modelName == "" {
			io.WriteString(c, "\r\nexample\r\nUsername:")
		} else {
			io.WriteString(c, "\r\n<leaf>")
			expect("display version")
			io.WriteString(c, "display version\r\nVRP (R) software, Version 5.170 (S5720 V200R011C10SPC600)\r\nHUAWEI "+modelName+" Routing Switch uptime is 3 weeks\r\n<leaf>")
			for _, cmd := range commands {
				expect(cmd)
				io.WriteString(c, cmd+"\r\n"+reply(cmd))
			}
		}
		if b, e := r.ReadByte(); e != io.EOF {
			t.Errorf("expected connection close, got %x %v", b, e)
		}
	}()
	return device{ln.Addr().String(), transport.TelnetConfig("collector", "example")}
}

func TestSnapshot(t *testing.T) {
	d := terminal(t, chassis, "screen-length 0 temporary", "display interface", "display lldp neighbor", "display lldp local", "display current-configuration interface GigabitEthernet")
	s, err := d.Snapshot(context.Background())
	if err != nil || len(s.Interfaces) != 2 || s.ProductModel != chassis || s.Hostname != "leaf" || s.ProductVersion != "5.170 (S5720 V200R011C10SPC600)" || s.CounterTime.IsZero() || s.CounterEnd.Before(s.CounterTime) {
		t.Fatal(s, err)
	}
	p := s.Interfaces[0]
	if v := p.Switch; v == nil || v.Mode != "trunk" || v.PVID != 1015 || v.ReadOnly || v.VLANs != "1,99,1015,1030" || v.LLDP != "on" {
		t.Fatal(v)
	}
	if v := s.Interfaces[1].Switch; v == nil || v.LLDP != "off" || v.Mode != "hybrid" {
		t.Fatal(v)
	}
	if p.Name != "GigabitEthernet0/0/11" || p.MAC != "00:25:9e:03:cb:a1" || s.Interfaces[1].MAC != "" || p.State != "up" || p.Speed != "1000M" || s.Interfaces[1].State != "down" || *s.Interfaces[1].Counters["rx_bytes"] != 0 || p.QoS != nil {
		t.Fatal(p)
	}
	for key, want := range map[string]uint64{"rx_bytes": 9007199254740993, "rx_packets": 4475973081, "tx_bytes": 2244315741763, "rx_crc_errors": 1, "rx_errors": 2, "tx_errors": 4, "tx_pause_packets": 3, "rx_dropped": 0, "tx_dropped": 3510} {
		if got := p.Counters[key]; got == nil || *got != want {
			t.Fatal(key, got)
		}
	}
	if s.LLDP != "huawei" || len(s.Neighbors) != 2 || s.Neighbors[0] != (model.Neighbor{Local: p.Name, Remote: "node-1.example", Port: "enp1s0"}) || s.Neighbors[1].Port != "Eth1/1" {
		t.Fatal(s.Neighbors)
	}
}

func TestSampler(t *testing.T) {
	d := terminal(t, chassis, "screen-length 0 temporary", "display interface", "display interface")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	read, err := d.OpenInterfaceSampler(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := read()
		if err != nil || len(s.Interfaces) != 2 || len(s.Neighbors) != 0 {
			t.Fatal(s, err)
		}
	}
}

func TestFailClosed(t *testing.T) {
	for _, name := range []string{"", "S5720S-28P-SI-ACX", "S5720"} {
		d := terminal(t, name)
		_, err := d.Snapshot(context.Background())
		if err == nil || strings.Contains(err.Error(), "example") || name != "" && !errors.Is(err, model.UnsupportedModel(chassis)) {
			t.Fatal(name, err)
		}
	}
	if _, err := ports("GigabitEthernet0/0/1 current state : UP\nInput: 0 packets, 0 bytes"); err == nil {
		t.Fatal("accepted truncated counters")
	}
}

func TestSSHSampler(t *testing.T) {
	dir := t.TempDir()
	const script = `#!/bin/sh
printf '<leaf>'
while IFS= read -r cmd; do
  printf '%s\r\n' "$cmd"
  case "$cmd" in
  'display version') echo 'HUAWEI S5720S-28P-SI-AC Routing Switch uptime is 2 weeks';;
  'screen-length 0 temporary') ;;
  'display interface') printf '%s' "$PORTS";;
  *) exit 2;;
  esac
  printf '<leaf>'
done
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("PORTS", counters)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	d := device{address: "leaf"}
	read, err := d.OpenInterfaceSampler(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := read()
		if err != nil || s.Hostname != "leaf" || len(s.Interfaces) != 2 {
			t.Fatal(s, err)
		}
	}
}
