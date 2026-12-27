package main

import (
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func TestBondTargets(t *testing.T) {
	i, h := testController(t)
	snap := scenario{name: "dual", cards: 2}.fixtures()["node-1"].snap
	raw, _ := json.Marshal(snap)
	if _, err := i.db.Exec("INSERT INTO devices(name,driver,target,snapshot) VALUES('node-1','linux-inventory','node-1',?)", raw); err != nil {
		t.Fatal(err)
	}
	b := driver.Bond{Name: "bond0", Mode: "active-backup", Members: []string{"enp1s0f0", "enp2s0f0"}, Primary: "enp2s0f0", MIIMon: 100}
	url := "?id=1&name=node-1"
	data := networkPolicy{Bonds: []driver.Bond{b}, Links: []driver.Network{{Interface: b.Name, VLAN: 120}}}
	for _, bad := range []func(*driver.Bond){
		func(x *driver.Bond) { x.Name = "enp1s0f0" }, func(x *driver.Bond) { x.Name = "../etc" },
		func(x *driver.Bond) { x.Members = []string{"enp2s0f0", "enp2s0f0"} },
		func(x *driver.Bond) { x.Members = []string{"enp1s0f0", "unknown"} },
		func(x *driver.Bond) { x.Primary = "other" }, func(x *driver.Bond) { x.MIIMon = 0 },
		func(x *driver.Bond) { x.Mode = "802.3ad" }, func(x *driver.Bond) { x.Remove = true },
	} {
		invalid := b
		bad(&invalid)
		qosCall(t, h, "PUT", "network"+url, scenarioToken, networkPolicy{Bonds: []driver.Bond{invalid}, Links: []driver.Network{}}, 400, nil)
	}
	data.Links[0].Interface = "enp1s0f0"
	qosCall(t, h, "PUT", "network"+url, scenarioToken, data, 400, nil)
	data.Links[0].Interface = b.Name
	qosCall(t, h, "PUT", "network"+url, scenarioToken, data, 200, &data)
	if data.Revision != 1 || !reflect.DeepEqual(data.Bonds[0], b) {
		t.Fatal(data)
	}
	on := true
	qosCall(t, h, "PUT", "qos"+url, scenarioToken, policy{QoS: &driver.QoS{NP: &on, RP: &on}}, 200, nil)
	data.Links[0].VLAN = 0
	qosCall(t, h, "PUT", "network"+url, scenarioToken, data, 400, nil)
	data.Bonds = []driver.Bond{}
	data.Links = []driver.Network{{Interface: "enp1s0f0", VLAN: 120}, {Interface: "enp2s0f0", VLAN: 121}}
	qosCall(t, h, "PUT", "network"+url, scenarioToken, data, 200, nil)
	var token accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "net", "Days": 1, "Permissions": []string{"network"}}, 201, &token)
	qosCall(t, h, "POST", "network/bond"+url, token.Token, map[string]any{"Action": "apply", "Confirm": true, "Revision": 2, "Bond": "bond0"}, 403, nil)
}

func TestBondLab(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const node = "node-1"
	const leaf = "leaf-a0"
	modes := switchPort{LLDP: "on", LACP: "active", Group: 10, Mode: "trunk", VLANs: "120"}
	b := driver.Bond{Name: "bond0", Mode: "active-backup", Members: []string{"eth0", "eth1"}, Primary: "eth0", MIIMon: 100}
	empty := driver.BondState{Bond: driver.Bond{Name: "bond0", Remove: true}}
	state := empty
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "POST" {
			var change struct {
				Before driver.BondState `json:"expected_bond"`
				After  driver.BondState `json:"bond"`
			}
			if json.NewDecoder(r.Body).Decode(&change) != nil || !reflect.DeepEqual(change.Before, state) {
				http.Error(w, "drift", 409)
				return
			}
			state = change.After
		}
		bonds := map[string]driver.BondState{}
		if !state.Bond.Remove {
			bonds[b.Name] = state
		}
		json.NewEncoder(w).Encode(map[string]any{"Name": node, "Simulated": true, "Ports": []reading{{Port: "eth0", Peer: leaf, Remote: "Eth1/1"}, {Port: "eth1", Peer: leaf, Remote: "Eth1/2"}}, "Bonds": bonds})
	}))
	defer server.Close()
	sw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		json.NewEncoder(w).Encode(sample{Name: leaf, Simulated: true, Ports: []reading{{Port: "Eth1/1", Peer: node, Remote: "eth0", Switch: &modes}, {Port: "Eth1/2", Peer: node, Remote: "eth1", Switch: &modes}}})
	}))
	defer sw.Close()
	m := &monitor{db: db, client: *server.Client(), keys: map[string]string{"operator": "op", "reviewer": "review"}, endpoints: map[string]int{node: server.Listener.Addr().(*net.TCPAddr).Port, leaf: sw.Listener.Addr().(*net.TCPAddr).Port}, expected: map[string]map[string]metric{}, latest: map[string][]metric{}}
	plan := fabric.Plan{Switches: []fabric.Switch{{Name: leaf, Plane: "A", PortPrefix: "Eth1/"}}, Hosts: []fabric.Host{{Name: node, Connections: []fabric.Connection{{Leaf: leaf, LeafPort: 1, Netdev: "eth0"}, {Leaf: leaf, LeafPort: 2, Netdev: "eth1"}}}}}
	h, err := m.routes(plan, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	h, err = inventoryHandler(db, h, scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(driver.Snapshot{BondLab: true, LLDP: "simulated", Interfaces: []driver.Interface{{Name: "eth0"}, {Name: "eth1"}}})
	if _, err = db.Exec("INSERT INTO devices(name,driver,target,snapshot) VALUES(?,'linux-inventory','sim',?)", node, raw); err != nil {
		t.Fatal(err)
	}
	p := networkPolicy{Bonds: []driver.Bond{b}, Links: []driver.Network{{Interface: b.Name, VLAN: 120, Addresses: []string{"10.0.0.5/24"}}}}
	qosCall(t, h, "PUT", "network?id=1&name=node-1", scenarioToken, p, 200, nil)
	req := map[string]any{"Action": "plan", "NodeID": 1, "Name": node, "Port": "eth0", "Bond": b.Name, "Revision": 1}
	const preview = "lab/bond/preview"
	qosCall(t, h, "POST", preview, scenarioToken, req, 409, nil)
	mu.Lock()
	modes.Group = 0
	modes.LACP = "off"
	mu.Unlock()
	var c change
	qosCall(t, h, "POST", preview, scenarioToken, req, 200, &c)
	if c.State != "pending" || c.BondBefore == nil || !c.BondBefore.Bond.Remove || !reflect.DeepEqual(c.BondAfter.Bond, b) {
		t.Fatal(c)
	}
	act := func(action, actor string, code int) {
		t.Helper()
		qosCall(t, h, "POST", "lab", actor, map[string]any{"Action": action, "ID": c.ID, "Drained": true}, code, nil)
	}
	act("apply", "op", 409)
	act("approve", "review", 200)
	mu.Lock()
	modes.VLANs = "20"
	mu.Unlock()
	act("apply", "op", 409)
	mu.Lock()
	modes.VLANs = "120"
	mu.Unlock()
	act("apply", "op", 200)
	mu.Lock()
	if !reflect.DeepEqual(state, *c.BondAfter) {
		t.Error("apply mismatch", state)
	}
	mu.Unlock()
	act("rollback", "op", 200)
	mu.Lock()
	if !reflect.DeepEqual(state, empty) {
		t.Error("rollback mismatch", state)
	}
	mu.Unlock()
}
