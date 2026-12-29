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
