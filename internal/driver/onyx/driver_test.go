package onyx

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const onyxTable = `Port   Operational state       Speed    Negotiation
Eth1/9     Up                 25G         Auto
Eth1/17    Up                 25G         Auto
Eth1/22    Down (Suspend)     Unknown     Auto
Eth1/23/1  Up                 100Gx4 (auto) Auto
`
const onyxCounts = `Eth1/17:
  Rx:
    30     packets
    9,007,199,254,740,993    bytes
    5      packets of 64 bytes
    4      error packets
    3      ECN marked packets
  Tx:
    789    bytes
    88     packets
    5      discard packets
    19     pause packets
    11     ECN marked packets
Eth1/9: Rx:
    54     bytes
    N/A    error packets
`
const onyxPeers = `Local Interface      Device ID            Port ID              System Name
------------------------------------------------------------------------------
Eth1/17   aa:bb:cc:dd:ee:00   aa:bb:cc:dd:ee:01    node-3.example
Eth1/9    aa:bb:cc:dd:ee:00   enp1s0f1np1          node-3.example
Eth1/23/1 aa:bb:cc:dd:ee:02   Ethernet 1/20        sw2
`
const onyxDetail = `Eth1/17:
  Remote Index       : 3
  Remote port-id     : aa:bb:cc:dd:ee:01
  Remote port description : enp1s0f0np0
  Remote system name : node-3.example
`

func TestOnyxSwitch(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addr := l.Addr().String()
	file := filepath.Join(t.TempDir(), "known")
	if err = os.WriteFile(file, []byte(knownhosts.Line([]string{addr}, signer.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", file)
	cfg := &ssh.ServerConfig{KeyboardInteractiveCallback: func(c ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
		in, err := challenge(c.User(), "", []string{"Password: "}, []bool{false})
		if err != nil || len(in) != 1 || in[0] != "fixture" {
			return nil, fmt.Errorf("bad login")
		}
		_, err = challenge(c.User(), "", nil, nil)
		return nil, err
	}}
	cfg.AddHostKey(signer)
	config, err := transport.ClientConfig("onyx-ssh", "admin", OnyxPassword("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	d := New(addr, transport.SwitchConfig{SSH: config})
	for _, mode := range []string{"inventory", "sample", "scheduled"} {
		sample := mode != "inventory"
		cmds := []string{"no cli session paging enable", "show inventory", "show interfaces ethernet counters", "show interfaces ethernet status", "show interfaces ethernet counters pfc prio 3"}
		if sample {
			cmds = append(cmds, "show interfaces ethernet counters", "show interfaces ethernet counters pfc prio 3")
			if mode == "scheduled" {
				cmds[2], cmds[3] = cmds[3], cmds[2]
				cmds = append(cmds[:5:5], append([]string{"show interfaces ethernet status"}, cmds[5:]...)...)
			}
		} else {
			cmds = []string{"enable", "no cli session paging enable", "show inventory", "show version", "show interfaces ethernet status", "show interfaces ethernet counters", "show interfaces ethernet counters pfc prio 3", "show lldp remote", "show lldp interfaces ethernet 1/17 remote",
				"show dcb priority-flow-control", "show qos", "show interfaces ethernet 1/9 congestion-control", "show interfaces ethernet 1/17 congestion-control", "show interfaces ethernet 1/22 congestion-control", "show interfaces ethernet 1/23/1 congestion-control", "show interfaces ethernet", "show interfaces switchport", "show lldp local", "show lldp interfaces", "show interfaces port-channel summary"}
		}
		done := make(chan error, 1)
		go func() { done <- onyxSession(l, cfg, cmds) }()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		var s model.Snapshot
		if sample {
			var read func() (model.Snapshot, error)
			var refresh func() error
			if mode == "scheduled" {
				read, refresh, err = d.(device).OpenScheduledSampler(ctx)
			} else {
				read, err = d.(device).OpenInterfaceSampler(ctx)
			}
			for n := 0; n < 2 && err == nil; n++ {
				if n == 1 && refresh != nil {
					if err = refresh(); err != nil {
						break
					}
				}
				before := time.Now()
				s, err = read()
				if err == nil && (s.CounterEnd.Before(s.CounterTime) || s.PFCTime.Before(s.CounterEnd) || s.PFCEnd.Before(s.PFCTime)) {
					t.Fatal("out-of-order counter commands")
				}
				if err == nil && (s.CounterTime.Before(before) || s.CounterTime.After(time.Now())) {
					t.Fatal("missing counter timestamp", s.CounterTime)
				}
			}
		} else {
			s, err = d.Snapshot(ctx)
		}
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if err = <-done; err != nil {
			t.Fatal(err)
		}
		if s.ProductModel != "MSN2010-CB2F" || s.Hostname != "switch-323f82" || len(s.Interfaces) != 4 || s.Interfaces[0].Speed != "25G" || s.Interfaces[2].State != "down" || s.Interfaces[3].Speed != "100Gx4" {
			t.Fatal(s)
		}
		if v := s.Interfaces[1].Switch; sample && v != nil || !sample && (v == nil || v.Mode != "trunk" || v.VLANs != "1-4094" || v.LLDP != "on") {
			t.Fatal("unexpected port settings", v)
		}
		if v := s.Interfaces[2].Switch; !sample && (v == nil || v.Mode != "access" || v.LLDP != "tx") {
			t.Fatal(v)
		}
		counters := s.Interfaces[1].Counters
		for name, want := range map[string]uint64{"rx_bytes": 9007199254740993, "rx_packets": 30, "tx_bytes": 789, "tx_packets": 88, "rx_ecn_marks": 3, "tx_ecn_marks": 11, "tx_dropped": 5, "rx_errors": 4, "tx_pause_packets": 19, "tx_prio3_pause": 17, "rx_prio3_pause": 6, "tx_prio3_pause_duration_raw": 1024} {
			if counters[name] == nil || *counters[name] != want {
				t.Fatal(name, counters)
			}
		}
		if len(s.Interfaces[0].Counters) != 1 || *s.Interfaces[0].Counters["rx_bytes"] != 54 || s.Interfaces[2].Counters != nil {
			t.Fatal(s.Interfaces)
		}
		if !sample && (s.Interfaces[1].MAC != "98:03:9b:94:d9:a0" || s.Interfaces[3].MAC != "98:03:9b:94:d9:a1" || s.Interfaces[0].MAC != "") {
			t.Fatal(s.Interfaces)
		}
		if !sample && (s.ProductVersion != "3.10.4006" || s.LLDP != "onyx" || len(s.Neighbors) != 3 || s.Neighbors[0].Port != "enp1s0f0np0" || s.Neighbors[2].Port != "Eth1/20") {
			t.Fatal(s)
		}
	}
}

func serveOnyx(l net.Listener, cfg *ssh.ServerConfig, serve func(ssh.Channel) error) error {
	conn, err := l.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	_, channels, requests, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return err
	}
	go ssh.DiscardRequests(requests)
	ch, reqs, err := (<-channels).Accept()
	if err != nil {
		return err
	}
	defer ch.Close()
	for _, kind := range []string{"pty-req", "shell"} {
		r := <-reqs
		if r == nil || r.Type != kind {
			return fmt.Errorf("expected %s", kind)
		}
		r.Reply(true, nil)
	}
	return serve(ch)
}

func onyxSession(l net.Listener, cfg *ssh.ServerConfig, commands []string) error {
	return serveOnyx(l, cfg, func(ch ssh.Channel) error {
		const prompt = "switch-323f82 [standalone: master] "
		mode := "#"
		if commands[0] == "enable" {
			mode = ">"
		}
		fmt.Fprint(ch, "NVIDIA Onyx Switch Management\r\n", prompt, mode, " ")
		in := bufio.NewScanner(ch)
		for _, expected := range commands {
			if !in.Scan() || in.Text() != expected {
				return fmt.Errorf("expected %s got %s", expected, in.Text())
			}
			payload := map[string]string{
				"show interfaces switchport": "Interface Mode Access vlan Allowed vlans\nEth1/17 trunk N/A 1-4094\nEth1/22 access 1",
				"show lldp local":            "LLDP: enabled",
				"show lldp interfaces":       "Interface Receive Transmit TLV\nEth1/17 Enabled Enabled PD\nEth1/22 Disabled Enabled PD",
				"show interfaces ethernet":   "Eth1/17:\n Mac address: 98:03:9b:94:d9:a0\nEth1/23/1:\n Mac address: 98:03:9b:94:d9:a1", "show inventory": "CHASSIS MSN2010-CB2F TEST", "show version": "Product release: 3.10.4006\nProduct model: x86onie", "show interfaces ethernet status": onyxTable, "show interfaces ethernet counters": onyxCounts, "show interfaces ethernet counters pfc prio 3": `Eth1/17:
    PFC 3:
        Rx:
            6 pause packets
        Tx:
            17 pause packets
            1,024 pause duration
    PFC 4:
        Tx:
            89 pause packets
Eth1/22:
    Tx:
        89 pause packets`, "show lldp remote": onyxPeers, "show lldp interfaces ethernet 1/17 remote": onyxDetail}[expected]
			fmt.Fprint(ch, expected, "\r\n", payload, "\r\n", prompt, "# ")
		}
		return nil
	})
}

func TestOnyxIncomplete(t *testing.T) {
	if _, err := onyxStatus("% Unrecognized command"); err == nil {
		t.Fatal("missing status")
	}
	if _, ok := onyxNeighbors("% Access denied"); ok {
		t.Fatal("LLDP should be unavailable")
	}
	if peers, ok := onyxNeighbors("Local Interface Device ID Port ID System Name"); !ok || len(peers) != 0 {
		t.Fatal("empty LLDP table")
	}
	peers, _ := onyxNeighbors(onyxPeers)
	n := peers[0]
	for _, input := range []string{strings.ReplaceAll(onyxDetail, "node-3", "node-4"), onyxDetail + strings.ReplaceAll(onyxDetail, "enp1s0f0np0", "eth8"), "no remote data"} {
		if onyxRemotePort(input, n) != n.Port {
			t.Fatal("incorrect port attribution")
		}
	}
}

func TestOnyxQoS(t *testing.T) {
	ports := []model.Interface{{Name: "Eth1/1"}, {Name: "Eth1/2"}, {Name: "Eth1/3"}, {Name: "Eth1/4/1"}, {Name: "Eth1/4/2"}}
	if got := strings.Join(onyxRanges(ports), ","); got != "1/1-1/3,1/4/1-1/4/2" {
		t.Fatal(got)
	}
	const pfc = `PFC: enabled
Priority Enabled List: 3
Priority Disabled List: 0 1 2 4 5 6 7
Interface        PFC admin        PFC oper
Eth1/1           Auto             Disabled
Eth1/2           On               Enabled
Eth1/3           On               Enabled`
	const mapping = `Eth1/1:
  Trust mode             : L2
  Egress Interface: Eth1/1
    switch-priority   PCP(DEI)   DSCP     TC
    3                 3(0)       24       3
Eth1/2:
  Trust mode             : L3
  Egress Interface: Eth1/2
    3                 3(0)       24       3
Eth1/3:
  Egress Interface: Eth1/3
    3                 3(0)       24       5`
	const congestion = `Interface ethernet: 1/1:
  ECN marked packets: 123
  TC-3:
    Mode: none
  TC-4:
    Mode: ECN
Interface ethernet: 1/2:
  TC-3:
    Mode               : ECN
    Threshold mode     : absolute
    Minimum threshold  : 3000 KB
    Maximum threshold  : 3000 KB
  TC-4:
    Mode: none
Interface ethernet: 1/3:
  TC-3:
    Mode: RED
  TC-5:
    Mode: both
    Minimum threshold: 25%
    Maximum threshold: 75%
Interface ethernet: 1/4/1:
  TC-3:
    Mode: ECN`
	addOnyxQoS(ports, pfc, mapping, congestion)
	a, b, c := ports[0], ports[1], ports[2]
	if *a.QoS.PFC || *a.QoS.Marking || a.OnyxQoS.PFCAdmin != "Auto" {
		t.Fatal(a.QoS, a.OnyxQoS)
	}
	if !*b.QoS.PFC || !*b.QoS.Marking || b.QoS.MinKiB != 3000 || b.QoS.MaxKiB != 3000 || b.QoS.Probability != 0 || b.OnyxQoS.Trust != "L3" {
		t.Fatal(b.QoS, b.OnyxQoS)
	}
	if !*c.QoS.Marking || c.QoS.MaxKiB != 0 || c.OnyxQoS.Maximum != "75%" || *c.OnyxQoS.TrafficClass != 5 {
		t.Fatal(c.QoS, c.OnyxQoS)
	}
	if ports[3].QoS != nil || ports[4].QoS != nil {
		t.Fatal("missing mapping should stay unknown")
	}
	addOnyxQoS(ports, strings.Replace(pfc, "Enabled List: 3", "Enabled List: 4", 1), "", "")
	if ports[1].QoS != nil {
		t.Fatal("missing priority 3 must remain unknown")
	}
	addOnyxQoS(ports, strings.Replace(pfc, "Disabled List: 0", "Disabled List: 3", 1), "", "")
	if *ports[1].QoS.PFC {
		t.Fatal("disabled priority")
	}
	addOnyxQoS(ports, "% Access denied", "", "")
	if ports[1].QoS != nil || ports[1].OnyxQoS != nil {
		t.Fatal("missing readback must stay unknown")
	}
}

func TestChassisRequired(t *testing.T) {
	for _, raw := range []string{"Product model: x86onie", "MGMT MSN2010-CB2F", "CHASSIS MSN2010-CB2F2", "CHASSIS MSN2100-CB2F\nMGMT MSN2010-CB2F"} {
		if sn2010Inventory(raw) {
			t.Fatal(raw)
		}
	}
}
