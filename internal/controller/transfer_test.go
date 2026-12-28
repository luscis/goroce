package controller

import (
	"fmt"
	"testing"
)

func TestTransferBounds(t *testing.T) {
	idx := pathIndex{access: map[endpoint]pathAccess{}}
	var ports []portTraffic
	for i, v := range []int{80, 60, 40, -100, -50, -30} {
		p := fmt.Sprint(i)
		idx.access[endpoint{"leaf", p}] = pathAccess{host: "host-" + p, plane: "A", rail: "0"}
		ports = append(ports, portTraffic{Port: p, Valid: true, Matched: true, RXBytes: uint64(max(v, 0)), TXBytes: uint64(max(-v, 0))})
	}
	m := idx.transfers("leaf", ports)
	if m == nil {
		t.Fatal("balanced counters rejected")
	}
	// All 80 bytes from the busiest input could also go to the other exits.
	for i, maximum := range []uint64{80, 60, 40} {
		if got := m.bounds(fmt.Sprint(i), "3", nil, 100); *got != (byteRange{0, maximum}) {
			t.Fatal(i, got)
		}
	}
	ports[3].TXBytes, ports[4].TXBytes = 130, 20
	m = idx.transfers("leaf", ports)
	if got := m.bounds("0", "3", nil, 130); *got != (byteRange{30, 80}) {
		t.Fatal(got)
	}
	// Fix 50 bytes of upstream traffic on a link with 80 total. With only
	// 30 downstream, their shared portion can be anywhere between 0 and 30.
	ports[0].RXBytes, ports[1].RXBytes, ports[2].RXBytes = 50, 30, 0
	ports[3].TXBytes, ports[4].TXBytes, ports[5].TXBytes = 80, 0, 0
	m = idx.transfers("leaf", ports)
	if got := m.bounds("0", "3", &byteRange{30, 30}, 80); *got != (byteRange{0, 30}) {
		t.Fatal(got)
	}
	if got := m.bounds("0", "3", &byteRange{60, 70}, 80); *got != (byteRange{30, 50}) {
		t.Fatal(got)
	}
	ports[3].Drops = true
	if idx.transfers("leaf", ports) != nil {
		t.Fatal("lossy matrix accepted")
	}
	ports[3].Drops = false
	ports[3].TXBytes--
	if idx.transfers("leaf", ports) != nil {
		t.Fatal("unbalanced matrix accepted")
	}
	ports[3].TXBytes++
	idx.access[endpoint{"leaf", "3"}] = pathAccess{host: "host-0", plane: "A", rail: "0"}
	if idx.transfers("leaf", ports) != nil {
		t.Fatal("infeasible return to same host accepted")
	}
}
