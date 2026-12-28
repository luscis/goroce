package controller

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

const trafficInterval = 2 * time.Second
const trafficWindow = 5 * time.Minute

// Each direction is an aggregate port rate in Gbit/s. Keep the two sides
// separate so a packet observed at a NIC and a switch is never added twice.
type trafficRates struct {
	RX, TX       float64
	Valid, Total int
}

type trafficPoint struct {
	At                int64 // Unix seconds
	Servers, Switches trafficRates
}

// Match the HCA inventory: a bonded card may expose RDMA on just one
// function. Include its other physical ports, never the logical devices.
func hcaPorts(snapshot *driver.Snapshot) map[string]bool {
	if snapshot == nil {
		return nil
	}
	logical := map[string]bool{"": true}
	for _, bond := range snapshot.Bonds {
		logical[bond.Name] = true
	}
	for _, network := range snapshot.Networks {
		logical[network.VLANDevice] = true
	}
	cards := map[string]bool{}
	ports := map[string]bool{}
	for _, nic := range snapshot.Interfaces {
		if nic.RDMA == nil || nic.VirtualFunction || logical[nic.Name] {
			continue
		}
		ports[nic.Name] = true
		if card := physicalCard(nic); card != "" {
			cards[card] = true
		}
	}
	for _, nic := range snapshot.Interfaces {
		if !nic.VirtualFunction && !logical[nic.Name] && cards[physicalCard(nic)] {
			ports[nic.Name] = true
		}
	}
	return ports
}

func (p *trafficPoint) add(x *metric) {
	r := &p.Servers
	if x.IsSwitch {
		r = &p.Switches
	} else if !x.hca {
		return
	}
	r.Total++
	if !x.Valid || (x.Physical != nil && (!x.Physical.Bytes || x.Physical.Stale)) {
		return
	}
	r.Valid++
	r.RX += x.RX
	r.TX += x.TX
}

// Sample independently of open browsers. Only the aggregate and active
// environment histories are retained, never per-port time series.
func (m *monitor) recordTraffic(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := &trafficPoint{At: now.Unix()}
	points := map[string]*trafficPoint{"": all}
	for _, rows := range m.latest {
		if len(rows) == 0 {
			continue
		}
		id := rows[0].EnvironmentID
		if points[id] == nil {
			points[id] = &trafficPoint{At: now.Unix()}
		}
		for i := range rows {
			points[id].add(&rows[i])
			if id != "" {
				all.add(&rows[i])
			}
		}
	}
	if m.traffic == nil {
		m.traffic = make(map[string][]trafficPoint)
	}
	for id := range m.traffic {
		if points[id] == nil {
			delete(m.traffic, id)
		}
	}
	for id, p := range points {
		h := m.traffic[id]
		for len(h) > 0 && h[0].At < now.Add(-trafficWindow).Unix() {
			h = h[1:]
		}
		m.traffic[id] = append(h, *p)
	}
}

func (m *monitor) serveTraffic(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("environment")
	m.mu.RLock()
	history := append([]trafficPoint{}, m.traffic[id]...)
	m.mu.RUnlock()
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(history)
}
