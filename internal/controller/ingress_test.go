package controller

import (
	"fmt"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

func TestIngressOptions(t *testing.T) {
	plan := topologyExample(t, "lab-32x16")
	sw := map[string]fabric.Switch{}
	for _, s := range plan.Switches {
		sw[s.Name] = s
	}
	idx := newPathIndex(plan, sw)
	// The first input is much busier than the second but is active only
	// when another output also transmits. The third never overlaps.
	port := func(n int, rx, tx [3]uint64) metric {
		x := metric{IsSwitch: true, Name: "leaf-a0", Valid: true, Expected: "peer remote",
			reading: reading{Port: fmt.Sprintf("Eth1/%d", n), Peer: "peer", Remote: "remote",
				Counters: map[string]uint64{}}}
		for i := 0; i <= 3; i++ {
			x.Time = time.Unix(int64(i), 0)
			if i > 0 {
				x.Counters["rx_bytes"] += rx[i-1]
				x.Counters["tx_bytes"] += tx[i-1]
			}
			x.trackTraffic()
		}
		return x
	}
	zero := [3]uint64{}
	ports := []metric{
		port(33, zero, [3]uint64{50, 0, 20}),
		port(1, [3]uint64{100, 0, 0}, zero),
		port(2, [3]uint64{0, 0, 20}, zero),
		port(3, [3]uint64{0, 200, 0}, zero),
		port(34, [3]uint64{100, 100, 100}, [3]uint64{50, 200, 0}),
	}
	freeze := func() *congestionSnapshot {
		s := ports[0].freeze()
		s.Ranking = []contribution{{Path: "unrelated", Bytes: 70}}
		idx.trace(s, map[string][]metric{"leaf-a0": ports}, "leaf-a0", 0)
		return s
	}
	s := freeze()
	if len(s.Ports) != 5 || s.Ports[4].TXBytes != 250 || s.CandidateCount != 2 || len(s.Options) != 2 {
		t.Fatalf("unexpected snapshot %+v", s)
	}
	if a, b := s.Options[0], s.Options[1]; a.Port != "Eth1/2" || a.Uncontested != 1 || a.Overlap != 1 ||
		b.Port != "Eth1/1" || b.OtherExits != 1 || b.OtherTXBytes != 250 || b.Uncontested != 0 {
		t.Fatalf("ignored competing exits or time overlap: %+v", s.Options)
	}

	ports[4].history = ports[4].history[1:]
	ports[1].history[2].matched = false
	missing := freeze()
	if missing.Ports[4].Valid || !missing.Ports[1].Valid || missing.Ports[1].Matched ||
		len(missing.Options) != 1 || !missing.Options[0].Incomplete || missing.Options[0].Uncontested != 0 {
		t.Fatalf("used partial counters or unverified cabling: %+v", missing)
	}
	if !s.Ports[4].Valid || !s.Ports[1].Matched {
		t.Fatal("later sampling changed a frozen snapshot")
	}
	ports[0].IsSwitch = false
	if s := freeze(); len(s.Ports) != len(ports) || len(s.Options) != 0 {
		t.Fatal("inferred forwarding between host NICs")
	}
	ports[0].IsSwitch = true
	ports[0].history[0].matched = false
	if len(freeze().Options) != 0 {
		t.Fatal("unverified alert port attributed")
	}
}

func TestIngressWindowAndAllCandidates(t *testing.T) {
	plan := topologyExample(t, "lab-32x16")
	sw := map[string]fabric.Switch{}
	for _, s := range plan.Switches {
		sw[s.Name] = s
	}
	idx := newPathIndex(plan, sw)
	var ports []metric
	for _, n := range []int{33, 8, 7, 6, 5, 4} {
		x := metric{IsSwitch: true, Name: "leaf-a0", Time: time.Unix(4, 0),
			reading: reading{Port: fmt.Sprintf("Eth1/%d", n)}}
		for i := 0; i <= 4; i++ {
			if n == 33 && i == 0 {
				continue
			}
			x.history = append(x.history, trafficSample{at: time.Unix(int64(i), 0),
				rx: uint64(100 + i*10), tx: uint64(i * 50), matched: true})
		}
		ports = append(ports, x)
	}
	s := ports[0].freeze()
	idx.trace(s, map[string][]metric{"leaf-a0": ports}, "leaf-a0", 0)
	if s.Seconds != 3 || s.Ports[1].RXBytes != 30 || s.CandidateCount != 5 ||
		len(s.Options) != 5 || s.Options[0].Port != "Eth1/4" || s.Options[2].Port != "Eth1/6" {
		t.Fatalf("different windows or unstable order: %+v", s)
	}
	if idx.mayForward("leaf-a0", "Eth1/4", "Eth1/9") || idx.mayForward("leaf-a0", "Eth1/33", "Eth1/34") ||
		idx.mayForward("spine-a0", "Eth1/1", "Eth1/2") || !idx.mayForward("spine-a0", "Eth1/1", "Eth1/3") {
		t.Fatal("incorrect access, parallel or spine transit")
	}
}
