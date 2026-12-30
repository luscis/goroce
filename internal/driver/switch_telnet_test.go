package driver

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// Each transcript starts with a real Telnet login. Hardware drivers must
// reject an unknown model before proceeding to any configuration commands.
func TestTelnetSwitchSessions(t *testing.T) {
	t.Setenv("GOROCE_FAKENOS_LAB", "")
	for _, tc := range []struct {
		mode, prompt string
		commands     []string
	}{
		{NetworkOSE550, "leaf#", []string{"terminal length 0", "show version"}},
		{H3CComware, "<leaf>", []string{"screen-length disable", "display version"}},
		{HuaweiS5720S, "<leaf>", []string{"display version"}},
		{MaipuNSS5820, "leaf#", []string{"show version"}},
		{Cisco93180, "leaf#", []string{"terminal length 0", "show version | json"}},
		{NvidiaSN2010, "leaf>", []string{"enable", "no cli session paging enable", "show inventory"}},
		{"fakenos", "leaf#", []string{"show interface status", "show lldp neighbors"}},
		{"sonic-ssh", "reader@leaf:~$ ", []string{"show interfaces counters", "show interfaces counters"}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			d, err := WithTelnet(tc.mode, ln.Addr().String(), "reader", "example")
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				c, err := ln.Accept()
				if err != nil {
					done <- err
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(3 * time.Second))
				r := bufio.NewReader(c)
				prompt := tc.prompt
				io.WriteString(c, "leaf login: ")
				for _, want := range append([]string{"reader", "example"}, tc.commands...) {
					line, err := r.ReadString('\n')
					if err != nil || !strings.HasSuffix(line, "\r\n") || (line != want+"\r\n" && !(tc.mode == "sonic-ssh" && want == "show interfaces counters" && strings.Contains(line, want))) {
						done <- fmt.Errorf("unexpected command or line ending: %v", err)
						return
					}
					switch want {
					case "reader":
						io.WriteString(c, "reader\r\nPassword: ")
						continue
					case "example":
						io.WriteString(c, "\r\n"+prompt)
						continue
					case "enable":
						prompt = "leaf#"
					}
					io.WriteString(c, line)
					switch want {
					case "show interface status":
						io.WriteString(c, "Port       Name      Status     Vlan   Duplex  Speed  Type\r\nEth1/1     core 1    connected  trunk  full    100G   QSFP\r\n")
					case "show lldp neighbors":
						io.WriteString(c, "Device ID   Local Intf\r\nTotal entries displayed: 0\r\n")
					case "show interfaces counters":
						io.WriteString(c, "\r\n__GOROCE_BEGIN__\r\nIFACE  STATE  RX_OK\r\nEthernet0  U  123\r\n\r\n__GOROCE_END__0\r\n")
					}
					io.WriteString(c, prompt)
				}
				done <- nil
			}()
			if tc.mode == "sonic-ssh" {
				read, err := OpenInterfaceSampler(ctx, d)
				if err != nil {
					t.Fatal(err)
				}
				for range 2 {
					snap, err := read()
					if err != nil || len(snap.Interfaces) != 1 || *snap.Interfaces[0].Counters["RX_OK"] != 123 {
						t.Fatal(snap, err)
					}
				}
			} else {
				snap, err := SampleInterfaces(ctx, d)
				if tc.mode == "fakenos" {
					if err != nil || len(snap.Interfaces) != 1 {
						t.Fatal(snap, err)
					}
				} else {
					var mismatch UnsupportedModel
					if !errors.As(err, &mismatch) {
						t.Errorf("expected model check, got %v", err)
					}
				}
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
