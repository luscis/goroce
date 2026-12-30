package controller

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

const trafficInterval = 2 * time.Second
const trafficWindow = 5 * time.Minute
const dashboardWindow = time.Hour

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

type deviceTrafficPoint struct {
	At int64 // Unix seconds
	trafficRates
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

func (p *trafficPoint) rates(isSwitch bool) *trafficRates {
	if isSwitch {
		return &p.Switches
	}
	return &p.Servers
}

func (r *trafficRates) merge(other trafficRates) {
	r.RX += other.RX
	r.TX += other.TX
	r.Valid += other.Valid
	r.Total += other.Total
}

func (p *trafficPoint) add(x *metric) {
	if !x.IsSwitch && !x.hca {
		return
	}
	r := p.rates(x.IsSwitch)
	r.Total++
	if !x.Valid || (x.Physical != nil && (!x.Physical.Bytes || x.Physical.Stale || x.Physical.exceeded())) {
		return
	}
	r.Valid++
	r.RX += x.RX
	r.TX += x.TX
}

// Keep the device and environment charts on the same clock and port set.
func (m *monitor) recordTraffic(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := &trafficPoint{At: now.Unix()}
	points := map[string]*trafficPoint{"": all}
	if m.deviceTraffic == nil {
		m.deviceTraffic = make(map[string][]deviceTrafficPoint)
	}
	cutoff := now.Add(-trafficWindow).Unix()
	for name, rows := range m.latest {
		if len(rows) == 0 {
			continue
		}
		id := rows[0].EnvironmentID
		if points[id] == nil {
			points[id] = &trafficPoint{At: now.Unix()}
		}
		var device trafficPoint
		for i := range rows {
			device.add(&rows[i])
		}
		sw := rows[0].IsSwitch
		rates := *device.rates(sw)
		points[id].rates(sw).merge(rates)
		if id != "" {
			all.rates(sw).merge(rates)
		}
		h := m.deviceTraffic[name]
		for len(h) > 0 && h[0].At < cutoff {
			h = h[1:]
		}
		m.deviceTraffic[name] = append(h, deviceTrafficPoint{all.At, rates})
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
		for len(h) > 0 && h[0].At < now.Add(-dashboardWindow).Unix() {
			h = h[1:]
		}
		m.traffic[id] = append(h, *p)
	}
}

func (m *monitor) serveTraffic(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var since int64
	if raw := q.Get("since"); raw != "" {
		var err error
		since, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || since < 0 {
			http.Error(w, "Invalid timestamp", http.StatusBadRequest)
			return
		}
	}
	scope := q.Get("environment")
	w.Header().Set("Cache-Control", "no-store")
	// Inventory requests only the devices on the visible page.
	if names := q["device"]; len(names) > 0 {
		if len(names) > 32 {
			http.Error(w, "Too many devices", http.StatusBadRequest)
			return
		}
		history := make(map[string][]deviceTrafficPoint)
		m.mu.RLock()
		for _, name := range names {
			if !inMonitorScope(scope, m.latest[name]) {
				continue
			}
			points := m.deviceTraffic[name]
			start := sort.Search(len(points), func(i int) bool { return points[i].At >= since })
			history[name] = append([]deviceTrafficPoint{}, points[start:]...)
		}
		m.mu.RUnlock()
		json.NewEncoder(w).Encode(history)
		return
	}
	m.mu.RLock()
	points := m.traffic[scope]
	// Include the cursor so the browser can detect a missing overlap
	// after a controller restart or an extended absence.
	start := sort.Search(len(points), func(i int) bool { return points[i].At >= since })
	history := append([]trafficPoint{}, points[start:]...)
	m.mu.RUnlock()
	json.NewEncoder(w).Encode(history)
}
