package controller

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// These points are independent of congestion detection and event snapshots.
// Keep only interval values. Never copy device counter maps into history.
type portPoint struct {
	rateCheck
	At                                                  int64   // Unix milliseconds
	RX, TX                                              float32 // Gbit/s
	Bytes                                               bool
	RXMarks, TXMarks, RXFrames, TXFrames, Frames, Drops *uint64 `json:",string,omitempty"`
}

type portTrend struct {
	mu     sync.Mutex
	points []portPoint
}

func (x *metric) recordPoint() {
	if x.trend == nil {
		x.trend = new(portTrend)
	}
	h := x.trend
	p := portPoint{At: x.Time.UnixMilli()}
	if b := x.pfcHistory[preSlots-1]; b != nil {
		p.Bytes = b.Bytes
		if p.Bytes {
			p.RX, p.TX = float32(b.RX), float32(b.TX)
			if x.Physical != nil {
				p.rateCheck = x.Physical.rateCheck
			}
		}
		p.RXMarks, p.TXMarks, p.Drops = b.RXMarks, b.TXMarks, b.Drops
		p.RXFrames, p.TXFrames, p.Frames = b.RXFrames, b.TXFrames, b.Frames
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := len(h.points); n > 0 && h.points[n-1].At >= p.At {
		return
	}
	h.trim(x.Time)
	h.points = append(h.points, p)
}

func (h *portTrend) trim(now time.Time) {
	cutoff := now.Add(-trafficWindow).UnixMilli()
	for len(h.points) > 0 && h.points[0].At <= cutoff {
		h.points[0] = portPoint{}
		h.points = h.points[1:]
	}
}

func (m *monitor) servePortTrend(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name, port := q.Get("device"), q.Get("port")
	m.mu.RLock()
	rows := m.latest[name]
	var h *portTrend
	found := false
	if inMonitorScope(q.Get("environment"), rows) {
		for i := range rows {
			if rows[i].Port == port {
				h, found = rows[i].trend, true
				break
			}
		}
	}
	m.mu.RUnlock()
	if !found {
		http.NotFound(w, r)
		return
	}
	points := []portPoint{}
	if h != nil {
		h.mu.Lock()
		h.trim(time.Now())
		points = append(points, h.points...)
		h.mu.Unlock()
	}
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(points)
}
