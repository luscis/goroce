package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"strconv"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

// devices.snapshot is the durable full observation, including QoS and counters.
// Use the controller clock for scheduling, even when a node's clock is wrong.
// Only previously scanned targets, joined nodes and scan-authorized enrollments
// may initiate unattended SSH connections.
const syncSchema = `
 CREATE TABLE IF NOT EXISTS device_sync(
 device INTEGER PRIMARY KEY, enabled INTEGER NOT NULL DEFAULT 1,
 attempted INTEGER NOT NULL DEFAULT 0, failed INTEGER NOT NULL DEFAULT 0,
 qos BLOB);
 CREATE TRIGGER IF NOT EXISTS forget_sync AFTER DELETE ON devices BEGIN
 DELETE FROM device_sync WHERE device=OLD.id;
 END;
 INSERT OR IGNORE INTO device_sync(device)
 SELECT id FROM devices WHERE id IN (SELECT id FROM managed_nodes) OR snapshot IS NOT NULL;`

type syncStatus struct {
	Attempted time.Time
	Failed    bool
}

type deviceSync struct {
	interval, diagnosticInterval time.Duration
	parallel                     int
	switches                     *switchCollection
	// A pending hardware change pauses new jobs without making TryLock on
	// the interactive apply path fail continuously on busy controllers.
	lab     *monitor
	gate    sync.RWMutex
	active  sync.Map // device ID -> completion channel
	scans   sync.Map // independent Onyx inventory sessions, one per device
	samples sync.Map // device ID -> latest diagnosticSample
}

func (s *deviceSync) claim(ctx context.Context, id int64, wait bool) func() {
	return claimRead(ctx, &s.active, id, wait)
}

func (s *deviceSync) claimManual(ctx context.Context, id int64) func() {
	scan := claimRead(ctx, &s.scans, id, true)
	if scan == nil {
		return nil
	}
	read := s.claim(ctx, id, true)
	if read == nil {
		scan()
		return nil
	}
	return func() { read(); scan() }
}

func claimRead(ctx context.Context, active *sync.Map, id int64, wait bool) func() {
	done := make(chan struct{})
	for {
		current, busy := active.LoadOrStore(id, done)
		if !busy {
			return func() {
				active.Delete(id)
				close(done)
			}
		}
		if !wait {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-current.(chan struct{}):
		}
	}
}

type syncJob struct {
	id, revision, attempted      int64
	mode                         string
	full, independent, dedicated bool
}

// Close the result set before dispatch. SQLite uses a single connection.
func (i inventory) syncJobs(ctx context.Context) ([]syncJob, error) {
	rows, err := i.db.QueryContext(ctx, `SELECT d.id,d.revision,d.driver,s.attempted
 FROM device_sync s JOIN devices d ON s.device=d.id
 WHERE s.enabled=1 AND (d.access_method<>'join' OR d.id IN (SELECT id FROM managed_nodes)) ORDER BY d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []syncJob
	dedicated := 0
	for rows.Next() {
		var j syncJob
		if err := rows.Scan(&j.id, &j.revision, &j.mode, &j.attempted); err != nil {
			return nil, err
		}
		age := time.Since(time.UnixMilli(j.attempted))
		j.full = age < 0 || age >= i.syncer.interval
		if i.syncer.switches != nil && driver.ModelDriver(j.mode) == driver.NvidiaSN2010 && dedicated < switchCapacity {
			j.dedicated = true
			dedicated++
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

func (i inventory) startSync() func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		i.runSync(ctx)
	}()
	return func() { cancel(); <-done }
}

func (i inventory) runSync(ctx context.Context) {
	s := i.syncer
	var workers sync.WaitGroup
	defer workers.Wait()
	if s.switches != nil {
		workers.Add(1)
		go func() {
			defer workers.Done()
			i.runSwitchCollection(ctx)
		}()
	}
	slots := make(chan struct{}, s.parallel)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	last := make(map[int64]time.Time)
	tick := time.Now()
	for ctx.Err() == nil {
		jobs, err := i.syncJobs(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("Read device sync queue: %v", err)
		}
		if s.switches != nil {
			ordinary := jobs[:0]
			for _, j := range jobs {
				if !j.dedicated {
					ordinary = append(ordinary, j)
				} else {
					delete(last, j.id)
				}
			}
			jobs = ordinary
		}
		// Onyx uses a separate SSH connection for a full scan. Version,
		// LLDP and QoS commands can take several diagnostic periods. Queue
		// those scans behind counters, still within the same worker limit.
		if s.parallel > 1 {
			for k, j := range jobs {
				if j.full && driver.ModelDriver(j.mode) == driver.NvidiaSN2010 && j.attempted > 0 {
					if v, ok := s.samples.Load(j.id); ok && v.(diagnosticSample).Revision == j.revision {
						jobs[k].full = false
						if _, running := s.scans.Load(j.id); !running {
							j.independent = true
							jobs = append(jobs, j)
						}
					}
				}
			}
		}
		seen := make(map[int64]bool, len(jobs))
		for _, j := range jobs {
			seen[j.id] = true
			period, _ := i.diagnosticTiming(j.mode)
			batched := false
			// Real Linux collectors sample between requests. Lab endpoints and
			// drivers without a retained session still use a single observation.
			if v, ok := s.samples.Load(j.id); ok {
				sample := v.(diagnosticSample)
				if sample.Revision == j.revision && !sample.Stale {
					batched = sample.ReportIntervalMS > 0
					period = max(period, time.Duration(sample.ReportIntervalMS)*time.Millisecond)
				}
			}
			if !j.full && tick.Sub(last[j.id]) < period-100*time.Millisecond {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case slots <- struct{}{}:
			}
			active := &s.active
			if j.independent {
				active = &s.scans
			}
			release := claimRead(ctx, active, j.id, false)
			// A large Onyx counters response can straddle a tick. Allow one
			// bounded waiter instead of missing an entire sampling period.
			waitForRead := release == nil && !j.full && driver.ModelDriver(j.mode) == driver.NvidiaSN2010 && period == time.Second
			if release == nil && !waitForRead {
				<-slots
				continue
			}
			// A full inventory read does not restart the server batch clock.
			if !j.full || (!batched && !j.independent) {
				last[j.id] = tick
			}
			waitUntil := tick.Add(900 * time.Millisecond)
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() { <-slots }()
				if waitForRead {
					wait, cancel := context.WithDeadline(ctx, waitUntil)
					release = s.claim(wait, j.id, true)
					cancel()
					if release == nil {
						return
					}
				}
				defer release()
				if !s.gate.TryRLock() {
					return
				}
				defer s.gate.RUnlock()
				if ctx.Err() == nil {
					i.syncDevice(ctx, j)
				}
			}()
		}
		if err == nil {
			for id := range last {
				if !seen[id] {
					delete(last, id)
					s.samples.Delete(id)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case tick = <-ticker.C:
		}
	}
}

func (i inventory) syncDevice(ctx context.Context, j syncJob) {
	// The job may have waited behind other devices. Never follow a changed
	// target or run a queued refresh after a newer manual scan.
	id := strconv.FormatInt(j.id, 10)
	a, code, _ := i.scanAsset(id)
	if code != 200 || a.Revision != j.revision {
		return
	}
	if j.full {
		if _, code, err := i.collectSnapshot(ctx, a, true, j.independent); code == 500 && ctx.Err() == nil {
			log.Printf("Could not store scan for device %d: %v", a.ID, err)
		}
		return
	}
	sample, err := i.backgroundDiagnostics(ctx, a)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		if old, ok := i.syncer.samples.Load(j.id); ok && old.(diagnosticSample).Revision == a.Revision {
			sample = old.(diagnosticSample)
		}
		sample.Revision = a.Revision
		sample.Stale = true
	}
	// A lab monitor can still be on the tick preceding an inventory scan.
	// Keep the newer counters until the independent monitor catches up.
	if err == nil && sample.LLDP == "simulated" {
		if v, ok := i.syncer.samples.Load(j.id); ok {
			prev := v.(diagnosticSample)
			if prev.Revision == sample.Revision && sample.Time.Before(prev.Time) {
				return
			}
		}
	}
	i.syncer.samples.Store(j.id, sample)
}

// Keep optimistic concurrency checks for changes to wiring, interfaces and
// configuration. A new timestamp, fluctuating resource usage or traffic alone
// must not invalidate an open plan editor or a diagnostic session.
func sameInventory(before, after []byte) bool {
	var a, b driver.Snapshot
	if json.Unmarshal(before, &a) != nil || json.Unmarshal(after, &b) != nil {
		return false
	}
	for _, s := range []*driver.Snapshot{&a, &b} {
		s.Time = time.Time{}
		if h := s.Hardware; h != nil {
			h.CPUBusy, h.MemAvailable = nil, nil
			for k := range h.Disks {
				h.Disks[k].Free = 0
			}
		}
		for k := range s.Interfaces {
			n := &s.Interfaces[k]
			n.Counters = nil
			if n.RDMA != nil {
				n.RDMA.Counters = nil
			}
		}
	}
	return reflect.DeepEqual(a, b)
}

func setSyncTarget(tx *sql.Tx, id int64, enabled bool) error {
	_, err := tx.Exec("INSERT OR REPLACE INTO device_sync(device,enabled) VALUES(?,?)", id, enabled)
	return err
}

// Old lab servers accept only the one-shot inventory command. Reuse their
// authenticated monitor samples instead of opening another SSH connection
// on every tick. Real devices always use their own diagnostic driver.
func (i inventory) backgroundDiagnostics(ctx context.Context, a asset) (diagnosticSample, error) {
	if m := i.syncer.lab; m != nil && a.AccessMethod == accessSSH {
		var name string
		var raw []byte
		if err := i.db.QueryRowContext(ctx, "SELECT name,snapshot FROM devices WHERE id=? AND revision=?", a.ID, a.Revision).Scan(&name, &raw); err != nil {
			return diagnosticSample{}, err
		}
		var snap driver.Snapshot
		if json.Unmarshal(raw, &snap) == nil && snap.LLDP == "simulated" {
			m.mu.RLock()
			rows, ok := m.latest[name]
			m.mu.RUnlock()
			if ok {
				return simulatedDiagnostics(snap, a.Revision, rows)
			}
		}
	}
	d, err := i.scanDriver(a)
	if err != nil {
		return diagnosticSample{}, err
	}
	return i.sampleDiagnostics(ctx, a, d)
}

func simulatedDiagnostics(s driver.Snapshot, revision int64, rows []metric) (diagnosticSample, error) {
	ports := make(map[string]metric, len(rows))
	for _, r := range rows {
		ports[r.Port] = r
	}
	out := diagnosticFrom(s, revision)
	out.Neighbors = nil
	for k := range out.Interfaces {
		n := &out.Interfaces[k]
		r, ok := ports[n.Name]
		if !ok || len(r.Counters) == 0 || r.Time.IsZero() {
			return diagnosticSample{}, fmt.Errorf("missing simulated port counters")
		}
		out.Time = r.Time
		n.Counters = make(map[string]*string, len(r.Counters))
		for key, value := range r.Counters {
			v := strconv.FormatUint(value, 10)
			n.Counters[key] = &v
		}
		if r.Peer != "" {
			out.Neighbors = append(out.Neighbors, driver.Neighbor{Local: n.Name, Remote: r.Peer, Port: r.Remote})
		}
	}
	return out, nil
}
