package controller

import (
	"cmp"
	"math"
	"slices"
	"time"
)

const (
	preSlots  = 3
	postSlots = 2
)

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
	rateCheck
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
	BucketSeconds            float64     // nominal polling period
	ByCycle                  bool        `json:",omitempty"`
	bounds                   []time.Time // actual alert-port read times, immutable after publication
	TriggerIndex             int         `json:",omitempty"`
	PostPending              bool        `json:",omitempty"`
	Buckets                  []trafficBucket
	Ranking                  []contribution
	AnalysisAt               time.Time                `json:",omitempty"`
	AnalysisSeconds          float64                  `json:",omitempty"`
	Devices                  map[string][]portTraffic `json:",omitempty"`
	Ports                    []portTraffic            `json:",omitempty"`
	Options                  []ingressOption          `json:",omitempty"`
	TraceLimited             bool                     `json:",omitempty"`
	OtherMarkedExits         []string                 `json:",omitempty"`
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
	// Retain extra samples for offset peer clocks. Only the five alert
	// intervals below can contribute traffic to a trace.
	if len(x.history) > 2*(preSlots+postSlots)+1 {
		x.history = x.history[1:]
	}
}

func (x metric) freeze() *congestionSnapshot {
	// Preserve exactly three reads' worth of deltas even if a poll drifts.
	// Repeat the first boundary to leave missing leading intervals empty.
	bounds := make([]time.Time, preSlots+1)
	for k := range bounds {
		bounds[k] = x.history[max(0, len(x.history)-len(bounds)+k)].at
	}
	s := x.window(bounds, x.Time, true)
	if s.Seconds > 0 && (x.Physical == nil || x.Physical.Bytes) {
		s.ByCycle = true
		s.TriggerIndex = preSlots
		s.PostPending = true
		s.Buckets = append(s.Buckets, make([]trafficBucket, postSlots)...)
	}
	return s
}

// Include the next two consecutive deltas, never a fraction of a third
// interval. A lost baseline ends the wait without fabricating a zero.
func (x metric) completeTrend() *congestionSnapshot {
	s := *x.Snapshot
	i := slices.IndexFunc(x.history, func(h trafficSample) bool { return h.at.Equal(s.At) })
	if i >= 0 && len(x.history)-1-i < postSlots {
		return nil
	}
	s.PostPending = false
	if i < 0 {
		return &s
	}
	bounds := slices.Clone(s.bounds)
	for _, sample := range x.history[i+1 : i+1+postSlots] {
		bounds = append(bounds, sample.at)
	}
	final := x.window(bounds, bounds[len(bounds)-1], x.Physical == nil)
	s.bounds, s.Buckets, s.Seconds = bounds, final.Buckets, final.Seconds
	s.RXBytes, s.TXBytes = final.RXBytes, final.TXBytes
	if x.Physical == nil {
		s.Ranking = final.Ranking
		s.NICSource = ""
	}
	return &s
}

// All peers use the same alert-port boundaries. Clip the last interval
// to common coverage without moving the peak to another interval.
func (x metric) window(bounds []time.Time, through time.Time, rank bool) *congestionSnapshot {
	end := bounds[len(bounds)-1]
	s := &congestionSnapshot{
		Observation: x.Physical, At: end, Queue: x.Queue, Depth: x.Depth, P99: x.P99, ECN: x.ECN, Peer: x.Peer, Remote: x.Remote,
		LinkGbps: x.LinkGbps, RXGbps: x.RX, TXGbps: x.TX,
		bounds: bounds, BucketSeconds: x.period.Seconds(), Seconds: end.Sub(bounds[0]).Seconds(),
	}
	if s.BucketSeconds == 0 {
		s.BucketSeconds = 1
	}
	s.Buckets = make([]trafficBucket, len(bounds)-1)
	var rx, tx float64
	totals := map[string]float64{}
	invalid := map[string]bool{}
	for i, b := range x.history[1:] {
		a := x.history[i]
		dt := b.at.Sub(a.at).Seconds()
		lo, hi := max(0, a.at.Sub(bounds[0])), min(end.Sub(bounds[0]), through.Sub(bounds[0]), b.at.Sub(bounds[0]))
		if lo >= hi || dt <= 0 {
			continue
		}
		fraction := (hi - lo).Seconds() / dt
		dr, dtX := float64(b.rx-a.rx), float64(b.tx-a.tx)
		rx += dr * fraction
		tx += dtX * fraction
		for j := range s.Buckets {
			overlap := (min(hi, bounds[j+1].Sub(bounds[0])) - max(lo, bounds[j].Sub(bounds[0]))).Seconds()
			if overlap <= 0 {
				continue
			}
			bucket := &s.Buckets[j]
			bucket.Seconds += overlap
			bucket.RX += dr * overlap / dt
			bucket.TX += dtX * overlap / dt
		}
		if !rank {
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
		if x.Physical != nil {
			b.rateCheck = checkRate(b.RX, b.TX, x.LinkGbps)
		}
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
