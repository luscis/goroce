package controller

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

type syncFixture func(context.Context) (driver.Snapshot, error)

func (f syncFixture) Capabilities() driver.Capabilities                     { return driver.Capabilities{} }
func (f syncFixture) Snapshot(ctx context.Context) (driver.Snapshot, error) { return f(ctx) }

func syncController(t *testing.T, path string, f syncFixture) (inventory, http.Handler) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	i := inventory{db: db, legacy: true, diagnosticsPool: newDiagnosticPool(),
		syncer: &deviceSync{interval: 5 * time.Minute, parallel: 1},
		open:   func(mode, target string) (driver.Driver, error) { return f, nil }}
	t.Cleanup(i.diagnosticsPool.close)
	h, err := i.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	return i, h
}

func TestSyncCachedObservations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.db")
	raw := scenario{name: "dual", cards: 2}.fixtures()["node-1"].snap
	on := true
	counter := uint64(1<<53 + 1)
	raw.Interfaces[0].Counters = map[string]*uint64{"rx_bytes": &counter}
	raw.Interfaces[0].QoS = &driver.QoS{NP: &on}
	reads := 0
	var failure error
	read := func(context.Context) (driver.Snapshot, error) {
		reads++
		raw.Time = time.Now().UTC()
		return raw, failure
	}
	i, h := syncController(t, path, read)
	scenarioCall(t, h, "POST", "devices", map[string]string{"Name": "node-001", "Driver": "linux-ssh", "Target": "node"}, nil)
	ctx := context.Background()
	run := func(full bool) {
		t.Helper()
		jobs, err := i.syncJobs(ctx)
		if err != nil || len(jobs) != 1 {
			t.Fatal(jobs, err)
		}
		jobs[0].full = full
		i.syncDevice(ctx, jobs[0])
	}
	get := func() asset {
		var list []asset
		scenarioCall(t, h, "GET", "devices", nil, &list)
		return list[0]
	}
	if node := get(); node.ConnectionStatus != "unverified" || node.AccessMethod != accessSSH || node.Driver != driver.LinuxSSH {
		t.Fatalf("unexpected direct SSH identity: %+v", node)
	}
	run(true)
	first := get()
	if first.ConnectionStatus != "connected" || first.Snapshot == nil || first.Sync == nil || first.Sync.Failed || first.Revision != 1 {
		t.Fatalf("first scan: %+v", first)
	}
	counter++
	raw.Hardware.Disks[0].Free--
	run(true)
	if next := get(); next.Revision != first.Revision || *next.Snapshot.Interfaces[0].Counters["rx_bytes"] != counter {
		t.Fatal("traffic invalidated the device revision or was not saved")
	}
	counter++
	run(false)
	var diag diagnosticSample
	var q qosReading
	for range 2 {
		scenarioCall(t, h, "GET", "devices/1/diagnostics", nil, &diag)
		scenarioCall(t, h, "GET", "devices/1/qos", nil, &q)
		if diag.Stale || *diag.Interfaces[0].Counters["rx_bytes"] != "9007199254740995" || !q.Cached || !*q.Ports["enp1s0f0"].NP {
			t.Fatal(diag, q)
		}
	}
	if reads != 3 {
		t.Fatal("opening detail contacted the device", reads)
	}
	diag.ReportIntervalMS = 3000
	i.syncer.samples.Store(first.ID, diag)
	run(true)
	if v, ok := i.syncer.samples.Load(first.ID); !ok || !v.(diagnosticSample).Time.Equal(diag.Time) || v.(diagnosticSample).ReportIntervalMS != 3000 {
		t.Fatal("inventory refresh replaced the active batch")
	}
	on = false
	q = qosReading{}
	scenarioCall(t, h, "GET", "devices/1/qos?refresh=1", nil, &q)
	if q.Cached || *q.Ports["enp1s0f0"].NP || reads != 5 {
		t.Fatal("explicit refresh missed", q)
	}
	failure = errors.New("offline")
	run(false)
	run(true)
	scenarioCall(t, h, "GET", "devices/1/diagnostics", nil, &diag)
	if !diag.Stale || *diag.Interfaces[0].Counters["rx_bytes"] != "9007199254740995" {
		t.Fatal("lost last sample")
	}
	i.db.Close()
	i, h = syncController(t, path, read)
	scenarioCall(t, h, "GET", "devices/1/qos", nil, &q)
	if !q.Cached || *q.Ports["enp1s0f0"].NP || reads != 7 {
		t.Fatal("lost QoS cache on restart", q)
	}
	if a := get(); a.ConnectionStatus != "offline" || !a.Sync.Failed || !*a.Snapshot.Interfaces[0].QoS.NP || a.Revision != first.Revision {
		t.Fatal("failed refresh replaced snapshot", a)
	}
	failure = nil
	raw.Neighbors = nil
	run(true)
	if a := get(); a.ConnectionStatus != "connected" || a.Sync.Failed || len(a.Snapshot.Neighbors) != 0 || a.Revision != first.Revision+1 {
		t.Fatal("recovery or topology revision", a)
	}
	scenarioCall(t, h, "DELETE", "devices/1", nil, nil)
	var count int
	if err := i.db.QueryRow("SELECT count(*) FROM device_sync").Scan(&count); err != nil || count != 0 {
		t.Fatal("orphaned cache", count, err)
	}
}

func TestSyncScheduler(t *testing.T) {
	var reads atomic.Int32
	var active atomic.Int32
	done := make(chan struct{})
	read := func(ctx context.Context) (driver.Snapshot, error) {
		if active.Add(1) > 1 {
			t.Error("exceeded parallelism")
		}
		defer active.Add(-1)
		if reads.Add(1) == 4 {
			close(done)
			<-ctx.Done()
			return driver.Snapshot{}, ctx.Err()
		}
		return driver.Snapshot{Time: time.Now(), Interfaces: []driver.Interface{{Name: "Eth1/1", State: "up"}}}, nil
	}
	i, h := syncController(t, ":memory:", read)
	for _, target := range []string{"leaf-a0", "leaf-a1"} {
		scenarioCall(t, h, "POST", "devices", map[string]string{"Name": target, "Driver": "nxos-ssh", "Target": target}, nil)
	}
	scenarioCall(t, h, "POST", "devices", map[string]string{"Name": "node-001", "Driver": "linux-ssh", "AccessMethod": accessJoin, "Target": "192.0.2.1"}, nil)
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "registrar", "Days": 1, "Permissions": []string{"devices"}}, 201, &key)
	qosCall(t, h, "POST", "devices", key.Token, map[string]string{"Name": "leaf-b0", "Driver": "nxos-ssh", "Target": "leaf-b0"}, 200, nil)
	jobs, err := i.syncJobs(context.Background())
	if err != nil || len(jobs) != 2 || !jobs[0].full || !jobs[1].full {
		t.Fatal(jobs, err)
	}
	stop := i.startSync()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		stop()
		t.Fatal("no unattended samples")
	}
	stop()
	if active.Load() != 0 {
		t.Fatal("worker left running")
	}
	jobs, err = i.syncJobs(context.Background())
	if err != nil || len(jobs) != 2 || jobs[0].full || jobs[1].full {
		t.Fatal("refresh not throttled", jobs, err)
	}
	var q qosReading
	scenarioCall(t, h, "GET", "devices/1/qos", nil, &q)
	if !q.Cached || len(q.Ports) != 1 || reads.Load() != 4 {
		t.Fatal("switch cache", q)
	}
}

func TestSyncRejectsReplacedTarget(t *testing.T) {
	var i inventory
	var h http.Handler
	i, h = syncController(t, ":memory:", func(ctx context.Context) (driver.Snapshot, error) {
		scenarioCall(t, h, "PUT", "devices/1", map[string]string{"Name": "leaf-a0", "Driver": "nxos-ssh", "Target": "new"}, nil)
		return driver.Snapshot{Time: time.Now(), Hostname: "obsolete"}, nil
	})
	scenarioCall(t, h, "POST", "devices", map[string]string{"Name": "leaf-a0", "Driver": "nxos-ssh", "Target": "old"}, nil)
	jobs, err := i.syncJobs(context.Background())
	if err != nil || len(jobs) != 1 {
		t.Fatal(jobs, err)
	}
	i.syncDevice(context.Background(), jobs[0])
	i.syncDevice(context.Background(), jobs[0])
	var list []asset
	scenarioCall(t, h, "GET", "devices", nil, &list)
	if list[0].Target != "new" || list[0].Snapshot != nil || list[0].Sync != nil || list[0].Revision != 1 {
		t.Fatal("stale job updated replacement", list)
	}
}

func TestSyncLabTimeOrder(t *testing.T) {
	s := driver.Snapshot{LLDP: "simulated", Interfaces: []driver.Interface{{Name: "eth0"}}}
	i, h := syncController(t, ":memory:", func(context.Context) (driver.Snapshot, error) { return s, nil })
	scenarioCall(t, h, "POST", "devices", map[string]string{"Name": "node-001", "Driver": "linux-ssh", "Target": "node"}, nil)
	i.syncer.lab = newMonitor(nil)
	ctx := context.Background()
	i.syncDevice(ctx, syncJob{id: 1, full: true})
	read := func() diagnosticSample {
		v, ok := i.syncer.samples.Load(int64(1))
		if !ok {
			t.Fatal("no diagnostics")
		}
		return v.(diagnosticSample)
	}
	first := read()
	job := syncJob{id: 1, revision: first.Revision}
	for _, offset := range []time.Duration{-38 * time.Millisecond, time.Second} {
		at := first.Time.Add(offset)
		i.syncer.lab.latest["node-001"] = []metric{{Time: at, reading: reading{Port: "eth0", Counters: map[string]uint64{"rx_bytes": 10}}}}
		i.syncDevice(ctx, job)
		want := first.Time
		if offset > 0 {
			want = at
		}
		if got := read(); got.Stale || !got.Time.Equal(want) {
			t.Fatalf("lab clock: got %v, want %v", got.Time, want)
		}
	}
	job.full = true
	i.syncDevice(ctx, job)
	if !read().Time.Equal(first.Time.Add(time.Second)) {
		t.Fatal("inventory scan replaced lab counters")
	}
}

func TestSyncLabSamples(t *testing.T) {
	s := driver.Snapshot{LLDP: "simulated", Interfaces: []driver.Interface{{Name: "eth0"}}}
	now := time.Now()
	row := metric{Time: now, reading: reading{Port: "eth0", Peer: "leaf-a0", Remote: "Eth1/1", Counters: map[string]uint64{"rx_bytes": 1<<53 + 1}}}
	out, err := simulatedDiagnostics(s, 7, []metric{row})
	if err != nil || out.Revision != 7 || !out.Time.Equal(now) || out.Neighbors[0].Remote != "leaf-a0" || *out.Interfaces[0].Counters["rx_bytes"] != "9007199254740993" {
		t.Fatal(out, err)
	}
	row.Counters = nil
	if _, err := simulatedDiagnostics(s, 7, []metric{row}); err == nil {
		t.Fatal("missing telemetry treated as fresh")
	}
}

func TestSyncParallelLimit(t *testing.T) {
	if err := Serve(flag.NewFlagSet("serve", flag.ContinueOnError), []string{"-sync-parallel", "33", "-port", "0"}); err == nil || !strings.Contains(err.Error(), "1–32") {
		t.Fatal(err)
	}
	if err := Serve(flag.NewFlagSet("serve", flag.ContinueOnError), []string{"-sync-parallel", "32", "-port", "0"}); err == nil || err.Error() != "invalid port" {
		t.Fatal(err)
	}
}

func TestOnyxSlowReadDoesNotSkipNextTick(t *testing.T) {
	var reads, active atomic.Int32
	started := make(chan time.Time, 2)
	inv, _ := syncController(t, ":memory:", func(ctx context.Context) (driver.Snapshot, error) {
		if active.Add(1) != 1 {
			t.Error("overlapping Onyx commands")
		}
		defer active.Add(-1)
		n := reads.Add(1)
		if n <= 2 {
			started <- time.Now()
		}
		if n == 1 {
			select {
			case <-time.After(1200 * time.Millisecond):
			case <-ctx.Done():
				return driver.Snapshot{}, ctx.Err()
			}
		}
		return driver.Snapshot{Interfaces: []driver.Interface{{Name: "Eth1/1"}}}, nil
	})
	inv.syncer.diagnosticInterval = time.Second
	inv.syncer.parallel = 2
	if _, err := inv.db.Exec("INSERT INTO devices(name,driver,target) VALUES('leaf-1','onyx-ssh','switch')"); err != nil {
		t.Fatal(err)
	}
	if _, err := inv.db.Exec("INSERT INTO device_sync(device,attempted) VALUES(1,?)", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	stop := inv.startSync()
	defer stop()
	next := func() time.Time {
		select {
		case at := <-started:
			return at
		case <-time.After(4 * time.Second):
			t.Fatal("missing poll")
			return time.Time{}
		}
	}
	first := next()
	if elapsed := next().Sub(first); elapsed >= 1800*time.Millisecond {
		t.Fatalf("lost a poll: %v", elapsed)
	}
}

type slowOnyxInventory struct {
	syncFixture
	polls chan time.Time
}

func (d slowOnyxInventory) SampleInterfaces(ctx context.Context) (driver.Snapshot, error) {
	select {
	case d.polls <- time.Now():
	case <-ctx.Done():
		return driver.Snapshot{}, ctx.Err()
	}
	return driver.Snapshot{LLDP: "diagnostic-only", Interfaces: []driver.Interface{{Name: "Eth1/1"}}}, nil
}

func TestOnyxInventoryDoesNotInterruptDiagnostics(t *testing.T) {
	inv, _ := syncController(t, ":memory:", nil)
	inv.syncer.parallel = 2
	inv.syncer.diagnosticInterval = 2 * time.Second
	started, finish := make(chan struct{}, 1), make(chan struct{})
	d := slowOnyxInventory{polls: make(chan time.Time, 4), syncFixture: func(ctx context.Context) (driver.Snapshot, error) {
		started <- struct{}{}
		select {
		case <-finish:
		case <-ctx.Done():
			return driver.Snapshot{}, ctx.Err()
		}
		return driver.Snapshot{Interfaces: []driver.Interface{{Name: "Eth1/1"}}}, nil
	}}
	inv.open = func(_, _ string) (driver.Driver, error) { return d, nil }
	if _, err := inv.db.Exec(`INSERT INTO devices(name,driver,target,snapshot) VALUES('leaf-1','onyx-ssh','switch','{"Interfaces":[{"Name":"Eth1/1"}]}');
	INSERT INTO device_sync(device,attempted) VALUES(1,1)`); err != nil {
		t.Fatal(err)
	}
	inv.syncer.samples.Store(int64(1), diagnosticSample{Time: time.Now().Add(-time.Minute)})
	stop := inv.startSync()
	defer stop()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no inventory read")
	}
	for range 2 {
		select {
		case <-d.polls:
		case <-time.After(3 * time.Second):
			t.Fatal("inventory blocked a diagnostic interval")
		}
	}
	close(finish)
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if _, busy := inv.syncer.scans.Load(int64(1)); !busy {
			v, _ := inv.syncer.samples.Load(int64(1))
			if sample := v.(diagnosticSample); sample.Revision != 0 || sample.LLDP != "diagnostic-only" {
				t.Fatal("inventory replaced the newer diagnostic sample")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("inventory did not complete")
}
