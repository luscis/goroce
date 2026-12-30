package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

type diagnosticSample struct {
	Sequence         uint64             `json:",omitempty"`
	PlannedAt        *time.Time         `json:",omitempty"`
	ReceivedAt       *time.Time         `json:",omitempty"`
	Reset            bool               `json:",omitempty"`
	PFCMissing       bool               `json:",omitempty"`
	Commands         *commandTimes      `json:",omitempty"`
	Collection       *switchQuality     `json:",omitempty"`
	Previous         []diagnosticSample `json:",omitempty"`
	ReportIntervalMS int64              `json:",omitempty"`
	Stale            bool               `json:",omitempty"`
	Revision         int64
	Time             time.Time
	LLDP             string
	Neighbors        []driver.Neighbor
	Interfaces       []diagnosticInterface
}

type commandTimes struct {
	CounterEnd, PFCTime, PFCEnd time.Time
}

type diagnosticRDMA struct{ Device, Port, Model, State string }

type diagnosticInterface struct {
	LinkGbps         float64 `json:",omitempty"`
	Name, State, PCI string
	RDMA             *diagnosticRDMA `json:",omitempty"`
	Counters         map[string]*string
}

// Cached samples and their history are shared by all sessions.
func (s diagnosticSample) withoutNeighbors() diagnosticSample {
	s.Neighbors = nil
	s.Previous = slices.Clone(s.Previous)
	for j, previous := range s.Previous {
		s.Previous[j] = previous.withoutNeighbors()
	}
	return s
}

// A live read must not replace the inventory snapshot or advance its revision.
func (i inventory) diagnostics(w http.ResponseWriter, r *http.Request) {
	respond := func(sample diagnosticSample) {
		if requestScope(r) != nil {
			sample = sample.withoutNeighbors()
		}
		json.NewEncoder(w).Encode(sample)
	}
	a, code, err := i.scanAsset(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	if i.syncer != nil {
		if value, ok := i.syncer.samples.Load(a.ID); ok {
			sample := value.(diagnosticSample)
			if sample.Revision == a.Revision && !sample.Time.IsZero() {
				period, _ := i.diagnosticTiming(a.Driver)
				sample.Stale = sample.Stale || time.Since(sample.Time) > sample.expiry(period)
				sample.Collection = i.syncer.switches.quality(a.ID, a.Revision)
				respond(sample)
				return
			}
		}
		var raw []byte
		var snap driver.Snapshot
		if i.db.QueryRow("SELECT snapshot FROM devices WHERE id=? AND revision=?", a.ID, a.Revision).Scan(&raw) == nil && json.Unmarshal(raw, &snap) == nil && !snap.Time.IsZero() {
			sample := diagnosticFrom(snap, a.Revision)
			sample.Stale = true
			sample.Collection = i.syncer.switches.quality(a.ID, a.Revision)
			respond(sample)
			return
		}
		http.Error(w, "Waiting for first sample", http.StatusServiceUnavailable)
		return
	}
	d, err := i.scanDriver(a)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	sample, err := i.sampleDiagnostics(r.Context(), a, d)
	if err != nil {
		http.Error(w, connectionError(err).Error(), http.StatusBadGateway)
		return
	}
	respond(sample)
}

// Allow a complete batch and scheduler jitter, without accepting old data
// as a new interval. Non-batched devices retain the original expiry policy.
func (s diagnosticSample) expiry(period time.Duration) time.Duration {
	return max(3*period, time.Duration(s.ReportIntervalMS)*time.Millisecond+period)
}

func (i inventory) diagnosticTiming(mode string) (time.Duration, time.Duration) {
	period, timeout := 2*time.Second, 5*time.Second
	if driver.ModelDriver(mode) == driver.NvidiaSN2010 || mode == driver.H3CComware {
		timeout = 10 * time.Second
	}
	if i.syncer != nil && i.syncer.diagnosticInterval != 0 {
		period = max(time.Second, i.syncer.diagnosticInterval)
	}
	// The NSS5820 CLI takes about four seconds for a full counter table.
	if mode == driver.MaipuNSS5820 {
		return max(period, 5*time.Second), 12 * time.Second
	}
	return period, timeout
}

func (i inventory) sampleDiagnostics(parent context.Context, a asset, d driver.Driver) (diagnosticSample, error) {
	period, timeout := i.diagnosticTiming(a.Driver)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if protocol := d.Capabilities().Transport; protocol == "ssh" || protocol == "telnet" {
		return i.diagnosticsPool.sample(ctx, a, d, period, timeout)
	}
	s, err := driver.SampleInterfaces(ctx, d)
	s.Time = time.Now().UTC()
	if err != nil {
		return diagnosticSample{}, err
	}
	return diagnosticFrom(s, a.Revision), nil
}

func diagnosticFrom(s driver.Snapshot, revision int64) diagnosticSample {
	ports := make([]diagnosticInterface, 0, len(s.Interfaces))
	for _, nic := range s.Interfaces {
		p := diagnosticInterface{Name: nic.Name, LinkGbps: linkGbps(nic.Speed), State: nic.State, PCI: nic.PCI, Counters: map[string]*string{}}
		// Preserve single-event deltas even after a byte counter exceeds 2^53.
		add := func(counters map[string]*uint64) {
			for key, value := range counters {
				p.Counters[key] = nil
				if value != nil {
					n := strconv.FormatUint(*value, 10)
					p.Counters[key] = &n
				}
			}
		}
		add(nic.Counters)
		if rd := nic.RDMA; rd != nil {
			p.RDMA = &diagnosticRDMA{rd.Device, rd.Port, rd.Model, rd.State}
			add(rd.Counters)
		}
		ports = append(ports, p)
	}
	return diagnosticSample{
		Revision: revision, Time: s.Time,
		LLDP: s.LLDP, Neighbors: s.Neighbors, Interfaces: ports,
	}
}
