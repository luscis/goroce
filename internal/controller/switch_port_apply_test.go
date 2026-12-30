package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/driver/model"
)

type portFixture struct {
	*fixtureDevice
	requests []driver.PortRequest
	conflict bool
	observed map[string]driver.PortSettings
	drift    bool
	block    chan struct{}
}

func (d *portFixture) SwitchPorts(_ context.Context, req driver.PortRequest) (driver.PortPlan, error) {
	if d.conflict {
		return driver.PortPlan{}, model.PortConflict("不同 VLAN")
	}
	d.requests = append(d.requests, req)
	if req.Digest != "" {
		if d.block != nil {
			<-d.block
		}
		d.observed = req.Targets
	}
	if req.Targets == nil && !d.drift {
		return driver.PortPlan{Global: true, Ports: d.observed}, nil
	}
	if req.MigrateVLAN && req.Digest != "" {
		return driver.PortPlan{Global: true, Ports: req.Targets, GroupVLAN: &driver.PortSettings{Mode: "access", VLANs: "99"}}, nil
	}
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
	qosCall(t, h, "POST", path+"/lacp/apply", scenarioToken, invalid, 200, nil)
	if len(d.requests) != 1 || !d.requests[0].MigrateVLAN {
		t.Fatal(d.requests)
	}
	d.requests = nil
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
		var task configTask
		qosCall(t, h, "POST", url+"/apply", scenarioToken, confirm, 202, &task)
		task = waitTask(t, h, task.ID)
		if task.State != "succeeded" || json.Unmarshal(task.Result, &plan) != nil {
			t.Fatal(task)
		}
		if plan.DeviceRevision != req.DeviceRevision+1 {
			t.Fatal(plan)
		}
		req.DeviceRevision = plan.DeviceRevision
		if len(d.requests) != 4 || d.requests[3].Targets != nil || d.requests[0].Targets != nil || d.requests[0].Feature != feature || d.requests[1].Digest != "" || d.requests[2].Digest == "" {
			t.Fatal(d.requests)
		}
		for _, r := range d.requests[1:3] {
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

func waitTask(t *testing.T, h http.Handler, id int64) configTask {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var task configTask
		qosCall(t, h, "GET", fmt.Sprintf("tasks/%d", id), scenarioToken, nil, 200, &task)
		if task.Finished != 0 {
			return task
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("task did not finish", id)
	return configTask{}
}

func TestAsyncPortTasks(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := &portFixture{fixtureDevice: &fixtureDevice{}, block: make(chan struct{}), drift: true}
	h, err := (inventory{db: db, open: func(string, string) (driver.Driver, error) { return d, nil }}).handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO devices(name,driver,target,snapshot,revision) VALUES('leaf','onyx-ssh','leaf','{"Interfaces":[{"Name":"Eth1/2"},{"Name":"Eth1/3"}]}',5)`); err != nil {
		t.Fatal(err)
	}
	const path = "devices/1/ports"
	ports := []string{"Eth1/2", "Eth1/3"}
	qosCall(t, h, "PUT", path, scenarioToken, map[string]any{"Ports": ports[1:], "Settings": switchPort{Mode: "access", VLANs: "99"}}, 200, nil)
	qosCall(t, h, "PUT", path, scenarioToken, map[string]any{"Revision": 1, "Ports": ports, "Settings": switchPort{LACP: "active", Group: 12}}, 200, nil)
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "op", "Days": 1, "Permissions": []string{"network", "apply", "scan"}}, 201, &key)
	req := portCommandRequest{DeviceRevision: 5, Revision: 2, Ports: ports, Confirm: true, Digest: strings.Repeat("a", 64)}
	var first, second configTask
	qosCall(t, h, "POST", path+"/lacp/apply", scenarioToken, req, 202, &first)
	qosCall(t, h, "POST", path+"/lacp/apply", key.Token, req, 202, &second)
	if first.State != "queued" || second.ID != first.ID+1 {
		t.Fatal(first, second)
	}
	qosCall(t, h, "GET", fmt.Sprintf("tasks/%d", first.ID), key.Token, nil, 404, nil)
	var page struct{ Items []configTask }
	qosCall(t, h, "GET", "tasks", key.Token, nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != second.ID {
		t.Fatal(page)
	}
	qosCall(t, h, "DELETE", fmt.Sprintf("tokens/%d", key.ID), scenarioToken, nil, 204, nil)
	close(d.block)
	if r := waitTask(t, h, first.ID); r.State != "check_failed" || !strings.Contains(r.Error, "对账") {
		t.Fatal(r)
	}
	if r := waitTask(t, h, second.ID); r.State != "failed" || !strings.Contains(r.Error, "权限") {
		t.Fatal(r)
	}
	if len(d.requests) != 2 {
		t.Fatal(d.requests)
	}
}

func TestMigrationRetiresOnlyVerifiedVLANs(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := &portFixture{fixtureDevice: &fixtureDevice{}}
	h, err := (inventory{db: db, open: func(string, string) (driver.Driver, error) { return d, nil }}).handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO devices(name,driver,access_method,target,snapshot,revision) VALUES('leaf','huawei-s5720s-28p-si-ac','ssh','leaf','{"Interfaces":[{"Name":"GigabitEthernet0/0/3"},{"Name":"GigabitEthernet0/0/4"}]}',5)`); err != nil {
		t.Fatal(err)
	}
	const path = "devices/1/ports"
	ports := []string{"GigabitEthernet0/0/3", "GigabitEthernet0/0/4"}
	qosCall(t, h, "PUT", path, scenarioToken, map[string]any{"Ports": ports[1:], "Settings": switchPort{LLDP: "on", Mode: "access", VLANs: "99"}}, 200, nil)
	qosCall(t, h, "PUT", path, scenarioToken, map[string]any{"Revision": 1, "Ports": ports, "Settings": switchPort{LACP: "lacp", Group: 12}}, 200, nil)
	req := portCommandRequest{DeviceRevision: 5, Revision: 2, Ports: ports, Confirm: true, MigrateVLAN: true, Digest: strings.Repeat("a", 64)}
	var task configTask
	d.conflict = true
	qosCall(t, h, "POST", path+"/lacp/apply", scenarioToken, req, 202, &task)
	if r := waitTask(t, h, task.ID); r.State != "failed" || r.Error != "不同 VLAN" {
		t.Fatal(r)
	}
	var target portTargets
	qosCall(t, h, "GET", path, scenarioToken, nil, 200, &target)
	if target.Revision != 2 || target.Ports[ports[1]].VLANs != "99" {
		t.Fatal(target)
	}
	d.conflict = false
	qosCall(t, h, "POST", path+"/lacp/apply", scenarioToken, req, 202, &task)
	var plan driver.PortPlan
	if r := waitTask(t, h, task.ID); r.State != "succeeded" || json.Unmarshal(r.Result, &plan) != nil || plan.Revision != 3 || plan.GroupVLAN.VLANs != "99" {
		t.Fatal(r)
	}
	qosCall(t, h, "GET", path, scenarioToken, nil, 200, &target)
	if target.Revision != 3 || target.Ports[ports[1]] != (switchPort{LACP: "lacp", Group: 12, LLDP: "on"}) {
		t.Fatal(target)
	}
}
