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
	d := device{address: l.Addr().String(), config: &ssh.ClientConfig{User: "fixture", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())}}
	var digest string
	for _, phase := range []string{"read", "preview", "disabled", "stale", "apply", "failed-verification", "already-on"} {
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
					read := func(state string) error {
						if phase == "disabled" {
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
			if phase == "read" {
				ports = nil
			}
			if phase == "already-on" {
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
			case "apply", "already-on":
				if err != nil || plan.Ports["Eth1/1"].LLDP != "on" || plan.Ports["Eth1/2"].LLDP != "off" || len(plan.Commands) > 0 {
					t.Fatal(plan, err)
				}
			default:
				if err == nil || phase == "failed-verification" && !strings.Contains(err.Error(), "回读未通过") {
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
