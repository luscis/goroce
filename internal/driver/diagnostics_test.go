package driver

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSampleInterfaces(t *testing.T) {
	for _, mode := range []string{"linux-inventory", "linux-managed", "linux-ssh", "sonic-ssh"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			d := device{mode: mode, ssh: func(ctx context.Context, target, cmd string) ([]byte, error) {
				calls++
				if mode == "sonic-ssh" {
					if cmd != "show interfaces counters" {
						t.Fatalf("unexpected command %q", cmd)
					}
					return []byte("IFACE  STATE  RX_OK  TX_OK\nEthernet0  U  200  100"), nil
				}
				if !strings.HasPrefix(cmd, "python3 -c 'interfaces_only = True") {
					t.Fatal("expected interface collector")
				}
				return []byte(`{"Interfaces":[{"Name":"eth0","Counters":{"rx_bytes":1}}]}`), nil
			}}
			s, err := SampleInterfaces(context.Background(), d)
			if err != nil || calls != 1 || len(s.Interfaces) != 1 || len(s.Interfaces[0].Counters) == 0 {
				t.Fatalf("sample: %+v, %v, calls %d", s, err, calls)
			}
		})
	}
}

func TestLinuxDiagnosticCounters(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	root := t.TempDir()
	for _, dir := range []string{"mgmt0/device", "mgmt0/statistics", "roce0/device/infiniband/mlx5_0/ports/1/hw_counters", "lo"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for file, value := range map[string]string{
		"mgmt0/operstate":             "down",
		"mgmt0/statistics/rx_packets": "100",
		"roce0/dev_port":              "0",
		"roce0/device/infiniband/mlx5_0/ports/1/hw_counters/np_cnp_sent": "12",
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	d := device{mode: "linux-inventory", ssh: func(ctx context.Context, target, cmd string) ([]byte, error) {
		cmd = strings.ReplaceAll(cmd, "/sys/class/net", root)
		cmd = strings.Replace(cmd, "def command(*args):", `def command(*args):
    assert args[0] in ("ethtool", "/usr/sbin/lldpcli")
    return ""`, 1)
		return exec.CommandContext(ctx, "sh", "-c", cmd).Output()
	}}
	s, err := SampleInterfaces(context.Background(), d)
	if err != nil || len(s.Interfaces) != 2 {
		t.Fatal(s, err)
	}
	mgmt, roce := s.Interfaces[0], s.Interfaces[1]
	if mgmt.State != "down" || mgmt.Counters["rx_packets"] == nil || *mgmt.Counters["rx_packets"] != 100 ||
		roce.RDMA == nil || roce.RDMA.Counters["np_cnp_sent"] == nil || *roce.RDMA.Counters["np_cnp_sent"] != 12 {
		t.Fatalf("unexpected interfaces %+v", s.Interfaces)
	}
}
