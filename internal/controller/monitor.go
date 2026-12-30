package controller

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"github.com/luscis/goroce/internal/tokenfile"
)

// Original lab images model every NIC and switch port at 100 Gbps.
const legacyLabGbps = 100

type reading struct {
	LinkGbps           float64           `json:",omitempty"`
	PathTX             map[string]uint64 `json:",omitempty"`
	bond               *driver.BondState
	Switch             *switchPort `json:",omitempty"`
	batch, allPorts    portMap
	QoS                *driver.QoS `json:",omitempty"`
	Port, Peer, Remote string
	Queue, Depth       int
	P99                int `json:"p99_us"`
	Counters           map[string]uint64
}
type sample struct {
	period    time.Duration
	Bonds     map[string]driver.BondState `json:",omitempty"`
	Name      string
	Ports     []reading
	Simulated bool
}
type metric struct {
	QoSDifferences []qosDifference  `json:",omitempty"`
	EnvironmentID  string           `json:",omitempty"`
	DeviceID       int64            `json:",omitempty"`
	Physical       *portObservation `json:",omitempty"`
	history        []trafficSample
	trend          *portTrend
	period         time.Duration
	bytesValid     bool
	reportedPFC    bool
	pfcHistory     [preSlots]*pfcInterval
	pfcPending     [postSlots]int64
	PFCEventID     int64      `json:",omitempty"`
	PFCDirection   string     `json:",omitempty"`
	PFCSend        *pfcSend   `json:",omitempty"`
	PFCDetail      *pfcDetail `json:",omitempty"`
	hca            bool
	Snapshot       *congestionSnapshot `json:",omitempty"`
	EventID        int64               `json:",omitempty"`
	Impact         *pathImpact         `json:",omitempty"`
	IsSwitch       bool
	reading
	Name, Plane, Expected, Status string
	Time                          time.Time
	RX, TX, ECN                   float64
	Valid, Drop, Congested, PFC   bool
	busy, normal, clean           int
	markCounter                   string
	CongestionLevel               int `json:",omitempty"`
}
type monitor struct {
	mailer        *mailNotifier
	partitions    *monitorPartitions
	paths         *pathIndex
	db            *sql.DB
	endpoints     map[string]int
	auth          string
	roles         map[string]tokenSource
	expected      map[string]map[string]metric
	mu            sync.RWMutex
	latest        map[string][]metric
	traffic       map[string][]trafficPoint
	deviceTraffic map[string][]deviceTrafficPoint
	client        http.Client
	change        sync.Mutex
}

func (m *monitor) device(ctx context.Context, name string, body any) (sample, error) {
	var s sample
	port, ok := m.endpoints[name]
	if !ok {
		return s, fmt.Errorf("unknown device")
	}
	method := "GET"
	var b []byte
	if body != nil {
		method = "POST"
		b, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d/", port), bytes.NewReader(b))
	if err != nil {
		return s, err
	}
	req.Header.Set("Authorization", "Bearer "+m.auth)
	resp, err := m.client.Do(req)
	if err != nil {
		return s, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return s, fmt.Errorf("%s: %s", name, resp.Status)
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&s); err != nil || s.Name != name || !s.Simulated {
		return s, fmt.Errorf("invalid lab response")
	}
	return s, nil
}
func advance(old metric, r reading, now time.Time) metric {
	x := old
	x.Time = now
	x.reading = r
	x.Valid = false
	x.bytesValid = false
	x.RX = 0
	x.TX = 0
	x.ECN = 0
	x.beginPFC()
	x.Status = "未知"
	dt := now.Sub(old.Time).Seconds()
	delta := map[string]uint64{}
	period := old.period.Seconds()
	if period == 0 {
		period = 1 // Legacy lab replays.
	}
	if dt < 0.4*period || dt > 1.8*period {
		x.busy = 0
		x.normal = 0
		x.clean = 0
		return x
	}
	keys := [...]string{"rx_bytes", "tx_bytes", "rx_packets", "queue_drops", "ecn_marks", "pfc_frames"}
	for _, k := range keys {
		a, ok := old.Counters[k]
		b, ok2 := r.Counters[k]
		if ok && ok2 && b >= a {
			delta[k] = b - a
		}
	}
	_, rx := delta["rx_bytes"]
	_, tx := delta["tx_bytes"]
	x.bytesValid = rx && tx
	_, known := delta["ecn_marks"]
	marked := delta["ecn_marks"] > 0
	canJudge := known && (marked || delta["rx_packets"] > 0)
	x.updateCongestion(canJudge, marked)
	// A valid mark increment survives missing ancillary counters. A
	// byte-only sample can still support tracing on another port.
	if len(delta) != len(keys) && !(canJudge && (marked || old.Congested)) {
		x.clean = 0
		return x
	}
	x.Valid = true
	x.Status = "正常"
	if x.bytesValid {
		x.RX = float64(delta["rx_bytes"]) * 8 / dt / 1e9
		x.TX = float64(delta["tx_bytes"]) * 8 / dt / 1e9
	} else {
		x.history = nil
	}
	x.trackPFC(old, func(key string) (uint64, bool) {
		v, ok := delta[key]
		return v, ok
	})
	x.clean++
	if drops, ok := delta["queue_drops"]; !ok {
		x.clean = 0
	} else if drops > 0 {
		x.Drop = true
		x.clean = 0
	} else if x.clean >= 3 {
		x.Drop = false
	}
	if delta["rx_packets"] == 0 {
		x.Status = "无流量"
	} else {
		x.ECN = float64(delta["ecn_marks"]) * 100 / float64(delta["rx_packets"])
	}
	if x.PFC {
		x.Status = "PFC 事件"
	}
	if r.Queue != 3 {
		x.Status = "DSCP 26 队列漂移"
	}
	if x.Expected != "" && r.Peer+" "+r.Remote != x.Expected {
		x.Status = "接线不符"
	}
	if x.Congested {
		x.Status = "持续拥塞"
	}
	if x.Drop {
		x.Status = "无损队列丢弃"
	}
	return x
}
func (m *monitor) poll(name string, target string, inv inventory) {
	var session *driver.NXSession
	read := func() sample {
		if target == "" {
			s, _ := m.device(context.Background(), name, nil)
			return s
		}

		if session == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			var credentialID int64
			var method string
			if err := m.db.QueryRow("SELECT access_method,coalesce(credential,0) FROM devices LEFT JOIN device_credentials ON device=id WHERE name=? AND target=? AND driver='fakenos'", name, target).Scan(&method, &credentialID); err != nil {
				return sample{}
			}
			d, err := inv.openDevice("fakenos", method, target, credentialID)
			if err != nil {
				return sample{}
			}
			session, _ = driver.OpenNXSession(ctx, d)
			if session == nil {
				return sample{}
			}
		}
		raw, err := session.LabTelemetry(time.Now().Add(850 * time.Millisecond))
		var s sample
		if err != nil || json.Unmarshal(raw, &s) != nil || s.Name != name || !s.Simulated {
			session.Close()
			session = nil
			return sample{}
		}
		return s
	}

	period, _ := inv.diagnosticTiming("")
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		s := read()
		s.period = period
		m.record(name, s, time.Now().UTC())
		<-ticker.C
	}
}

func (m *monitor) record(name string, s sample, now time.Time) {
	if m.partitions != nil {
		m.recordLab(name, s, now)
		return
	}
	ports := map[string]reading{}
	for _, p := range s.Ports {
		ports[p.Port] = p
	}
	m.mu.RLock()
	prev := m.latest[name]
	m.mu.RUnlock()
	next := make([]metric, 0, len(prev))
	for _, p := range prev {
		r := ports[p.Port]
		r.Port = p.Port
		if s.Simulated && r.LinkGbps == 0 && r.Counters != nil {
			r.LinkGbps = legacyLabGbps
		}
		p.period = s.period
		x := advance(p, r, now)
		x.trackTraffic()
		next = append(next, x)
	}
	m.publish(name, prev, next, now)
}

func (m *monitor) publish(name string, prev, next []metric, now time.Time) {
	var batch map[string][]metric
	trace := func(s *congestionSnapshot, i int) {
		if batch == nil {
			m.mu.RLock()
			batch = maps.Clone(m.latest)
			m.mu.RUnlock()
			batch[name] = next
		}
		m.paths.trace(s, batch, name, i)
	}
	// Freeze only after every subscribed port has advanced to this batch.
	for i := range next {
		x, p := &next[i], prev[i]
		upgrade := x.EventID != 0 && x.CongestionLevel > p.CongestionLevel
		if x.Snapshot != nil && x.Snapshot.PostPending {
			if completed := x.completeTrend(); completed != nil {
				// Keep the frozen pre-trigger analysis when post-trigger
				// timing is inconsistent. Do not infer a rise or fall from it.
				if completed.Buckets[preSlots].Seconds > 0 && !exceedsLink(completed.Buckets[preSlots:]) {
					// Rebuild once on the same five-cycle grid for every port.
					// Published traces may still be in use by SSE readers.
					completed.Devices = nil
					trace(completed, i)
					if len(completed.Ranking) > 0 && m.paths != nil {
						m.paths.resolveNICs(completed, x.Plane, "snapshot")
					}
				}
				x.Snapshot = completed
				data, err := json.Marshal(completed)
				if err == nil && x.EventID != 0 {
					// The second follow-up can both complete the trace and
					// raise the incident to L3. Persist them in one write.
					_, err = m.db.Exec(`UPDATE events SET data=json_set(CAST(data AS TEXT), '$.Snapshot', json(?), '$.CongestionLevel', ?)
						WHERE id=? AND json_extract(CAST(data AS TEXT), '$.Snapshot.PostPending')=1`, string(data), x.CongestionLevel, x.EventID)
					upgrade = false
				}
				if err != nil {
					fmt.Println(err)
				}
			}
		}
		if upgrade {
			// Preserve the first marked sample and event ID on escalation.
			if _, err := m.db.Exec(`UPDATE events SET data=json_set(CAST(data AS TEXT), '$.CongestionLevel', ?) WHERE id=?`, x.CongestionLevel, x.EventID); err != nil {
				fmt.Println(err)
			}
		}
		m.mailer.portChanges(&p, x)
		if !x.Congested {
			x.Impact, x.Snapshot, x.EventID = nil, nil, 0
		} else if x.Impact == nil && m.paths != nil {
			x.Impact = m.paths.impact(endpoint{name, p.Port})
			x.Snapshot = x.freeze()
			if x.IsSwitch && (x.Physical == nil || x.markCounter == "tx_ecn_marks") {
				for _, other := range next {
					if other.busy > 0 && other.Port != x.Port && (other.Physical == nil || other.markCounter == "tx_ecn_marks") {
						x.Snapshot.OtherMarkedExits = append(x.Snapshot.OtherMarkedExits, other.Port)
					}
				}
			}
			trace(x.Snapshot, i)
			m.paths.resolveNICs(x.Snapshot, x.Plane, "snapshot")
		}
		x.recordPoint()
		m.updatePFC(x, p)
		changed := x.Status != p.Status || x.PFC || x.Congested != p.Congested
		if x.Physical != nil {
			// Skip routine baseline and polling transitions on physical ports.
			changed = x.Congested != p.Congested || x.Drop != p.Drop || x.startsPFC(&p)
			// Mixed-use alerts have their own lifecycle. A simultaneous
			// ECN event must neither suppress them nor be cleared by them.
			if x.Physical.mixed() != p.Physical.mixed() {
				event := *x
				event.Status = "疑似网卡混用"
				if !x.Physical.mixed() {
					event.Status = "网卡混用已恢复"
				}
				event.PFC, event.PFCEventID, event.PFCSend, event.PFCDirection = false, 0, nil, ""
				event.Congested, event.CongestionLevel, event.Snapshot, event.Impact, event.EventID = false, 0, nil, nil, 0
				data, err := json.Marshal(struct {
					*metric
					ClearedCongestion bool
				}{&event, false})
				if err == nil {
					_, err = m.db.Exec("INSERT INTO events(at,device,port,status,data) VALUES(?,?,?,?,?)",
						now.Format(time.RFC3339Nano), name, p.Port, event.Status, data)
				}
				if err != nil {
					fmt.Println(err)
				}
			}
		}
		if changed {
			if x.PFC {
				x.freezePFC()
			}
			// A fresh controller also starts with Congested=false. Record the
			// actual transition so startup samples cannot close older alerts.
			data, _ := json.Marshal(struct {
				*metric
				ClearedCongestion bool
			}{x, p.Congested && !x.Congested})
			if result, err := m.db.Exec("INSERT INTO events(at,device,port,status,data) VALUES(?,?,?,?,?)", now.Format(time.RFC3339Nano), name, p.Port, x.Status, data); err != nil {
				fmt.Println(err)
			} else {
				id, _ := result.LastInsertId()
				if x.Snapshot != nil && x.EventID == 0 {
					x.EventID = id
				}
				if x.PFC {
					x.PFCEventID = id
					x.pfcPending[0] = id
				}
			}
		}
	}
	m.mu.Lock()
	m.latest[name] = next
	m.mu.Unlock()
}

func startLab(dir string, inv inventory, plan fabric.Plan, next http.Handler) (http.Handler, error) {
	m := inv.performance
	db := inv.db
	m.roles = map[string]tokenSource{}
	m.client = http.Client{Timeout: 800 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	b, err := os.ReadFile(filepath.Join(dir, "endpoints.json"))
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &m.endpoints); err != nil {
		return nil, err
	}
	b, err = os.ReadFile(filepath.Join(dir, "auth"))
	if err != nil {
		return nil, err
	}
	if len(b) < 32 {
		return nil, fmt.Errorf("invalid lab credential")
	}
	m.auth = string(b)
	for _, role := range []string{"operator", "reviewer"} {
		source := fileTokenSource(filepath.Join(dir, role), tokenfile.DefaultDays)
		if _, expires := source(); expires == 0 {
			return nil, fmt.Errorf("invalid lab %s token", role)
		}
		m.roles[role] = source
	}
	operator, _ := m.roles["operator"]()
	reviewer, _ := m.roles["reviewer"]()
	if operator == reviewer {
		return nil, fmt.Errorf("separate reviewer required")
	}
	mux, err := m.routes(plan, next)
	if err != nil {
		return nil, err
	}
	targets := map[string]string{}
	if os.Getenv("GOROCE_LAB_SSH") == "1" {
		for _, sw := range plan.Switches {
			if len(m.latest[sw.Name]) == 0 {
				continue
			}
			var target string
			if err := db.QueryRow("SELECT target FROM devices WHERE name=? AND driver='fakenos'", sw.Name).Scan(&target); err != nil {
				return nil, fmt.Errorf("enroll %s first: %w", sw.Name, err)
			}
			targets[sw.Name] = target
		}
	}
	if inv.syncer != nil {
		inv.syncer.lab = m
	}
	names := keys(m.latest)
	period, _ := inv.diagnosticTiming("")
	for i, name := range names {
		time.AfterFunc(time.Duration(i)*period/time.Duration(len(names)), func() { m.poll(name, targets[name], inv) })
	}
	return mux, nil
}

func (m *monitor) configure(plan fabric.Plan) {
	sw := map[string]fabric.Switch{}
	for _, s := range plan.Switches {
		sw[s.Name] = s
	}
	m.paths = newPathIndex(plan, sw)
	iface := func(name string, n int) string { return sw[name].PortName(n) }
	add := func(a, p, b, q, plane string) {
		if m.expected[a] == nil {
			m.expected[a] = map[string]metric{}
		}
		_, isSwitch := sw[a]
		x := metric{IsSwitch: isSwitch, Name: a, Plane: plane, Expected: b + " " + q, Status: "未知", reading: reading{Port: p}}
		m.expected[a][p] = x
		m.latest[a] = append(m.latest[a], x)
	}
	for _, h := range plan.Hosts {
		for _, c := range h.Connections {
			p := iface(c.Leaf, c.LeafPort)
			plane := sw[c.Leaf].Plane
			add(h.Name, c.Netdev, c.Leaf, p, plane)
			add(c.Leaf, p, h.Name, c.Netdev, plane)
		}
	}
	for _, u := range plan.Uplinks {
		a, b := iface(u.Leaf, u.LeafPort), iface(u.Spine, u.SpinePort)
		add(u.Leaf, a, u.Spine, b, sw[u.Leaf].Plane)
		add(u.Spine, b, u.Leaf, a, sw[u.Leaf].Plane)
	}
}

const eventSchema = `CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY,at TEXT,device TEXT,port TEXT,status TEXT,data BLOB);`

// Configure the expected links and API independently of the sampling transport.
func (m *monitor) routes(plan fabric.Plan, next http.Handler) (http.Handler, error) {
	db := m.db
	_, err := db.Exec(eventSchema + `
 CREATE INDEX IF NOT EXISTS events_pfc_id ON events(id) WHERE ` + pfcPredicate + `;
 CREATE INDEX IF NOT EXISTS events_port_id ON events(device,port,id);
 CREATE INDEX IF NOT EXISTS events_environment_id ON events(json_extract(CAST(data AS TEXT), '$.EnvironmentID'),id);
 CREATE TABLE IF NOT EXISTS changes(id INTEGER PRIMARY KEY,body BLOB);
 CREATE TABLE IF NOT EXISTS audit(id INTEGER PRIMARY KEY,at TEXT,actor TEXT,body BLOB);`)
	if err != nil {
		return nil, err
	}
	m.configure(plan)
	for n := range m.latest {
		if m.endpoints[n] < 1 {
			return nil, fmt.Errorf("missing endpoint %s", n)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("/", next)
	// The persistent navigation needs a count, not every port's frozen trace.
	mux.HandleFunc("GET /api/v1/performance/congestion", func(w http.ResponseWriter, r *http.Request) {
		scope := r.URL.Query().Get("environment")
		var counts struct{ Active, Valid, Total int }
		m.mu.RLock()
		for _, rows := range m.latest {
			if !inMonitorScope(scope, rows) {
				continue
			}
			counts.Total += len(rows)
			for i := range rows {
				if rows[i].Valid && (rows[i].Physical == nil || rows[i].Physical.CongestionKnown) {
					counts.Valid++
				}
				// Keep open incidents through sample gaps and overlapping drops.
				if rows[i].Congested {
					counts.Active++
				}
			}
		}
		m.mu.RUnlock()
		json.NewEncoder(w).Encode(counts)
	})
	mux.HandleFunc("GET /api/v1/performance/traffic", m.serveTraffic)
	mux.HandleFunc("GET /api/v1/performance/trend", m.servePortTrend)
	mux.HandleFunc("GET /api/v1/performance/stream", m.stream)
	mux.HandleFunc("GET /api/v1/performance", func(w http.ResponseWriter, r *http.Request) {
		scope := r.URL.Query().Get("environment")
		m.mu.RLock()
		snap := make(map[string][]metric)
		for n, v := range m.latest {
			if inMonitorScope(scope, v) {
				snap[n] = v
			}
		}
		m.mu.RUnlock()
		json.NewEncoder(w).Encode(snap)
	})
	mux.HandleFunc("GET /api/v1/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.NotFound(w, r)
			return
		}
		event, err := m.readEvent(db.QueryRowContext(r.Context(), eventQuery+" WHERE e.id=?", id))
		if err == sql.ErrNoRows {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "cannot read event", 500)
			return
		}
		if scope := r.URL.Query().Get("environment"); scope != "" && scope != event.EnvironmentID {
			http.NotFound(w, r)
			return
		}
		// Supplement legacy snapshots without rewriting the archive.
		if event.Snapshot != nil && event.EnvironmentID == "" && event.Physical == nil {
			s := event.Snapshot
			m.paths.resolveNICs(s, event.Plane, "current")
			if s.LinkGbps == 0 {
				s.LinkGbps = legacyLabGbps
				s.LegacySpeed = true
				if s.At.Equal(event.Time) {
					s.RXGbps, s.TXGbps = event.RX, event.TX
				} else if len(s.Buckets) > 0 {
					// A later event may carry a copy of the earlier snapshot.
					last := s.Buckets[len(s.Buckets)-1]
					s.RXGbps, s.TXGbps = last.RX, last.TX
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(event)
	})
	mux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		q := eventQuery + " WHERE 1=1"
		var args []any
		if scope := r.URL.Query().Get("environment"); scope != "" {
			q += " AND json_extract(CAST(e.data AS TEXT), '$.EnvironmentID')=?"
			args = append(args, scope)
		}
		switch r.URL.Query().Get("type") {
		case "qos":
			q += " AND status IN (?,?)"
			args = append(args, qosMismatch, qosCleared)
		case "pfc":
			q += " AND (" + pfcPredicate + ")"
		case "congestion":
			// Filter before limiting and omit later copies of the frozen trace.
			q += ` AND status IN ('持续拥塞','无损队列丢弃')
				AND json_extract(CAST(data AS TEXT), '$.Congested') = 1
				AND coalesce(json_extract(CAST(data AS TEXT), '$.Snapshot.At'), at) = at`
		}
		rows, err := db.QueryContext(r.Context(), q+" ORDER BY e.id DESC LIMIT 100", args...)
		if err != nil {
			http.Error(w, "cannot read events", 500)
			return
		}
		defer rows.Close()
		list := []archivedEvent{}
		for rows.Next() {
			event, err := m.readEvent(rows)
			if err != nil {
				http.Error(w, "cannot read event", 500)
				return
			}
			list = append(list, event)
		}
		if rows.Err() != nil {
			http.Error(w, "cannot read events", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(list)
	})
	if m.endpoints == nil {
		return mux, nil
	}
	for path, q := range map[string]string{
		"GET /api/v1/audit":   "SELECT json_object('actor',actor,'at',at,'change',json(body)) FROM audit ORDER BY id DESC LIMIT 100",
		"GET /api/v1/changes": "SELECT body FROM changes ORDER BY id DESC LIMIT 100",
	} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			rows, e := db.QueryContext(r.Context(), q)
			if e != nil {
				http.Error(w, e.Error(), 500)
				return
			}
			defer rows.Close()
			list := []json.RawMessage{}
			for rows.Next() {
				var raw []byte
				if rows.Scan(&raw) == nil {
					list = append(list, raw)
				}
			}
			json.NewEncoder(w).Encode(list)
		})
	}
	mux.HandleFunc("POST /api/v1/lab/preview", m.control)
	mux.HandleFunc("POST /api/v1/lab/ports/preview", m.control)
	mux.HandleFunc("POST /api/v1/lab/bond/preview", m.control)
	mux.HandleFunc("POST /api/v1/lab", m.control)
	return mux, nil
}

// stream sends a full state on connect, then only the devices sampled since the last frame.
func (m *monitor) stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	scope := r.URL.Query().Get("environment")
	// Published slices are immutable. A scope change can replace the
	// metadata without changing the timestamp of the latest sample.
	sent := map[string]*metric{}
	first := true
	heartbeat := time.Now()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		batch := map[string][]metric{}
		m.mu.RLock()
		for name := range sent {
			if !inMonitorScope(scope, m.latest[name]) {
				batch[name] = []metric{}
				delete(sent, name)
			}
		}
		for name, rows := range m.latest {
			if !inMonitorScope(scope, rows) {
				continue
			}
			if sent[name] != &rows[0] {
				batch[name] = rows
				sent[name] = &rows[0]
			}
		}
		m.mu.RUnlock()
		if first || len(batch) > 0 || time.Since(heartbeat) >= 2*time.Second {
			first = false
			heartbeat = time.Now()
			payload, e := json.Marshal(batch)
			if e != nil {
				return
			}
			if _, e = fmt.Fprintf(w, "data: %s\n\n", payload); e != nil {
				return
			}
			if http.NewResponseController(w).Flush() != nil {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}
