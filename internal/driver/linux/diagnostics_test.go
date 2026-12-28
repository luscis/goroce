package linux

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver/internal/transport"
)

func TestLinuxDiagnosticCounters(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	root := t.TempDir()
	for _, dir := range []string{"mgmt0/device", "mgmt0/statistics", "roce0/statistics", "roce0/device/infiniband/mlx5_0/ports/1/counters", "roce0/device/infiniband/mlx5_0/ports/1/hw_counters", "lo"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for file, value := range map[string]string{
		"mgmt0/operstate":             "down",
		"mgmt0/statistics/rx_packets": "100",
		"roce0/dev_port":              "0",
		"roce0/statistics/rx_bytes":   "653378",
		"roce0/statistics/tx_packets": "1224",
		"roce0/device/infiniband/mlx5_0/ports/1/hw_counters/np_cnp_sent": "12",
		"roce0/device/infiniband/mlx5_0/ports/1/counters/port_rcv_data":  "12345",
		"roce0/device/infiniband/mlx5_0/ports/1/counters/port_xmit_data": "444",
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	d := device{shell: transport.Shell{Run: func(ctx context.Context, target, cmd string) ([]byte, error) {
		cmd = strings.ReplaceAll(cmd, "/sys/class/net", root)
		cmd = strings.Replace(cmd, "def command(*args):", `def command(*args):
    assert args[0] in ("ethtool", "/usr/sbin/lldpcli")
    if args[0] == "ethtool":
        return "rx_bytes_phy: 3687315694731\ntx_bytes_phy: 1162372564141\nrx_packets_phy: 3462250318\ntx_packets_phy: unavailable\nrx_prio3_bytes: 3673362214810"
    return ""`, 1)
		return exec.CommandContext(ctx, "sh", "-c", cmd).Output()
	}}}
	s, err := d.SampleInterfaces(context.Background())
	if err != nil || len(s.Interfaces) != 2 {
		t.Fatal(s, err)
	}
	mgmt, roce := s.Interfaces[0], s.Interfaces[1]
	for key, want := range map[string]uint64{"rx_bytes": 3687315694731, "tx_bytes": 1162372564141, "rx_packets": 3462250318, "tx_packets": 1224, "rx_prio3_bytes": 3673362214810} {
		if v := roce.Counters[key]; v == nil || *v != want {
			t.Fatalf("unexpected %s counter: %v", key, v)
		}
	}
	if roce.RDMA == nil || roce.RDMA.Counters["rx_rdma_bytes"] == nil || *roce.RDMA.Counters["rx_rdma_bytes"] != 49380 ||
		roce.RDMA.Counters["tx_rdma_bytes"] == nil || *roce.RDMA.Counters["tx_rdma_bytes"] != 1776 {
		t.Fatal("incorrect RDMA data units")
	}
	if mgmt.State != "down" || mgmt.Counters["rx_packets"] == nil || *mgmt.Counters["rx_packets"] != 100 ||
		roce.RDMA == nil || roce.RDMA.Counters["np_cnp_sent"] == nil || *roce.RDMA.Counters["np_cnp_sent"] != 12 {
		t.Fatalf("unexpected interfaces %+v", s.Interfaces)
	}
}
