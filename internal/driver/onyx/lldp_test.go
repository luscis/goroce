package onyx

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

const lldpHeader = "Interface  Receive  Transmit  TLVs\r\n------------------------------\r\n"

func TestLLDPPortPlan(t *testing.T) {
	m, err := parseLLDPPorts(lldpHeader + "Eth1/1 Enabled Disabled PD\r\nEth1/2 Disabled Enabled PD\r\nEth1/3 Disabled Disabled\r\nEth1/4 Enabled Enabled\r\n")
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	for _, name := range []string{"Eth1/1", "Eth1/2", "Eth1/3"} {
		lines, e := onyxChanges(name, model.PortSettings{LLDP: m[name]}, model.PortSettings{LLDP: "on"})
		if e != nil {
			t.Fatal(e)
		}
		plan = append(plan, lines...)
	}
	if err != nil || !slices.Equal(plan, []string{"interface ethernet 1/1", "lldp transmit", "exit", "interface ethernet 1/2", "lldp receive", "exit", "interface ethernet 1/3", "lldp receive", "lldp transmit", "exit"}) {
		t.Fatal(plan, err)
	}
	for _, bad := range []string{"", "Eth1/1 Enabled Enabled", "Interface Transmit Receive\nEth1/1 Enabled Disabled", lldpHeader + "Eth1/1 yes Enabled", lldpHeader + "Eth1/1 Enabled Disabled\nEth1/1 Disabled Disabled"} {
		if _, err := parseLLDPPorts(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestOnyxLLDPSession(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d := device{address: l.Addr().String(), config: transport.SwitchConfig{SSH: &ssh.ClientConfig{User: "fixture", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())}}}
	var digest string
	for _, phase := range []string{"read", "preview", "disabled", "stale", "apply", "failed-verification", "already-on", "global-read", "global-preview", "global-apply", "global-failed"} {
		t.Run(phase, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				done <- serveOnyx(l, cfg, func(ch ssh.Channel) error {
					fmt.Fprint(ch, "leaf# ")
					in := bufio.NewReader(ch)
					step := func(want, reply, prompt string) error {
						got, err := in.ReadString('\n')
						if err != nil || got != want+"\n" {
							return fmt.Errorf("wanted %q, got %q %v", want, got, err)
						}
						_, err = fmt.Fprintf(ch, "%s\r\n%s\r\nleaf %s ", want, reply, prompt)
						return err
					}
					if err := step("no cli session paging enable", "", "#"); err != nil {
						return err
					}
					if err := step("show inventory", "CHASSIS MSN2010-CB2F TEST", "#"); err != nil {
						return err
					}
					disabled := phase == "disabled" || strings.HasPrefix(phase, "global-")
					read := func(state string) error {
						if disabled {
							return step("show lldp local", "LLDP is Disabled", "#")
						}
						if err := step("show lldp local", "LLDP is Enabled\r\nLocal global configuration", "#"); err != nil {
							return err
						}
						return step("show lldp interfaces", lldpHeader+"Eth1/1 "+state+" PD\r\nEth1/2 Disabled Disabled PD", "#")
					}
					state := "Enabled Disabled"
					if phase == "stale" {
						state = "Disabled Disabled"
					}
					if phase == "already-on" {
						state = "Enabled Enabled"
					}
					if err := read(state); err != nil {
						return err
					}
					if phase == "global-apply" || phase == "global-failed" {
						for _, line := range [][2]string{
							{"configure terminal", "(config)#"},
							{"lldp", "(config)#"},
							{"interface ethernet 1/1", "(config interface ethernet 1/1)#"},
							{"lldp receive", "(config interface ethernet 1/1)#"},
							{"lldp transmit", "(config interface ethernet 1/1)#"},
							{"exit", "(config)#"}, {"exit", "#"},
						} {
							if err := step(line[0], "", line[1]); err != nil {
								return err
							}
						}
						disabled = phase == "global-failed"
						if err := read("Enabled Enabled"); err != nil {
							return err
						}
					}
					if phase == "apply" || phase == "failed-verification" {
						for _, line := range [][2]string{{"configure terminal", "(config)#"}, {"interface ethernet 1/1", "(config interface ethernet 1/1)#"}, {"lldp transmit", "(config interface ethernet 1/1)#"}, {"exit", "(config)#"}, {"exit", "#"}} {
							if err := step(line[0], "", line[1]); err != nil {
								return err
							}
						}
						if phase == "apply" {
							state = "Enabled Enabled"
						}
						if err := read(state); err != nil {
							return err
						}
					}
					if b, err := in.ReadByte(); err == nil {
						return fmt.Errorf("unexpected extra command %q", b)
					}
					return nil
				})
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			ports := []string{"Eth1/1"}
			confirm := digest
			if phase == "read" || phase == "global-read" {
				confirm = ""
				ports = nil
			}
			if phase == "already-on" || phase == "global-preview" {
				confirm = ""
			}
			req := model.PortRequest{Feature: "lldp", Ports: []string{"Eth1/1"}, Digest: confirm}
			if ports != nil {
				req.Targets = map[string]model.PortSettings{"Eth1/1": {LLDP: "on"}}
			}
			plan, err := d.SwitchPorts(ctx, req)
			if e := <-done; e != nil {
				t.Fatal(e)
			}
			switch phase {
			case "read":
				if err != nil || plan.Ports["Eth1/1"].LLDP != "rx" || len(plan.Commands) > 0 {
					t.Fatal(plan, err)
				}
			case "preview":
				if err != nil || len(plan.Digest) != 64 || len(plan.Commands) != 5 {
					t.Fatal(plan, err)
				}
				digest = plan.Digest
			case "global-read":
				if err != nil || plan.Global || len(plan.Ports) > 0 || plan.Digest != "" || len(plan.Commands) > 0 {
					t.Fatal(plan, err)
				}
			case "global-preview":
				want := []string{"configure terminal", "lldp", "interface ethernet 1/1", "lldp receive", "lldp transmit", "exit", "exit"}
				if err != nil || plan.Global || len(plan.Ports) > 0 || !slices.Equal(plan.Commands, want) || len(plan.Digest) != 64 {
					t.Fatal(plan, err)
				}
				digest = plan.Digest
			case "apply", "already-on", "global-apply":
				if !plan.Global {
					t.Fatal(plan, err)
				}
				if err != nil || plan.Ports["Eth1/1"].LLDP != "on" || plan.Ports["Eth1/2"].LLDP != "off" || len(plan.Commands) > 0 {
					t.Fatal(plan, err)
				}
			default:
				if err == nil || (phase == "failed-verification" || phase == "global-failed") && !strings.Contains(err.Error(), "回读未通过") {
					t.Fatal(phase, err)
				}
			}
		})
	}
}

func TestOnyxSwitchports(t *testing.T) {
	const header = "Interface Mode Access vlan Allowed vlans\n"
	plan, err := parseSwitchports(header + "Eth1/1 access 5\nEth1/2 trunk - 11-13, 21\nEth1/3 trunk all\nEth1/4 hybrid 5 6\n")
	if err != nil || len(plan.Ports) != 3 || plan.Ports["Eth1/1"].VLANs != "5" || plan.Ports["Eth1/2"].VLANs != "11-13,21" || plan.Ports["Eth1/3"].VLANs != "1-4094" {
		t.Fatal(plan, err)
	}
	lines, err := onyxChanges("Eth1/1", plan.Ports["Eth1/1"], plan.Ports["Eth1/2"])
	if err != nil || !slices.Equal(lines, []string{"interface ethernet 1/1", "switchport mode trunk", "switchport trunk allowed-vlan 11-13,21", "exit"}) {
		t.Fatal(lines, err)
	}
	for _, row := range []string{"Eth1/1 trunk 1 20", "Eth1/1 access 4095", "Eth1/1 trunk 1-3\nEth1/1 trunk 2"} {
		if _, err := parseSwitchports(header + row); err == nil {
			t.Fatal(row)
		}
	}
}

func TestReadOnyxLACP(t *testing.T) {
	const header = "Group Port-Channel Type Member Ports\r\n----- ----- ----- -----\r\n"
	const summary = header + "1 Po10(U) LACP Eth1/1(D)\r\n                    Eth1/2(S)\r\n2 Po11(D) Static Eth1/3(P)"
	for _, invalid := range []string{"% unknown command", header + "1 Po1(U) LACP Eth1/1(U) Eth1/1(D)", header + "1 Po2(U) unknown Eth1/3(P)"} {
		if _, err := channelSummary(invalid); err == nil {
			t.Fatal(invalid)
		}
	}
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d := device{address: l.Addr().String(), config: transport.SwitchConfig{SSH: &ssh.ClientConfig{User: "fixture", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())}}}
	done := make(chan error, 1)
	go func() {
		done <- serveOnyx(l, cfg, func(ch ssh.Channel) error {
			fmt.Fprint(ch, "leaf# ")
			in := bufio.NewReader(ch)
			for _, step := range [][2]string{
				{"no cli session paging enable", ""},
				{"show inventory", "CHASSIS MSN2010-CB2F TEST"},
				{"show interfaces port-channel summary", summary},
				{"show lacp interfaces ethernet 1/1", "Port: 1/1\r\nChannel Group: 10\r\nLACP Activity: Active"},
				{"show lacp interfaces ethernet 1/2", "Port: 1/2\r\nChannel Group: 10\r\nLACP Activity: Passive"},
				{"show lacp", "Port-channel Module Admin Status: disabled"},
				{"show interfaces switchport", "Interface Mode Access vlan Allowed vlans\r\nEth1/4 access 99"},
			} {
				line, err := in.ReadString('\n')
				if err != nil || line != step[0]+"\n" {
					return fmt.Errorf("read command %q: %v", line, err)
				}
				fmt.Fprintf(ch, "%s\r\n%s\r\nleaf# ", step[0], step[1])
			}
			if b, e := in.ReadByte(); e == nil {
				return fmt.Errorf("unexpected extra command %q", b)
			}
			return nil
		})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	plan, err := d.SwitchPorts(ctx, model.PortRequest{Feature: "lacp", Ports: []string{"Eth1/1", "Eth1/2", "Eth1/3", "Eth1/4"}})
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if err != nil || plan.MemberVLANs["Eth1/4"].VLANs != "99" || plan.Ports["Eth1/1"] != (model.PortSettings{LACP: "active", Group: 10}) || plan.Ports["Eth1/2"].LACP != "passive" || plan.Ports["Eth1/3"] != (model.PortSettings{LACP: "static", Group: 11}) || plan.Ports["Eth1/4"].LACP != "off" {
		t.Fatal(plan, err)
	}
}

func TestDownLACPMembers(t *testing.T) {
	raw := "Group Port-Channel Type Member Ports\n1 Po9(D) UNKNOWN\n2 Po10(D) LACP Eth1/21(D) Eth1/22(D)\n"
	groups := map[int]string{}
	members, err := parseChannels(raw, groups)
	if err != nil || len(members) != 2 || groups[9] != "unknown" || groups[10] != "lacp" || members["Eth1/21"].Group != 10 {
		t.Fatal(groups, members, err)
	}
	ports, err := onyxStatus("Eth1/21 inherited Down Unknown Auto\nEth1/22 inherited Up 100G Auto")
	if err != nil || len(ports) != 2 || ports[0].State != "down" || ports[1].State != "up" {
		t.Fatal(ports, err)
	}
}

func TestOnyxMigration(t *testing.T) {
	v := model.PortSettings{Mode: "access", VLANs: "99"}
	join := joinVLAN(nil)
	group, err := join.NewGroup("port-channel 12", v)
	if err != nil || !slices.Equal(group, []string{"interface port-channel 12", "switchport access vlan 99", "exit"}) {
		t.Fatal(group, err)
	}
	got, err := join.Member("Eth1/2", v, model.PortSettings{LACP: "active", Group: 12})
	if err != nil || !slices.Equal(got, []string{"interface ethernet 1/2", "switchport access vlan 1", "channel-group 12 mode active", "exit"}) {
		t.Fatal(got, err)
	}
}
