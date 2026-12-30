package controller

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Only use an unambiguous line rate. A breakout label such as 100Gx4
// alone does not identify the capacity of the reporting interface.
var linkSpeedPattern = regexp.MustCompile(`(?i)^\s*([0-9]+(?:\.[0-9]+)?)\s*([mgt])(?:bps|bit/s)?\s*$`)

func linkGbps(speed string) float64 {
	m := linkSpeedPattern.FindStringSubmatch(speed)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	switch m[2] {
	case "m", "M":
		return n / 1000
	case "t", "T":
		return n * 1000
	}
	return n
}

// Allow 5% for sampling jitter in each direction. Retain the measured
// rates, including values above nominal speed, without clamping them.
type rateCheck struct {
	RXOverLimit bool `json:",omitempty"`
	TXOverLimit bool `json:",omitempty"`
}

func checkRate(rx, tx, speed float64) rateCheck {
	if speed <= 0 {
		return rateCheck{}
	}
	// Match overLimit in diagnostics.js, including roundoff at exactly 105%.
	limit := speed * (1.05 + 1e-12)
	return rateCheck{RXOverLimit: rx > limit, TXOverLimit: tx > limit}
}

func (c rateCheck) exceeded() bool { return c.RXOverLimit || c.TXOverLimit }

func exceedsLink(buckets []trafficBucket) bool {
	for _, b := range buckets {
		if b.exceeded() {
			return true
		}
	}
	return false
}

// Archive reads use only the speed recorded at the event, never current
// inventory. Older events predate rate checks and may include a comparison
// derived from an impossible post-trigger sample.
func (x *metric) checkArchivedRates() {
	if x.Physical == nil {
		return
	}
	if x.LinkGbps == 0 {
		x.LinkGbps = linkGbps(x.Physical.Speed)
	}
	x.Physical.rateCheck = checkRate(x.RX, x.TX, x.LinkGbps)
	s := x.Snapshot
	if s == nil || s.Observation == nil {
		return
	}
	if s.LinkGbps == 0 {
		s.LinkGbps = linkGbps(s.Observation.Speed)
	}
	s.Observation.rateCheck = checkRate(s.RXGbps, s.TXGbps, s.LinkGbps)
	// Keep the original flags until we know why the exit row was discarded.
	x.restoreArchivedExit()
	for i := range s.Buckets {
		b := &s.Buckets[i]
		b.rateCheck = checkRate(b.RX, b.TX, s.LinkGbps)
	}
	if !exceedsLink(s.Buckets) {
		return
	}
	for i := range s.Ports {
		if s.Ports[i].Port == x.Port {
			s.Ports[i].LinkGbps = s.LinkGbps
		}
	}
	if s.TriggerIndex != preSlots || len(s.Buckets) < preSlots || exceedsLink(s.Buckets[:preSlots]) {
		s.Options, s.CandidateCount, s.TraceLimited = nil, 0, false
	} else if s.AnalysisAt.After(s.At) {
		for i := range s.Options {
			o := &s.Options[i]
			o.After, o.Range, o.Incomplete = nil, nil, true
		}
	}
}

// Older snapshots discarded the exit row at 100% of link rate, but retained
// the alert's exact cycle boundaries and rates. Use the frozen analysis
// window, which can end partway through a cycle. Never consult live topology.
func (x *metric) restoreArchivedExit() {
	s := x.Snapshot
	if !x.IsSwitch || !s.ByCycle || !s.Observation.Bytes || s.Observation.Stale || s.LinkGbps <= 0 ||
		s.TriggerIndex != preSlots || len(s.Buckets) != preSlots+postSlots || s.AnalysisSeconds <= 0 ||
		s.AnalysisAt.IsZero() || s.At.IsZero() || len(s.Options) > 0 || s.CandidateCount > 0 {
		return
	}
	exit := findPort(s.Ports, x.Port)
	if exit == nil || exit.Valid || len(exit.Buckets) != 0 || exit.RXBytes != 0 || exit.TXBytes != 0 ||
		exit.Peer != s.Peer || exit.Remote != s.Remote || exit.LinkGbps != 0 && exit.LinkGbps != s.LinkGbps {
		return
	}
	n := preSlots
	if s.AnalysisAt.After(s.At) {
		n = len(s.Buckets)
	}
	buckets := make([]trafficBucket, n)
	remaining := time.Duration(math.Round(s.AnalysisSeconds * 1e9))
	start := s.At
	for _, b := range s.Buckets[:preSlots] {
		start = start.Add(-time.Duration(math.Round(b.Seconds * 1e9)))
	}
	// Durations use the monotonic clock. Archived timestamps only retain
	// wall time, so allow sub-millisecond skew in this consistency check.
	if (s.AnalysisAt.Sub(start) - remaining).Abs() >= time.Millisecond {
		return
	}
	var rx, tx float64
	recovered := false
	for i, b := range s.Buckets[:n] {
		if remaining == 0 {
			break
		}
		if b.Seconds <= 0 || b.RX < 0 || b.TX < 0 || checkRate(b.RX, b.TX, s.LinkGbps).exceeded() {
			return
		}
		recovered = recovered || (b.RXOverLimit && b.RX > s.LinkGbps) || (b.TXOverLimit && b.TX > s.LinkGbps)
		span := min(remaining, time.Duration(math.Round(b.Seconds*1e9)))
		remaining -= span
		buckets[i] = trafficBucket{Seconds: span.Seconds(), RX: b.RX, TX: b.TX}
		rx += b.RX * span.Seconds()
		tx += b.TX * span.Seconds()
	}
	if !recovered || remaining != 0 {
		return
	}
	exit.Valid, exit.Reconstructed = true, true
	exit.LinkGbps, exit.Buckets = s.LinkGbps, buckets
	exit.RXBytes, exit.TXBytes = uint64(math.Round(rx/8e-9)), uint64(math.Round(tx/8e-9))
	x.matchArchivedInputs(exit)
}

// An old invalid row cannot prove continuous peer matching. Report only
// local timing evidence for host pairs actually recorded in this event.
func (x *metric) matchArchivedInputs(exit *portTraffic) {
	s, buckets := x.Snapshot, exit.Buckets
	if x.Impact == nil || exit.Peer == "" || exit.Remote == "" || x.Expected != exit.Peer+" "+exit.Remote {
		return
	}
	for _, in := range s.Ports {
		if !in.Valid || !in.Matched || in.Port == exit.Port || in.Peer == exit.Peer || in.RXBytes == 0 || len(in.Buckets) != len(buckets) {
			continue
		}
		if !slices.ContainsFunc(x.Impact.Examples, func(pair pairImpact) bool {
			return pair.A == in.Peer && pair.B == exit.Peer || pair.B == in.Peer && pair.A == exit.Peer
		}) {
			continue
		}
		o := ingressOption{Port: in.Port, Stop: "archive", Incomplete: true, rx: in.RXBytes}
		aligned, preOverlap := true, false
		for i, b := range in.Buckets {
			if math.Abs(b.Seconds-buckets[i].Seconds) > 1e-9 {
				aligned = false
				break
			}
			if b.Seconds > 0 && b.RX > 0 && buckets[i].TX > 0 {
				o.Overlap += b.Seconds
				preOverlap = preOverlap || i < preSlots
			}
		}
		if !aligned || !preOverlap {
			continue
		}
		o.comparePeak(in.Buckets, buckets, preSlots)
		if phases, _ := o.agreement(); phases > 0 {
			s.Options = append(s.Options, o)
		}
	}
	slices.SortStableFunc(s.Options, func(a, b ingressOption) int { return cmp.Compare(b.rx, a.rx) })
	s.CandidateCount = len(s.Options)
}
