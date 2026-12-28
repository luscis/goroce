package controller

import (
	"math"
	"slices"
	"testing"
	"time"
)

func TestCongestionSnapshot(t *testing.T) {
	// The earliest 0.5 s is outside the five-second window. The newest
	// 1.5 s crosses the boundary between the final two display buckets.
	x := metric{Time: time.Unix(10, 0), ECN: 25, reading: reading{Queue: 3, Depth: 96, P99: 85}}
	add := func(age time.Duration, rx, tx, a, b, c uint64) {
		x.history = append(x.history, trafficSample{at: x.Time.Add(-age), rx: rx, tx: tx, paths: map[string]uint64{"A": a, "B": b, "C": c}})
	}
	add(5500*time.Millisecond, 0, 0, 0, 0, 0)
	add(4500*time.Millisecond, 100, 200, 100, 50, 50)
	add(3500*time.Millisecond, 200, 400, 200, 100, 100)
	add(2500*time.Millisecond, 300, 600, 300, 150, 150)
	add(1500*time.Millisecond, 400, 800, 400, 200, 200)
	add(0, 550, 1400, 400, 650, 350)
	s := x.freeze()
	if s.RXBytes != 500 || s.TXBytes != 1300 || len(s.Buckets) != 5 || s.Seconds != 5 ||
		!slices.Equal(s.Ranking, []contribution{{Path: "B", Bytes: 625}, {Path: "A", Bytes: 350}, {Path: "C", Bytes: 325}}) {
		t.Fatalf("unexpected five second window %+v", s)
	}
	for i, n := range []float64{200, 200, 200, 300, 400} {
		if math.Abs(s.Buckets[i].TX*1e9/8-n) > 1e-6 {
			t.Fatalf("bucket %d: %+v", i, s.Buckets[i])
		}
	}
	delete(x.history[3].paths, "A")
	x.history[4].paths["B"] = 0
	if got := x.freeze().Ranking; !slices.Equal(got, []contribution{{Path: "C", Bytes: 325}}) {
		t.Fatalf("missing or reset path counted: %+v", got)
	}
	x.Valid = false
	x.trackTraffic()
	if len(x.history) != 1 {
		t.Fatal("retained invalid interval")
	}
}
