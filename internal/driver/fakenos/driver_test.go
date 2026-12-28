package fakenos

import "testing"

func TestFakeNOS(t *testing.T) {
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
