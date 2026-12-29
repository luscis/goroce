package controller

import (
	"fmt"
	"math"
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

// The final marked interval can be quiet after upstream rate control.
// Include an unrelated burst on either side of the permitted evidence.
func TestThrottleBeforeAlert(t *testing.T) {
	plan := topologyExample(t, "lab-32x16")
	sw := map[string]fabric.Switch{}
	for _, s := range plan.Switches {
		sw[s.Name] = s
	}
	idx := newPathIndex(plan, sw)
	for _, tc := range []struct {
		name           string
		output, source [5]uint64
		peak, phases   int
	}{
		{"already-slow", [5]uint64{20, 90, 10, 5, 5}, [5]uint64{10, 70, 4, 2, 2}, 2, 2},
		{"rebound", [5]uint64{85, 30, 8, 90, 95}, [5]uint64{75, 20, 5, 80, 90}, 3, 1},
		{"stopped-at-alert", [5]uint64{20, 90, 0, 0, 0}, [5]uint64{10, 70, 0, 0, 0}, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := make([]metric, 4)
			for i, port := range []string{"Eth1/33", "Eth1/1", "Eth1/2", "Eth1/3"} {
				rows[i] = metric{IsSwitch: true, Name: "leaf-a0", Valid: true, Expected: "peer remote", Physical: &portObservation{Bytes: true, MarkSource: "tx_ecn_marks"}, reading: reading{Port: port, Peer: "peer", Remote: "remote", Counters: map[string]uint64{}}}
			}
			// A late second post-alert read must not be clipped at +4 s.
			// The adjacent, out-of-window intervals contain unrelated bursts.
			millis := [...]int64{2000, 2000, 2000, 2100, 1600, 2350, 2300, 1800, 2000}
			now := time.Unix(100, 0)
			push := func(cycle int) {
				ms := millis[cycle+5]
				now = now.Add(time.Duration(ms) * time.Millisecond)
				for i := range rows {
					x := &rows[i]
					x.period, x.Time = 2*time.Second, now
					if cycle >= -2 && cycle <= 2 {
						k := cycle + 2
						rate := []uint64{tc.output[k], tc.source[k], 0, 40}[i]
						if i == 2 && cycle > 0 {
							rate = 100
						}
						key := "rx_bytes"
						if i == 0 {
							key = "tx_bytes"
						}
						x.Counters[key] += rate * 125000 * uint64(ms)
					} else if i == 2 {
						x.Counters["rx_bytes"] += 100 * 125000 * uint64(ms)
					}
					x.trackTraffic()
				}
			}
			for cycle := -5; cycle <= 0; cycle++ {
				push(cycle)
			}
			trace := func(s *congestionSnapshot) {
				idx.trace(s, map[string][]metric{"leaf-a0": rows}, "leaf-a0", 0)
				if len(s.Options) == 0 || s.Options[0].Port != "Eth1/1" {
					t.Fatalf("wrong order: %+v", s.Options)
				}
				for _, o := range s.Options {
					if o.Port == "Eth1/2" {
						t.Fatal("outside or post-only traffic selected")
					}
				}
				o := s.Options[0]
				n, _ := o.agreement()
				if o.PeakBefore != tc.peak || o.AtTrigger == nil || o.AtTrigger.RX >= 0 || o.AtTrigger.TX >= 0 || n != tc.phases {
					t.Fatalf("missed throttling: %+v", o)
				}
				t.Logf("exit %v, input %v Gbps, first %s, peak %d cycles before trigger, aligned phases %d", tc.output, tc.source, o.Port, o.PeakBefore, n)
			}
			prelim := rows[0].freeze()
			trace(prelim)
			if tc.name == "stopped-at-alert" {
				// A real drop to zero is useful unless fresh marks conflict
				// with a stationary byte counter in that same sample.
				delta := uint64(308)
				rows[0].Physical.TXMarks = &markStats{Delta: &delta}
				s := rows[0].freeze()
				idx.trace(s, map[string][]metric{"leaf-a0": rows}, "leaf-a0", 0)
				if len(s.Options) == 0 || s.Options[0].AtTrigger != nil || s.Options[0].Before == nil {
					t.Fatalf("conflicting counters scored as a fall: %+v", s.Options)
				}
				rows[0].Physical.TXMarks = nil
			}
			rows[0].Snapshot = prelim
			push(1)
			if rows[0].completeTrend() != nil {
				t.Fatal("closed after one follow-up cycle")
			}
			push(2)
			push(3)
			final := rows[0].completeTrend()
			trace(final)
			for i, b := range final.Buckets {
				if b.Seconds != float64(millis[i+3])/1000 || math.Abs(b.TX-float64(tc.output[i])) > 1e-6 {
					t.Fatalf("misaligned cycle %d: %+v", i, b)
				}
			}
			if final.Seconds != 10.15 || final.AnalysisSeconds != 10.15 || final.Ports[2].RXBytes != 410*125000000 || prelim.Seconds != 6.05 || final.AnalysisAt.Sub(final.At) != 4100*time.Millisecond {
				t.Fatal("window escaped the three pre-alert and two post-alert cycles")
			}
		})
	}
}
