package driver

import (
	"context"
	"strings"
	"testing"
)

func TestDrivers(t *testing.T) {
	for _, a := range []struct{ mode, cmd, body, name string }{
		{"linux-ssh", "goroce probe -count 1", `{"Time":"2026-12-27T12:00:00Z","Ports":[{"Device":"mlx5_0","Port":"1"}]}`, "mlx5_0/1"},
		{"sonic-ssh", "show interfaces counters", "IFACE  STATE   RX_OK   RX_BPS    TX_OK\nEthernet0  U   1,024   2.00 MB/s   0", "Ethernet0"},
	} {
		x, err := Open(a.mode, "device-01")
		if err != nil {
			t.Fatal(err)
		}
		d := x.(device)
		d.ssh = func(ctx context.Context, h, cmd string) ([]byte, error) {
			if a.mode == "sonic-ssh" && cmd == "hostname" {
				return []byte("rack-Switch01\n"), nil
			}
			if a.mode == "sonic-ssh" && cmd == sonicQoSCommand {
				return []byte(`{"Ethernet0":{"pfc_enable":"3,4"}}
                {"Ethernet0|3":{"wred_profile":"lossless"}}
                {"lossless":{"ecn":"ecn_all","green_min_threshold":"65536","green_max_threshold":"262144","green_drop_probability":"10"}}`), nil
			}
			if a.mode == "linux-ssh" && strings.HasPrefix(cmd, "python3 -c ") {
				return []byte(`{"CPUs":16,"CPUBusy":0,"MemTotal":1048576,"MemAvailable":0,"Disks":[{"Mount":"/","Total":4096,"Free":1024}]}`), nil
			}
			if cmd != a.cmd || h != "device-01" {
				t.Fatal(cmd, h)
			}
			return []byte(a.body), nil
		}
		s, e := d.Snapshot(context.Background())
		if e != nil || len(s.Interfaces) != 1 || s.Interfaces[0].Name != a.name || d.Capabilities().PowerControl {
			t.Fatal(s, e)
		}
		if a.mode == "linux-ssh" && (s.Hardware == nil || s.Hardware.CPUs != 16 || *s.Hardware.CPUBusy != 0 || *s.Hardware.MemAvailable != 0 || s.Hardware.Disks[0].Free != 1024) {
			t.Fatal(s.Hardware)
		}
		if a.mode == "sonic-ssh" {
			q := s.Interfaces[0].QoS
			if s.Hostname != "rack-Switch01" || q == nil || q.PFC == nil || !*q.PFC || q.Marking == nil || !*q.Marking || q.MinKiB != 64 || q.MaxKiB != 256 || q.Probability != 10 {
				t.Fatal(q)
			}
		}
		if a.mode == "sonic-ssh" && *s.Interfaces[0].Counters["RX_OK"] != 1024 {
			t.Fatal(s)
		}
	}
	if _, e := Open("linux-ssh", "-bad"); e == nil {
		t.Fatal("accepted invalid host")
	}
	if _, e := parseSONiC("unknown"); e == nil {
		t.Fatal("accepted unsupported output")
	}
}

func TestNXOS(t *testing.T) {
	rows, e := nxInterfaces("Port       Name      Status     Vlan   Duplex  Speed  Type\nEth1/1     core 1    connected  trunk  full    100G   QSFP\n")
	if e != nil || len(rows) != 1 || rows[0].State != "connected" {
		t.Fatal(rows, e)
	}
	neighbors, e := nxNeighbors("Device ID   Local Intf\nlong-device\n  Eth1/3 120 BR Ethernet1/7\nTotal entries displayed: 1")
	if e != nil || neighbors[0].Remote != "long-device" || neighbors[0].Port != "Eth1/7" {
		t.Fatal(neighbors, e)
	}
	if _, e := nxNeighbors("Device ID\nTotal entries displayed: 2"); e == nil {
		t.Fatal("incomplete LLDP accepted")
	}
}
