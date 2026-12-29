package controller

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

func TestDiagnosticPoolShare(t *testing.T) {
	p := newDiagnosticPool()
	defer p.close()
	var opens, reads atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	p.open = func(ctx context.Context, _ driver.Driver) (func() (driver.Snapshot, error), error) {
		opens.Add(1)
		return func() (driver.Snapshot, error) {
			if reads.Add(1) == 1 {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return driver.Snapshot{}, ctx.Err()
				}
			}
			return driver.Snapshot{}, nil
		}, nil
	}
	a := asset{ID: 1}
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { _, err := p.sample(ctx, a, nil, time.Second, time.Second); first <- err }()
	<-started
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	results := make(chan diagnosticSample, 12)
	for n := 0; n < cap(results); n++ {
		go func() { s, _ := p.sample(context.Background(), a, nil, time.Second, time.Second); results <- s }()
	}
	close(release)
	stamp := (<-results).Time
	for n := 1; n < cap(results); n++ {
		if s := <-results; stamp.IsZero() || s.Time != stamp {
			t.Fatal("did not share sample")
		}
	}
	p.mu.Lock()
	p.entries[a.ID].next = time.Now()
	p.mu.Unlock()
	if _, err := p.sample(context.Background(), a, nil, time.Second, time.Second); err != nil || opens.Load() != 1 || reads.Load() != 2 {
		t.Fatal("unexpected reconnect or sample count", err, opens.Load(), reads.Load())
	}
}

func TestDiagnosticPoolLifecycle(t *testing.T) {
	p := newDiagnosticPool()
	defer p.close()
	var sessions []context.Context
	p.open = func(ctx context.Context, _ driver.Driver) (func() (driver.Snapshot, error), error) {
		sessions = append(sessions, ctx)
		return func() (driver.Snapshot, error) { return driver.Snapshot{}, nil }, nil
	}
	a := asset{ID: 1, CredentialID: 4, Revision: 1}
	get := func() {
		t.Helper()
		if _, err := p.sample(context.Background(), a, nil, time.Second, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	get()
	a.Revision++
	get()
	if len(sessions) != 2 || sessions[0].Err() == nil {
		t.Fatal("revision reused old session")
	}
	p.invalidate(0, 4)
	if sessions[1].Err() == nil {
		t.Fatal("credential change left session open")
	}
	p.idle = 20 * time.Millisecond
	get()
	select {
	case <-sessions[2].Done():
	case <-time.After(time.Second):
		t.Fatal("idle session did not close")
	}
	get()
	p.close()
	if sessions[3].Err() == nil {
		t.Fatal("shutdown left session open")
	}
}

func TestDiagnosticPoolTimeoutAndRetry(t *testing.T) {
	p := newDiagnosticPool()
	defer p.close()
	var attempts int
	p.open = func(ctx context.Context, _ driver.Driver) (func() (driver.Snapshot, error), error) {
		attempts++
		if attempts == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return func() (driver.Snapshot, error) { return driver.Snapshot{}, nil }, nil
	}
	a := asset{ID: 1}
	for n := 0; n < 2; n++ {
		if _, err := p.sample(context.Background(), a, nil, time.Second, 20*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	}
	if attempts != 1 {
		t.Fatal("retried during backoff")
	}
	p.mu.Lock()
	p.entries[a.ID].next = time.Now()
	p.mu.Unlock()
	if _, err := p.sample(context.Background(), a, nil, time.Second, time.Second); err != nil || attempts != 2 {
		t.Fatal(err, attempts)
	}
}
