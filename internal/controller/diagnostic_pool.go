package controller

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

// A shared sampler per device serves scheduled or on-demand reads. Limit
// retained sessions independently of concurrent reads on large inventories.
const maxRetainedSamplers = 128

type diagnosticPool struct {
	mu        sync.Mutex
	entries   map[int64]*diagnosticEntry
	dedicated int
	idle      time.Duration
	open      func(context.Context, driver.Driver) (func() (driver.Snapshot, error), error)
}

type diagnosticEntry struct {
	switches             *switchCollection
	refresh              func() error
	refreshAt            time.Time
	retain               bool
	revision, credential int64
	expiry               *time.Timer
	life                 context.Context
	cancel               context.CancelFunc
	read                 func() (diagnosticSample, error)
	result               *diagnosticResult
	next                 time.Time
	backoff              time.Duration
}

type diagnosticResult struct {
	done   chan struct{}
	sample diagnosticSample
	err    error
}

func newDiagnosticPool() *diagnosticPool {
	return &diagnosticPool{entries: make(map[int64]*diagnosticEntry), idle: time.Minute, open: driver.OpenInterfaceSampler}
}

func (p *diagnosticPool) drop(id int64) {
	if e := p.entries[id]; e != nil {
		if e.switches != nil {
			p.dedicated--
		}
		e.expiry.Stop()
		e.cancel()
		delete(p.entries, id)
	}
}

func (p *diagnosticPool) invalidate(id, credential int64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if id != 0 {
		p.drop(id)
		return
	}
	for id, e := range p.entries {
		if e.credential == credential {
			p.drop(id)
		}
	}
}

func (p *diagnosticPool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id := range p.entries {
		p.drop(id)
	}
	p.entries = nil
}

func (p *diagnosticPool) sample(ctx context.Context, a asset, d driver.Driver, period, timeout time.Duration) (diagnosticSample, error) {
	return p.poll(ctx, a, d, period, timeout, nil)
}

func (p *diagnosticPool) poll(ctx context.Context, a asset, d driver.Driver, period, timeout time.Duration, switches *switchCollection) (diagnosticSample, error) {
	p.mu.Lock()
	e := p.entries[a.ID]
	if p.entries == nil || (e != nil && e.revision > a.Revision) {
		p.mu.Unlock()
		return diagnosticSample{}, context.Canceled
	}
	if e == nil || e.revision != a.Revision || e.credential != a.CredentialID || e.switches != switches {
		p.drop(a.ID)
		e = &diagnosticEntry{revision: a.Revision, credential: a.CredentialID, switches: switches,
			retain: len(p.entries)-p.dedicated < maxRetainedSamplers}
		if switches != nil {
			e.retain = true
			p.dedicated++
		}
		p.entries[a.ID] = e
	} else {
		e.expiry.Stop()
	}
	var expiry *time.Timer
	expiry = time.AfterFunc(p.idle, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.entries[a.ID] == e && e.expiry == expiry {
			p.drop(a.ID)
		}
	})
	e.expiry = expiry
	now := time.Now()
	// A zero next deadline denotes an in-flight read.
	// Background Onyx reads are serialized by the scheduler. A delayed
	// response must not satisfy the following tick from the browser cache.
	scheduled := (switches != nil || driver.ModelDriver(a.Driver) == driver.NvidiaSN2010 && period == time.Second) && e.backoff == 0
	if switches != nil && e.backoff != 0 && now.Before(e.next) {
		p.mu.Unlock()
		return diagnosticSample{}, errSwitchBackoff
	}
	if e.result == nil || (!e.next.IsZero() && (scheduled || !now.Before(e.next))) {
		if e.read == nil {
			e.life, e.cancel = context.WithCancel(context.Background())
		}
		e.result = &diagnosticResult{done: make(chan struct{})}
		e.next = time.Time{}
		// Allow for browser timer jitter around the next polling boundary.
		go p.collect(e, d, period, now.Add(period-period/10), timeout)
	}
	result := e.result
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return diagnosticSample{}, ctx.Err()
	case <-result.done:
		return result.sample, result.err
	}
}

type batchSampler interface {
	OpenDiagnosticBatch(context.Context) (func() ([]driver.Snapshot, error), error)
}

func (p *diagnosticPool) openReader(e *diagnosticEntry, d driver.Driver, period time.Duration) (func() (diagnosticSample, error), error) {
	if b, ok := d.(batchSampler); ok && period == time.Second && e.retain {
		read, err := b.OpenDiagnosticBatch(e.life)
		if err != nil {
			return nil, err
		}
		return func() (diagnosticSample, error) {
			frames, err := read()
			if err != nil {
				return diagnosticSample{}, err
			}
			if len(frames) == 0 {
				return diagnosticSample{}, errors.New("empty diagnostic batch")
			}
			last := len(frames) - 1
			out := diagnosticFrom(frames[last], e.revision)
			out.ReportIntervalMS = (3 * period).Milliseconds()
			for _, f := range frames[:last] {
				out.Previous = append(out.Previous, diagnosticFrom(f, e.revision))
			}
			return out, nil
		}, nil
	}
	open := p.open
	if e.switches != nil {
		select {
		case e.switches.connect <- struct{}{}:
			defer func() { <-e.switches.connect }()
		case <-e.life.Done():
			return nil, e.life.Err()
		default:
			return nil, errSwitchConnecting
		}
		if sampler, ok := d.(scheduledSampler); ok {
			open = func(ctx context.Context, _ driver.Driver) (func() (driver.Snapshot, error), error) {
				read, refresh, err := sampler.OpenScheduledSampler(ctx)
				e.refresh, e.refreshAt = refresh, time.Now().Add(15*time.Second)
				return read, err
			}
		}
	}
	read, err := open(e.life, d)
	if err != nil {
		return nil, err
	}
	return func() (diagnosticSample, error) {
		s, err := read()
		// A failed second command still leaves a usable Ethernet sample.
		// Keep its error so collect discards the broken CLI session.
		if err != nil && (e.switches == nil || s.PFCTime.IsZero()) {
			return diagnosticSample{}, err
		}
		s.Time = s.CounterTime
		if s.Time.IsZero() {
			s.Time = time.Now().UTC()
		}
		out := diagnosticFrom(s, e.revision)
		if e.switches != nil && !s.CounterEnd.IsZero() {
			out.Commands = &commandTimes{s.CounterEnd, s.PFCTime, s.PFCEnd}
			out.PFCMissing = err != nil
		}
		return out, err
	}, nil
}

func (p *diagnosticPool) collect(e *diagnosticEntry, d driver.Driver, period time.Duration, next time.Time, timeout time.Duration) {
	result := e.result
	timer := time.AfterFunc(timeout, e.cancel)
	var s diagnosticSample
	var err error
	reconnect := e.read == nil && e.switches != nil
	if e.read == nil {
		e.read, err = p.openReader(e, d, period)
	}
	if err == nil {
		s, err = e.read()
		s.Reset = reconnect
	}
	if !timer.Stop() {
		err = context.DeadlineExceeded
	} else if e.life.Err() != nil {
		err = e.life.Err()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil || !e.retain {
		e.cancel()
		e.read = nil
		e.refresh = nil
	}
	if errors.Is(err, errSwitchConnecting) {
		e.backoff = 0
	} else if err != nil {
		e.backoff = min(30*time.Second, max(time.Second, e.backoff*2))
		next = time.Now().Add(e.backoff)
		if e.switches != nil {
			next = next.Add(switchJitter(e.backoff))
		}
	} else {
		e.backoff = 0
	}
	e.next = next
	result.sample, result.err = s, err
	close(result.done)
}
