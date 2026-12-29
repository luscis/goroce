package controller

import (
	"strconv"
	"time"
)

type congestionEvidence struct {
	counter string
	depth   bool
}

// Availability is independent for each measurement. Packet-only drivers
// cannot report bandwidth, and ECN counters alone do not measure backlog.
type markStats struct {
	Counter   string
	Total     uint64  `json:",string"`
	Delta     *uint64 `json:",string,omitempty"`
	PerSecond float64
	Percent   *float64 `json:",omitempty"`
}

type portObservation struct {
	sequence uint64
	pfcTime  time.Time
	rateCheck
	RXTraffic, TXTraffic                             *hcaTraffic `json:",omitempty"`
	RXMarks, TXMarks                                 *markStats  `json:",omitempty"`
	MarkSource                                       string      `json:",omitempty"`
	Speed                                            string      `json:",omitempty"`
	Stale, Bytes, Packets, ECNKnown, CongestionKnown bool
	QueueKnown, DepthKnown                           bool
	RXpps, TXpps                                     float64
}

func observePort(old metric, nic diagnosticInterface, now time.Time, period time.Duration) metric {
	return observeTimedPort(old, nic, now, period, time.Time{})
}

func observeTimedPort(old metric, nic diagnosticInterface, now time.Time, period time.Duration, pfcTime time.Time) metric {
	x := old
	x.period = period
	o := &portObservation{Speed: old.Physical.Speed, Stale: nic.Name == ""}
	o.pfcTime = pfcTime
	x.Physical = o
	x.LinkGbps = nic.LinkGbps
	if x.LinkGbps == 0 {
		x.LinkGbps = linkGbps(o.Speed)
	}
	x.Time = now
	x.Valid, x.bytesValid = false, false
	x.beginPFC()
	x.RX, x.TX, x.ECN, x.Depth, x.Queue = 0, 0, 0, 0, 0
	x.Counters = map[string]uint64{}
	for key, value := range nic.Counters {
		if value != nil {
			if n, err := strconv.ParseUint(*value, 10, 64); err == nil {
				x.Counters[key] = n
			}
		}
	}
	alias := func(dst, src string) {
		if _, ok := x.Counters[dst]; ok {
			return
		}
		if v, ok := x.Counters[src]; ok {
			x.Counters[dst] = v
		}
	}
	alias("rx_packets", "RX_OK")
	alias("tx_packets", "TX_OK")
	alias("rx_dropped", "RX_DRP")
	alias("tx_dropped", "TX_DRP")
	alias("retrans", "roce_adp_retrans")
	alias("queue_drops", "rx_prio3_discards")
	// Ordinary Ethernet pause counters are not priority-specific PFC.
	_, x.reportedPFC = x.Counters["pfc_frames"]
	if !x.reportedPFC {
		r, rx := x.Counters["rx_prio3_pause"]
		t, tx := x.Counters["tx_prio3_pause"]
		if rx || tx {
			x.Counters["pfc_frames"] = r + t
		}
	}
	dt := now.Sub(old.Time)
	consecutive := (old.LinkGbps == 0 || old.LinkGbps == x.LinkGbps) && !o.Stale && !old.Physical.Stale && dt >= period/2 && dt <= period*3/2
	// Ethernet and per-priority counters come from separate CLI commands.
	// A late PFC command must not invalidate an otherwise good byte delta.
	pfcGap := false
	if !pfcTime.IsZero() || !old.Physical.pfcTime.IsZero() {
		span := pfcTime.Sub(old.Physical.pfcTime)
		pfcGap = span < period/2 || span > period*3/2
	}
	delta := func(key string) (uint64, bool) {
		switch key {
		case "pfc_frames", "tx_prio3_pause", "rx_prio3_pause", "tx_prio3_pause_duration", "tx_prio3_pause_duration_raw":
			if pfcGap {
				return 0, false
			}
		}
		a, ok := old.Counters[key]
		b, has := x.Counters[key]
		_, wasPhysical := old.Counters[key+"_phy"]
		_, isPhysical := x.Counters[key+"_phy"]
		if !consecutive || !ok || !has || b < a || wasPhysical != isPhysical {
			return 0, false
		}
		return b - a, true
	}
	rx, r := delta("rx_bytes")
	tx, t := delta("tx_bytes")
	if r && t {
		o.Bytes, x.bytesValid = true, true
		x.RX, x.TX = float64(rx)*8e-9/dt.Seconds(), float64(tx)*8e-9/dt.Seconds()
		o.rateCheck = checkRate(x.RX, x.TX, x.LinkGbps)
	}
	rp, r := delta("rx_packets")
	tp, t := delta("tx_packets")
	if r && t {
		o.Packets = true
		o.RXpps, o.TXpps = float64(rp)/dt.Seconds(), float64(tp)/dt.Seconds()
	}
	x.Valid = o.Bytes || o.Packets
	if !x.IsSwitch {
		o.RXTraffic = compareHCA(old.Physical.RXTraffic, "rx", dt.Seconds(), delta)
		o.TXTraffic = compareHCA(old.Physical.TXTraffic, "tx", dt.Seconds(), delta)
	}
	x.observeECN(old, dt, delta)
	if consecutive {
		x.trackPFC(old, delta)
	}
	if v, ok := delta("queue_drops"); ok {
		x.clean++
		if v > 0 {
			x.Drop = true
			x.clean = 0
		} else if x.clean >= 3 {
			x.Drop = false
		}
	} else {
		x.clean = 0
	}
	x.Status = "采样中"
	switch {
	case o.Stale:
		x.Status = "未知"
	case x.Drop:
		x.Status = "无损队列丢弃"
	case x.Congested && !o.CongestionKnown:
		x.Status = "未知"
	case x.Congested:
		x.Status = "持续拥塞"
	case o.mixed():
		x.Status = "疑似网卡混用"
	case x.PFC:
		x.Status = "PFC 事件"
	case x.Valid && x.Expected != "" && x.Peer != "" && x.Expected != x.Peer+" "+x.Remote:
		x.Status = "接线不符"
	case x.Valid:
		x.Status = "正常"
	case consecutive:
		x.Status = "未知"
	}
	if !o.Bytes {
		x.history = nil
	}
	x.trackTraffic()
	return x
}

// Counters describe a single observation point. Never sum the same packet
// across a switch and its receiving HCA, or combine opposite directions.
func (x *metric) observeECN(old metric, dt time.Duration, delta func(string) (uint64, bool)) {
	o := x.Physical
	stats := func(key, packets string) *markStats {
		total, ok := x.Counters[key]
		if !ok {
			return nil
		}
		m := &markStats{Counter: key, Total: total}
		if added, valid := delta(key); valid {
			m.Delta = &added
			m.PerSecond = float64(added) / dt.Seconds()
			if count, valid := delta(packets); valid && count > 0 && added <= count {
				ratio := 100 * float64(added) / float64(count)
				m.Percent = &ratio
			}
		}
		return m
	}
	o.RXMarks = stats("np_ecn_marked_roce_packets", "rx_packets")
	if o.RXMarks == nil {
		o.RXMarks = stats("rx_ecn_marks", "rx_packets")
	}
	if o.RXMarks == nil {
		o.RXMarks = stats("ecn_marks", "rx_packets")
	}
	o.TXMarks = stats("tx_ecn_marks", "tx_packets")
	// The switch's egress counter is the local marking signal. Ingress
	// marks can originate upstream and are shown separately.
	marks := o.TXMarks
	dir := "tx"
	// Keep following an RX-only incident if TX later becomes available.
	followRX := old.Congested && o.RXMarks != nil && old.evidence.counter == o.RXMarks.Counter
	if marks == nil || followRX || !x.IsSwitch && o.RXMarks != nil {
		marks = o.RXMarks
		dir = "rx"
	}
	if marks != nil && marks.Percent != nil {
		o.ECNKnown = true
		x.ECN = *marks.Percent
	}
	depth, depthOK := x.Counters["queue_depth"]
	o.DepthKnown = depthOK
	_, o.QueueKnown = x.Counters["queue"]
	x.Depth = int(depth)
	x.Queue = int(x.Counters["queue"])

	// A change of direction or detection rule starts a new streak. Only
	// observations from the original source can clear an open incident.
	if marks == nil {
		x.updateCongestion(false, false)
		return
	}
	rule := congestionEvidence{counter: marks.Counter, depth: depthOK}
	if old.Congested && !old.evidence.depth {
		rule.depth = false
	}
	if old.evidence != rule {
		x.busy, x.normal = 0, 0
		if old.Congested {
			return
		}
		x.evidence = rule
	}
	if rule.depth {
		o.CongestionKnown = o.ECNKnown && x.Valid
		x.updateCongestion(o.CongestionKnown, x.ECN >= 10 && depth > 0)
		return
	}
	// With no depth sample, track sustained CE observations. A zero mark
	// delta only supports recovery if traffic continued in that direction.
	o.MarkSource = marks.Counter
	if marks.Delta == nil {
		x.updateCongestion(false, false)
		return
	}
	// A valid CE increment is evidence even when the packet counter
	// cannot provide a matching denominator.
	o.CongestionKnown = *marks.Delta > 0
	if !o.CongestionKnown {
		if _, ok := x.Counters[dir+"_packets"]; ok {
			packets, valid := delta(dir + "_packets")
			o.CongestionKnown = valid && packets > 0
		} else {
			bytes, valid := delta(dir + "_bytes")
			o.CongestionKnown = valid && bytes > 0
		}
	}
	x.Valid = x.Valid || o.CongestionKnown
	x.updateCongestion(o.CongestionKnown, *marks.Delta > 0)
}

func (x *metric) updateCongestion(known, busy bool) {
	switch {
	case !known:
		x.busy, x.normal = 0, 0
	case busy:
		x.busy++
		x.normal = 0
		if x.busy >= 3 {
			x.Congested = true
		}
	default:
		x.busy = 0
		x.normal++
		if x.normal >= 3 {
			x.Congested = false
		}
	}
}
