package driver

import (
	"context"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/linux"
	"github.com/luscis/goroce/internal/driver/sonic"
)

func TestSampleInterfaces(t *testing.T) {
	for _, mode := range []string{"linux-ssh", "sonic-ssh"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			shell := transport.Shell{Run: func(ctx context.Context, target, cmd string) ([]byte, error) {
				calls++
				if mode == "sonic-ssh" {
					if !strings.Contains(cmd, "show interfaces counters") || !strings.Contains(cmd, "show pfc counters") {
						t.Fatalf("unexpected command %q", cmd)
					}
					return []byte("IFACE  STATE  RX_OK  TX_OK\nEthernet0  U  200  100"), nil
				}
				if !strings.HasPrefix(cmd, "python3 -c 'interfaces_only = True") {
					t.Fatal("expected interface collector")
				}
				return []byte(`{"Interfaces":[{"Name":"eth0","Counters":{"rx_bytes":1}}]}`), nil
			}}
			d := linux.New(shell)
			if mode == "sonic-ssh" {
				d = sonic.New(shell)
			}
			s, err := SampleInterfaces(context.Background(), d)
			if err != nil || calls != 1 || len(s.Interfaces) != 1 || len(s.Interfaces[0].Counters) == 0 {
				t.Fatalf("sample: %+v, %v, calls %d", s, err, calls)
			}
		})
	}
}
