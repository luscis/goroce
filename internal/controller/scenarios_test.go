package controller

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"github.com/luscis/goroce/internal/probe"
)

// Only the device transport is substituted. The tests enroll and scan through
// HTTP, and discover from the resulting SQLite snapshots without importing a plan.
type fixtureDevice struct {
	mode string
	snap driver.Snapshot
}

func (d *fixtureDevice) Capabilities() driver.Capabilities                 { return driver.Capabilities{} }
func (d *fixtureDevice) Snapshot(context.Context) (driver.Snapshot, error) { return d.snap, nil }

type scenario struct {
	name  string
	cards int
	bond  string
}

func (s scenario) ports() int {
	if s.bond != "" || s.name == "pair" {
		return 2
	}
	return 1
}
func (s scenario) fixtures() map[string]*fixtureDevice {
	devices := map[string]*fixtureDevice{}
	add := func(name, mode string) *driver.Snapshot {
		d := &fixtureDevice{mode, driver.Snapshot{Time: time.Unix(100, 0).UTC(), Target: name, LLDP: "fixture", Interfaces: []driver.Interface{}}}
		devices[name] = d
		return &d.snap
	}
	sw := func(name string) *driver.Snapshot {
		d := add(name, "fakenos")
		for n := 1; n <= 16; n++ {
			d.Interfaces = append(d.Interfaces, driver.Interface{Name: fmt.Sprintf("Eth1/%d", n), State: "notconnect"})
		}
		return d
	}
	connect := func(a, b *driver.Snapshot, port int, remote string) {
		i := &a.Interfaces[port-1]
		i.State = "connected"
		a.Neighbors = append(a.Neighbors, driver.Neighbor{Local: i.Name, Remote: b.Target, Port: remote})
	}
	spines := []*driver.Snapshot{sw("spine-a0"), sw("spine-b0")}
	busy, avail := 37.5, uint64(48<<30)
	for _, name := range []string{"node-1", "node-2"} {
		host := add(name, "linux-ssh")
		host.Hardware = &driver.Hardware{CPUs: 16, CPUBusy: &busy, MemTotal: 64 << 30, MemAvailable: &avail, Disks: []driver.Disk{{Mount: "/", Total: 256 << 30, Free: 128 << 30}}}
	}
	for r := 0; r < s.cards; r++ {
		leaf := sw(fmt.Sprintf("leaf-%c%d", 'a'+r%2, r/2))
		spine := spines[r%2]
		connect(leaf, spine, 16, spine.Interfaces[r/2].Name)
		connect(spine, leaf, r/2+1, "Eth1/16")
		for n, name := range []string{"node-1", "node-2"} {
			host := &devices[name].snap
			for f := 0; f < s.ports(); f++ {
				nic := driver.Interface{Name: fmt.Sprintf("enp%ds0f%d", r+1, f), PCI: fmt.Sprintf("0000:%02x:00.%d", r+1, f), State: "up",
					RDMA: &probe.Port{Device: fmt.Sprintf("mlx5_%d", r*s.ports()+f), Port: "1", Model: "ConnectX-5", State: "4: ACTIVE"}}
				if s.bond != "" {
					nic.Bond, nic.BondMode, nic.MemberState = "bond"+strconv.Itoa(r), s.bond, "active"
					if f == 1 && s.bond == "active-backup" {
						nic.MemberState = "backup"
					}
				}
				host.Interfaces = append(host.Interfaces, nic)
				if f == 0 || s.bond == "" {
					parent := nic.Name
					if nic.Bond != "" {
						parent = nic.Bond
					}
					host.Networks = append(host.Networks, driver.Network{Interface: parent, VLAN: 120})
				}
				port := 1 + n*s.ports() + f
				connect(leaf, host, port, nic.Name)
				// The standby link is only advertised on the switch side.
				if nic.MemberState != "backup" {
					host.Neighbors = append(host.Neighbors, driver.Neighbor{Local: nic.Name, Remote: leaf.Target, Port: leaf.Interfaces[port-1].Name})
				}
			}
		}
	}
	if s.name == "same-hostname" {
		// Both servers advertise the same FQDN and share the RDMA port names.
		// Extra ordinary NICs exercise LLDP links outside the inferred fabric.
		const hostname = "node-1.domain.tld"
		one, two := &devices["node-1"].snap, &devices["node-2"].snap
		for _, host := range []*driver.Snapshot{one, two} {
			host.Hardware.Hostname = hostname
			host.Interfaces = append(host.Interfaces, driver.Interface{Name: "eth0"}, driver.Interface{Name: "eth1"})
			host.Neighbors = append(host.Neighbors, driver.Neighbor{Local: "eth1", Remote: "leaf-a0", Port: "Eth1/6"})
		}
		for _, name := range []string{"leaf-a0", "leaf-b0"} {
			for j, n := range devices[name].snap.Neighbors {
				if n.Remote == "node-1" || n.Remote == "node-2" {
					devices[name].snap.Neighbors[j].Remote = hostname
				}
			}
		}
		one.Interfaces = append(one.Interfaces, driver.Interface{Name: "enp129s0f1"})
		one.Neighbors = append(one.Neighbors, driver.Neighbor{Local: "enp129s0f1", Remote: "leaf-a0", Port: "Eth1/3"})
		two.Interfaces = append(two.Interfaces, driver.Interface{Name: "eno1"})
		leaf := &devices["leaf-a0"].snap
		for j, nic := range []string{"enp129s0f1", "eno1", "eth0", "eth1"} {
			connect(leaf, &driver.Snapshot{Target: hostname}, j+3, nic)
		}
	}
	return devices
}

const scenarioToken = "isolated-scenario-token-0123456789"

func scenarioCall(t *testing.T, h http.Handler, method, path string, body, out any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, "http://127.0.0.1:8080/api/v1/"+path, bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+scenarioToken)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 && !(method == "DELETE" && w.Code == 204) {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}
func scenarioPlan(t *testing.T, h http.Handler) fabric.Plan {
	t.Helper()
	var res struct {
		Source string
		Fabric fabric.Plan
	}
	scenarioCall(t, h, "GET", "topology", nil, &res)
	if res.Source != "discovered" {
		t.Fatal(res.Source)
	}
	return res.Fabric
}

func TestFabricScenarios(t *testing.T) {
	for _, s := range []scenario{{"dual", 2, ""}, {"eight", 8, ""}, {"pair", 2, ""}, {"lacp", 2, "802.3ad"}, {"standby", 2, "active-backup"}, {"same-hostname", 2, ""}} {
		t.Run(s.name, func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			fixtures := s.fixtures()
			inv := inventory{db: db, legacy: true, open: func(mode, target string) (driver.Driver, error) {
				d := fixtures[target]
				if d == nil || d.mode != mode {
					return nil, fmt.Errorf("unexpected device %s %s", mode, target)
				}
				return d, nil
			}}
			view := serveView(fabric.Plan{}, true, db)
			h, err := inv.handler(view, scenarioToken)
			if err != nil {
				t.Fatal(err)
			}
			ids := map[string]int64{}
			scan := func(name string) {
				var snap driver.Snapshot
				scenarioCall(t, h, "POST", fmt.Sprintf("devices/%d/scan", ids[name]), nil, &snap)
				if len(snap.Neighbors) != len(fixtures[name].snap.Neighbors) {
					t.Fatal("neighbor count", name)
				}
			}
			for _, mode := range []string{"linux-ssh", "fakenos"} {
				for _, name := range keys(fixtures) {
					if fixtures[name].mode != mode {
						continue
					}
					var saved asset
					scenarioCall(t, h, "POST", "devices", map[string]string{"Name": name, "Target": name, "Driver": mode}, &saved)
					if saved.ID == 0 {
						t.Fatal("missing asset ID")
					}
					ids[name] = saved.ID
					scan(name)
				}
				if mode == "linux-ssh" {
					partial := scenarioPlan(t, h)
					if len(partial.Hosts) != 0 || len(partial.Switches) != 0 || len(partial.Issues) == 0 {
						t.Fatal("inferred network before switch scan")
					}
				}
			}
			var assets []asset
			scenarioCall(t, h, "GET", "devices", nil, &assets)
			if len(assets) != s.cards+4 {
				t.Fatal(len(assets))
			}
			for _, d := range assets {
				if d.Driver == "linux-ssh" && len(d.BondPairs) != s.cards*(s.ports()-1) {
					t.Fatalf("%s unexpected dual-port cards: %+v", d.Name, d.BondPairs)
				}
				if d.Snapshot == nil || d.Driver == "linux-ssh" && (d.Snapshot.Hardware == nil || d.Snapshot.Hardware.CPUs != 16) {
					t.Fatal("snapshot", d.Name)
				}
			}
			plan := scenarioPlan(t, h)
			if len(plan.Issues) != 0 || len(plan.Hosts) != 2 || len(plan.Switches) != s.cards+2 || len(plan.Uplinks) != s.cards {
				t.Fatalf("unexpected topology %+v", plan)
			}
			if err := plan.Validate(); err != nil {
				t.Fatal(err)
			}
			for _, sw := range plan.Switches {
				plane := "A"
				if strings.HasPrefix(sw.Name, "leaf-b") || sw.Name == "spine-b0" {
					plane = "B"
				}
				if sw.Plane != plane || sw.Ports != 16 {
					t.Fatal(sw)
				}
			}
			for hostIndex, host := range plan.Hosts {
				if len(host.Connections) != s.cards*s.ports() {
					t.Fatal(host)
				}
				for j, c := range host.Connections {
					r, f := j/s.ports(), j%s.ports()
					member := ""
					if s.bond != "" {
						member = "active"
						if f == 1 && s.bond == "active-backup" {
							member = "backup"
						}
					}
					if c.Rail != strconv.Itoa(r) || c.Leaf != fmt.Sprintf("leaf-%c%d", 'a'+r%2, r/2) ||
						c.Card != fmt.Sprintf("0000:%02x:00", r+1) || c.Port != f+1 ||
						c.BondMode != s.bond || c.MemberState != member || c.LeafPort != hostIndex*s.ports()+f+1 {
						t.Fatalf("bad connection %+v", c)
					}
				}
			}
			m := &monitor{db: db, endpoints: map[string]int{}, expected: map[string]map[string]metric{}, latest: map[string][]metric{}}
			for k := range fixtures {
				m.endpoints[k] = 1
			}
			routes, err := m.routes(plan, view)
			if err != nil {
				t.Fatal(err)
			}
			inv.bins = testNodeBinaries()
			joinServer, inv, err := inv.startJoin("", t.TempDir()+"/controller-key", nil)
			if err != nil {
				t.Fatal(err)
			}

			defer joinServer.Close()
			if s.name == "dual" {
				inv.login, err = loginInstructions("/opt/lab/device.token", 18082, "linux", "192.0.2.1:8082", "ops@lab")
				if err != nil {
					t.Fatal(err)
				}
			}
			ui, err := inv.handler(routes, scenarioToken)
			if err != nil {
				t.Fatal(err)
			}
			if s.name == "same-hostname" {
				checkDuplicateServerLinks(t, ui, ids["leaf-a0"])
				if os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
					scenarioBrowser(t, ui, s.name, fmt.Sprint(ids["leaf-a0"]), fmt.Sprint(ids["node-1"]))
				}
				// One server's inventory is stale. Both APIs must stop using
				// ambiguous assignments until a successful scan restores them.
				missing := fixtures["node-2"]
				delete(fixtures, "node-2")
				qosCall(t, ui, "POST", fmt.Sprintf("devices/%d/scan", ids["node-2"]), scenarioToken, nil, http.StatusBadRequest, nil)
				fixtures["node-2"] = missing
				var stale inventoryView
				scenarioCall(t, ui, "GET", "navigation", nil, &stale)
				if stale.Fabric == nil || len(stale.Fabric.Hosts) != 0 {
					t.Fatal("failed scan retained ambiguous server links", stale.Fabric)
				}
				if got := scenarioPlan(t, ui); !reflect.DeepEqual(*stale.Fabric, got) {
					t.Fatal("topology disagrees with navigation after scan failure", got)
				}
				scan("node-2")
				checkDuplicateServerLinks(t, ui, ids["leaf-a0"])
				if !reflect.DeepEqual(plan, scenarioPlan(t, ui)) {
					t.Fatal("rescan did not restore resolved links")
				}
				return
			}
			exerciseAlerts(t, m, ui, s)
			if os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
				if s.name == "dual" {
					// The UI re-adds spine-b0.
					scenarioCall(t, ui, "DELETE", fmt.Sprintf("devices/%d", ids["spine-b0"]), nil, nil)
				}
				scenarioBrowser(t, ui, s.name, strconv.Itoa(s.cards), strconv.Itoa(s.ports()))
			}
			if s.bond != "" {
				host := &fixtures["node-1"].snap
				host.Interfaces[0].MemberState = "inactive"
				if s.bond == "active-backup" {
					host.Interfaces[0].MemberState = "backup"
					host.Interfaces[1].MemberState = "active"
					// Only the new active port advertises on the server.
					host.Neighbors[0].Local = host.Interfaces[1].Name
					host.Neighbors[0].Port = "Eth1/2"
				}
				scan("node-1")
				changed := scenarioPlan(t, h)
				if len(changed.Issues) != 0 || len(changed.Hosts) != 2 || len(changed.Hosts[0].Connections) != 4 {
					t.Fatal("member transition dropped a physical link", changed)
				}
				for i, c := range changed.Hosts[0].Connections {
					want := plan.Hosts[0].Connections[i]
					want.MemberState = host.Interfaces[i].MemberState
					if c != want {
						t.Fatalf("changed cabling during %s transition: %+v", s.bond, c)
					}
				}
				host.Interfaces[0].MemberState = "active"
				if s.bond == "active-backup" {
					host.Interfaces[1].MemberState = "backup"
					host.Neighbors[0].Local = host.Interfaces[0].Name
					host.Neighbors[0].Port = "Eth1/1"
				}
				scan("node-1")
				if restored := scenarioPlan(t, h); !reflect.DeepEqual(restored, plan) {
					t.Fatal("bond state not restored")
				}
			}
			// Conflicting LLDP must not silently keep the old link. Restore and rescan.
			edge := &fixtures["leaf-a0"].snap.Neighbors[1]
			old := edge.Port
			edge.Port = "wrong-port"
			scan("leaf-a0")
			broken := scenarioPlan(t, h)
			if len(broken.Issues) == 0 || len(broken.Hosts[0].Connections) != s.cards*s.ports()-1 {
				t.Fatal("missed conflict", broken.Issues)
			}
			edge.Port = old
			scan("leaf-a0")
			if fixed := scenarioPlan(t, h); len(fixed.Issues) > 0 || len(fixed.Hosts[0].Connections) != s.cards*s.ports() {
				t.Fatal("rescan did not restore link")
			}
		})
	}
}

func checkDuplicateServerLinks(t *testing.T, h http.Handler, leafID int64) {
	t.Helper()
	var view inventoryView
	scenarioCall(t, h, "GET", "navigation", nil, &view)
	for _, d := range view.Devices {
		if d.ID != leafID {
			continue
		}
		for port, want := range map[string]lldpPeer{
			"Eth1/1": {Name: "node-1", Match: "reverse", Reciprocal: true},
			"Eth1/2": {Name: "node-2", Match: "reverse", Reciprocal: true},
			"Eth1/3": {Name: "node-1", Match: "interface", Reciprocal: true},
			"Eth1/4": {Name: "node-2", Match: "interface"},
			"Eth1/5": {Match: "ambiguous", Conflict: true},
			"Eth1/6": {Match: "conflict", Conflict: true},
		} {
			if got := d.LLDPPeers[port]; got != want {
				t.Errorf("%s: got %+v, want %+v", port, got, want)
			}
		}
		return
	}
	t.Fatal("missing leaf in navigation")
}

// Drive the same window, event persistence and SSE snapshot used by live polling.
// A synthetic clock keeps the checks deterministic and avoids background pollers.
func exerciseAlerts(t *testing.T, m *monitor, h http.Handler, s scenario) {
	t.Helper()
	var tick, marks, drops, pfc, uplinkMarks uint64
	const node = "node-1"
	const port = "enp1s0f0"
	const leaf, uplink = "leaf-b0", "Eth1/16"
	sampleStep := func(fault, want, wantUplink string) {
		t.Helper()
		tick++
		switch fault {
		case "uplink":
			uplinkMarks += 10
		case "busy":
			marks += 20
		case "drop":
			drops++
		case "pfc":
			pfc++
		}
		for name, ports := range m.expected {
			data := sample{Name: name, Simulated: true}
			for id, x := range ports {
				r := reading{Port: id, Queue: 3, Counters: map[string]uint64{"rx_packets": 100 * tick, "rx_bytes": 1000000 * tick, "tx_bytes": 2000000 * tick, "ecn_marks": 0, "pfc_frames": 0, "queue_drops": 0}}
				if _, err := fmt.Sscan(x.Expected, &r.Peer, &r.Remote); err != nil {
					t.Fatal(err)
				}
				if name == leaf && id == uplink {
					r.Counters["ecn_marks"] = uplinkMarks
					if fault == "uplink" {
						r.Depth = 1
					}
				}
				if name == node && id == port {
					if s.name == "dual" {
						r.PathTX = map[string]uint64{"node-1 → leaf-a0 → node-2": 2000000 * tick}
					}
					r.Counters["ecn_marks"] = marks
					r.Counters["queue_drops"] = drops
					r.Counters["pfc_frames"] = pfc
					switch fault {
					case "offline":
						continue
					case "drift":
						r.Queue = 0
					case "busy":
						r.Depth = 32
					case "wrong":
						r.Peer = "wrong"
					}
				}
				data.Ports = append(data.Ports, r)
			}
			m.record(name, data, time.Unix(int64(tick), 0).UTC())
		}
		var performance map[string][]metric
		scenarioCall(t, h, "GET", "performance", nil, &performance)
		count := 0
		var sawNode, sawUplink bool
		for _, rows := range performance {
			for _, x := range rows {
				count++
				if x.Name == leaf && x.Port == uplink {
					sawUplink = true
					if !x.IsSwitch || x.Plane != "B" || x.Expected != "spine-b0 Eth1/1" || x.Status != wantUplink || x.Congested != (wantUplink == "持续拥塞") {
						t.Fatalf("tick %d uplink got %+v want %s", tick, x, wantUplink)
					}
				} else if x.Name == node && x.Port == port {
					sawNode = true
					if x.Status != want || x.Valid != (want != "未知") || x.Plane != "A" || x.Expected != "leaf-a0 Eth1/1" {
						t.Fatalf("tick %d got %+v want %s", tick, x, want)
					}
				} else if tick > 1 && x.Status != "正常" {
					t.Fatal("unrelated link affected", x)
				}
			}
		}
		if !sawNode || !sawUplink {
			t.Fatal("missing monitored port")
		}
		if count != 2*(2*s.cards*s.ports()+s.cards) {
			t.Fatal("endpoint count", count)
		}
		var summary struct{ Active, Valid, Total int }
		scenarioCall(t, h, "GET", "performance/congestion", nil, &summary)
		open := 0
		if wantUplink == "持续拥塞" || want == "持续拥塞" {
			open = 1
		}
		if summary.Active != open || summary.Total != count || tick == 1 && summary.Valid != 0 {
			t.Fatalf("tick %d congestion summary %+v", tick, summary)
		}
	}
	sampleStep("", "未知", "未知")
	sampleStep("", "正常", "正常")
	// The B-plane uplink reaches the ECN threshold for four windows.
	// Only one congestion transition should be persisted.
	sampleStep("uplink", "正常", "正常")
	sampleStep("uplink", "正常", "正常")
	sampleStep("uplink", "正常", "持续拥塞")
	sampleStep("uplink", "正常", "持续拥塞")
	sampleStep("", "正常", "持续拥塞")
	sampleStep("", "正常", "持续拥塞")
	step := func(fault, want string) {
		t.Helper()
		sampleStep(fault, want, "正常")
	}
	step("", "正常")
	step("wrong", "接线不符")
	step("drift", "DSCP 26 队列漂移")
	step("pfc", "PFC 事件")
	step("busy", "正常")
	step("busy", "正常")
	step("busy", "持续拥塞")
	step("", "持续拥塞")
	step("", "持续拥塞")
	step("", "正常")
	step("offline", "未知")
	step("", "未知")
	step("", "正常")
	step("drop", "无损队列丢弃")
	step("", "无损队列丢弃")
	step("", "无损队列丢弃")
	step("", "正常")
	step("drop", "无损队列丢弃")
	var events []metric
	scenarioCall(t, h, "GET", "events", nil, &events)
	var incidents []metric
	scenarioCall(t, h, "GET", "events?type=congestion", nil, &incidents)
	if len(incidents) != 2 || incidents[0].Name != node || incidents[1].Name != leaf || incidents[0].EventID == 0 {
		t.Fatalf("unexpected congestion history: %+v", incidents)
	}
	var states, uplinkStates []string
	for _, e := range events {
		if e.Name == leaf && e.Port == uplink {
			uplinkStates = append(uplinkStates, e.Status)
		}
		if e.Name == node && e.Port == port {
			states = append(states, e.Status)
		}
	}
	if !slices.Equal(uplinkStates, []string{"正常", "持续拥塞", "正常"}) {
		t.Fatalf("uplink event transitions %v", uplinkStates)
	}
	want := []string{"无损队列丢弃", "正常", "无损队列丢弃", "正常", "未知", "正常", "持续拥塞", "正常", "PFC 事件", "DSCP 26 队列漂移", "接线不符", "正常"}
	if !slices.Equal(states, want) {
		t.Fatalf("event transitions %v", states)
	}
}

func scenarioBrowser(t *testing.T, ui http.Handler, scenario, arg1, arg2 string) {
	t.Helper()
	server := httptest.NewServer(ui)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	script, err := filepath.Abs("../../tests/scenarios.cjs")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "node", script, server.URL, scenario, arg1, arg2)
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), "SCENARIO_TOKEN="+scenarioToken)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v %s", err, out)
	} else {
		t.Log(string(out))
	}
}
