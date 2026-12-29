package controller

import (
	"encoding/json"
	"testing"

	"github.com/luscis/goroce/internal/driver"
)

func TestLosslessVLAN(t *testing.T) {
	i, h := testController(t)
	snap := scenario{name: "lacp", cards: 2, bond: "802.3ad"}.fixtures()["node-1"].snap
	snap.Interfaces[0].Name = "p2p1_0"
	snap.Interfaces[0].Bond = ""
	snap.Interfaces[1].VirtualFunction = true
	snap.Networks = []driver.Network{{Interface: "p2p1_0", Addresses: []string{"192.0.2.1/24"}}}
	ports := qosFrom(snap, 1, false).Ports
	if _, ok := ports["p2p1_0"]; !ok {
		t.Fatal("missing untagged PF in QoS readback")
	}
	if _, ok := ports[snap.Interfaces[1].Name]; ok {
		t.Fatal("VF included in PF readback")
	}
	raw, _ := json.Marshal(snap)
	if _, err := i.db.Exec("INSERT INTO devices(name,driver,access_method,target,snapshot) VALUES('node-1','linux-ssh','ssh','node-1',?)", raw); err != nil {
		t.Fatal(err)
	}
	url := "?id=1&name=node-1"
	on, off := true, false
	q := policy{QoS: &driver.QoS{NP: &on, RP: &off, PFC: &on}}
	// An untagged PF with a direct IP and a bond without any network
	// targets must both allow lossless settings.
	qosCall(t, h, "GET", "qos"+url+"&port="+snap.Interfaces[1].Name, scenarioToken, nil, 404, nil)
	qosCall(t, h, "PUT", "qos"+url+"&port=p2p1_0", scenarioToken, q, 200, &q)
	net := networkPolicy{Links: []driver.Network{
		{Interface: "p2p1_0", Addresses: []string{"192.0.2.1/24"}},
		{Interface: "bond1", VLAN: 21},
	}}
	qosCall(t, h, "PUT", "network"+url, scenarioToken, net, 200, &net)
	qosCall(t, h, "PUT", "qos"+url, scenarioToken, q, 200, &q)
	net.Links[1].VLAN = 4095
	qosCall(t, h, "PUT", "network"+url, scenarioToken, net, 400, nil)
	net.Links = []driver.Network{}
	qosCall(t, h, "PUT", "network"+url, scenarioToken, net, 200, &net)
	qosCall(t, h, "PUT", "qos"+url, scenarioToken, q, 200, &q)
	var token accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "qos", "Days": 1, "Permissions": []string{"qos"}}, 201, &token)
	apply := map[string]any{"Revision": q.Revision, "Confirm": true}
	qosCall(t, h, "POST", "qos/apply"+url, token.Token, apply, 403, nil)
	qosCall(t, h, "POST", "qos/apply"+url, scenarioToken, apply, 400, nil)
	apply["Revision"] = q.Revision - 1
	qosCall(t, h, "POST", "qos/apply"+url, scenarioToken, apply, 409, nil)
	q.QoS.NP = &off
	qosCall(t, h, "PUT", "qos"+url, scenarioToken, q, 200, nil)
	qosCall(t, h, "PUT", "network"+url, scenarioToken, net, 200, nil)
	qosCall(t, h, "DELETE", "devices/1", scenarioToken, nil, 204, nil)
	var remaining int
	if err := i.db.QueryRow("SELECT (SELECT count(*) FROM port_policy)+(SELECT count(*) FROM network_policy)").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("orphaned server targets")
	}
}
