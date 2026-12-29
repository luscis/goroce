package controller

import (
	"regexp"
	"strconv"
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

// A direction above line rate is evidence of inconsistent sampling. Keep
// the original measurements for audit, never clamp them to the link speed.
type rateCheck struct {
	RXOverLimit bool `json:",omitempty"`
	TXOverLimit bool `json:",omitempty"`
}

func checkRate(rx, tx, speed float64) rateCheck {
	if speed <= 0 {
		return rateCheck{}
	}
	// Allow only floating-point roundoff at the exact boundary.
	limit := speed * (1 + 1e-12)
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
		s.Options, s.CandidateCount = nil, 0
	} else if s.AnalysisAt.After(s.At) {
		for i := range s.Options {
			o := &s.Options[i]
			o.After, o.Range, o.Incomplete = nil, nil, true
		}
	}
}
