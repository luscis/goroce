package controller

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

type scheduledSampler interface {
	OpenScheduledSampler(context.Context) (func() (driver.Snapshot, error), func() error, error)
}

const (
	switchGroups    = 4
	switchGroupSize = 32
	switchCapacity  = switchGroups * switchGroupSize
)

var errSwitchBackoff = errors.New("switch sampler backing off")
var errSwitchConnecting = errors.New("switch connection budget exhausted")

type switchCollection struct {
	groups        [switchGroups]chan struct{}
	connect, slow chan struct{}
	targets       sync.Map // device ID -> *switchTarget
}

func newSwitchCollection() *switchCollection {
	c := &switchCollection{connect: make(chan struct{}, 8), slow: make(chan struct{}, 10)}
	for k := range c.groups {
		c.groups[k] = make(chan struct{}, switchGroupSize)
	}
	return c
}

func switchJitter(delay time.Duration) time.Duration {
	return time.Duration(rand.Int64N(int64(delay/5))) - delay/10
}

type switchQuality struct {
	Group                                                 int
	Planned, Completed, OnTime, Skipped, Failed, Timeouts uint64
	Busy, NoSlot, Changing, Backoff, SchedulerLate        uint64
	StatusRefreshes, StatusErrors                         uint64
	ConnectBusy, LastOnTime                               uint64
	Degraded                                              bool
	DispatchMS, ReadMS, IntervalMS                        int64
	LastIssue                                             string `json:",omitempty"`
}

type switchTarget struct {
	job     syncJob
	slot    int
	cancel  context.CancelFunc
	mu      sync.Mutex
	quality switchQuality
}

func (c *switchCollection) quality(id, revision int64) *switchQuality {
	if c == nil {
		return nil
	}
	v, ok := c.targets.Load(id)
	if !ok {
		return nil
	}
	t := v.(*switchTarget)
	if t.job.revision != revision {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	q := t.quality
	q.Degraded = q.Planned > q.LastOnTime+3
	return &q
}

// Reconcile membership independently of the ordinary worker queue. Each
// target owns a monotonic timer that continues while the database is busy.
func (i inventory) runSwitchCollection(ctx context.Context) {
	c := i.syncer.switches
	epoch := time.Now().Add(50 * time.Millisecond)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer func() {
		c.targets.Range(func(id, _ any) bool {
			i.diagnosticsPool.invalidate(id.(int64), 0)
			return true
		})
		c.targets.Clear()
	}()
	var slots [switchCapacity]*switchTarget
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		jobs, err := i.syncJobs(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("Read switch collection queue: %v", err)
		} else if err == nil {
			current := make(map[int64]int64)
			for _, j := range jobs {
				if j.dedicated {
					current[j.id] = j.revision
				}
			}
			for n, t := range slots {
				if t == nil {
					continue
				}
				if rev, ok := current[t.job.id]; ok && rev == t.job.revision {
					continue
				}
				t.cancel()
				c.targets.Delete(t.job.id)
				i.diagnosticsPool.invalidate(t.job.id, 0)
				slots[n] = nil
				if _, ok := current[t.job.id]; !ok {
					i.syncer.samples.Delete(t.job.id)
				}
			}
			for _, j := range jobs {
				if !j.dedicated {
					continue
				}
				v, ok := c.targets.Load(j.id)
				if !ok {
					for n := range slots {
						if slots[n] != nil {
							continue
						}
						life, cancel := context.WithCancel(ctx)
						t := &switchTarget{job: j, slot: n, cancel: cancel}
						t.quality.Group = n%switchGroups + 1
						slots[n], v = t, t
						c.targets.Store(j.id, t)
						wg.Add(1)
						go func() { defer wg.Done(); i.runSwitchTimer(life, t, epoch) }()
						break
					}
				}
				if j.full {
					i.trySwitchScan(ctx, j, v.(*switchTarget).slot, epoch, &wg)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Keep newly enrolled devices responsive. Spread a backlog of overdue
// inventory scans over the first interval instead of opening all at startup.
func (i inventory) trySwitchScan(ctx context.Context, j syncJob, slot int, epoch time.Time, wg *sync.WaitGroup) {
	s := i.syncer
	if j.attempted > 0 && time.Since(epoch) < time.Duration(slot)*s.interval/switchCapacity {
		return
	}
	release := claimRead(ctx, &s.scans, j.id, false)
	if release == nil {
		return
	}
	select {
	case s.switches.slow <- struct{}{}:
	default:
		release()
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer release()
		defer func() { <-s.switches.slow }()
		if !s.gate.TryRLock() {
			return
		}
		defer s.gate.RUnlock()
		j.independent = true
		i.syncDevice(ctx, j)
	}()
}

func switchPhase(epoch, now time.Time, slot int, period time.Duration) time.Time {
	next := epoch.Add(time.Duration(slot) * period / switchCapacity)
	if next.Before(now) {
		next = next.Add((now.Sub(next) + period - 1) / period * period)
	}
	return next
}

func (i inventory) runSwitchTimer(ctx context.Context, t *switchTarget, epoch time.Time) {
	period, timeout := i.diagnosticTiming(t.job.mode)
	next := switchPhase(epoch, time.Now(), t.slot, period)
	timer := time.NewTimer(time.Until(next))
	defer timer.Stop()
	var reads sync.WaitGroup
	defer reads.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		// Drop missed deadlines, never issue a burst of catch-up reads.
		late := uint64(time.Since(next) / period)
		next = next.Add(time.Duration(late) * period)
		t.mu.Lock()
		q := &t.quality
		q.Planned += late + 1
		q.Skipped += late
		q.SchedulerLate += late
		seq := q.Planned
		t.mu.Unlock()
		i.trySwitchRead(ctx, t, next, seq, period, timeout, &reads)
		next = next.Add(period)
		timer.Reset(time.Until(next))
	}
}

func (t *switchTarget) skip(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	q := &t.quality
	q.Skipped++
	q.LastIssue = reason
	switch reason {
	case "busy":
		q.Busy++
	case "capacity":
		q.NoSlot++
	case "change":
		q.Changing++
	case "backoff":
		q.Backoff++
	case "connect":
		q.ConnectBusy++
	}
}

func (i inventory) trySwitchRead(ctx context.Context, t *switchTarget, planned time.Time, seq uint64, period, timeout time.Duration, wg *sync.WaitGroup) {
	s := i.syncer
	release := s.claim(ctx, t.job.id, false)
	if release == nil {
		t.skip("busy")
		return
	}
	group := s.switches.groups[t.slot%switchGroups]
	select {
	case group <- struct{}{}:
	default:
		release()
		t.skip("capacity")
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer release()
		defer func() { <-group }()
		if !s.gate.TryRLock() {
			t.skip("change")
			return
		}
		defer s.gate.RUnlock()
		i.readSwitch(ctx, t, planned, seq, period, timeout)
	}()
}

func (i inventory) readSwitch(ctx context.Context, t *switchTarget, planned time.Time, seq uint64, period, timeout time.Duration) {
	j := t.job
	s := i.syncer
	a, code, _ := i.scanAsset(strconv.FormatInt(j.id, 10))
	if ctx.Err() != nil || code != 200 || a.Revision != j.revision || a.Driver != j.mode {
		t.skip("change")
		return
	}
	started := time.Now()
	var sample diagnosticSample
	d, err := i.scanDriver(a)
	if err == nil {
		readCtx, cancel := context.WithTimeout(ctx, timeout)
		sample, err = i.diagnosticsPool.poll(readCtx, a, d, period, timeout, s.switches)
		cancel()
	}
	if ctx.Err() != nil {
		return
	}
	if errors.Is(err, errSwitchBackoff) {
		t.skip("backoff")
		return
	}
	if errors.Is(err, errSwitchConnecting) {
		t.skip("connect")
		return
	}
	// A device edit can race a slow SSH read. Recheck before publication.
	cur, code, _ := i.scanAsset(strconv.FormatInt(j.id, 10))
	if code != 200 || cur.Revision != j.revision || ctx.Err() != nil {
		t.skip("change")
		return
	}
	finished := time.Now()
	old, _ := s.samples.Load(j.id)
	prev, _ := old.(diagnosticSample)
	if prev.Revision != j.revision {
		prev = diagnosticSample{Revision: j.revision}
	}
	if (err == nil || sample.PFCMissing) && (sample.Time.IsZero() || !sample.Time.After(prev.Time)) {
		t.skip("busy")
		return
	}
	t.mu.Lock()
	q := &t.quality
	q.DispatchMS = started.Sub(planned).Milliseconds()
	q.ReadMS = finished.Sub(started).Milliseconds()
	if err != nil {
		q.Failed++
		q.LastIssue = "read"
		if errors.Is(err, context.DeadlineExceeded) {
			q.Timeouts++
			q.LastIssue = "timeout"
		}
		if !sample.PFCMissing {
			t.mu.Unlock()
			prev.Stale = true
			prev.Previous = nil
			s.samples.Store(j.id, prev)
			return
		}
	} else {
		q.Completed++
		if !finished.After(planned.Add(period)) {
			q.OnTime++
			q.LastOnTime = seq
		}
	}
	if !prev.Time.IsZero() {
		q.IntervalMS = sample.Time.Sub(prev.Time).Milliseconds()
	}
	if sample.Commands != nil {
		q.DispatchMS = sample.Time.Sub(planned).Milliseconds()
	}
	t.mu.Unlock()
	sample.Sequence = seq
	sample.PlannedAt = &planned
	sample.ReceivedAt = &finished
	sample.Reset = sample.Reset || prev.Stale || prev.Sequence == 0 || seq != prev.Sequence+1
	if !prev.Stale && prev.Sequence > 0 {
		// Retain at most three earlier frames. Never chain history slices.
		history := prev.Previous
		prev.Previous = nil
		sample.Previous = append(append([]diagnosticSample(nil), history[max(0, len(history)-2):]...), prev)
	}
	s.samples.Store(j.id, sample)
	i.refreshSwitchStatus(ctx, t, planned.Add(period))
}

// The device read claim is still held here. Use the same verified terminal,
// after publication. Never run a second command on a busy session.
func (i inventory) refreshSwitchStatus(ctx context.Context, t *switchTarget, deadline time.Time) {
	p := i.diagnosticsPool
	c := i.syncer.switches
	p.mu.Lock()
	e := p.entries[t.job.id]
	if e == nil || e.refresh == nil || e.next.IsZero() || e.revision != t.job.revision || time.Now().Before(e.refreshAt) {
		p.mu.Unlock()
		return
	}
	if time.Until(deadline) < 500*time.Millisecond && time.Since(e.refreshAt) < 15*time.Second {
		p.mu.Unlock()
		return
	}
	select {
	case c.slow <- struct{}{}:
	default:
		p.mu.Unlock()
		return
	}
	defer func() { <-c.slow }()
	refresh, cancel := e.refresh, e.cancel
	p.mu.Unlock()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	timer := time.AfterFunc(5*time.Second, cancel)
	err := refresh()
	ok := timer.Stop() && err == nil
	p.mu.Lock()
	if p.entries[t.job.id] == e {
		if ok {
			e.refreshAt = time.Now().Add(15 * time.Second)
		} else {
			p.drop(t.job.id)
		}
	}
	p.mu.Unlock()
	t.mu.Lock()
	if ok {
		t.quality.StatusRefreshes++
	} else {
		t.quality.StatusErrors++
	}
	t.mu.Unlock()
}
