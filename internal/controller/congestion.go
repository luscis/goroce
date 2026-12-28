package controller

import (
	"cmp"
	"math"
	"slices"
	"time"
)

const physicalBucket = 2 * time.Second

func (x metric) lookback() time.Duration {
	if x.Physical != nil {
		return 4 * physicalBucket
	}
	return 5 * time.Second
}

// Keep one sample before the left boundary to prorate an interval that
// straddles it. Invalid deltas start a new baseline, never a zero-rate slot.
type trafficSample struct {
	at      time.Time
	rx, tx  uint64
	paths   map[string]uint64
	matched bool
	drops   uint64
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
	Observation              *portObservation `json:",omitempty"`
	LinkGbps, RXGbps, TXGbps float64
	LegacySpeed              bool   `json:",omitempty"`
	NICSource                string `json:",omitempty"`
	At                       time.Time
	Seconds                  float64
	RXBytes, TXBytes         uint64
	Queue, Depth, P99        int
	ECN                      float64
	Peer, Remote             string
	BucketSeconds            float64
	PostPending              bool `json:",omitempty"`
	Buckets                  []trafficBucket
	Ranking                  []contribution
	AnalysisAt               time.Time                `json:",omitempty"`
	AnalysisSeconds          float64                  `json:",omitempty"`
	Devices                  map[string][]portTraffic `json:",omitempty"`
	Ports                    []portTraffic            `json:",omitempty"`
	Options                  []ingressOption          `json:",omitempty"`
	CandidateCount           int                      `json:",omitempty"`
}

func (x *metric) trackTraffic() {
	if !x.Valid && !x.bytesValid {
		x.history = nil
	}
	x.history = append(x.history, trafficSample{
		at: x.Time, rx: x.Counters["rx_bytes"], tx: x.Counters["tx_bytes"], paths: x.PathTX,
		drops: x.Counters["queue_drops"], matched: x.Peer != "" && x.Remote != "" && x.Peer+" "+x.Remote == x.Expected,
	})
	for len(x.history) > 1 && x.Time.Sub(x.history[1].at) >= x.lookback()+2*time.Second {
		x.history = x.history[1:]
	}
}

func (x metric) freeze() *congestionSnapshot {
	width := time.Second
	if x.Physical != nil {
		width = physicalBucket
	}
	s := x.window(x.Time, min(x.lookback(), x.Time.Sub(x.history[0].at)).Seconds(), width.Seconds(), true)
	if x.Physical != nil && x.Physical.Bytes {
		s.PostPending = true
		s.Buckets = append(s.Buckets, trafficBucket{})
	}
	return s
}

// Complete the final interval once, without modifying an already published
// snapshot. A gap leaves the initial pre-alert analysis intact.
func (x metric) completeTrend() *congestionSnapshot {
	s := *x.Snapshot
	end := s.At.Add(physicalBucket)
	covered := len(x.history) > 1 && !x.history[0].at.After(s.At)
	if covered && x.Time.Before(end) {
		return nil
	}
	s.PostPending = false
	if covered {
		post := x.window(end, s.BucketSeconds, s.BucketSeconds, false)
		s.Buckets = slices.Clone(s.Buckets)
		s.Buckets[len(s.Buckets)-1] = post.Buckets[0]
		s.Seconds += post.Seconds
		s.RXBytes += post.RXBytes
		s.TXBytes += post.TXBytes
	}
	return &s
}

func (x metric) window(end time.Time, seconds, width float64, snapshot bool) *congestionSnapshot {
	s := &congestionSnapshot{
		Observation: x.Physical, At: end, Queue: x.Queue, Depth: x.Depth, P99: x.P99, ECN: x.ECN, Peer: x.Peer, Remote: x.Remote,
		LinkGbps: x.LinkGbps, RXGbps: x.RX, TXGbps: x.TX,
	}
	s.Seconds, s.BucketSeconds = seconds, width
	// Use the alert port's grid for every peer, even across different
	// polling cadences. An empty leading bucket means no coverage.
	count := int(math.Ceil(seconds / width))
	if snapshot && x.Physical != nil && x.Physical.Bytes {
		count = 4
	}
	s.Buckets = make([]trafficBucket, count)
	var rx, tx float64
	totals := map[string]float64{}
	invalid := map[string]bool{}
	for i, b := range x.history[1:] {
		a := x.history[i]
		dt := b.at.Sub(a.at).Seconds()
		lo, hi := max(0, end.Sub(b.at).Seconds()), min(s.Seconds, end.Sub(a.at).Seconds())
		if lo >= hi {
			continue
		}
		fraction := (hi - lo) / dt
		dr, dtX := float64(b.rx-a.rx), float64(b.tx-a.tx)
		rx += dr * fraction
		tx += dtX * fraction
		for j := range s.Buckets {
			overlap := min(hi, float64(j+1)*width) - max(lo, float64(j)*width)
			if overlap <= 0 {
				continue
			}
			bucket := &s.Buckets[len(s.Buckets)-1-j]
			bucket.Seconds += overlap
			bucket.RX += dr * overlap / dt
			bucket.TX += dtX * overlap / dt
		}
		if !snapshot {
			continue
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
		if b.Seconds == 0 {
			continue
		}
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
