package controller

import (
	"encoding/json"
	"fmt"
)

// Keep integer counters exact in browsers. A missing delta differs from zero.
type pfcSend struct {
	Counter string
	Delta   uint64 `json:",string"`
}

type pfcInterval struct {
	TXDurationUS, TXDurationRaw *uint64 `json:",string,omitempty"`
	Seconds                     float64
	Bytes                       bool
	RX, TX                      float64
	RXFrames, TXFrames, Frames  *uint64 `json:",string,omitempty"`
	RXMarks, TXMarks, Drops     *uint64 `json:",string,omitempty"`
}

// Direction describes activity at the local port in the trigger interval.
// A nonzero lifetime total or an aggregate delta cannot establish direction.
func (b *pfcInterval) direction() string {
	if b == nil {
		return "unknown"
	}
	rx := positivePFC(b.RXFrames)
	tx := positivePFC(b.TXFrames) || positivePFC(b.TXDurationUS) || positivePFC(b.TXDurationRaw)
	switch {
	case rx && tx:
		return "RX/TX"
	case rx:
		return "RX"
	case tx:
		return "TX"
	default:
		return "unknown"
	}
}

func positivePFC(n *uint64) bool { return n != nil && *n > 0 }

type pfcDetail struct {
	TXDurationTotalUS, TXDurationTotalRaw *uint64        `json:",string,omitempty"`
	RXTotal, TXTotal, Total               *uint64        `json:",string,omitempty"`
	Buckets                               []*pfcInterval `json:",omitempty"`
	BucketSeconds                         float64        `json:",omitempty"`
}

// Historical events only have totals. Never subtract two event records:
// neither the sampling interval nor intervening counter resets are known.
func pfcDetails(x metric) *pfcDetail {
	total := func(key string) *uint64 {
		if n, ok := x.Counters[key]; ok {
			return &n
		}
		return nil
	}
	d := &pfcDetail{TXDurationTotalUS: total("tx_prio3_pause_duration"),
		TXDurationTotalRaw: total("tx_prio3_pause_duration_raw"), RXTotal: total("rx_prio3_pause"), TXTotal: total("tx_prio3_pause")}
	if (d.RXTotal == nil && d.TXTotal == nil) || x.reportedPFC {
		d.Total = total("pfc_frames")
	}
	return d
}

// PFC can be valid without byte counters. Retain independent readings on
// the actual sample boundaries, even when some counters are unavailable.
func (x *metric) beginPFC() {
	copy(x.pfcHistory[:], x.pfcHistory[1:])
	x.pfcHistory[preSlots-1] = nil
	x.PFC, x.PFCDetail, x.PFCSend, x.PFCDirection = false, nil, nil, ""
}

func (x *metric) trackPFC(old metric, change func(string) (uint64, bool)) {
	delta := func(key string) *uint64 {
		n, ok := change(key)
		if !ok {
			return nil
		}
		return &n
	}
	dt := x.Time.Sub(old.Time)
	b := &pfcInterval{Seconds: dt.Seconds(), Bytes: x.bytesValid, RX: x.RX, TX: x.TX,
		TXDurationUS: delta("tx_prio3_pause_duration"), TXDurationRaw: delta("tx_prio3_pause_duration_raw"),
		RXFrames: delta("rx_prio3_pause"), TXFrames: delta("tx_prio3_pause"), Drops: delta("queue_drops")}
	if x.Physical == nil || x.reportedPFC && old.reportedPFC {
		b.Frames = delta("pfc_frames")
	}
	if x.Physical == nil {
		b.RXMarks = delta("ecn_marks")
	} else {
		if marks := x.Physical.RXMarks; marks != nil {
			b.RXMarks = marks.Delta
		}
		if marks := x.Physical.TXMarks; marks != nil {
			b.TXMarks = marks.Delta
		}
	}
	x.pfcHistory[preSlots-1] = b
	// A newly available direction or aggregate may have a nonzero baseline.
	// Never infer duration from frames. Some switches report only frames,
	// or provide a duration counter without specifying its unit.
	switch {
	case positivePFC(b.TXDurationUS):
		x.PFCSend = &pfcSend{"tx_prio3_pause_duration", *b.TXDurationUS}
	case positivePFC(b.TXDurationRaw):
		x.PFCSend = &pfcSend{"tx_prio3_pause_duration_raw", *b.TXDurationRaw}
	case x.IsSwitch && positivePFC(b.TXFrames):
		x.PFCSend = &pfcSend{"tx_prio3_pause", *b.TXFrames}
	}
	x.PFC = x.PFCSend != nil || positivePFC(b.Frames) || positivePFC(b.RXFrames) || positivePFC(b.TXFrames)
	if x.PFC {
		x.PFCDirection = b.direction()
	}
}

// A send burst can start while RX is active. A frame-only report must
// not mask the first positive duration sample.
func (x *metric) startsPFC(old *metric) bool {
	return x.PFC && (!old.PFC || x.PFCSend != nil && (old.PFCSend == nil ||
		old.PFCSend.Counter == "tx_prio3_pause" && x.PFCSend.Counter != old.PFCSend.Counter))
}

// A one-cycle burst can end before either follow-up arrives. Track each
// event independently, including overlapping windows and simultaneous ECN.
func (m *monitor) updatePFC(x *metric, old metric) {
	if !x.PFC {
		x.PFCEventID = 0
	}
	copy(x.pfcPending[1:], old.pfcPending[:])
	x.pfcPending[0] = 0
	for i, id := range old.pfcPending {
		if id == 0 {
			continue
		}
		data, err := json.Marshal(x.pfcHistory[preSlots-1])
		if err == nil {
			_, err = m.db.Exec(`UPDATE events SET data=json_insert(CAST(data AS TEXT), '$.PFCDetail.Buckets[#]', json(?))
				WHERE id=? AND json_array_length(CAST(data AS TEXT), '$.PFCDetail.Buckets')=?`, string(data), id, preSlots+i)
		}
		if err != nil {
			fmt.Println(err)
		}
	}
}

func (x *metric) freezePFC() {
	d := pfcDetails(*x)
	d.BucketSeconds = x.period.Seconds()
	if d.BucketSeconds == 0 {
		d.BucketSeconds = 1 // Legacy lab replays.
	}
	d.Buckets = append(d.Buckets, x.pfcHistory[:]...)
	x.PFCDetail = d
	x.PFCEventID = 0
}
