package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

type diagnosticSample struct {
	Revision   int64
	Time       time.Time
	LLDP       string
	Neighbors  []driver.Neighbor
	Interfaces []diagnosticInterface
}

type diagnosticRDMA struct{ Device, Port, Model, State string }

type diagnosticInterface struct {
	Name, State, PCI string
	RDMA             *diagnosticRDMA `json:",omitempty"`
	Counters         map[string]*string
}

// A live read must not replace the inventory snapshot or advance its revision.
func (i inventory) diagnostics(w http.ResponseWriter, r *http.Request) {
	a, d, code, err := i.openScan(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	s, err := driver.SampleInterfaces(ctx, d)
	if err != nil {
		http.Error(w, connectionError(err).Error(), http.StatusBadGateway)
		return
	}
	ports := make([]diagnosticInterface, 0, len(s.Interfaces))
	for _, nic := range s.Interfaces {
		p := diagnosticInterface{Name: nic.Name, State: nic.State, PCI: nic.PCI, Counters: map[string]*string{}}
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
	json.NewEncoder(w).Encode(diagnosticSample{
		Revision: a.Revision, Time: time.Now().UTC(),
		LLDP: s.LLDP, Neighbors: s.Neighbors, Interfaces: ports,
	})
}
