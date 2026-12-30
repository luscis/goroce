package controller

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
	snap.Interfaces[1].Name = "enp1s0f1"
	snap.Interfaces[1].PCI = "0000:01:00.1"
	raw, _ := json.Marshal(snap)
	if _, err := i.db.Exec("INSERT INTO devices(name,driver,access_method,target,snapshot) VALUES('node-1','linux-ssh','ssh','node-1',?)", raw); err != nil {
		t.Fatal(err)
	}
	b := driver.Bond{Name: "bond0", Mode: "active-backup", Members: []string{"enp1s0f0", "enp1s0f1"}, Primary: "enp1s0f1", MIIMon: 100}
	url := "?id=1&name=node-1"
	data := networkPolicy{Bonds: []driver.Bond{b}, Links: []driver.Network{{Interface: b.Name, VLAN: 120}}}
	for _, bad := range []func(*driver.Bond){
		func(x *driver.Bond) { x.Name = "enp1s0f0" }, func(x *driver.Bond) { x.Name = "../etc" },
		func(x *driver.Bond) { x.Members = []string{"enp1s0f1", "enp1s0f1"} },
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
	data.Links[0] = driver.Network{Interface: b.Name}
	data.Bonds[0].Primary = ""
	data.Bonds[0].UpDelay, data.Bonds[0].DownDelay = 100, 100
	qosCall(t, h, "PUT", "network"+url, scenarioToken, data, 200, &data)
	if b := data.Bonds[0]; b.Primary != "" || b.UpDelay != 100 || b.DownDelay != 100 {
		t.Fatal("unexpected automatic primary or delay settings", b)
	}
	data.Bonds = []driver.Bond{}
	data.Links = []driver.Network{{Interface: "enp1s0f0", VLAN: 120}, {Interface: "enp1s0f1", VLAN: 121}}
	qosCall(t, h, "PUT", "network"+url, scenarioToken, data, 200, &data)
	var token accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "net", "Days": 1, "Permissions": []string{"network"}}, 201, &token)
	qosCall(t, h, "POST", "network/bond"+url, token.Token, map[string]any{"Action": "apply", "Confirm": true, "Revision": data.Revision, "Bond": "bond0"}, 403, nil)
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
	m := &monitor{db: db, client: *server.Client(), roles: map[string]tokenSource{"operator": staticTokenSource("op"), "reviewer": staticTokenSource("review")}, endpoints: map[string]int{node: server.Listener.Addr().(*net.TCPAddr).Port, leaf: sw.Listener.Addr().(*net.TCPAddr).Port}, expected: map[string]map[string]metric{}, latest: map[string][]metric{}}
	plan := fabric.Plan{Switches: []fabric.Switch{{Name: leaf, Plane: "A", PortPrefix: "Eth1/"}}, Hosts: []fabric.Host{{Name: node, Connections: []fabric.Connection{{Leaf: leaf, LeafPort: 1, Netdev: "eth0"}, {Leaf: leaf, LeafPort: 2, Netdev: "eth1"}}}}}
	h, err := m.routes(plan, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	h, err = inventoryHandler(db, h, scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(driver.Snapshot{BondLab: true, LLDP: "simulated", Interfaces: []driver.Interface{{Name: "eth0", Card: "card0"}, {Name: "eth1", Card: "card0"}}})
	if _, err = db.Exec("INSERT INTO devices(name,driver,access_method,target,snapshot) VALUES(?,'linux-ssh','ssh','sim',?)", node, raw); err != nil {
		t.Fatal(err)
	}
	p := networkPolicy{Bonds: []driver.Bond{b}, Links: []driver.Network{{Interface: b.Name, VLAN: 120, VLANDevice: "ipsan-0", Addresses: []string{"10.0.0.5/24"}}}}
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
	if c.State != "pending" || c.BondBefore == nil || !c.BondBefore.Bond.Remove || !reflect.DeepEqual(c.BondAfter.Bond, b) || c.BondAfter.Links[0].VLANDevice != "ipsan-0" {
		t.Fatal(c)
	}
	act := func(action, actor string, code int) {
		t.Helper()
		qosCall(t, h, "POST", "lab", actor, map[string]any{"Action": action, "ID": c.ID, "Drained": true}, code, nil)
	}
	act("apply", "op", 409)
	act("approve", "review", 200)
	// If a rescan splits a pair across cards, approval cannot authorize it.
	if _, err = db.Exec("UPDATE devices SET snapshot=json_set(snapshot,'$.Interfaces[1].Card','other') WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	act("apply", "op", 409)
	if _, err = db.Exec("UPDATE devices SET snapshot=? WHERE id=1", raw); err != nil {
		t.Fatal(err)
	}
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

func TestBondPhysicalPairs(t *testing.T) {
	for _, tc := range []struct {
		name string
		nics []driver.Interface
		want bool
	}{
		{"serial", []driver.Interface{{Name: "p0", Card: "A"}, {Name: "p1", Card: "A"}}, true},
		{"pci", []driver.Interface{{Name: "p0", PCI: "0000:41:00.0"}, {Name: "p1", PCI: "0000:41:00.1"}}, true},
		{"different slots", []driver.Interface{{Name: "p0", PCI: "0000:41:00.0"}, {Name: "p1", PCI: "0000:42:00.0"}}, false},
		{"different serials", []driver.Interface{{Name: "p0", Card: "A", PCI: "0000:41:00.0"}, {Name: "p1", Card: "B", PCI: "0000:41:00.1"}}, false},
		{"unknown", []driver.Interface{{Name: "p0"}, {Name: "p1"}}, false},
		{"virtual function", []driver.Interface{{Name: "p0", Card: "A"}, {Name: "p1", Card: "A", VirtualFunction: true}}, false},
		{"four port", []driver.Interface{{Name: "p0", Card: "A"}, {Name: "p1", Card: "A"}, {Name: "p2", Card: "A", Bond: "bond1"}, {Name: "p3", Card: "A", State: "down"}}, false},
		{"unavailable peer", []driver.Interface{{Name: "p0", Card: "A"}, {Name: "p1", Card: "A", Bond: "bond1"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, b := range []driver.Bond{
				{Name: "bond0", Mode: "active-backup", Members: []string{"p1", "p0"}, MIIMon: 100, Primary: "p0"},
				{Name: "bond0", Mode: "802.3ad", Members: []string{"p0", "p1"}, MIIMon: 100, Hash: "layer3+4", Rate: "fast"},
			} {
				d := policyDevice{nics: tc.nics}
				if err := d.bondParents([]driver.Bond{b}); (err == nil) != tc.want {
					t.Fatalf("mode %s, want valid=%t, got %v", b.Mode, tc.want, err)
				}
			}
		})
	}
}

func TestBondPairAPI(t *testing.T) {
	i, h := testController(t)
	snap := scenario{name: "pair", cards: 2}.fixtures()["node-1"].snap
	raw, _ := json.Marshal(snap)
	if _, err := i.db.Exec("INSERT INTO devices(name,driver,access_method,target,snapshot) VALUES('node-1','linux-ssh','ssh','node-1',?)", raw); err != nil {
		t.Fatal(err)
	}
	const url = "?id=1&name=node-1"
	const a, b, c, d = "enp1s0f0", "enp1s0f1", "enp2s0f0", "enp2s0f1"
	one := driver.Bond{Name: "bond0", Mode: "active-backup", Members: []string{a, b}, MIIMon: 100, Primary: a}
	two := driver.Bond{Name: "bond1", Mode: "802.3ad", Members: []string{c, d}, MIIMon: 100, Hash: "layer3+4", Rate: "fast"}
	for _, members := range [][]string{{a}, {a, a}, {a, c}, {a, b, c}, {a, b, c, d}} {
		for _, invalid := range []driver.Bond{one, two} {
			invalid.Members = members
			qosCall(t, h, "PUT", "network"+url, scenarioToken, networkPolicy{Bonds: []driver.Bond{invalid}, Links: []driver.Network{}}, 400, nil)
		}
	}
	p := networkPolicy{Bonds: []driver.Bond{one, two}, Links: []driver.Network{}}
	qosCall(t, h, "PUT", "network"+url, scenarioToken, p, 200, &p)
	if p.Revision != 1 || len(p.Bonds) != 2 {
		t.Fatal(p)
	}
	// A new scan moved the second port to another slot.
	snap.Interfaces[1].PCI = "0000:03:00.0"
	snap.BondLab = true
	raw, _ = json.Marshal(snap)
	if _, err := i.db.Exec("UPDATE devices SET snapshot=?", raw); err != nil {
		t.Fatal(err)
	}
	qosCall(t, h, "POST", "network/bond"+url, scenarioToken, map[string]any{"Action": "apply", "Confirm": true, "Bond": "bond0", "Revision": 1}, 409, nil)
	qosCall(t, h, "PUT", "network"+url, scenarioToken, p, 400, nil)
	p.Bonds[0] = driver.Bond{Name: "bond0", Remove: true}
	qosCall(t, h, "PUT", "network"+url, scenarioToken, p, 200, nil)
}

func TestSwitchServerBondPair(t *testing.T) {
	i, h := testController(t)
	fixtures := scenario{name: "pair", cards: 2}.fixtures()
	sw := fixtures["leaf-a0"].snap
	setPeers := func(second string) {
		sw.Neighbors = []driver.Neighbor{
			{Local: "Eth1/1", Remote: "node-1", Port: "enp1s0f0"},
			{Local: "Eth1/2", Remote: "node-1", Port: second},
		}
		raw, _ := json.Marshal(sw)
		if _, err := i.db.Exec("UPDATE devices SET snapshot=? WHERE id=1", raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"leaf-a0", "node-1"} {
		f := fixtures[name]
		raw, _ := json.Marshal(f.snap)
		if _, err := i.db.Exec("INSERT INTO devices(name,driver,target,snapshot) VALUES(?,?,?,?)", name, f.mode, name, raw); err != nil {
			t.Fatal(err)
		}
	}
	const path = "devices/1/ports?name=leaf-a0"
	input := map[string]any{"Ports": []string{"Eth1/1", "Eth1/2"}, "Settings": switchPort{LACP: "active", Group: 10}}
	setPeers("enp2s0f1")
	qosCall(t, h, "PUT", path, scenarioToken, input, 400, nil)
	setPeers("enp1s0f0")
	qosCall(t, h, "PUT", path, scenarioToken, input, 400, nil)
	setPeers("enp1s0f1")
	qosCall(t, h, "PUT", path, scenarioToken, input, 200, nil)
}
