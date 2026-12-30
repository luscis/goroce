package controller

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

// Eight 80 Gbit/s inputs and eight burst sources feed eight 100G exits.
// Each exit gets one new mark per affected interval, even with zero depth.
// Replay only the margins and peer counters, without revealing the pairing.
func TestCongestionBurst16x8(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		period, offset, duration time.Duration
		level                    int
		wantRise                 float64
	}{
		{"one-second", time.Second, 0, time.Second, 1, 20},
		{"two-second-poll", 2 * time.Second, 0, time.Second, 1, 10},
		{"across-boundary", 2 * time.Second, 1500 * time.Millisecond, time.Second, 2, 5},
		{"sustained", time.Second, 0, 4 * time.Second, 3, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			if _, err := db.Exec(eventSchema); err != nil {
				t.Fatal(err)
			}
			m := newMonitor(db)
			p := scaleFabric{2, 16, 1}.plan()
			p.Uplinks = slices.DeleteFunc(p.Uplinks, func(u fabric.Uplink) bool { return u.LeafPort > 24 })
			m.configure(p)
			const leaf = "leaf-A00"
			ports := m.latest[leaf]
			if len(ports) != 24 {
				t.Fatal(len(ports))
			}
			for _, rows := range m.latest {
				for i := range rows {
					x := &rows[i]
					x.Physical = &portObservation{}
					x.Peer, x.Remote, _ = strings.Cut(x.Expected, " ")
				}
			}
			trigger := time.Unix(100, 0).UTC()
			ids := map[int64]string{}
			// Cycle 0 ends at the trigger. Start with a baseline and two
			// steady intervals. Continue through three clear intervals.
			last := int((tc.offset + tc.duration - 1) / tc.period)
			for k := -3; k <= last+3; k++ {
				at := trigger.Add(time.Duration(k) * tc.period)
				end := time.Duration(k+1) * tc.period
				overlap := max(0, min(end, tc.offset+tc.duration)-max(end-tc.period, tc.offset))
				steady, burst := 80*uint64(tc.period)/8, 20*uint64(overlap)/8
				var marks uint64
				if overlap > 0 {
					marks = 1
				}
				read := func(old metric, rx, tx, added uint64) metric {
					c := map[string]uint64{
						"rx_bytes":     old.Counters["rx_bytes"] + rx,
						"tx_bytes":     old.Counters["tx_bytes"] + tx,
						"tx_packets":   old.Counters["tx_packets"] + tx/1000,
						"tx_ecn_marks": old.Counters["tx_ecn_marks"] + added,
						"queue_depth":  0, "queue_drops": 0,
					}
					nic := portSample(at, c).Interfaces[0]
					nic.LinkGbps, nic.Name = 100, old.Port
					return observePort(old, nic, at, tc.period)
				}
				prev := m.latest[leaf]
				next := make([]metric, len(prev))
				for i, x := range prev {
					if i >= 16 {
						next[i] = read(x, 0, steady+burst, marks)
						continue
					}
					v := steady
					if i >= 8 {
						v = burst
					}
					next[i] = read(x, v, 0, 0)
					h := m.latest[x.Peer]
					h[0] = read(h[0], 0, v, 0)
				}
				m.publish(leaf, prev, next, at)
				for _, x := range next[16:] {
					if k < 0 || k == last+3 {
						if x.Congested || x.CongestionLevel != 0 || x.Snapshot != nil {
							t.Fatal("unexpected open alert", k, x.Port)
						}
						continue
					}
					s := x.Snapshot
					if !x.Congested || x.CongestionLevel != min(k+1, tc.level) || x.EventID == 0 || s == nil || !s.At.Equal(trigger) || s.PostPending != (k < 2) {
						t.Fatalf("cycle %d port %s level %d event %d", k, x.Port, x.CongestionLevel, x.EventID)
					}
					ids[x.EventID] = x.Port
					if len(s.OtherMarkedExits) != 7 || slices.Contains(s.OtherMarkedExits, x.Port) || len(s.Options) != 16 || s.TXGbps != 80+tc.wantRise {
						t.Fatal("unexpected concurrent snapshot", x.Port, len(s.OtherMarkedExits), len(s.Options), s.TXGbps)
					}
					for j, o := range s.Options {
						isBurst := slices.ContainsFunc(ports[8:16], func(p metric) bool { return p.Port == o.Port })
						if isBurst != (j < 8) || isBurst != (o.TriggerRise != nil) {
							t.Fatal("burst ranking", k, j, o.Port, o.TriggerRise)
						}
						if isBurst && *o.TriggerRise != (trafficChange{tc.wantRise, tc.wantRise}) {
							t.Fatal("unexpected change", o.TriggerRise)
						}
						if o.OtherExits != 7 || o.Range == nil || o.Range.Min != 0 || o.Range.Max != findPort(s.Ports, o.Port).RXBytes {
							t.Fatal("ambiguous contribution", k, j, o.Range)
						}
					}
				}
			}
			if len(ids) != 8 {
				t.Fatal("expected one event per exit", ids)
			}
			for id, port := range ids {
				e, err := m.readEvent(db.QueryRow(eventQuery+" WHERE e.id=?", id))
				if err != nil || e.Port != port || e.CongestionLevel != tc.level || e.CongestionState != "recovered" || e.Snapshot == nil || e.Snapshot.PostPending || !e.Snapshot.At.Equal(trigger) || len(e.Snapshot.Options) != 16 {
					t.Fatal("incorrect archive", id, port, err)
				}
			}
			t.Logf("%d exits, trigger TX %.0f Gbit/s, peak L%d, 8 burst sources ranked before 8 steady inputs", len(ids), 80+tc.wantRise, tc.level)
		})
	}
}

func TestTriggerRiseUsesPriorTime(t *testing.T) {
	// The first interval has the highest TX. Weighting 100 and 60 by
	// their durations yields 70, so the 80 Gbit/s trigger still rose.
	out := []trafficBucket{{Seconds: 1, TX: 100}, {Seconds: 3, TX: 60}, {Seconds: 2, TX: 80}}
	in := []trafficBucket{{Seconds: 1, RX: 20}, {Seconds: 3, RX: 0}, {Seconds: 2, RX: 20}}
	if got := triggerRise(in, out, 3); got == nil || *got != (trafficChange{RX: 15, TX: 10}) {
		t.Fatal("lost trigger rise after earlier peak", got)
	}
	if triggerRise(in[2:], out[2:], 1) != nil {
		t.Fatal("assumed a zero baseline on startup")
	}
	in[2].RX = 5
	if triggerRise(in, out, 3) != nil {
		t.Fatal("steady input counted as a burst")
	}
}
