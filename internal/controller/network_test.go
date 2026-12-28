package controller

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/luscis/goroce/internal/driver"
)

func TestServerNetwork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "network.db")
	plan, err := load(path, "../../examples/lab-32x16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h, err := inventoryHandler(db, http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	base := "network?plan=" + url.QueryEscape(plan.Name) + "&name="
	up := true
	good := driver.Network{Interface: "enp65s0f0", VLAN: 101, Up: &up, MTU: 9000, Addresses: []string{"10.30.0.1/24", "fd00::1/64"}}
	a, b := base+"node-001", base+"node-002"
	p := networkPolicy{Links: []driver.Network{good, {Interface: good.Interface, VLAN: 102, VLANDevice: "roce-storage", Addresses: []string{"10.31.0.1/24"}}}}
	qosCall(t, h, "PUT", a, "", p, 401, nil)
	qosCall(t, h, "PUT", base+"leaf-a0", scenarioToken, p, 404, nil)
	for _, invalid := range []driver.Network{
		{Interface: good.Interface, VLAN: 102, Alias: "read-only"}, {Interface: good.Interface, VLANDevice: "storage"},
		{Interface: good.Interface, VLAN: 102, VLANDevice: "enp65s0f0.101"},
		{Interface: good.Interface, VLAN: 102, VLANDevice: "enp129s0f0"},
		{Interface: good.Interface, VLAN: 102, VLANDevice: "lo"},
		{Interface: good.Interface, VLAN: 102, VLANDevice: "invalid/name"},
		{Interface: good.Interface, VLAN: 102, VLANDevice: "0123456789abcdef"},
		{Interface: good.Interface, VLAN: 102, ConnectedRoutes: []driver.ConnectedRoute{{Destination: "9.9.9.0/24", Source: "9.9.9.13"}}},
		{Interface: "not-a-nic"}, {Interface: good.Interface, VLAN: -1}, {Interface: good.Interface, VLAN: 4095},
		{Interface: good.Interface, MTU: 70000}, {Interface: good.Interface, Addresses: []string{"10.0.0.1"}},
		{Interface: good.Interface, Addresses: []string{"10.0.0.255/24"}},
		{Interface: good.Interface, Addresses: []string{"fd00::2/64"}, MTU: 800},
		{Interface: "enp129s0f0", Addresses: []string{"fd00:0:0::1/96"}}, good,
	} {
		qosCall(t, h, "PUT", a, scenarioToken, networkPolicy{Links: []driver.Network{good, invalid}}, 400, nil)
	}
	qosCall(t, h, "PUT", a, scenarioToken, p, 200, nil)
	var stored networkPolicy
	qosCall(t, h, "GET", a, scenarioToken, nil, 200, &stored)
	if len(stored.Links) != 2 || stored.Links[0].VLANDevice != "enp65s0f0.101" || stored.Links[1].VLANDevice != "roce-storage" {
		t.Fatal(stored)
	}
	qosCall(t, h, "PUT", a, scenarioToken, p, 409, nil)
	other := networkPolicy{Links: []driver.Network{{Interface: good.Interface, Addresses: []string{"10.30.0.2/24"}}}}
	qosCall(t, h, "PUT", b, scenarioToken, other, 200, nil)
	p.Revision = 1
	qosCall(t, h, "PUT", b, scenarioToken, p, 409, nil)
	var read networkPolicy
	qosCall(t, h, "GET", b, scenarioToken, nil, 200, &read)
	if read.Revision != 1 || read.Links[0].Addresses[0] != "10.30.0.2/24" {
		t.Fatal("conflict did not preserve existing target", read)
	}
	qosCall(t, h, "PUT", a, scenarioToken, networkPolicy{Revision: 1, Links: []driver.Network{}}, 200, nil)
	qosCall(t, h, "PUT", b, scenarioToken, p, 200, nil)
	// Physical members must not receive independent IPs when enslaved.
	device := scenario{name: "lacp", cards: 2, bond: "802.3ad"}.fixtures()["node-1"]
	raw, _ := json.Marshal(device.snap)
	if _, err = db.Exec("INSERT INTO devices(id,name,driver,target,snapshot) VALUES(1,'node-1',?,'node-1',?)", device.mode, raw); err != nil {
		t.Fatal(err)
	}
	e := "network?id=1&name=node-1"
	good.Interface = "enp1s0f0"
	qosCall(t, h, "PUT", e, scenarioToken, networkPolicy{Links: []driver.Network{good}}, 400, nil)
	good.Interface = "bond0"
	qosCall(t, h, "PUT", e, scenarioToken, networkPolicy{Links: []driver.Network{good}}, 200, nil)
	qosCall(t, h, "DELETE", "devices/1", scenarioToken, nil, 204, nil)
	var n int
	if err = db.QueryRow("SELECT count(*) FROM network_address WHERE realm='asset'").Scan(&n); err != nil || n != 0 {
		t.Fatal("dangling IP after deletion", err, n)
	}
}

func TestNetworkVLANNames(t *testing.T) {
	const parent = "bond-long-name"
	d := policyDevice{network: map[string]bool{parent: true, "bond2": true},
		nics:     []driver.Interface{{Name: "eth0", Bond: parent}},
		observed: []driver.Network{{Interface: parent, VLAN: 852, VLANDevice: "ipsan-0"}},
	}
	p := networkPolicy{Links: []driver.Network{{Interface: parent, VLAN: 852, VLANDevice: "ipsan-0"}}}
	if _, err := p.validate(d); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "eth0", "bond2", "bad space"} {
		p.Links[0].VLANDevice = name
		if _, err := p.validate(d); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	p.Links[0] = driver.Network{Interface: "bond2", VLAN: 852, VLANDevice: "ipsan-0"}
	if _, err := p.validate(d); err == nil {
		t.Fatal("reused another VLAN's scanned name")
	}
}
