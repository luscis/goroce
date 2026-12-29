package controller

import (
	"context"
	"database/sql"
	"net/http"
	"slices"
	"testing"

	"github.com/luscis/goroce/internal/driver"
)

type checkFixture struct {
	*fixtureDevice
	ports []string
}

func (d *checkFixture) CheckQoS(_ context.Context, ports []string) ([]driver.CommandResult, error) {
	d.ports = ports
	return []driver.CommandResult{{Command: "show qos", Output: "TC 3"}}, nil
}
func TestSwitchQoSCheck(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := &checkFixture{fixtureDevice: &fixtureDevice{}}
	inv := inventory{db: db, open: func(mode, target string) (driver.Driver, error) { return d, nil }}
	h, err := inv.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO devices(name,driver,target,snapshot,revision) VALUES('leaf-1','onyx-ssh','leaf-1','{"Interfaces":[{"Name":"Eth1/2"},{"Name":"Eth1/3"}]}',5)`); err != nil {
		t.Fatal(err)
	}
	const path = "devices/1/qos/check"
	var token accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "QoS only", "Days": 1, "Permissions": []string{"qos"}}, 201, &token)
	qosCall(t, h, "POST", path, token.Token, map[string]any{"Revision": 5}, 403, nil)
	qosCall(t, h, "POST", path, scenarioToken, map[string]any{"Revision": 4}, 409, nil)
	qosCall(t, h, "POST", path, scenarioToken, map[string]any{"Revision": 5, "Command": "show version"}, 400, nil)
	qosCall(t, h, "POST", path, scenarioToken, map[string]any{"Revision": 5, "Port": "Eth1/2\nexit"}, 400, nil)
	if d.ports != nil {
		t.Fatal("unexpected device read")
	}
	var results []driver.CommandResult
	qosCall(t, h, "POST", path, scenarioToken, map[string]any{"Revision": 5, "Port": "Eth1/3"}, 200, &results)
	if !slices.Equal(d.ports, []string{"Eth1/3"}) || len(results) != 1 || results[0].Output != "TC 3" {
		t.Fatal(d.ports, results)
	}
	qosCall(t, h, "POST", path, scenarioToken, map[string]any{"Revision": 5}, 200, &results)
	if !slices.Equal(d.ports, []string{"Eth1/2", "Eth1/3"}) {
		t.Fatal(d.ports)
	}
}

func TestSwitchApplyGuards(t *testing.T) {
	inv, h := testController(t)
	const path = "devices/1/qos/apply"
	if _, err := inv.db.Exec(`INSERT INTO devices(id,name,driver,target,snapshot,revision) VALUES(1,'leaf-1','onyx-ssh','leaf-1','{"Interfaces":[{"Name":"Eth1/2"}]}',5)`); err != nil {
		t.Fatal(err)
	}
	for _, permissions := range [][]string{{"scan", "qos"}, {"scan", "apply"}, {"apply", "qos"}} {
		var token accessKey
		qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": permissions[0] + "-" + permissions[1], "Days": 1, "Permissions": permissions}, 201, &token)
		qosCall(t, h, "POST", path, token.Token, map[string]any{"Revision": 1, "DeviceRevision": 5}, 403, nil)
	}
	qosCall(t, h, "POST", path, scenarioToken, map[string]any{"Revision": 1, "DeviceRevision": 5}, 400, nil)
	if _, err := inv.db.Exec("INSERT INTO device_credentials(device,credential) VALUES(1,99)"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []map[string]any{
		{"Revision": 1, "DeviceRevision": 5, "Confirm": true},
		{"Revision": 1, "DeviceRevision": 5, "Digest": "bad"},
		{"Revision": 1, "DeviceRevision": 5, "Commands": []string{"exit"}},
	} {
		qosCall(t, h, "POST", path, scenarioToken, v, 400, nil)
	}
	qosCall(t, h, "POST", path, scenarioToken, map[string]any{"Revision": 1, "DeviceRevision": 4}, 409, nil)
	qosCall(t, h, "POST", path, scenarioToken, map[string]any{"Revision": 1, "DeviceRevision": 5}, 409, nil)
}
