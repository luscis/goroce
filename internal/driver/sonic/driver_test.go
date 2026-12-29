package sonic

import (
	"context"
	"testing"

	"github.com/luscis/goroce/internal/driver/internal/transport"
)

func TestInventory(t *testing.T) {
	d := New(transport.Shell{Target: "device-01", Run: func(ctx context.Context, h, cmd string) ([]byte, error) {
		if cmd == "hostname" {
			return []byte("rack-Switch01\n"), nil
		}
		if cmd == mmuCommand {
			return []byte("33554432\n"), nil
		}
		if cmd == sonicQoSCommand {
			return []byte(`{"Ethernet0":{"pfc_enable":"3,4"}}
                {"Ethernet0|3":{"wred_profile":"lossless"}}
                {"lossless":{"ecn":"ecn_all","green_min_threshold":"65536","green_max_threshold":"262144","green_drop_probability":"10"}}`), nil
		}

		if cmd != sampleCommand || h != "device-01" {
			t.Fatal(cmd, h)
		}
		return []byte("IFACE  STATE   RX_OK   RX_BPS    TX_OK\nEthernet0  U   1,024   2.00 MB/s   0\n__PFC__\n" +
			"Port Rx  PFC0 PFC1 PFC2 PFC3 PFC4\nEthernet0 0 1 2 13 4\n" +
			"Port Tx  PFC0 PFC1 PFC2 PFC3 PFC4\nEthernet0 0 1 2 3,000 4"), nil
	}})
	s, err := d.Snapshot(context.Background())
	if err != nil || len(s.Interfaces) != 1 || s.Interfaces[0].Name != "Ethernet0" || *s.Interfaces[0].Counters["RX_OK"] != 1024 {
		t.Fatal(s, err)
	}
	if c := s.Interfaces[0].Counters; *c["rx_prio3_pause"] != 13 || *c["tx_prio3_pause"] != 3000 {
		t.Fatal(c)
	}
	q := s.Interfaces[0].QoS
	if s.MMUBytes != 33554432 || s.Hostname != "rack-Switch01" || q == nil || q.PFC == nil || !*q.PFC || q.Marking == nil || !*q.Marking || q.MinKiB != 64 || q.MaxKiB != 256 || q.Probability != 10 {
		t.Fatal(q)
	}
	if _, e := parseSONiC("unknown"); e == nil {
		t.Fatal("accepted unsupported output")
	}
}
