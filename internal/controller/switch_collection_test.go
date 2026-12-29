package controller

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

type scheduledFixture struct {
	timedSwitch
	mu     sync.Mutex
	starts []time.Time
	opens  atomic.Int32
}

func (f *scheduledFixture) OpenInterfaceSampler(ctx context.Context) (func() (driver.Snapshot, error), error) {
	f.opens.Add(1)
	return func() (driver.Snapshot, error) {
		start := time.Now()
		f.mu.Lock()
		f.starts = append(f.starts, start)
		f.mu.Unlock()
		s, err := f.Snapshot(ctx)
		if err != nil {
			return s, err
		}
		s.CounterTime = start
		for n := 1; n <= 64; n++ {
			value := uint64(f.completed.Load())*10000 + uint64(n)
			s.Interfaces = append(s.Interfaces, driver.Interface{Name: fmt.Sprintf("Eth1/%d", n), State: "up", Speed: "25G",
				Counters: map[string]*uint64{"rx_bytes": &value, "tx_bytes": &value, "tx_prio3_pause": &value}})
		}
		return s, nil
	}, nil
}

func addSwitchFixture(t *testing.T, i inventory, n int, mode string) int64 {
	t.Helper()
	name := fmt.Sprintf("device-%d", n)
	res, err := i.db.Exec("INSERT INTO devices(name,driver,target) VALUES(?,?,?)", name, mode, name)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.db.Exec("INSERT INTO device_sync(device,attempted) VALUES(?,?)", id, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	return id
}

// Measure actual command starts in a common 60-second window. An arbitrary
// finish-time boundary can hide a late device or count the next round twice.
func TestSwitchCollectionScale(t *testing.T) {
	if os.Getenv("GOROCE_COLLECTION_SCALE") != "1" {
		t.Skip("set GOROCE_COLLECTION_SCALE=1")
	}
	i, _ := syncController(t, ":memory:", nil)
	i.syncer.switches = newSwitchCollection()
	i.syncer.parallel = 32
	i.syncer.diagnosticInterval = 2 * time.Second
	targets := map[string]driver.Driver{}
	var switches []*scheduledFixture
	for n := 0; n < 128; n++ {
		mode := "onyx-ssh"
		if n%2 == 1 {
			mode = driver.NvidiaSN2010
		}
		addSwitchFixture(t, i, n, mode)
		d := &scheduledFixture{timedSwitch: timedSwitch{latency: 1350 * time.Millisecond}}
		targets[fmt.Sprintf("device-%d", n)] = d
		switches = append(switches, d)
	}
	for n := 128; n < 256; n++ {
		addSwitchFixture(t, i, n, driver.LinuxSSH)
		targets[fmt.Sprintf("device-%d", n)] = &timedServer{timedSwitch{latency: 100 * time.Millisecond}}
	}
	i.open = func(_, target string) (driver.Driver, error) { return targets[target], nil }
	stop := i.startSync()
	start := time.Now().Add(4 * time.Second)
	end := start.Add(time.Minute)
	completions := func() (int, int) {
		completed, onTime := 0, 0
		i.syncer.switches.targets.Range(func(_, value any) bool {
			target := value.(*switchTarget)
			target.mu.Lock()
			completed += int(target.quality.Completed)
			onTime += int(target.quality.OnTime)
			target.mu.Unlock()
			return true
		})
		return completed, onTime
	}
	time.Sleep(time.Until(start.Add(1600 * time.Millisecond)))
	before, beforeOnTime := completions()
	time.Sleep(time.Until(end.Add(1600 * time.Millisecond)))
	after, afterOnTime := completions()
	i.diagnosticsPool.mu.Lock()
	retained := i.diagnosticsPool.dedicated
	other := 0
	for _, e := range i.diagnosticsPool.entries {
		if e.switches == nil && e.retain {
			other++
		}
	}
	i.diagnosticsPool.mu.Unlock()
	stop()
	if retained != 128 || other != 128 {
		t.Errorf("retained %d switches and %d servers", retained, other)
	}
	var jitter []time.Duration
	total, met := 0, 0
	for n, d := range switches {
		d.mu.Lock()
		starts := slices.Clone(d.starts)
		d.mu.Unlock()
		count := 0
		for k, at := range starts {
			if at.Before(start) || !at.Before(end) {
				continue
			}
			count++
			if k > 0 {
				jitter = append(jitter, (at.Sub(starts[k-1]) - 2*time.Second).Abs())
			}
		}
		total += count
		if count >= 30 {
			met++
		}
		v, ok := i.syncer.samples.Load(int64(n + 1))
		if !ok || len(v.(diagnosticSample).Interfaces) != 64 || d.opens.Load() != 1 {
			t.Errorf("device %d missing ports or reconnected", n)
		}
	}
	if len(jitter) == 0 {
		t.Fatal("no intervals")
	}
	slices.Sort(jitter)
	p95, p99 := jitter[len(jitter)*95/100], jitter[len(jitter)*99/100]
	t.Logf("60s, 128 switches x 64 ports + 128 servers: %d/3840 starts, %d/128 reached 30, jitter P95 %v P99 %v max %v", total, met, p95, p99, jitter[len(jitter)-1])
	t.Logf("60s completion window: %d completed, %d on time", after-before, afterOnTime-beforeOnTime)
	if total < 3821 || afterOnTime-beforeOnTime < 3821 || p95 > 100*time.Millisecond || p99 > 250*time.Millisecond {
		t.Error("collection budget exceeded")
	}
}

func TestSwitchCollectionDefaults(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"default", nil, "true"},
		{"shared queue", []string{"-switch-collection=false"}, "false"},
		{"background disabled", []string{"-sync-interval=0"}, "true"},
		{"both disabled", []string{"-sync-interval=0", "-switch-collection=false"}, "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := flag.NewFlagSet("serve", flag.ContinueOnError)
			// Stop before opening a database or listener.
			err := Serve(fs, append(tc.args, "-port=0"))
			if err == nil || err.Error() != "invalid port" {
				t.Fatalf("unexpected startup validation: %v", err)
			}
			if got := fs.Lookup("switch-collection").Value.String(); got != tc.want {
				t.Fatalf("switch-collection = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestSwitchCollectionConfigAndPhases(t *testing.T) {
	if err := Serve(flag.NewFlagSet("serve", flag.ContinueOnError), []string{"-switch-collection", "-sync-interval=0", "-port=0"}); err == nil || err.Error() != "switch collection requires background sync" {
		t.Fatal(err)
	}
	start := time.Now()
	for k := 0; k < 128; k++ {
		next := switchPhase(start, start, k, 2*time.Second)
		if next.Sub(start) != time.Duration(k)*15625*time.Microsecond || switchPhase(start, next.Add(time.Millisecond), k, 2*time.Second) != next.Add(2*time.Second) {
			t.Fatal(k, next)
		}
	}
	i, _ := syncController(t, ":memory:", nil)
	i.syncer.switches = newSwitchCollection()
	for k := 0; k < 129; k++ {
		addSwitchFixture(t, i, k, "onyx-ssh")
	}
	addSwitchFixture(t, i, 129, driver.LinuxSSH)
	jobs, err := i.syncJobs(context.Background())
	if err != nil || len(jobs) != 130 {
		t.Fatal(len(jobs), err)
	}
	for k, j := range jobs {
		if j.dedicated != (k < 128) {
			t.Fatal(j)
		}
	}
}

func TestSwitchCollectionIsolation(t *testing.T) {
	i, _ := syncController(t, ":memory:", nil)
	i.syncer.switches = newSwitchCollection()
	id := addSwitchFixture(t, i, 1, "onyx-ssh")
	second := addSwitchFixture(t, i, 2, driver.NvidiaSN2010)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	jobs, err := i.syncJobs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	one, two := &switchTarget{job: jobs[0]}, &switchTarget{job: jobs[1], slot: 1}
	entered, unblock := make(chan struct{}), make(chan struct{})
	var once sync.Once
	slow := syncFixture(func(ctx context.Context) (driver.Snapshot, error) {
		once.Do(func() { close(entered) })
		select {
		case <-ctx.Done():
			return driver.Snapshot{}, ctx.Err()
		case <-unblock:
			return driver.Snapshot{}, nil
		}
	})
	fast := &scheduledFixture{}
	i.open = func(_, target string) (driver.Driver, error) {
		if target == "device-1" {
			return slow, nil
		}
		return fast, nil
	}
	var blocked, reads sync.WaitGroup
	start := time.Now()
	i.trySwitchRead(ctx, one, start, 1, 2*time.Second, 3*time.Second, &blocked)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("read not started")
	}
	i.trySwitchRead(ctx, one, start, 2, 2*time.Second, 3*time.Second, &blocked)
	for _, seq := range []uint64{1, 2, 3, 4, 5, 7} {
		i.trySwitchRead(ctx, two, time.Now(), seq, 2*time.Second, 3*time.Second, &reads)
		reads.Wait()
		v, ok := i.syncer.samples.Load(second)
		if !ok {
			t.Fatal("slow switch delayed healthy switch")
		}
		s := v.(diagnosticSample)
		if s.Sequence != seq || s.Reset != (seq == 1 || seq == 7) || len(s.Previous) > 3 {
			t.Fatal(s.Sequence, s.Reset, len(s.Previous))
		}
		for _, prev := range s.Previous {
			if len(prev.Previous) != 0 {
				t.Fatal("history chain retained")
			}
		}
	}
	if _, err := i.db.Exec("UPDATE devices SET revision=revision+1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	close(unblock)
	blocked.Wait()
	if _, ok := i.syncer.samples.Load(id); ok || one.quality.Busy != 1 || one.quality.Changing != 1 {
		t.Fatal("stale read published", one.quality)
	}
	if fast.opens.Load() != 1 || two.quality.Completed != 6 {
		t.Fatal(fast.opens.Load(), two.quality)
	}
	i.syncer.gate.Lock()
	i.trySwitchRead(ctx, two, time.Now(), 8, 2*time.Second, time.Second, &reads)
	reads.Wait()
	i.syncer.gate.Unlock()
	if two.quality.Changing != 1 {
		t.Fatal("missed configuration gate")
	}
}

type switchCommandFixture struct {
	timedSwitch
	read    func() (driver.Snapshot, error)
	refresh func() error
}

func (f *switchCommandFixture) OpenScheduledSampler(ctx context.Context) (func() (driver.Snapshot, error), func() error, error) {
	return f.read, f.refresh, nil
}

func TestSwitchCollectionCommandFailure(t *testing.T) {
	i, h := syncController(t, ":memory:", nil)
	i.syncer.switches = newSwitchCollection()
	id := addSwitchFixture(t, i, 1, "onyx-ssh")
	ctx := context.Background()
	jobs, err := i.syncJobs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	target := &switchTarget{job: jobs[0]}
	c := i.syncer.switches
	c.targets.Store(id, target)
	var refreshes, reads int
	d := &switchCommandFixture{}
	d.read = func() (driver.Snapshot, error) {
		reads++
		at := time.Now()
		v := uint64(reads)
		s := driver.Snapshot{CounterTime: at, CounterEnd: at, PFCTime: at, PFCEnd: at,
			Interfaces: []driver.Interface{{Name: "Eth1/1", Counters: map[string]*uint64{"rx_bytes": &v}}}}
		if reads == 3 {
			return s, fmt.Errorf("PFC command failed")
		}
		return s, nil
	}
	d.refresh = func() error {
		refreshes++
		v, _ := i.syncer.samples.Load(id)
		if v.(diagnosticSample).Sequence != 3 {
			t.Error("status refresh delayed counter publication")
		}
		return nil
	}
	i.open = func(_, target string) (driver.Driver, error) { return d, nil }
	run := func(n uint64) {
		target.quality.Planned = n
		i.readSwitch(ctx, target, time.Now(), n, 2*time.Second, time.Second)
	}
	for k := 0; k < cap(c.connect); k++ {
		c.connect <- struct{}{}
	}
	run(1)
	if reads != 0 || target.quality.ConnectBusy != 1 {
		t.Fatal("unbounded connection attempts")
	}
	<-c.connect
	run(2)
	p := i.diagnosticsPool
	p.mu.Lock()
	p.entries[id].refreshAt = time.Now().Add(-time.Second)
	p.mu.Unlock()
	run(3)
	run(4)
	run(5)
	if refreshes != 1 || reads != 3 || target.quality.Backoff != 1 {
		t.Fatal(refreshes, reads, target.quality)
	}
	var sample diagnosticSample
	scenarioCall(t, h, "GET", fmt.Sprintf("devices/%d/diagnostics", id), nil, &sample)
	if sample.Sequence != 4 || !sample.PFCMissing || sample.Stale || sample.Reset || sample.Collection == nil || sample.Collection.Failed != 1 || sample.Commands == nil || sample.PlannedAt == nil || sample.ReceivedAt == nil || *sample.Interfaces[0].Counters["rx_bytes"] != "3" {
		t.Fatal(sample)
	}
	p.mu.Lock()
	p.entries[id].next = time.Now()
	p.mu.Unlock()
	run(6)
	v, _ := i.syncer.samples.Load(id)
	if !v.(diagnosticSample).Reset {
		t.Fatal("reconnection reused the old baseline")
	}
}

func TestSwitchCollectionPFCClock(t *testing.T) {
	at := time.Unix(100, 0)
	x := metric{IsSwitch: true, Physical: &portObservation{}}
	read := func(value uint64, offset time.Duration) {
		at = at.Add(2 * time.Second)
		n := portSample(at, map[string]uint64{"rx_bytes": value, "tx_bytes": value, "tx_prio3_pause": value}).Interfaces[0]
		x = observeTimedPort(x, n, at, 2*time.Second, at.Add(offset))
	}
	read(1, 0)
	read(2, 1500*time.Millisecond)
	if x.PFC || !x.Physical.Bytes {
		t.Fatal("out-of-window PFC or lost byte delta")
	}
	read(3, 1500*time.Millisecond)
	if !x.PFC || x.PFCSend == nil {
		t.Fatal("missing PFC after two valid readings")
	}
}
