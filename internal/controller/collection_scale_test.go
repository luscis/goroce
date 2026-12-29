package controller

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

// Opt-in scheduler test. No network or live inventory is used. Timings model
// occupied workers, not the CPU cost of SSH and counter parsing.
type timedSwitch struct {
	completed atomic.Int64
	latency   time.Duration
}

func (*timedSwitch) Capabilities() driver.Capabilities { return driver.Capabilities{Transport: "ssh"} }
func (d *timedSwitch) Snapshot(ctx context.Context) (driver.Snapshot, error) {
	select {
	case <-ctx.Done():
		return driver.Snapshot{}, ctx.Err()
	case <-time.After(d.latency):
	}
	d.completed.Add(1)
	return driver.Snapshot{Time: time.Now()}, nil
}
func (d *timedSwitch) OpenInterfaceSampler(ctx context.Context) (func() (driver.Snapshot, error), error) {
	return func() (driver.Snapshot, error) { return d.Snapshot(ctx) }, nil
}

type timedServer struct{ timedSwitch }

func (d *timedServer) OpenDiagnosticBatch(ctx context.Context) (func() ([]driver.Snapshot, error), error) {
	return func() ([]driver.Snapshot, error) {
		s, err := d.Snapshot(ctx)
		if err != nil {
			return nil, err
		}
		now := s.Time
		return []driver.Snapshot{{Time: now.Add(-2 * time.Second)}, {Time: now.Add(-time.Second)}, {Time: now}}, nil
	}, nil
}

func TestCollectionCapacity(t *testing.T) {
	testCapacity(t, time.Second, [][2]int{{16, 112}, {24, 104}, {25, 103}, {26, 102}, {27, 101}, {28, 100}, {30, 98}, {32, 96}, {32, 0}, {40, 88}, {0, 128}})
}

func TestCollectionCapacityTwoSeconds(t *testing.T) {
	testCapacity(t, 2*time.Second, [][2]int{{24, 104}, {32, 96}, {40, 88}, {48, 80}, {56, 72}, {64, 64}, {64, 0}, {0, 128}})
}

func testCapacity(t *testing.T, period time.Duration, sizes [][2]int) {
	if os.Getenv("GOROCE_COLLECTION_SCALE") != "1" {
		t.Skip("set GOROCE_COLLECTION_SCALE=1 to run the timed scheduler exercise")
	}
	switchTarget, serverTarget := int64(30), int64(30)
	if period == time.Second {
		switchTarget, serverTarget = 60, 20
	}
	for _, size := range sizes {
		ns, nh := size[0], size[1]
		t.Run(fmt.Sprintf("%d-switches-%d-servers", ns, nh), func(t *testing.T) {
			t.Parallel()
			inv, _ := syncController(t, ":memory:", nil)
			inv.syncer.parallel = 32
			inv.syncer.diagnosticInterval = period
			targets := make(map[string]driver.Driver)
			counters := make([]*atomic.Int64, ns+nh)
			for k := range counters {
				name, mode := fmt.Sprintf("device-%d", k), "onyx-ssh"
				if k < ns {
					d := &timedSwitch{latency: 950 * time.Millisecond}
					targets[name] = d
					counters[k] = &d.completed
				} else {
					d := &timedServer{timedSwitch{latency: 100 * time.Millisecond}}
					targets[name] = d
					counters[k] = &d.completed
					mode = driver.LinuxSSH
				}
				if _, err := inv.db.Exec("INSERT INTO devices(name,driver,target) VALUES(?,?,?)", name, mode, name); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := inv.db.Exec("INSERT INTO device_sync(device,attempted) SELECT id,? FROM devices", time.Now().UnixMilli()); err != nil {
				t.Fatal(err)
			}
			inv.open = func(_, target string) (driver.Driver, error) { return targets[target], nil }
			stop := inv.startSync()
			time.Sleep(3 * time.Second)
			for _, c := range counters {
				c.Swap(0)
			}
			time.Sleep(60 * time.Second)
			for _, part := range []struct {
				kind   string
				counts []*atomic.Int64
				want   int64
			}{{"switch", counters[:ns], switchTarget}, {"server", counters[ns:], serverTarget}} {
				if len(part.counts) == 0 {
					continue
				}
				var total, met int64
				low, high := int64(100), int64(0)
				for _, c := range part.counts {
					n := c.Load()
					total += n
					low = min(n, low)
					high = max(n, high)
					if n >= part.want {
						met++
					}
				}
				t.Logf("%s in 60s: %d/%d met target, mean %.2f reports, range %d-%d", part.kind, met, len(part.counts), float64(total)/float64(len(part.counts)), low, high)
				if total == 0 {
					t.Error("no samples collected")
				}
			}
			stop()
		})
	}
}
