package controller

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

// Only the read API sees the union of the partitions. Each monitor owns its
// baselines, paths and congestion history, including in the all-environments view.
type monitorPartitions struct {
	mu         sync.RWMutex
	generation int64
	byName     map[string]*monitor
	devices    map[string]asset
}

func newMonitor(db *sql.DB) *monitor {
	return &monitor{db: db, expected: map[string]map[string]metric{}, latest: map[string][]metric{}}
}

func inMonitorScope(scope string, rows []metric) bool {
	return len(rows) > 0 && (scope == "" || rows[0].EnvironmentID == scope)
}

// Keep environment discovery off the hot path. Inventory revisions change
// for cabling edits, but not for background counter updates.
func (m *monitor) startPartitions(inv inventory) (func(), error) {
	_, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS monitor_generation(id INTEGER PRIMARY KEY, generation INTEGER);
	INSERT OR IGNORE INTO monitor_generation VALUES(1,1);`)
	if err != nil {
		return nil, err
	}
	for _, table := range []string{"devices", "environment_labels"} {
		for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
			when := ""
			if table == "devices" && op == "UPDATE" {
				when = " WHEN NEW.revision<>OLD.revision OR NEW.name<>OLD.name OR NEW.driver<>OLD.driver OR NEW.target<>OLD.target"
			}
			if _, err = m.db.Exec(fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS monitor_%s_%s AFTER %s ON %s%s BEGIN
				UPDATE monitor_generation SET generation=generation+1 WHERE id=1; END;`, table, op, op, table, when)); err != nil {
				return nil, err
			}
		}
	}
	if err := m.refreshPartitions(inv); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		var nextTraffic time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := m.refreshPartitions(inv); err != nil {
					log.Printf("Refresh monitor environments: %v", err)
					continue
				}
				m.readDiagnostics(inv, now.UTC())
				if !now.Before(nextTraffic) {
					m.recordTraffic(now)
					nextTraffic = now.Truncate(trafficInterval).Add(trafficInterval)
				}
			}
		}
	}()
	return func() { cancel(); <-done }, nil
}

func (m *monitor) refreshPartitions(inv inventory) error {
	p := m.partitions
	var gen int64
	if err := m.db.QueryRow("SELECT generation FROM monitor_generation WHERE id=1").Scan(&gen); err != nil {
		return err
	}
	p.mu.RLock()
	current := p.generation
	p.mu.RUnlock()
	if current >= gen {
		return nil
	}
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	view, err := inv.readEnvironments(tx)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.generation >= gen {
		return nil
	}
	m.repartition(inv, view)
	p.generation = gen
	return nil
}

func (m *monitor) repartition(inv inventory, view inventoryView) {
	p := m.partitions
	plan := inv.planned
	if plan == nil {
		plan = view.Fabric
	}
	ids := map[string]string{}
	plans := map[string]*fabric.Plan{}
	for _, g := range view.Environments {
		plans[g.ID] = &fabric.Plan{}
		for _, name := range g.Members {
			ids[name] = g.ID
		}
	}
	// Unattached devices have no inferred environment. Isolate them even
	// from one another while still reporting them in the aggregate.
	devices := map[string]asset{}
	for _, d := range view.Devices {
		if ids[d.Name] == "" {
			ids[d.Name] = memberKey(d)
			plans[memberKey(d)] = &fabric.Plan{}
		}
		devices[d.Name] = d
	}
	for _, sw := range plan.Switches {
		if sub := plans[ids[sw.Name]]; sub != nil {
			sub.Switches = append(sub.Switches, sw)
		}
	}
	for _, u := range plan.Uplinks {
		if sub := plans[ids[u.Leaf]]; sub != nil && ids[u.Leaf] == ids[u.Spine] {
			sub.Uplinks = append(sub.Uplinks, u)
		}
	}
	for _, h := range plan.Hosts {
		sub := plans[ids[h.Name]]
		if sub == nil {
			continue
		}
		host := h
		host.Connections = nil
		for _, c := range h.Connections {
			if ids[h.Name] == ids[c.Leaf] {
				host.Connections = append(host.Connections, c)
			}
		}
		sub.Hosts = append(sub.Hosts, host)
	}
	graph := indexLLDP(view.Devices)
	peers := map[endpoint]endpoint{}
	for local, peer := range graph.neighbors {
		if !graph.conflict[local] && !graph.conflict[peer] && ids[local.name] == ids[peer.name] && graph.neighbors[peer] == local {
			peers[local] = peer
		}
	}
	m.addObservedPaths(plans, ids, devices, peers)
	groups := map[string]*monitor{}
	for id, plan := range plans {
		group := newMonitor(m.db)
		group.mailer = m.mailer
		group.configure(*plan)
		groups[id] = group
	}
	next := map[string][]metric{}
	keepTraffic := map[string]bool{}
	byName := map[string]*monitor{}
	for name, id := range ids {
		group := groups[id]
		byName[name] = group
		d := devices[name]
		var rows []metric
		if m.endpoints[name] != 0 {
			// A boundary port still has local counters, even though the
			// cross-environment link is absent from the routing index.
			for _, port := range keys(m.expected[name]) {
				x := m.expected[name][port]
				x.EnvironmentID = id
				x.Expected = group.expected[name][port].Expected
				rows = append(rows, x)
			}
		} else if d.Snapshot != nil && d.ConnectionStatus != "pending" {
			for _, nic := range d.Snapshot.Interfaces {
				x := group.expected[name][nic.Name]
				x.Name, x.Port, x.DeviceID, x.EnvironmentID = name, nic.Name, d.ID, id
				x.IsSwitch = !strings.HasPrefix(d.Driver, "linux-")
				x.Physical = &portObservation{Speed: nic.Speed}
				x.Status = "采样中"
				peer := peers[endpoint{name, nic.Name}]
				x.Peer, x.Remote = peer.name, peer.port
				rows = append(rows, x)
			}
		}
		// Unrelated inventory changes must not reset other ports. A renamed,
		// moved or replaced device must never inherit a previous baseline.
		old := p.devices[name]
		if prev := p.byName[name]; prev != nil && old.ID == d.ID && old.Driver == d.Driver && old.AccessMethod == d.AccessMethod && old.Target == d.Target {
			keepTraffic[name] = len(rows) > 0 && inMonitorScope(id, prev.latest[name])
			before := map[string]metric{}
			for _, x := range prev.latest[name] {
				before[x.Port] = x
			}
			for j, x := range rows {
				y, ok := before[x.Port]
				if ok && x.Physical != nil && y.EnvironmentID != id {
					// Never use a cached reading from the old partition as
					// the first half of a rate calculation in the new one.
					rows[j].Time = y.Time
					continue
				}
				if !ok || y.EnvironmentID != id || y.Expected != x.Expected || y.Plane != x.Plane {
					continue
				}
				if x.Physical != nil && (y.Physical == nil || x.Peer != y.Peer || x.Remote != y.Remote || x.Physical.Speed != y.Physical.Speed) {
					continue
				}
				rows[j] = y
			}
		}
		// Refresh membership even when the port's sampling baseline was reused.
		if len(rows) > 0 && !rows[0].IsSwitch {
			ports := hcaPorts(d.Snapshot)
			for j := range rows {
				// A simulated fabric can run with only planned HCA links.
				rows[j].hca = ports[rows[j].Port] || (m.endpoints[name] != 0 && d.Snapshot == nil)
			}
		}
		// The monitor only needs the device identity and revision after
		// resolving the topology. Release the full inventory snapshots.
		if d.ID != 0 {
			devices[name] = asset{ID: d.ID, Revision: d.Revision, Driver: d.Driver, AccessMethod: d.AccessMethod, Target: d.Target}
		}
		group.latest[name] = rows
		if len(rows) > 0 {
			next[name] = rows
		}
	}
	p.byName, p.devices = byName, devices
	m.mu.Lock()
	m.latest = next
	for name := range m.deviceTraffic {
		if !keepTraffic[name] {
			delete(m.deviceTraffic, name)
		}
	}
	m.mu.Unlock()
}

// A controller can serve a planned lab and independently enrolled hardware.
// Use only reciprocal, globally unambiguous neighbors in the same environment.
// A device already in the plan keeps its original wiring, even on unused ports.
func (m *monitor) addObservedPaths(plans map[string]*fabric.Plan, ids map[string]string, devices map[string]asset, peers map[endpoint]endpoint) {
	unplanned := map[string]bool{}
	for name, d := range devices {
		if d.Snapshot != nil && d.ConnectionStatus != "pending" && m.endpoints[name] == 0 {
			unplanned[name] = true
		}
	}
	for _, plan := range plans {
		for _, sw := range plan.Switches {
			delete(unplanned, sw.Name)
		}
		for _, h := range plan.Hosts {
			delete(unplanned, h.Name)
		}
	}
	links := map[string]map[endpoint]endpoint{}
	for local, peer := range peers {
		if !unplanned[local.name] || !unplanned[peer.name] {
			continue
		}
		id := ids[local.name]
		if links[id] == nil {
			links[id] = map[endpoint]endpoint{}
		}
		links[id][local] = peer
	}
	members := map[string][]asset{}
	for _, name := range keys(unplanned) {
		id := ids[name]
		members[id] = append(members[id], devices[name])
	}
	for id, neighbors := range links {
		p := inferGraph(members[id], lldpGraph{neighbors: neighbors}, true)
		for i := range p.Switches {
			p.Switches[i].Plane = "LLDP-" + p.Switches[i].Plane
		}
		plan := plans[id]
		plan.Switches = append(plan.Switches, p.Switches...)
		plan.Hosts = append(plan.Hosts, p.Hosts...)
		plan.Uplinks = append(plan.Uplinks, p.Uplinks...)
	}
}

func (m *monitor) recordLab(name string, s sample, now time.Time) {
	p := m.partitions
	p.mu.RLock()
	defer p.mu.RUnlock()
	g := p.byName[name]
	if g == nil {
		return
	}
	for j, r := range s.Ports {
		if p.byName[r.Peer] != g {
			s.Ports[j].Peer, s.Ports[j].Remote = "", ""
		}
		for path := range r.PathTX {
			for _, hop := range strings.Split(path, " → ") {
				if device, _, _ := strings.Cut(hop, ":"); p.byName[device] != g {
					delete(r.PathTX, path)
					break
				}
			}
		}
	}
	g.record(name, s, now)
	m.shareRows(g, name)
}

func (m *monitor) shareRows(group *monitor, name string) {
	group.mu.RLock()
	rows := group.latest[name]
	group.mu.RUnlock()
	m.mu.Lock()
	m.latest[name] = rows
	m.mu.Unlock()
}

func (m *monitor) readDiagnostics(inv inventory, now time.Time) {
	if inv.syncer == nil {
		return
	}
	p := m.partitions
	p.mu.RLock()
	defer p.mu.RUnlock()
	for name, d := range p.devices {
		if m.endpoints[name] != 0 {
			continue
		}
		value, ok := inv.syncer.samples.Load(d.ID)
		if !ok {
			continue
		}
		s := value.(diagnosticSample)
		if s.Revision != d.Revision || s.Time.IsZero() {
			continue
		}
		g := p.byName[name]
		g.mu.RLock()
		prev := g.latest[name]
		g.mu.RUnlock()
		if len(prev) == 0 {
			continue
		}
		period, _ := inv.diagnosticTiming(d.Driver)
		stale := s.Stale || now.Sub(s.Time) > s.expiry(period)
		if stale {
			if prev[0].Physical.Stale {
				continue
			}
			s.Time = now
			s.Interfaces = nil
			s.Previous = nil
		} else if !s.Time.After(prev[0].Time) {
			continue
		}
		// Replay every interval in order, including transient marks and resets.
		// Only the final state is shared with readers of the combined view.
		for _, earlier := range s.Previous {
			if earlier.Revision == s.Revision && earlier.Time.After(prev[0].Time) && earlier.Time.Before(s.Time) {
				prev = g.publishDiagnostic(name, prev, earlier, period)
			}
		}
		g.publishDiagnostic(name, prev, s, period)
		m.shareRows(g, name)
	}
}

func (g *monitor) publishDiagnostic(name string, prev []metric, s diagnosticSample, period time.Duration) []metric {
	ports := make(map[string]diagnosticInterface, len(s.Interfaces))
	for _, n := range s.Interfaces {
		ports[n.Name] = n
	}
	next := make([]metric, len(prev))
	var pfcTime time.Time
	if s.Commands != nil && !s.PFCMissing {
		pfcTime = s.Commands.PFCTime
	}
	for k, old := range prev {
		if s.Reset || s.Sequence != 0 && old.Physical.sequence+1 != s.Sequence {
			old.Counters = nil
		}
		next[k] = observeTimedPort(old, ports[old.Port], s.Time, period, pfcTime)
		next[k].Physical.sequence = s.Sequence
	}
	g.publish(name, prev, next, s.Time)
	return next
}
