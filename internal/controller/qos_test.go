package controller

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func qosCall(t *testing.T, h http.Handler, method, endpoint, key string, input any, code int, result any) {
	t.Helper()
	b, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, "http://127.0.0.1:8080/api/v1/"+endpoint, bytes.NewReader(b))
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != code {
		t.Fatalf("%s %s: %d, want %d: %s", method, endpoint, w.Code, code, w.Body.String())
	}
	if result != nil {
		if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
			t.Fatal(err)
		}
	}
}

func TestQoSTargets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.db")
	plan, err := load(path, "../../examples/lab-32x16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler, err := inventoryHandler(db, http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	host := "qos?plan=" + url.QueryEscape(plan.Name) + "&name=node-001&port=enp65s0f0"
	sw := "qos?plan=" + url.QueryEscape(plan.Name) + "&name=leaf-a0&port=Eth1%2F1"
	for _, node := range []string{"node-001", "node-002"} {
		qosCall(t, handler, "PUT", "network?plan="+url.QueryEscape(plan.Name)+"&name="+node, scenarioToken, networkPolicy{Links: []driver.Network{{Interface: "enp65s0f0", VLAN: 120}, {Interface: "enp129s0f0", VLAN: 121}}}, 200, nil)
	}
	on, off := true, false
	nic := policy{QoS: &driver.QoS{NP: &on, RP: &off}}
	marking := policy{QoS: &driver.QoS{Marking: &on, MinKiB: 32, MaxKiB: 128, Probability: 25, PFC: &off}}
	qosCall(t, handler, "PUT", host, "", nic, 401, nil)
	qosCall(t, handler, "PUT", host, scenarioToken, marking, 400, nil)
	qosCall(t, handler, "PUT", sw, scenarioToken, nic, 400, nil)
	qosCall(t, handler, "PUT", sw+"99", scenarioToken, marking, 404, nil)
	for _, bad := range []driver.QoS{{Marking: &on, MinKiB: 20, MaxKiB: 20, Probability: 10}, {Marking: &on, MaxKiB: 20, Probability: 101}, {Marking: &off, MaxKiB: 5}, {Marking: &on, NP: &on, MaxKiB: 25, Probability: 1}} {
		qosCall(t, handler, "PUT", sw, scenarioToken, policy{QoS: &bad}, 400, nil)
	}
	for endpoint, body := range map[string]policy{host: nic, sw: marking} {
		qosCall(t, handler, "PUT", endpoint, scenarioToken, body, 200, nil)
		qosCall(t, handler, "PUT", endpoint, scenarioToken, body, 409, nil)
		var read policy
		qosCall(t, handler, "GET", endpoint, scenarioToken, nil, 200, &read)
		if read.Revision != 1 || !reflect.DeepEqual(read.QoS, body.QoS) {
			t.Fatal("incorrect stored target", read)
		}
	}
	base := "qos?plan=" + url.QueryEscape(plan.Name)
	node := base + "&name=node-001"
	leaf := base + "&name=leaf-a0"
	var shared policy
	qosCall(t, handler, "GET", node+"&port=enp129s0f0", scenarioToken, nil, 200, &shared)
	if shared.Revision != 1 || !reflect.DeepEqual(shared.QoS, nic.QoS) {
		t.Fatal("different NIC profile", shared)
	}
	shared.EnabledPorts = []string{"enp65s0f0"}
	qosCall(t, handler, "PUT", node, scenarioToken, shared, 400, nil)

	if shared.RDMAPriority == nil || *shared.RDMAPriority != 3 {
		t.Fatal("missing default priority", shared)
	}
	shared.EnabledPorts = nil
	for _, v := range []int{-1, 8} {
		shared.RDMAPriority = &v
		qosCall(t, handler, "PUT", node, scenarioToken, shared, 400, nil)
	}
	for _, v := range []int{0, 7} {
		shared.RDMAPriority = &v
		qosCall(t, handler, "PUT", node, scenarioToken, shared, 200, nil)
		var saved policy
		qosCall(t, handler, "GET", node+"&port=enp129s0f0", scenarioToken, nil, 200, &saved)
		if saved.RDMAPriority == nil || *saved.RDMAPriority != v || saved.QoS.PFC != nil {
			t.Fatal("priority changed PFC", saved)
		}
		shared = saved
	}
	shared.RDMAPriority = nil
	var retained policy
	qosCall(t, handler, "PUT", node, scenarioToken, shared, 200, &retained)
	if retained.RDMAPriority == nil || *retained.RDMAPriority != 7 {
		t.Fatal("older client lost priority", retained)
	}
	marking.Revision = 1
	for _, mask := range [][]string{nil, {"Eth1/99"}, {"Eth1/1", "Eth1/1"}} {
		marking.EnabledPorts = mask
		qosCall(t, handler, "PUT", leaf, scenarioToken, marking, 400, nil)
	}
	marking.EnabledPorts = []string{"Eth1/2", "Eth1/1"}
	marking.PFCPorts = []string{"Eth1/1", "Eth1/2"}
	marking.QoS.PFC = &on
	qosCall(t, handler, "PUT", leaf, scenarioToken, marking, 200, nil)
	var stored policy
	qosCall(t, handler, "GET", leaf+"&port=Eth1%2F3", scenarioToken, nil, 200, &stored)
	if stored.Revision != 2 || !reflect.DeepEqual(stored.EnabledPorts, []string{"Eth1/1", "Eth1/2"}) ||
		!reflect.DeepEqual(stored.target("Eth1/2", true), marking.QoS) ||
		!reflect.DeepEqual(stored.target("Eth1/3", true), &driver.QoS{Marking: &off}) {
		t.Fatal("incorrect switch profile", stored)
	}
	priority, flow := 6, 2
	stored.RDMAPriority = &priority
	stored.PFCPriority = &flow
	stored.EnabledPorts = []string{"Eth1/3"}
	stored.PFCPorts = []string{"Eth1/2"}
	var separate policy
	qosCall(t, handler, "PUT", leaf, scenarioToken, stored, 200, &separate)
	if active := separate.target("Eth1/3", true); active.PFC != nil || !*active.Marking {
		t.Fatal("RDMA enabled PFC", active)
	}
	if paused := separate.target("Eth1/2", true); paused.PFC == nil || !*paused.PFC || *paused.Marking {
		t.Fatal("PFC enabled ECN", paused)
	}
	stored = separate
	for _, bad := range [][]string{{}, {"Eth1/999"}, {"Eth1/2", "Eth1/2"}} {
		stored.PFCPorts = bad
		qosCall(t, handler, "PUT", leaf, scenarioToken, stored, 400, nil)
	}
	stored.EnabledPorts = []string{}
	stored.QoS.PFC = nil
	qosCall(t, handler, "PUT", leaf, scenarioToken, stored, 200, nil)
	var none policy
	qosCall(t, handler, "GET", leaf, scenarioToken, nil, 200, &none)
	if none.EnabledPorts == nil || len(none.EnabledPorts) != 0 || !reflect.DeepEqual(none.target("Eth1/1", true), &driver.QoS{Marking: &off}) {
		t.Fatal("all ports excluded with unmanaged PFC", none)
	}

	// A legacy node with conflicting NICs needs an explicit new profile.
	for port, enabled := range map[string]*bool{"enp65s0f0": &on, "enp129s0f0": &off} {
		raw, _ := json.Marshal(policy{Revision: 3, QoS: &driver.QoS{NP: enabled, RP: &on}})
		if _, err := db.Exec("INSERT INTO port_policy(scope,device,port,body) VALUES(?,?,?,?)", "server/"+plan.Name, "node-002", port, raw); err != nil {
			t.Fatal(err)
		}
	}
	var old policy
	qosCall(t, handler, "GET", base+"&name=node-002", scenarioToken, nil, 200, &old)
	if !old.Conflict || old.QoS != nil || old.Revision != 3 {
		t.Fatal(old)
	}
	nic.Revision = old.Revision
	qosCall(t, handler, "PUT", base+"&name=node-002", scenarioToken, nic, 200, nil)
	var resolved policy
	qosCall(t, handler, "GET", base+"&name=node-002&port=enp129s0f0", scenarioToken, nil, 200, &resolved)
	if resolved.Conflict || !reflect.DeepEqual(resolved.QoS, nic.QoS) || resolved.Revision != 4 {
		t.Fatal(resolved)
	}
}

func TestQoSChange(t *testing.T) {
	for _, name := range []string{"leaf-a0", "node-1"} {
		t.Run(name, func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			on, off := true, false
			sw := name == "leaf-a0"
			port, peer, remote := "enp1s0f0", "leaf-a0", "Eth1/1"
			before := driver.QoS{NP: &on, RP: &off, PFC: &on}
			target := driver.QoS{NP: &on, RP: &on}
			if sw {
				port, peer, remote = remote, "node-1", port
				before = driver.QoS{Marking: &off, PFC: &off}
				target = driver.QoS{Marking: &on, MinKiB: 64, MaxKiB: 128, Probability: 40, PFC: &on}
			}
			row := reading{Port: port, Peer: peer, Remote: remote, Queue: 3}
			var mu sync.Mutex
			writes := 0
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Header.Get("Authorization") != "Bearer lab-test" {
					w.WriteHeader(401)
					return
				}
				if r.Method == "POST" {
					var body struct {
						Port        string
						Expected    int
						ExpectedQoS *driver.QoS `json:"expected_qos"`
						QoS         *driver.QoS
						Queue       *int
						Disconnect  bool
					}
					if json.NewDecoder(r.Body).Decode(&body) != nil || body.Port != port || body.Expected != 3 || body.Queue != nil || !reflect.DeepEqual(body.ExpectedQoS, row.QoS) || body.QoS == nil {
						w.WriteHeader(409)
						return
					}
					writes++
					row.QoS = body.QoS
					if body.Disconnect {
						w.WriteHeader(503)
						return
					}
				}
				json.NewEncoder(w).Encode(sample{Name: name, Simulated: true, Ports: []reading{row}})
			}))
			defer endpoint.Close()
			op, review := "test-operator", "test-reviewer"
			m := &monitor{db: db, client: *endpoint.Client(), auth: "lab-test", keys: map[string]string{"operator": op, "reviewer": review},
				endpoints: map[string]int{"node-1": endpoint.Listener.Addr().(*net.TCPAddr).Port, "leaf-a0": endpoint.Listener.Addr().(*net.TCPAddr).Port}, expected: map[string]map[string]metric{}, latest: map[string][]metric{}}
			plan := fabric.Plan{Switches: []fabric.Switch{{Name: "leaf-a0", PortPrefix: "Eth1/", Plane: "A"}}, Hosts: []fabric.Host{{Name: "node-1", Connections: []fabric.Connection{{Leaf: "leaf-a0", LeafPort: 1, Netdev: "enp1s0f0"}}}}}
			h, err := m.routes(plan, http.NotFoundHandler())
			if err != nil {
				t.Fatal(err)
			}
			h, err = inventoryHandler(db, h, scenarioToken)
			if err != nil {
				t.Fatal(err)
			}
			device := scenario{name: "dual", cards: 2}.fixtures()[name]
			snap, _ := json.Marshal(device.snap)
			if _, err := db.Exec("INSERT INTO devices(id,name,driver,target,snapshot) VALUES(1,?,?,?,?)", name, device.mode, name, snap); err != nil {
				t.Fatal(err)
			}
			shared := policy{QoS: &target}
			if sw {
				shared.EnabledPorts = []string{port}
			}
			qosCall(t, h, "PUT", "qos?id=1&name="+name, scenarioToken, shared, 200, nil)
			var c change
			call := func(action, key string, drain bool, code int) {
				req := map[string]any{"Action": action, "Name": name, "Port": port, "Drained": drain, "ID": c.ID, "Disconnect": true}
				if action == "plan" {
					req["QoS"] = target
				}
				var out change
				if code == 200 {
					qosCall(t, h, "POST", "lab", key, req, code, &out)
					c = out
				} else {
					qosCall(t, h, "POST", "lab", key, req, code, nil)
				}
			}
			req := map[string]any{"Name": name, "Port": port, "Action": "plan"}
			var preview change
			qosCall(t, h, "POST", "lab/preview", "", req, 401, nil)
			qosCall(t, h, "POST", "lab/preview", scenarioToken, req, 200, &preview)
			if preview.State != "no-op" || preview.Writes != 0 {
				t.Fatal("unexpected queue preview")
			}
			for _, scope := range []string{"qos", "scan"} {
				var key accessKey
				qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "Preview", "Days": 1, "Permissions": []string{scope}}, 201, &key)
				if scope == "qos" {
					qosCall(t, h, "POST", "lab/preview", key.Token, req, 200, &preview)
				} else {
					qosCall(t, h, "POST", "lab/preview", key.Token, req, 403, nil)
				}
			}
			for _, action := range []string{"approve", "apply", "rollback", "reconcile", "inject"} {
				qosCall(t, h, "POST", "lab/preview", scenarioToken, map[string]any{"Action": action}, 403, nil)
			}
			call("plan", op, false, 409) // Unsupported endpoint.
			mu.Lock()
			row.QoS = &before
			mu.Unlock()
			override := target
			override.PFC = &off
			qosCall(t, h, "POST", "lab", op, map[string]any{"Action": "plan", "Name": name, "Port": port, "QoS": override}, 409, nil)
			call("plan", op, false, 200)
			shared.Revision = 1
			other := 5
			shared.RDMAPriority = &other
			qosCall(t, h, "PUT", "qos?id=1&name="+name, scenarioToken, shared, 200, nil)
			call("approve", review, false, 409)
			call("plan", op, false, 409)
			shared.Revision = 2
			baseline := 3
			shared.RDMAPriority = &baseline
			qosCall(t, h, "PUT", "qos?id=1&name="+name, scenarioToken, shared, 200, nil)
			call("plan", op, false, 200)
			if c.State != "pending" || !*c.QoSAfter.PFC {
				t.Fatal("PFC preservation or opt-in failed", c)
			}
			call("approve", op, false, 403)
			call("apply", op, true, 409)
			call("approve", review, false, 200)
			call("apply", op, false, 409)
			mu.Lock()
			row.Queue = 0
			mu.Unlock()
			call("apply", op, true, 409)
			mu.Lock()
			row.Queue = 3
			mu.Unlock()
			call("apply", op, true, 200)
			if c.State != "applied" || c.Writes != 1 {
				t.Fatal("lost response must be read back", c)
			}
			call("apply", op, true, 200)
			if c.Writes != 0 {
				t.Fatal(c)
			}
			call("rollback", op, true, 200)
			call("rollback", op, true, 200)
			mu.Lock()
			defer mu.Unlock()
			if c.State != "rolled-back" || writes != 2 || !reflect.DeepEqual(row.QoS, &before) {
				t.Fatal("rollback", c, writes)
			}
		})
	}
}

func TestNodeQoSReadback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	node := scenario{name: "dual", cards: 2}.fixtures()["node-1"]
	inv := inventory{db: db, open: func(mode, target string) (driver.Driver, error) { return node, nil }}
	h, err := inv.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO devices(name,driver,access_method,target,snapshot,revision)
 VALUES ('node-1','linux-ssh','ssh','node-1','{}',4)`); err != nil {
		t.Fatal(err)
	}
	const url = "devices/1/qos"
	qosCall(t, h, "GET", url, "", nil, 401, nil)
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "reader", "Days": 1, "Permissions": []string{"qos"}}, 201, &key)
	qosCall(t, h, "GET", url, key.Token, nil, 403, nil)
	for _, enabled := range []bool{true, false} {
		node.snap.Interfaces[0].QoS = &driver.QoS{NP: &enabled, PFC: &enabled}
		var got struct {
			Revision int64
			Ports    map[string]*driver.QoS
		}
		scenarioCall(t, h, "GET", url, nil, &got)
		q := got.Ports["enp1s0f0"]
		if got.Revision != 4 || len(got.Ports) != 2 || q == nil || q.NP == nil || *q.NP != enabled ||
			q.PFC == nil || *q.PFC != enabled || q.RP != nil || got.Ports["enp2s0f0"] != nil {
			t.Fatalf("incorrect observation: %+v", got)
		}
	}
	var snapshot string
	var policies int
	if err = db.QueryRow("SELECT snapshot, (SELECT count(*) FROM port_policy) FROM devices").Scan(&snapshot, &policies); err != nil || snapshot != "{}" || policies != 0 {
		t.Fatalf("read changed inventory or target: %v %s %d", err, snapshot, policies)
	}
}

func TestOnyxQoSReadback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	on, tc := true, 3
	sw := &fixtureDevice{snap: driver.Snapshot{Interfaces: []driver.Interface{
		{Name: "Eth1/1"},
		{Name: "Eth1/2", QoS: &driver.QoS{Marking: &on, PFC: &on, MinKiB: 3000, MaxKiB: 3000}, OnyxQoS: &driver.OnyxQoS{TrafficClass: &tc, Trust: "L3", KmaxLimitKiB: 12111}},
	}}}
	inv := inventory{db: db, open: func(mode, target string) (driver.Driver, error) { return sw, nil }}
	h, err := inv.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO devices(name,driver,target,snapshot,revision)
 VALUES ('leaf-1','onyx-ssh','leaf-1','{}',5)`); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Revision int64
		Ports    map[string]*driver.QoS
		Onyx     map[string]*driver.OnyxQoS
	}
	scenarioCall(t, h, "GET", "devices/1/qos", nil, &got)
	if got.Revision != 5 || len(got.Ports) != 2 || got.Ports["Eth1/1"] != nil || !reflect.DeepEqual(got.Ports["Eth1/2"], sw.snap.Interfaces[1].QoS) || !reflect.DeepEqual(got.Onyx["Eth1/2"], sw.snap.Interfaces[1].OnyxQoS) {
		t.Fatalf("unexpected readback: %+v", got)
	}
	var unchanged bool
	if err = db.QueryRow(`SELECT snapshot='{}' AND revision=5 AND NOT EXISTS(SELECT 1 FROM port_policy) FROM devices`).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("read changed inventory or target", err)
	}
}
