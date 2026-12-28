package controller

import (
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/node"
	"github.com/luscis/goroce/internal/probe"
)

func TestJoinWaitForNeighbors(t *testing.T) {
	port := &probe.Port{LinkLayer: "Ethernet"}
	s := driver.Snapshot{LLDP: "lldpcli", Interfaces: []driver.Interface{
		{Name: "up0", State: "up", RDMA: port},
		{Name: "up1", State: "up", RDMA: port},
		{Name: "down0", State: "down", RDMA: port},
		{Name: "mgmt", State: "up"},
	}, Neighbors: []driver.Neighbor{{Local: "up0"}}}
	if !waitingForLLDP(s) {
		t.Fatal("missing peer on an active RoCE port")
	}
	s.LLDP = "unavailable"
	if waitingForLLDP(s) {
		t.Fatal("unavailable LLDP should not schedule a retry")
	}
	s.LLDP = "lldpcli"
	s.Neighbors = append(s.Neighbors, driver.Neighbor{Local: "up1"})
	if waitingForLLDP(s) {
		t.Fatal("unexpected retry on complete scan")
	}
	s.Interfaces[0].Bond = "bond0"
	s.Interfaces = append(s.Interfaces, driver.Interface{Name: "backup", State: "up", Bond: "bond0"})
	if !waitingForLLDP(s) {
		t.Fatal("missing neighbor on the other bond member")
	}
	if err := node.NotifyJoinScan(t.TempDir()); err != nil {
		t.Fatal("local-only check must work without registration", err)
	}
}
