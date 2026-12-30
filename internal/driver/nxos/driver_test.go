package nxos

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const nxTestInterfaces = `{"TABLE_interface":{"ROW_interface":[
 {"interface":"mgmt0","state":"up"},
 {"interface":"Ethernet1/1","eth_hw_addr":"0011.2233.4455","state":"up","eth_speed":"25 Gb/s","eth_inbytes":9007199254740993,"eth_outbytes":"60","eth_indiscard":"12","eth_inerr":"--"},
 {"interface":"Eth1/2","state":"down","eth_inbytes":"0"},
 {"interface":"Ethernet1/49/2","state":"up","eth_speed":"25 Gb/s"}
]}}`
const nxTestPFC = `{"TABLE_pfc_interface":{"ROW_pfc_interface":[
 {"if_name_str":"Eth1/1","admin":"On","oper":"On","cos-list":"2-4,6","tx_ppp_cos_3":"1,024","rx_ppp_cos_3":2,"tx-stats":2048},
 {"if_name_str":"Eth1/2","admin":"Auto","oper":"Off"}
]}}`
const nxTestPolicy = `policy-map type queuing ROCE
  class type queuing c-out-8q-q3
    random-detect minimum-threshold 100 kbytes maximum-threshold 2 mbytes drop-probability 7 weight 0 ecn
  class type queuing c-out-8q-q4
    random-detect non-ecn
policy-map type queuing best-effort
  class type queuing c-out-8q-q3
    bandwidth remaining percent 20
system qos
  service-policy type queuing output ROCE
interface Ethernet1/2
  service-policy type queuing output best-effort
interface Ethernet1/49/2
  service-policy type queuing output unknown
`

func TestNXOSSession(t *testing.T) {
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(private)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	addr := listener.Addr().String()
	file := filepath.Join(t.TempDir(), "known")
	if err = os.WriteFile(file, []byte(knownhosts.Line([]string{addr}, signer.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", file)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	done := make(chan error, 1)
	// A strict transcript also checks that polling never fetches configuration.
	go func() {
		done <- func() error {
			for _, mode := range []transport.ReadMode{transport.Full, transport.ReadQoS, transport.Sample} {
				conn, err := listener.Accept()
				if err != nil {
					return err
				}
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				defer conn.Close()
				_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return err
				}
				go ssh.DiscardRequests(reqs)
				ch, requests, err := (<-chans).Accept()
				if err != nil {
					return err
				}
				defer ch.Close()
				for _, verb := range []string{"pty-req", "shell"} {
					r := <-requests
					if r == nil || r.Type != verb {
						return fmt.Errorf("expected %s", verb)
					}
					r.Reply(true, nil)
				}
				input := bufio.NewScanner(ch)
				fmt.Fprint(ch, "leaf-a0# ")
				cmds := []string{"terminal length 0", "show version | json"}
				cmds = append(cmds, "show interface | json")
				if mode == transport.Full {
					cmds = append(cmds, "show lldp neighbors detail | json")
				}
				if mode == transport.Sample {
					cmds = append(cmds, "show interface priority-flow-control detail | json", "show interface | json", "show interface priority-flow-control detail | json")
				} else {
					cmds = append(cmds, "show interface priority-flow-control detail | json", "show running-config ipqos")
				}
				if mode == transport.Full {
					cmds = append(cmds, "show feature | include lldp", "show running-config interface")
				}
				for _, cmd := range cmds {
					if !input.Scan() || input.Text() != cmd {
						return fmt.Errorf("expected %s got %s", cmd, input.Text())
					}
					raw := map[string]string{
						"show feature | include lldp":                        "lldp 1 enabled",
						"show running-config interface":                      "interface Ethernet1/1\n switchport mode trunk\n switchport trunk allowed vlan 5-7\n no lldp transmit\n",
						"show version | json":                                `{"chassis_id":"Nexus9000 C93180YC-FX3 chassis","kickstart_ver_str":"10.3(4a)"}`,
						"show interface | json":                              nxTestInterfaces,
						"show lldp neighbors detail | json":                  `{"TABLE_nbor_detail":{"ROW_nbor_detail":{"l_port_id":"Ethernet1/1","port_id":"aaaa.bbbb.cccc","port_desc":"enp1s0f0","sys_name":"node-1"}},"neigh_count":1}`,
						"show interface priority-flow-control detail | json": nxTestPFC,
						"show running-config ipqos":                          nxTestPolicy,
					}[cmd]
					fmt.Fprint(ch, cmd, "\r\n", raw, "\r\nleaf-a0# ")
				}
			}
			return nil
		}()
	}()
	config, err := transport.ClientConfig("nxos-ssh", "tester", ssh.Password("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	d := New(addr, transport.SwitchConfig{SSH: config})
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	scan, err := d.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if scan.Hostname != "leaf-a0" || !strings.Contains(scan.ProductModel, "93180YC") || scan.ProductVersion != "10.3(4a)" || len(scan.Neighbors) != 1 || scan.Neighbors[0].Port != "enp1s0f0" {
		t.Fatal(scan)
	}
	if v := scan.Interfaces[0].Switch; v == nil || v.LLDP != "rx" || v.VLANs != "5-7" {
		t.Fatal(v)
	}
	live, err := d.(device).ReadQoS(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []model.Snapshot{scan, live} {
		if len(s.Interfaces) != 3 {
			t.Fatal(s)
		}
		a, b, c := s.Interfaces[0], s.Interfaces[1], s.Interfaces[2]
		if a.Name != "Eth1/1" || a.MAC != "00:11:22:33:44:55" || a.Speed != "25 Gb/s" || *a.Counters["rx_bytes"] != 9007199254740993 || a.Counters["rx_errors"] != nil || *a.Counters["rx_dropped"] != 12 {
			t.Fatal(a)
		}
		if !*a.QoS.Marking || a.QoS.MinKiB != 100 || a.QoS.MaxKiB != 2048 || a.QoS.Probability != 7 || !*a.QoS.PFC || a.NXQoS.Policy != "ROCE" || !a.NXQoS.System {
			t.Fatal(a.QoS)
		}
		if b.State != "down" || *b.QoS.PFC || *b.QoS.Marking || c.QoS != nil {
			t.Fatal(b, c)
		}
	}
	read, err := d.(device).OpenInterfaceSampler(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s, err := read()
		if err != nil || len(s.Interfaces) != 3 || s.Interfaces[0].QoS != nil || *s.Interfaces[0].Counters["tx_prio3_pause"] != 1024 || *s.Interfaces[0].Counters["rx_prio3_pause"] != 2 {
			t.Fatal(s, err)
		}
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNXOSPartial(t *testing.T) {
	if _, err := nxPorts("Access denied"); err == nil {
		t.Fatal("invalid JSON")
	}
	if _, ok := nxPeers(`{"neigh_count":2}`); ok {
		t.Fatal("incomplete LLDP")
	}
	if _, ok := nxPriority3("unknown"); ok {
		t.Fatal("unknown list")
	}
	if nxKiB("1234 bytes") != -1 || nxKiB("44 packets") != -1 {
		t.Fatal("unsupported threshold")
	}
	p := []model.Interface{{Name: "Eth1/1"}}
	addNXQoS(p, "denied", strings.Split(nxTestPolicy, "system qos")[0])
	if p[0].QoS != nil {
		t.Fatal("unbound policy")
	}
}

func TestChassisRequired(t *testing.T) {
	for _, raw := range []string{"N9K-C93180YC-FX3", "Nexus9000 C93180YC-FX3 chassis", "93180YC-FX3"} {
		if !nexus93180.MatchString(raw) {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"", "Nexus9000 C93180YC-FX3S chassis", "C93180YC-FX3-EX", "N9K-C9332D-H2R"} {
		if nexus93180.MatchString(raw) {
			t.Fatal(raw)
		}
	}
}

func TestPortChannelVLAN(t *testing.T) {
	s := portcfg.Session{}
	joinVLAN(nil, &s)
	got, err := s.JoinVLAN.NewGroup("port-channel12", model.PortSettings{Mode: "trunk", VLANs: "99,500", PVID: 500})
	want := []string{"interface port-channel12", "switchport mode trunk", "switchport trunk allowed vlan 99,500", "switchport trunk native vlan 500", "exit"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}
