package controller

import (
	"context"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

// A shared sampler per device serves scheduled or on-demand reads. Limit
// retained sessions independently of concurrent reads on large inventories.
const maxRetainedSamplers = 128

type diagnosticPool struct {
	mu      sync.Mutex
	entries map[int64]*diagnosticEntry
	idle    time.Duration
	open    func(context.Context, driver.Driver) (func() (driver.Snapshot, error), error)
}

type diagnosticEntry struct {
	retain               bool
	revision, credential int64
	expiry               *time.Timer
	life                 context.Context
	cancel               context.CancelFunc
	read                 func() (driver.Snapshot, error)
	result               *diagnosticResult
	next                 time.Time
	backoff              time.Duration
}

type diagnosticResult struct {
	done   chan struct{}
	sample driver.Snapshot
	err    error
}

func newDiagnosticPool() *diagnosticPool {
	return &diagnosticPool{entries: make(map[int64]*diagnosticEntry), idle: time.Minute, open: driver.OpenInterfaceSampler}
}

func (p *diagnosticPool) drop(id int64) {
	if e := p.entries[id]; e != nil {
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

func (p *diagnosticPool) sample(ctx context.Context, a asset, d driver.Driver, period, timeout time.Duration) (driver.Snapshot, error) {
	p.mu.Lock()
	e := p.entries[a.ID]
	if p.entries == nil || (e != nil && e.revision > a.Revision) {
		p.mu.Unlock()
		return driver.Snapshot{}, context.Canceled
	}
	if e == nil || e.revision != a.Revision || e.credential != a.CredentialID {
		p.drop(a.ID)
		e = &diagnosticEntry{revision: a.Revision, credential: a.CredentialID, retain: len(p.entries) < maxRetainedSamplers}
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
	if e.result == nil || (!e.next.IsZero() && !now.Before(e.next)) {
		if e.read == nil {
			e.life, e.cancel = context.WithCancel(context.Background())
		}
		e.result = &diagnosticResult{done: make(chan struct{})}
		e.next = time.Time{}
		// Allow for browser timer jitter around the next polling boundary.
		go p.collect(e, d, now.Add(period-period/10), timeout)
	}
	result := e.result
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return driver.Snapshot{}, ctx.Err()
	case <-result.done:
		return result.sample, result.err
	}
}

func (p *diagnosticPool) collect(e *diagnosticEntry, d driver.Driver, next time.Time, timeout time.Duration) {
	result := e.result
	timer := time.AfterFunc(timeout, e.cancel)
	var s driver.Snapshot
	var err error
	if e.read == nil {
		e.read, err = p.open(e.life, d)
	}
	if err == nil {
		s, err = e.read()
	}
	if !timer.Stop() {
		err = context.DeadlineExceeded
	} else if e.life.Err() != nil {
		err = e.life.Err()
	}
	s.Time = time.Now().UTC()
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil || !e.retain {
		e.cancel()
		e.read = nil
	}
	if err != nil {
		e.backoff = min(30*time.Second, max(time.Second, e.backoff*2))
		next = time.Now().Add(e.backoff)
	} else {
		e.backoff = 0
	}
	e.next = next
	result.sample, result.err = s, err
	close(result.done)
}
