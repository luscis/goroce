package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/driver/model"
)

type portFixture struct {
	*fixtureDevice
	requests []driver.PortRequest
	conflict bool
}

func (d *portFixture) SwitchPorts(_ context.Context, req driver.PortRequest) (driver.PortPlan, error) {
	if d.conflict {
		return driver.PortPlan{}, model.PortConflict("不同 VLAN")
	}
	d.requests = append(d.requests, req)
	return driver.PortPlan{Global: true, Ports: req.Targets, Digest: strings.Repeat("a", 64)}, nil
}

func TestSwitchPortCommands(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := &portFixture{fixtureDevice: &fixtureDevice{}}
	inv := inventory{db: db, open: func(mode, target string) (driver.Driver, error) { return d, nil }}
	h, err := inv.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO devices(name,driver,target,snapshot,revision) VALUES('leaf-1','onyx-ssh','leaf-1','{"Interfaces":[{"Name":"Eth1/2"},{"Name":"Eth1/3"}]}',5)`); err != nil {
		t.Fatal(err)
	}
	const path = "devices/1/ports"
	const policy = path + "?name=leaf-1"
	ports := []string{"Eth1/2", "Eth1/3"}
	goal := switchPort{LLDP: "on", LACP: "active", Group: 4, Mode: "trunk", VLANs: "20,10-12"}
	qosCall(t, h, "PUT", path, scenarioToken, map[string]any{"Ports": ports, "Settings": goal}, 200, nil)
	var byID portTargets
	qosCall(t, h, "GET", path, scenarioToken, nil, 200, &byID)
	if byID.Revision != 1 || byID.Ports[ports[0]].Group != 4 {
		t.Fatal(byID)
	}
	qosCall(t, h, "GET", path+"?name=wrong", scenarioToken, nil, 404, nil)
	req := portCommandRequest{DeviceRevision: 5, Revision: 1, Ports: ports}
	d.conflict = true
	qosCall(t, h, "POST", path+"/lacp/apply", scenarioToken, req, 409, nil)
	d.conflict = false
	invalid := req
	invalid.MigrateVLAN = true
	qosCall(t, h, "POST", path+"/lacp/apply", scenarioToken, invalid, 400, nil)
	invalid.MigrateVLAN = false
	invalid.EnableLACP = true
	qosCall(t, h, "POST", path+"/vlan/apply", scenarioToken, invalid, 400, nil)
	qosCall(t, h, "POST", path+"/lacp/apply", scenarioToken, invalid, 200, nil)
	if len(d.requests) != 1 || !d.requests[0].EnableLACP {
		t.Fatal(d.requests)
	}
	d.requests = nil
	for _, permissions := range [][]string{{"scan", "network"}, {"scan", "apply"}, {"apply", "network"}} {
		var key accessKey
		qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": strings.Join(permissions, "-"), "Days": 1, "Permissions": permissions}, 201, &key)
		qosCall(t, h, "POST", path+"/lldp/apply", key.Token, req, 403, nil)
	}
	qosCall(t, h, "POST", path+"/lldp/read", scenarioToken, req, 400, nil)
	qosCall(t, h, "POST", path+"/vlan/apply", scenarioToken, map[string]any{"Commands": []string{"exit"}}, 400, nil)
	for _, tc := range []struct {
		req  portCommandRequest
		code int
	}{
		{portCommandRequest{DeviceRevision: 4, Revision: 1, Ports: ports}, 409},
		{portCommandRequest{DeviceRevision: 5, Revision: 2, Ports: ports}, 409},
		{portCommandRequest{DeviceRevision: 5, Revision: 1, Ports: []string{"Eth1/2", "Eth1/2"}}, 400},
		{portCommandRequest{DeviceRevision: 5, Revision: 1, Ports: []string{"Eth1/2\nexit"}}, 400},
		{portCommandRequest{DeviceRevision: 5, Revision: 1, Ports: ports, Confirm: true}, 400},
		{portCommandRequest{DeviceRevision: 5, Revision: 1, Ports: ports, Digest: strings.Repeat("a", 64)}, 400},
	} {
		qosCall(t, h, "POST", path+"/lldp/apply", scenarioToken, tc.req, tc.code, nil)
	}
	if len(d.requests) != 0 {
		t.Fatal(d.requests)
	}
	var reader accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "lacp-read", "Days": 1, "Permissions": []string{"scan"}}, 201, &reader)
	qosCall(t, h, "POST", path+"/lacp/read", reader.Token, req, 400, nil)
	qosCall(t, h, "POST", path+"/lacp/read", reader.Token, portCommandRequest{DeviceRevision: 5, Ports: ports}, 200, nil)
	if len(d.requests) != 1 || d.requests[0].Feature != "lacp" || d.requests[0].Targets != nil || d.requests[0].Digest != "" {
		t.Fatal(d.requests)
	}
	d.requests = nil
	for feature, expected := range map[string]driver.PortSettings{"lldp": {LLDP: "on"}, "lacp": {LACP: "active", Group: 4}, "vlan": {Mode: "trunk", VLANs: "10-12,20"}} {
		url := path + "/" + feature
		qosCall(t, h, "POST", url+"/read", scenarioToken, portCommandRequest{DeviceRevision: req.DeviceRevision, Ports: ports}, 200, nil)
		var plan driver.PortPlan
		qosCall(t, h, "POST", url+"/apply", scenarioToken, req, 200, &plan)
		confirm := req
		confirm.Confirm, confirm.Digest = true, plan.Digest
		qosCall(t, h, "POST", url+"/apply", scenarioToken, confirm, 200, &plan)
		if plan.DeviceRevision != req.DeviceRevision+1 {
			t.Fatal(plan)
		}
		req.DeviceRevision = plan.DeviceRevision
		if len(d.requests) != 3 || d.requests[0].Targets != nil || d.requests[0].Feature != feature || d.requests[1].Digest != "" || d.requests[2].Digest == "" {
			t.Fatal(d.requests)
		}
		for _, r := range d.requests[1:] {
			if r.Feature != feature || len(r.Targets) != 2 || r.Targets[ports[0]] != expected || r.Targets[ports[1]] != expected {
				t.Fatal(r)
			}
		}
		d.requests = nil
	}
	var raw []byte
	var fresh driver.Snapshot
	if err := db.QueryRow("SELECT snapshot FROM devices WHERE id=1").Scan(&raw); err != nil || json.Unmarshal(raw, &fresh) != nil {
		t.Fatal(err)
	}
	for _, p := range fresh.Interfaces {
		if p.Switch == nil || p.Switch.LLDP != "on" || p.Switch.Group != 4 || p.Switch.VLANs != "10-12,20" {
			t.Fatal(p)
		}
	}
	var saved portTargets
	qosCall(t, h, "PUT", policy, scenarioToken, map[string]any{"Revision": 1, "Ports": ports, "Feature": "vlan", "Clear": true}, 200, &saved)
	goal.Mode, goal.VLANs = "", ""
	if saved.Revision != 2 || saved.Ports[ports[0]] != goal {
		t.Fatal(saved)
	}
	req.Revision = 2
	qosCall(t, h, "POST", path+"/vlan/apply", scenarioToken, req, 409, nil)
	if len(d.requests) != 0 {
		t.Fatal(d.requests)
	}
}
