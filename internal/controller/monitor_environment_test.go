package controller

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"github.com/luscis/goroce/internal/probe"
)

func portSample(at time.Time, counters map[string]uint64) diagnosticSample {
	n := diagnosticInterface{Name: "eth0", Counters: map[string]*string{}}
	for k, v := range counters {
		text := strconv.FormatUint(v, 10)
		n.Counters[k] = &text
	}
	return diagnosticSample{Time: at, Interfaces: []diagnosticInterface{n}}
}

func TestPhysicalMetrics(t *testing.T) {
	at := time.Unix(100, 0)
	period := 8 * time.Second
	x := metric{IsSwitch: true, Physical: &portObservation{}}
	read := func(c map[string]uint64) metric {
		at = at.Add(period)
		x = observePort(x, portSample(at, c).Interfaces[0], at, period)
		return x
	}
	const base = uint64(1 << 54)
	if read(map[string]uint64{"rx_bytes": base, "tx_bytes": base, "tx_packets": 42, "tx_ecn_marks": 0}).Valid {
		t.Fatal("valid baseline")
	}
	read(map[string]uint64{"rx_bytes": base + 1e9, "tx_bytes": base + 2e9, "tx_packets": 142, "tx_ecn_marks": 20, "rx_pause_packets": 9})
	if !x.Valid || x.RX != 1 || x.TX != 2 || !x.Physical.ECNKnown || x.ECN != 20 || !x.Physical.CongestionKnown || !x.Congested || x.CongestionLevel != 1 || x.PFC {
		t.Fatalf("Onyx: %+v", x)
	}
	read(map[string]uint64{"rx_bytes": 1, "tx_bytes": 1})
	if x.Valid || x.Physical.ECNKnown {
		t.Fatal("reset or absent counter reused")
	}
	read(map[string]uint64{"RX_OK": 100, "TX_OK": 60})
	read(map[string]uint64{"RX_OK": 180, "TX_OK": 100})
	if !x.Valid || x.Physical.Bytes || !x.Physical.Packets || x.Physical.RXpps != 10 || x.Physical.TXpps != 5 {
		t.Fatalf("SONiC: %+v", x)
	}
}

func TestECNObservation(t *testing.T) {
	const base = uint64(1<<54 + 1)
	at := time.Unix(100, 0)
	period := 2 * time.Second
	x := metric{Physical: &portObservation{}}
	read := func(c map[string]uint64) {
		at = at.Add(period)
		x = observePort(x, portSample(at, c).Interfaces[0], at, period)
	}
	hca := func(marks, packets uint64) {
		read(map[string]uint64{"np_ecn_marked_roce_packets": marks, "rx_packets": packets})
	}
	for i := uint64(0); i <= 3; i++ {
		hca(base+i, 1000*i)
		if x.Congested != (i > 0) || x.CongestionLevel != int(i) {
			t.Fatal("HCA streak", i, x)
		}
	}
	frozen := x.freeze()
	rx := frozen.Observation.RXMarks
	if rx.Total != base+3 || *rx.Delta != 1 || rx.PerSecond != 0.5 || *rx.Percent != 0.1 || frozen.Seconds != 0 {
		t.Fatalf("HCA: %+v", rx)
	}
	hca(base+3, 4000)
	hca(base+3, 4000) // idle
	hca(0, 5000)      // reset
	hca(0, 6000)
	at = at.Add(2 * period)
	hca(0, 7000)
	if !x.Congested || x.Physical.CongestionKnown || x.Physical.RXMarks.Delta != nil {
		t.Fatalf("bad recovery during gap: %+v", x)
	}
	for i := uint64(1); i <= 3; i++ {
		hca(0, 7000+i)
		if x.Congested != (i < 3) || frozen.Observation.RXMarks.Total != base+3 {
			t.Fatal("HCA recovery", i, x)
		}
	}

	x = metric{IsSwitch: true, Physical: &portObservation{}}
	for i := uint64(0); i <= 6; i++ {
		read(map[string]uint64{"tx_ecn_marks": max(i, 3) - 3, "tx_packets": i * 100, "rx_packets": i * 10, "rx_ecn_marks": i})
		if x.Congested != (i > 3) || x.CongestionLevel != max(0, int(i)-3) {
			t.Fatal("switch should prefer TX", i, x)
		}
	}
	if x.ECN != 1 || *x.Physical.RXMarks.Percent != 10 || x.Physical.MarkSource != "tx_ecn_marks" {
		t.Fatal("directions mixed", x)
	}
	for i := uint64(7); i <= 10; i++ {
		read(map[string]uint64{"rx_ecn_marks": 6, "rx_packets": i * 10})
	}
	if !x.Congested || x.Physical.CongestionKnown {
		t.Fatal("RX cleared TX", x)
	}
	x = metric{IsSwitch: true, Physical: &portObservation{}}
	for i := uint64(0); i <= 3; i++ {
		read(map[string]uint64{"rx_ecn_marks": i, "rx_packets": 0})
	}
	if !x.Congested || x.Physical.ECNKnown || x.Physical.MarkSource != "rx_ecn_marks" {
		t.Fatal("RX marks without a denominator", x)
	}
	for i := uint64(1); i <= 3; i++ {
		read(map[string]uint64{"rx_ecn_marks": 3, "rx_packets": i, "tx_ecn_marks": 0})
	}
	if x.Congested {
		t.Fatal("RX recovery blocked when TX appeared", x)
	}
	x = metric{IsSwitch: true, Physical: &portObservation{}}
	for i := uint64(0); i <= 6; i++ {
		read(map[string]uint64{"tx_ecn_marks": 10 * i, "tx_packets": i * 100, "rx_packets": i, "queue_depth": i / 4})
		if x.Congested != (i > 0) || x.CongestionLevel != min(int(i), 3) || x.Physical.MarkSource != "tx_ecn_marks" {
			t.Fatal("depth rule", i, x)
		}
	}
}

func TestEnvironmentMonitor(t *testing.T) {
	inv, _ := testController(t)
	m := newMonitor(inv.db)
	m.partitions = &monitorPartitions{}
	inv.performance = m
	inv.syncer = &deviceSync{interval: time.Minute, diagnosticInterval: 8 * time.Second}
	routes, err := m.routes(fabric.Plan{}, consoleView(fabric.Plan{}, false, inv.db, true))
	if err != nil {
		t.Fatal(err)
	}
	h, err := inv.handler(routes, scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	for id, label := range []string{"甲 & A", "B"} {
		_, err := inv.db.Exec(`INSERT INTO devices(name,target,driver,access_method,snapshot) VALUES(?,?,?,?,'{"Interfaces":[{"Name":"eth0","RDMA":{"Device":"mlx5_0"}}]}')`, fmt.Sprintf("node-%d", id+1), label, []string{"linux-ssh", "onyx-ssh"}[id], []string{"ssh", ""}[id])
		if err != nil {
			t.Fatal(err)
		}
		_, err = inv.db.Exec(`INSERT INTO environment_labels VALUES(?,?)`, fmt.Sprintf("device:%d", id+1), label)
		if err != nil {
			t.Fatal(err)
		}
	}
	stop, err := m.startPartitions(inv)
	if err != nil {
		t.Fatal(err)
	}
	stop() // Drive the collector with a deterministic clock.
	a := "environment=" + url.QueryEscape("label:甲 & A")
	b := "environment=label:B"
	at := time.Now().UTC()
	run := func(tick uint64) {
		at = at.Add(8 * time.Second)
		for id := int64(1); id <= 2; id++ {
			counters := map[string]uint64{
				"rx_bytes": tick * 1e9, "tx_bytes": tick * 2e9,
				"rx_packets": tick * 100, "tx_packets": tick * 100,
			}
			marks := min(tick, 7) * 20
			if id == 1 {
				counters["np_ecn_marked_roce_packets"] = marks
			} else {
				counters["tx_ecn_marks"] = marks
				counters["rx_ecn_marks"] = tick * 2
			}
			inv.syncer.samples.Store(id, portSample(at, counters))
		}
		m.readDiagnostics(inv, at)
		m.readDiagnostics(inv, at) // cache hit must not advance any window
		m.recordTraffic(at)
	}
	for tick := uint64(0); tick <= 3; tick++ {
		run(tick)
	}
	get := func(scope string) map[string][]metric {
		var data map[string][]metric
		scenarioCall(t, h, "GET", "performance?"+scope, nil, &data)
		return data
	}
	if len(get("")) != 2 || len(get(a)) != 1 || len(get(b)) != 1 || len(get("environment=invalid")) != 0 {
		t.Fatal("scope leak", get(""))
	}
	x := get(a)["node-1"][0]
	if x.EnvironmentID != "label:甲 & A" || !x.Congested || x.EventID == 0 || x.RX != 1 || x.TX != 2 || x.Snapshot == nil {
		t.Fatalf("physical alert: %+v", x)
	}
	var trend []trafficPoint
	scenarioCall(t, h, "GET", "performance/traffic?"+a, nil, &trend)
	if len(trend) != 4 || trend[0].Servers.Valid != 0 || trend[3].Servers.RX != 1 || trend[3].Servers.TX != 2 || trend[3].Switches.Total != 0 {
		t.Fatal("scoped server traffic", trend)
	}
	scenarioCall(t, h, "GET", "performance/traffic?"+b, nil, &trend)
	if len(trend) != 4 || trend[3].Servers.Total != 0 || trend[3].Switches.RX != 1 {
		t.Fatal("scoped switch traffic", trend)
	}
	scenarioCall(t, h, "GET", "performance/traffic?environment=invalid", nil, &trend)
	if len(trend) != 0 {
		t.Fatal("unknown scope leaked rates")
	}
	deviceHistory := func(scope string) map[string][]deviceTrafficPoint {
		var history map[string][]deviceTrafficPoint
		scenarioCall(t, h, "GET", "performance/traffic?device=node-1&device=node-2&"+scope, nil, &history)
		return history
	}
	if d := deviceHistory(a); len(d) != 1 || len(d["node-1"]) != 4 || d["node-1"][3].RX != 1 {
		t.Fatal("unexpected device traffic in first environment", d)
	}
	var summary struct{ Active, Total, Valid int }
	scenarioCall(t, h, "GET", "performance/congestion?"+a, nil, &summary)
	if summary.Active != 1 || summary.Valid != 1 || summary.Total != 1 {
		t.Fatal(summary)
	}
	var list []archivedEvent
	scenarioCall(t, h, "GET", "events?type=congestion&"+a, nil, &list)
	if len(list) != 1 || list[0].Name != "node-1" || list[0].CongestionState != "active" {
		t.Fatal(list)
	}
	detail := fmt.Sprintf("events/%d?", x.EventID)
	qosCall(t, h, "GET", detail+b, scenarioToken, nil, 404, nil)
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "No scan", "Days": 1, "Permissions": []string{"devices"}}, 201, &key)
	for _, path := range []string{"performance", "performance/stream", "performance/traffic", "performance/congestion", "events", detail + a} {
		qosCall(t, h, "GET", path, key.Token, nil, 403, nil)
	}

	if os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
		scenarioBrowser(t, h, "monitor", "2", "1")
	}
	server := httptest.NewServer(h)
	defer server.Close()
	req, _ := http.NewRequest("GET", server.URL+"/api/v1/performance/stream?"+a, nil)
	req.Header.Set("Authorization", "Bearer "+scenarioToken)
	res, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	scanner := bufio.NewScanner(res.Body)
	frame := func() map[string][]metric {
		t.Helper()
		var rows map[string][]metric
		for scanner.Scan() {
			if data, ok := strings.CutPrefix(scanner.Text(), "data: "); ok {
				if err := json.Unmarshal([]byte(data), &rows); err != nil {
					t.Fatal(err)
				}
				return rows
			}
		}
		t.Fatalf("stream ended %d: %v", res.StatusCode, scanner.Err())
		return nil
	}
	if first := frame(); len(first) != 1 || len(first["node-1"]) != 1 {
		t.Fatal(first)
	}
	qosCall(t, h, "PUT", "topology/labels", scenarioToken, map[string]any{"Devices": []int{1}, "Label": "B"}, 204, nil)
	if len(get(a)) != 0 || get(b)["node-1"][0].Valid {
		t.Fatal("baseline migrated")
	}
	if d := deviceHistory(b); len(d["node-1"]) != 0 || len(d["node-2"]) != 4 || len(deviceHistory(a)) != 0 {
		t.Fatal("unexpected traffic after moving device", d)
	}
	if removed := frame(); len(removed) != 1 || len(removed["node-1"]) != 0 {
		t.Fatal(removed)
	}
	m.readDiagnostics(inv, at)
	run(4)
	if get(b)["node-1"][0].Valid {
		t.Fatal("reused a sample from the old environment")
	}
	for n := uint64(5); n <= 10; n++ {
		run(n)
	}
	var old archivedEvent
	scenarioCall(t, h, "GET", detail+a, nil, &old)
	if old.CongestionState != "unknown" || old.RecoveredAt != "" {
		t.Fatalf("cross-environment recovery: %+v", old)
	}
	scenarioCall(t, h, "GET", "events?type=congestion&"+b, nil, &list)
	if len(list) != 2 || list[0].CongestionState != "recovered" || list[1].CongestionState != "recovered" {
		t.Fatal(list)
	}
	m.readDiagnostics(inv, at.Add(25*time.Second))
	if stale := get(b)["node-1"][0]; stale.Valid || !stale.Physical.Stale {
		t.Fatalf("old sample not marked stale: %+v", stale)
	}
}

func TestMonitorPathIsolation(t *testing.T) {
	inv, _ := testController(t)
	plan := topologyExample(t, "pilot")
	inv.planned = &plan
	m := newMonitor(inv.db)
	m.partitions = &monitorPartitions{}
	m.endpoints = map[string]int{}
	for _, sw := range plan.Switches {
		m.endpoints[sw.Name] = 1
	}
	for _, host := range plan.Hosts {
		m.endpoints[host.Name] = 1
	}
	if _, err := m.routes(plan, http.NotFoundHandler()); err != nil {
		t.Fatal(err)
	}
	a := namedEnvironment("A")
	b := namedEnvironment("B")
	for name := range m.endpoints {
		if name == "sender-02" {
			b.Members = append(b.Members, name)
		} else {
			a.Members = append(a.Members, name)
		}
	}
	m.repartition(inv, inventoryView{Environments: []environment{a, b}})
	g := m.partitions.byName["sender-01"]
	if g == m.partitions.byName["sender-02"] || len(g.paths.byHost["sender-02"]) != 0 {
		t.Fatal("foreign host in path index")
	}
	if rows := m.latest["sender-02"]; len(rows) != 2 || rows[0].Expected != "" {
		t.Fatalf("boundary port lost or exposed a foreign peer: %+v", rows)
	}
	const local = "sender-01 → leaf-a1 → spine-a:1 → leaf-a2 → receiver-01"
	const foreign = "sender-02 → leaf-a1 → spine-a:1 → leaf-a2 → receiver-01"
	for i := uint64(1); i <= 4; i++ {
		m.record("leaf-a1", sample{Simulated: true, Ports: []reading{{
			Port: "Eth1/33", Peer: "spine-a", Remote: "Eth1/1", Queue: 3, Depth: 1,
			PathTX:   map[string]uint64{local: 10 * i, foreign: 10 * i},
			Counters: map[string]uint64{"rx_bytes": 20 * i, "tx_bytes": 20 * i, "rx_packets": 100 * i, "ecn_marks": 20 * i, "queue_drops": 0, "pfc_frames": 0},
		}}}, time.Unix(int64(i), 0))
	}
	for _, x := range m.latest["leaf-a1"] {
		if x.Port != "Eth1/33" {
			continue
		}
		if x.Snapshot == nil || len(x.Snapshot.Ranking) != 1 || x.Snapshot.Ranking[0].Path != local || x.Impact.Hosts != 2 || x.EnvironmentID != a.ID {
			t.Fatalf("bad partitioned alert: %+v", x)
		}
		return
	}
	t.Fatal("missing lab uplink")
}

func TestTrafficWindow(t *testing.T) {
	m := newMonitor(nil)
	m.latest["a"] = []metric{
		{EnvironmentID: "a", Valid: true, RX: 500, TX: 600},
		{EnvironmentID: "a", hca: true, Valid: true, RX: 2, TX: 1},
		{EnvironmentID: "a", hca: true, Valid: true, RX: 7, TX: 9, Physical: &portObservation{Bytes: true}},
		{EnvironmentID: "a", hca: true, Valid: true, RX: 90, Physical: &portObservation{Packets: true}},
		{EnvironmentID: "a", hca: true, Valid: true, TX: 90, Physical: &portObservation{Bytes: true, Stale: true}},
	}
	m.latest["b"] = []metric{{EnvironmentID: "b", IsSwitch: true, Valid: true, RX: 1, TX: 2}}
	start := time.Unix(1000, 0)
	for t := time.Duration(0); t <= 2*dashboardWindow; t += trafficInterval {
		m.recordTraffic(start.Add(t))
	}
	h := m.traffic[""]
	if len(h) != 1801 || h[0].At != 4600 || h[1800].At != 8200 {
		t.Fatal("unexpected history bounds", len(h))
	}
	if h[1800].Servers != (trafficRates{RX: 9, TX: 10, Valid: 2, Total: 4}) || h[1800].Switches.RX != 1 {
		t.Fatal("aggregation", h[1800])
	}
	var delta []trafficPoint
	scenarioCall(t, http.HandlerFunc(m.serveTraffic), "GET", "performance/traffic?environment=a&since=8198", nil, &delta)
	if len(delta) != 2 || delta[0].At != 8198 || delta[1].At != 8200 || delta[0].Switches.Total != 0 {
		t.Fatal("incremental traffic", delta)
	}
	var devices map[string][]deviceTrafficPoint
	scenarioCall(t, http.HandlerFunc(m.serveTraffic), "GET", "performance/traffic?device=a&device=b&device=absent", nil, &devices)
	if len(devices) != 2 || len(devices["a"]) != 151 || len(devices["b"]) != 151 || devices["a"][0].At != 7900 ||
		devices["a"][150].trafficRates != h[1800].Servers || devices["b"][150].trafficRates != h[1800].Switches {
		t.Fatal("unexpected device window or rates")
	}
	devices = nil
	scenarioCall(t, http.HandlerFunc(m.serveTraffic), "GET", "performance/traffic?device=b&since=8198", nil, &devices)
	if len(devices) != 1 || len(devices["b"]) != 2 || devices["b"][0].At != 8198 {
		t.Fatal("incremental device traffic", devices)
	}
	delete(m.latest, "a")
	m.recordTraffic(start.Add(2*dashboardWindow + trafficInterval))
	if len(m.traffic["a"]) != 0 || h[1800].Servers.Valid != 2 {
		t.Fatal("stale environment or changed history")
	}
}

func TestHCAPorts(t *testing.T) {
	rdma := &probe.Port{Device: "mlx5_bond_0"}
	ports := hcaPorts(&driver.Snapshot{
		Bonds:    []driver.Bond{{Name: "bond0"}},
		Networks: []driver.Network{{VLANDevice: "bond0.10", VLAN: 10}},
		Interfaces: []driver.Interface{
			{Name: "eno0", PCI: "0000:11:00.0"},
			{Name: "p0", Card: "A", RDMA: rdma, Bond: "bond0"},
			{Name: "p1", Card: "A", Bond: "bond0"},
			{Name: "vf0", Card: "A", RDMA: rdma, VirtualFunction: true},
			{Name: "bond0", Card: "A", RDMA: rdma},
			{Name: "bond0.10", Card: "A"},
			{Name: "p2", PCI: "0000:22:00.0", RDMA: rdma},
			{Name: "p3", PCI: "0000:22:00.1"},
			{Name: "p4", RDMA: rdma},
			{Name: "eno1"},
		},
	})
	if strings.Join(keys(ports), ",") != "p0,p1,p2,p3,p4" {
		t.Fatal(ports)
	}
}

func TestDiagnosticBatchReplay(t *testing.T) {
	inv, _ := testController(t)
	m := newMonitor(inv.db)
	if _, err := m.routes(fabric.Plan{}, http.NotFoundHandler()); err != nil {
		t.Fatal(err)
	}
	const name = "node-1"
	const id = int64(1)
	g := newMonitor(inv.db)
	g.latest[name] = []metric{{Name: name, Physical: &portObservation{}, reading: reading{Port: "eth0"}}}
	m.partitions = &monitorPartitions{devices: map[string]asset{name: {ID: id, Driver: driver.LinuxSSH}}, byName: map[string]*monitor{name: g}}
	inv.syncer = &deviceSync{diagnosticInterval: time.Second}
	start := time.Unix(100, 0)
	point := func(tick int, rx, marks uint64) diagnosticSample {
		return portSample(start.Add(time.Duration(tick)*time.Second), map[string]uint64{
			"rx_bytes": rx, "tx_bytes": 0, "rx_packets": uint64(tick) * 100, "np_ecn_marked_roce_packets": marks,
		})
	}
	submit := func(s diagnosticSample) metric {
		s.ReportIntervalMS = 3000
		inv.syncer.samples.Store(id, s)
		m.readDiagnostics(inv, s.Time)
		return m.latest[name][0]
	}
	submit(point(0, 0, 0))
	batch := point(3, 1000000000, 3)
	batch.Previous = []diagnosticSample{point(1, 125000000, 1), point(2, 500000000, 2)}
	x := submit(batch)
	if !x.Valid || x.RX != 4 || !x.Congested || len(x.history) != 4 {
		t.Fatalf("lost per-second evidence: %+v", x)
	}
	if y := submit(batch); len(y.history) != 4 || !y.Congested {
		t.Fatal("duplicate delivery changed history")
	}
	m.readDiagnostics(inv, batch.Time.Add(3500*time.Millisecond))
	if m.latest[name][0].Physical.Stale {
		t.Fatal("normal batch delay marked stale")
	}
	recovery := point(6, 1000000030, 3)
	recovery.Previous = []diagnosticSample{point(4, 1000000010, 3), point(5, 1000000020, 3)}
	if y := submit(recovery); y.Congested || !y.Valid {
		t.Fatal("missed recovery")
	}
	m.readDiagnostics(inv, recovery.Time.Add(5*time.Second))
	if !m.latest[name][0].Physical.Stale {
		t.Fatal("missing batch did not expire")
	}
}
