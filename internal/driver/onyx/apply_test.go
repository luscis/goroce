package onyx

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

func TestSwitchQoS(t *testing.T) {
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
	on := true
	targets := map[string]model.QoS{"Eth1/2": {Marking: &on, MinKiB: 3000, MaxKiB: 4000, Probability: 40, PFC: &on}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var digest string
	for _, phase := range []string{"preview", "stale", "apply", "verify-failed", "check", "limit"} {
		t.Run(phase, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				done <- serveOnyx(l, cfg, func(ch ssh.Channel) error {
					fmt.Fprint(ch, "leaf# ")
					in := bufio.NewReader(ch)
					expect := func(cmd, raw, mode string) error {
						line, err := in.ReadString('\n')
						if err != nil || line != cmd+"\n" {
							return fmt.Errorf("want %q got %q %v", cmd, line, err)
						}
						_, err = fmt.Fprintf(ch, "%s\r\n%s\r\nleaf %s ", cmd, raw, mode)
						return err
					}
					if err := expect("no cli session paging enable", "", "#"); err != nil {
						return err
					}
					if err := expect("show inventory", "CHASSIS MSN2010-CB2F TEST", "#"); err != nil {
						return err
					}
					read := func(max int) error {
						if phase != "check" {
							if err := expect("show interfaces ethernet status", "Eth1/2 Up 25G Auto", "#"); err != nil {
								return err
							}
						}
						if err := expect("show dcb priority-flow-control", "PFC: enabled\nPriority Enabled List: 3\nEth1/2 On Enabled", "#"); err != nil {
							return err
						}
						if err := expect("show qos", "Eth1/2:\nEgress Interface: Eth1/2\n3 3(0) 24 3", "#"); err != nil {
							return err
						}
						return expect("show interfaces ethernet 1/2 congestion-control", fmt.Sprintf("Interface ethernet: 1/2:\nTC-3:\nMode: ECN\nMinimum threshold: 3000 KB\nMaximum threshold: %d KB", max), "#")
					}
					max := 3000
					if phase == "stale" {
						max = 3500
					}
					if err := read(max); err != nil {
						return err
					}
					if phase == "limit" {
						if err := expect("configure terminal", "", "(config) #"); err != nil {
							return err
						}
						line, err := in.ReadString('?')
						if err != nil || line != "interface ethernet 1/2 traffic-class 3 congestion-control ecn minimum-absolute 12 maximum-absolute ?" {
							return fmt.Errorf("unexpected help %q", line)
						}
						fmt.Fprint(ch, "\r\n12 - 12111 KBs value\r\n")
					}
					if phase == "apply" || phase == "verify-failed" {
						for _, step := range [][2]string{{"configure terminal", "(config) #"}, {"interface ethernet 1/2", "(config interface ethernet 1/2) #"}, {"traffic-class 3 congestion-control ecn minimum-absolute 3000 maximum-absolute 4000", "(config interface ethernet 1/2) #"}, {"exit", "(config) #"}, {"exit", "#"}} {
							if err := expect(step[0], "", step[1]); err != nil {
								return err
							}
						}
						if phase == "apply" {
							max = 4000
						}
						if err := read(max); err != nil {
							return err
						}
					}
					if b, err := in.ReadByte(); err == nil {
						return fmt.Errorf("unexpected input %q", b)
					}
					return nil
				})
			}()
			switch phase {
			case "limit":
				s, err := d.ReadQoS(ctx)
				if err != nil || s.Interfaces[0].OnyxQoS.KmaxLimitKiB != 12111 {
					t.Fatal(s, err)
				}
			case "check":
				results, err := d.CheckQoS(ctx, []string{"Eth1/2"})
				if err != nil || len(results) != 3 || !strings.Contains(results[2].Output, "3000 KB") {
					t.Fatal(results, err)
				}
			default:
				lines, hash, err := d.SwitchQoS(ctx, targets, digest)
				if phase == "preview" {
					digest = hash
				}
				if phase == "verify-failed" || phase == "stale" {
					if err == nil {
						t.Fatal("expected refusal or failed verification")
					}
				} else if err != nil || len(lines) != 3 || len(hash) != 64 {
					t.Fatal(lines, err)
				}
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPortChangeScope(t *testing.T) {
	on, off, tc := true, false, 3
	p := model.Interface{Name: "Eth1/8", QoS: &model.QoS{Marking: &on, MinKiB: 3000, MaxKiB: 4000, PFC: &on}, OnyxQoS: &model.OnyxQoS{TrafficClass: &tc, Mode: "ecn", PFCAdmin: "On"}}
	targets := map[string]model.QoS{p.Name: {Marking: &on, MinKiB: 3000, MaxKiB: 4000, Probability: 40}}
	lines, err := portChanges([]model.Interface{p}, targets)
	if err != nil || len(lines) > 0 {
		t.Fatal(lines, err)
	}
	targets[p.Name] = model.QoS{Marking: &off}
	lines, err = portChanges([]model.Interface{p}, targets)
	if err != nil || len(lines) != 3 || lines[1] != "no traffic-class 3 congestion-control" {
		t.Fatal(lines, err)
	}
	p.OnyxQoS.Mode = "both"
	if _, err := portChanges([]model.Interface{p}, targets); err == nil {
		t.Fatal("would disable RED")
	}
	p.OnyxQoS.Mode = "ecn"
	targets[p.Name] = model.QoS{Marking: &on, MinKiB: 3000, MaxKiB: 4000, Probability: 40, PFC: &off}
	lines, err = portChanges([]model.Interface{p}, targets)
	if err != nil || len(lines) != 3 || lines[1] != "dcb priority-flow-control mode off" {
		t.Fatal(lines, err)
	}
}
