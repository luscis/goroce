package main

import (
	"cmp"
	"math"
	"slices"
	"time"
)

const lookback = 5 * time.Second

// Keep one sample before the left boundary to prorate an interval that
// straddles it. Invalid deltas start a new baseline, never a zero-rate slot.
type trafficSample struct {
	at     time.Time
	rx, tx uint64
	paths  map[string]uint64
}

type trafficBucket struct {
	Seconds, RX, TX float64 // duration and average Gbit/s
}

type pathNIC struct {
	Netdev, Card, LeafPort, Bond string
}

type contribution struct {
	SourceNIC, DestinationNIC *pathNIC `json:",omitempty"`
	Path                      string
	Bytes                     uint64
}

type congestionSnapshot struct {
	LinkGbps, RXGbps, TXGbps float64
	LegacySpeed              bool   `json:",omitempty"`
	NICSource                string `json:",omitempty"`
	At                       time.Time
	Seconds                  float64
	RXBytes, TXBytes         uint64
	Queue, Depth, P99        int
	ECN                      float64
	Peer, Remote             string
	Buckets                  []trafficBucket
	Ranking                  []contribution
}

func (x *metric) trackTraffic() {
	if !x.Valid {
		x.history = nil
	}
	x.history = append(x.history, trafficSample{x.Time, x.Counters["rx_bytes"], x.Counters["tx_bytes"], x.PathTX})
	for len(x.history) > 1 && x.Time.Sub(x.history[1].at) >= lookback {
		x.history = x.history[1:]
	}
}

func (x metric) freeze() *congestionSnapshot {
	s := &congestionSnapshot{
		At: x.Time, Queue: x.Queue, Depth: x.Depth, P99: x.P99, ECN: x.ECN, Peer: x.Peer, Remote: x.Remote,
		LinkGbps: x.LinkGbps, RXGbps: x.RX, TXGbps: x.TX,
	}
	s.Seconds = min(lookback, x.Time.Sub(x.history[0].at)).Seconds()
	s.Buckets = make([]trafficBucket, int(math.Ceil(s.Seconds)))
	var rx, tx float64
	totals := map[string]float64{}
	invalid := map[string]bool{}
	for i, b := range x.history[1:] {
		a := x.history[i]
		dt := b.at.Sub(a.at).Seconds()
		lo, hi := x.Time.Sub(b.at).Seconds(), min(s.Seconds, x.Time.Sub(a.at).Seconds())
		fraction := (hi - lo) / dt
		dr, dtX := float64(b.rx-a.rx), float64(b.tx-a.tx)
		rx += dr * fraction
		tx += dtX * fraction
		for j := range s.Buckets {
			overlap := min(hi, float64(j+1)) - max(lo, float64(j))
			if overlap <= 0 {
				continue
			}
			bucket := &s.Buckets[len(s.Buckets)-1-j]
			bucket.Seconds += overlap
			bucket.RX += dr * overlap / dt
			bucket.TX += dtX * overlap / dt
		}
		for path, end := range b.paths {
			start, ok := a.paths[path]
			if !ok || end < start {
				invalid[path] = true
				continue
			}
			totals[path] += float64(end-start) * fraction
		}
		for path := range a.paths {
			if _, ok := b.paths[path]; !ok {
				invalid[path] = true
			}
		}
	}
	s.RXBytes, s.TXBytes = uint64(math.Round(rx)), uint64(math.Round(tx))
	for i := range s.Buckets {
		b := &s.Buckets[i]
		b.RX *= 8e-9 / b.Seconds
		b.TX *= 8e-9 / b.Seconds
	}
	var covered uint64
	for path, total := range totals {
		if invalid[path] || total < 0.5 {
			continue
		}
		n := uint64(math.Round(total))
		covered += n
		s.Ranking = append(s.Ranking, contribution{Path: path, Bytes: n})
	}
	// Never assign unexplained bytes to paths inferred only from topology.
	if covered > s.TXBytes+uint64(len(s.Ranking)) {
		s.Ranking = nil
	}
	slices.SortFunc(s.Ranking, func(a, b contribution) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Path, b.Path))
	})
	return s
}
