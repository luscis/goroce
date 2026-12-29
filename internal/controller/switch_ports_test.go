package controller

import (
	"database/sql"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/luscis/goroce/internal/fabric"
)

func TestSwitchPorts(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const sw = "leaf-a0"
	ports := []string{"Eth1/1", "Eth1/2"}
	before := switchPort{LLDP: "on", LACP: "off", Mode: "access", VLANs: "1"}
	state := portMap{ports[0]: before, ports[1]: before}
	var mu sync.Mutex
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "POST" {
			var post struct {
				Expected portMap `json:"expected_ports"`
				Ports    portMap
			}
			if json.NewDecoder(r.Body).Decode(&post) != nil || !maps.Equal(post.Expected, state) || len(post.Ports) != 2 {
				http.Error(w, "incorrect baseline", 409)
				return
			}
			state = post.Ports
		}
		s := sample{Name: sw, Simulated: true}
		for i, p := range ports {
			v := state[p]
			s.Ports = append(s.Ports, reading{Port: p, Peer: "node-1", Remote: []string{"enp1s0f0", "enp1s0f1"}[i], Switch: &v})
		}
		json.NewEncoder(w).Encode(s)
	}))
	defer endpoint.Close()
	m := &monitor{db: db, client: *endpoint.Client(), roles: map[string]tokenSource{"operator": staticTokenSource("operator"), "reviewer": staticTokenSource("reviewer")},
		endpoints: map[string]int{sw: endpoint.Listener.Addr().(*net.TCPAddr).Port, "node-1": 1}, expected: map[string]map[string]metric{}, latest: map[string][]metric{}}
	plan := fabric.Plan{Switches: []fabric.Switch{{Name: sw, PortPrefix: "Eth1/", Plane: "A"}}, Hosts: []fabric.Host{{Name: "node-1", Connections: []fabric.Connection{
		{Leaf: sw, LeafPort: 1, Netdev: "enp1s0f0"}, {Leaf: sw, LeafPort: 2, Netdev: "enp1s0f1"},
	}}}}
	h, err := m.routes(plan, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	h, err = inventoryHandler(db, h, scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	fixtures := scenario{name: "lacp", cards: 2, bond: "802.3ad"}.fixtures()
	for _, n := range []string{sw, "node-1"} {
		d := fixtures[n]
		raw, _ := json.Marshal(d.snap)
		if _, err = db.Exec("INSERT INTO devices(name,driver,target,snapshot) VALUES(?,?,?,?)", n, d.mode, n, raw); err != nil {
			t.Fatal(err)
		}
	}
	const url = "devices/1/ports?name=leaf-a0"
	qosCall(t, h, "GET", "devices/2/ports?name=node-1", scenarioToken, nil, 404, nil)
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "reader", "Days": 1, "Permissions": []string{"scan"}}, 201, &key)
	qosCall(t, h, "PUT", url, key.Token, nil, 403, nil)
	for _, bad := range []switchPort{
		{LLDP: "bad"}, {LACP: "active"}, {Group: 7, LACP: "off"}, {Mode: "access", VLANs: "1,2"},
		{Mode: "trunk", VLANs: "0"}, {Mode: "trunk", VLANs: "4095"}, {Mode: "trunk", VLANs: "120-122,121"},
		{Mode: "trunk", VLANs: "120-119"}, {Mode: "native", VLANs: "120"},
	} {
		qosCall(t, h, "PUT", url, scenarioToken, map[string]any{"Ports": ports, "Settings": bad}, 400, nil)
	}
	patch := switchPort{LLDP: "off", LACP: "active", Group: 10, Mode: "trunk", VLANs: "130-131,120,132"}
	for _, names := range [][]string{{"Eth1/1"}, {"Eth1/1", "Eth1/1"}, {"Eth1/1", "Eth1/111"}} {
		qosCall(t, h, "PUT", url, scenarioToken, map[string]any{"Ports": names, "Settings": patch}, 400, nil)
	}
	data := map[string]any{"Revision": 0, "Ports": ports, "Settings": patch}
	var saved portTargets
	qosCall(t, h, "PUT", url, scenarioToken, data, 200, &saved)
	qosCall(t, h, "PUT", url, scenarioToken, data, 409, nil)
	if saved.Revision != 1 || len(saved.Ports) != 2 || saved.Ports["Eth1/1"].VLANs != "120,130-132" {
		t.Fatal(saved)
	}
	qosCall(t, h, "PUT", url, scenarioToken, map[string]any{"Revision": 1, "Ports": ports[:1], "Settings": switchPort{Mode: "access", VLANs: "10"}}, 400, nil)
	planURL := "lab/ports/preview"
	input := map[string]any{"Action": "plan", "Name": sw, "SwitchID": 1, "Revision": 1, "Ports": ports[:1]}
	qosCall(t, h, "POST", planURL, key.Token, input, 403, nil)
	qosCall(t, h, "POST", planURL, scenarioToken, input, 409, nil)
	input["Ports"] = ports
	var c change
	qosCall(t, h, "POST", planURL, scenarioToken, input, 200, &c)
	if c.State != "pending" || !maps.Equal(c.SwitchAfter, saved.Ports) || len(c.SwitchBefore) != 2 {
		t.Fatal(c)
	}
	act := func(action, role string, drain bool, code int) change {
		t.Helper()
		var out change
		var result any
		if code == 200 {
			result = &out
		}
		qosCall(t, h, "POST", "lab", role, map[string]any{"ID": c.ID, "Action": action, "Drained": drain}, code, result)
		return out
	}
	act("approve", "operator", false, 403)
	act("approve", "reviewer", false, 200)
	act("apply", "operator", false, 409)
	if out := act("apply", "operator", true, 200); out.State != "applied" || out.Writes != 1 {
		t.Fatal(out)
	}
	if out := act("apply", "operator", true, 200); out.Writes != 0 {
		t.Fatal(out)
	}
	if out := act("rollback", "operator", true, 200); out.State != "rolled-back" || out.Writes != 1 {
		t.Fatal(out)
	}
	qosCall(t, h, "POST", planURL, scenarioToken, input, 200, &c)
	act("approve", "reviewer", false, 200)
	qosCall(t, h, "PUT", url, scenarioToken, map[string]any{"Revision": 1, "Ports": ports, "Clear": true}, 200, nil)
	act("apply", "operator", true, 409)
	qosCall(t, h, "DELETE", "devices/1", scenarioToken, nil, 204, nil)
	var n int
	if err = db.QueryRow("SELECT count(*) FROM switch_ports").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
