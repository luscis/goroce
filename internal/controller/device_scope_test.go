package controller

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func TestDeviceScope(t *testing.T) {
	i, _ := testController(t)
	_, err := i.db.Exec(`INSERT INTO devices(name,driver,target,snapshot) VALUES
 ('leaf-1','fakenos','one','{"Interfaces":[{"Name":"Eth1/1"}],"Neighbors":[{"Local":"Eth1/1","Remote":"leaf-2","Port":"Eth1/2"}]}'),
 ('leaf-2','fakenos','two','{"Interfaces":[{"Name":"Eth1/2"}]}'),
 ('core-1','h3c-comware7','router','{"ProductModel":"MSR36-40","Interfaces":[{"Name":"GigabitEthernet0/0/1"}]}'),
 ('node-1','linux-ssh','server',NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	i.planned = &fabric.Plan{Name: "secret-plan", Switches: []fabric.Switch{{Name: "leaf-2"}}}
	h, err := i.handler(handler(*i.planned), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	qosCall(t, h, "PUT", "topology/labels", scenarioToken, map[string]any{"Devices": []int{1, 2, 3, 4}, "Label": "lab"}, 204, nil)
	tag := func(token string, ids []int, labels []string, code int) {
		t.Helper()
		qosCall(t, h, "PUT", "devices/permission-labels", token, map[string]any{"Devices": ids, "PermissionLabels": labels}, code, nil)
	}
	tag(scenarioToken, []int{1}, []string{"red", " ops "}, 204)
	tag(scenarioToken, []int{1, 99}, []string{"wrong"}, 400)
	tag(scenarioToken, []int{2}, []string{"ops", " ops"}, 400)
	tag(scenarioToken, []int{1, 1}, []string{"ops"}, 400)
	tag(scenarioToken, []int{2}, nil, 400)
	issue := func(scope deviceScope, permissions []string, code int) accessKey {
		t.Helper()
		var key accessKey
		var out any
		if code == 201 {
			out = &key
		}
		qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "ops", "Days": 7, "Permissions": permissions, "DeviceScope": scope}, code, out)
		return key
	}
	perms := []string{"devices", "scan", "console", "network", "qos", "apply"}
	for _, invalid := range []deviceScope{{}, {IDs: []int64{1, 1}}, {IDs: []int64{9}}, {All: true, IDs: []int64{1}}, {PermissionLabels: []string{" "}}, {PermissionLabels: []string{"red", "red"}}} {
		issue(invalid, perms, 400)
	}
	scope := deviceScope{IDs: []int64{3}, PermissionLabels: []string{"ops"}}
	for _, p := range []string{"credentials", "credential_export", "audit"} {
		issue(scope, []string{p}, 400)
	}
	key := issue(scope, perms, 201)
	if key.DeviceScope.encode() != scope.encode() {
		t.Fatal("scope lost on issue")
	}
	route := "tokens/1"
	var user identity
	qosCall(t, h, "POST", "session", key.Token, nil, 200, &user)
	if user.DeviceScope.encode() != scope.encode() {
		t.Fatal("missing session scope")
	}
	check := func(method, path string, code int) string {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, nil)
		req.Header.Set("Authorization", "Session "+user.Session)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, w.Code, code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, path := range []string{"/", "/switches", "/api/v1/topology", "/api/v1/navigation", "/api/v1/devices", "/api/v1/topology/labels"} {
		res := check("GET", path, 200)
		for _, hidden := range []string{"leaf-2", "node-1", "secret-plan"} {
			if strings.Contains(res, hidden) {
				t.Errorf("%s leaked %s", path, hidden)
			}
		}
	}
	var v inventoryView
	qosCall(t, h, "GET", "navigation", key.Token, nil, 200, &v)
	if len(v.Devices) != 2 || v.Devices[0].ID != 3 || v.Devices[1].ID != 1 ||
		!slices.Equal(v.Devices[1].PermissionLabels, []string{"ops", "red"}) || len(v.Environments) != 1 || len(v.Environments[0].Members) != 2 || v.Environments[0].Label != "lab" {
		t.Fatal(v)
	}
	for _, request := range []string{
		"GET devices/2/ports",
		"PUT devices/2/ports",
		"POST devices/2/ports/lldp/apply",
		"POST devices/2/scan",
		"GET devices/2/diagnostics",
		"DELETE devices/2",
		"PUT devices/2",
		"POST devices/2/qos/check",
		"GET qos?id=2&name=leaf-2",
		"PUT qos?plan=secret-plan&name=leaf-2",
		"POST qos/apply",
		"POST devices/4/scan",
		"POST devices",
		"POST devices/test",
		"GET join-scripts",
		"PUT topology/labels",
		"GET performance",
		"GET events",
		"POST lab/preview",
	} {
		method, path, _ := strings.Cut(request, " ")
		qosCall(t, h, method, path, key.Token, nil, 403, nil)
	}
	check("GET", "/console/devices/2", 403)
	tag(key.Token, []int{2}, []string{"ops"}, 403)
	check("GET", "/api/v1/devices/3/ports", 200)
	check("GET", "/api/v1/qos?id=1&name=leaf-1", 200)
	qosCall(t, h, "PUT", "devices/1/ports", key.Token, map[string]any{"Ports": []string{"Eth1/1"}, "Settings": switchPort{LLDP: "on"}}, 200, nil)
	qosCall(t, h, "PUT", "devices/1", key.Token, deviceInput{Driver: "fakenos", Target: "new", Name: "leaf-3"}, 403, nil)
	qosCall(t, h, "PUT", "devices/1", key.Token, deviceInput{Driver: "fakenos", Target: "one", Name: "leaf-3"}, 200, nil)
	if _, err := i.db.Exec(`INSERT INTO config_tasks(owner,actor,action,target,state,created,device_id) VALUES
 (1,'ops','config.apply','leaf-3','succeeded',1,1),(1,'ops','config.apply','leaf-2','succeeded',1,2)`); err != nil {
		t.Fatal(err)
	}
	check("GET", "/api/v1/tasks/1", 200)
	check("GET", "/api/v1/tasks/2", 404)
	tag(scenarioToken, []int{1}, []string{}, 204)
	check("GET", "/api/v1/tasks/1", 404)
	check("GET", "/api/v1/devices/1/ports", 403)
	tag(scenarioToken, []int{2}, []string{"ops"}, 204)
	check("GET", "/api/v1/devices/2/ports", 200)
	qosCall(t, h, "PATCH", route, scenarioToken, map[string]any{"Permissions": []string{"scan"}}, 204, nil)
	check("GET", "/api/v1/devices/1/ports", 403)
	check("DELETE", "/api/v1/devices/2", 403)
	var keys []accessKey
	qosCall(t, h, "GET", "tokens", scenarioToken, nil, 200, &keys)
	if len(keys) != 2 || keys[1].DeviceScope.encode() != scope.encode() {
		t.Fatal("scope lost after permission edit")
	}
	var rotated accessKey
	qosCall(t, h, "POST", route+"/rotate", scenarioToken, nil, 200, &rotated)
	if rotated.DeviceScope.encode() != scope.encode() {
		t.Fatal("scope lost on rotation")
	}
	check("GET", "/api/v1/devices", 401)
	qosCall(t, h, "PATCH", route, scenarioToken, map[string]any{"Permissions": perms, "DeviceScope": deviceScope{PermissionLabels: []string{"empty"}}}, 204, nil)
	var devices []asset
	qosCall(t, h, "GET", "devices", rotated.Token, nil, 200, &devices)
	if len(devices) != 0 {
		t.Fatal("unmatched label widened access")
	}
	qosCall(t, h, "PATCH", route, scenarioToken, map[string]any{"Permissions": perms, "DeviceScope": deviceScope{All: true}}, 204, nil)
	qosCall(t, h, "GET", "devices", rotated.Token, nil, 200, &devices)
	if len(devices) != 4 {
		t.Fatal("failed to restore global access")
	}
}

func TestQueuedDeviceScope(t *testing.T) {
	i, h := testController(t)
	if _, err := i.db.Exec(`INSERT INTO devices(name,driver,target,permission_labels) VALUES ('leaf-1','fakenos','one','["red"]');
	INSERT INTO config_tasks(owner,actor,action,target,state,created,device_id) VALUES (1,'ops','config.ports','leaf-1','queued',1,1)`); err != nil {
		t.Fatal(err)
	}
	i.tasks = &taskQueue{db: i.db, lock: new(sync.RWMutex)}
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "ops", "Days": 1, "Permissions": []string{"apply", "scan", "network"}, "DeviceScope": deviceScope{PermissionLabels: []string{"red"}}}, 201, &key)
	who := identity{tokenID: key.ID, Permissions: key.Permissions, DeviceScope: key.DeviceScope, digest: sha256.Sum256([]byte(key.Token)), Expires: time.Now().Add(time.Hour).Unix()}
	job := httptest.NewRequest("POST", "/api/v1/devices/1/ports/vlan/apply", nil)
	job.SetPathValue("id", "1")
	job.Pattern = "POST /api/v1/devices/{id}/ports/vlan/apply"
	run := func(want bool) {
		t.Helper()
		called := false
		i.executeTask(1, who, operation{}, job, func(w http.ResponseWriter, r *http.Request) {
			called = true
			beginCheck(r)
			w.Write([]byte("{}"))
		})
		if called != want {
			t.Fatalf("executed queued write = %v, want %v", called, want)
		}
	}
	run(true)
	qosCall(t, h, "PUT", "devices/permission-labels", scenarioToken, map[string]any{"Devices": []int{1}, "PermissionLabels": []string{}}, 204, nil)
	run(false)
	qosCall(t, h, "PATCH", "tokens/1", scenarioToken, map[string]any{"Permissions": who.Permissions, "DeviceScope": deviceScope{IDs: []int64{1}}}, 204, nil)
	run(false)
}

func TestScopedDiagnosticHistory(t *testing.T) {
	neighbors := []driver.Neighbor{{Remote: "leaf-2"}}
	cached := diagnosticSample{Neighbors: neighbors, Previous: []diagnosticSample{{Neighbors: neighbors}}}
	filtered := cached.withoutNeighbors()
	if len(filtered.Neighbors) != 0 || len(filtered.Previous[0].Neighbors) != 0 || len(cached.Previous[0].Neighbors) != 1 {
		t.Fatal("diagnostic history exposed neighbors or modified the shared sample")
	}
}

func TestServerDeviceScope(t *testing.T) {
	i, h := testController(t)
	if _, err := i.db.Exec(`INSERT INTO devices(name,driver,target,access_method,snapshot) VALUES
    ('leaf-1','fakenos','switch','ssh','{"Interfaces":[{"Name":"Eth1/1"}]}'),
    ('node-1','linux-ssh','192.0.2.3','join','{"Interfaces":[{"Name":"eth0"}]}'),
    ('node-2','linux-ssh','second','ssh',NULL),
    ('node-3','linux-ssh','third','ssh',NULL)`); err != nil {
		t.Fatal(err)
	}
	tag := func(ids []int, labels []string) {
		t.Helper()
		qosCall(t, h, "PUT", "devices/permission-labels", scenarioToken, map[string]any{"Devices": ids, "PermissionLabels": labels}, 204, nil)
	}
	tag([]int{1}, []string{"ops", "switch-only"})
	if os.Getenv("GOROCE_TEST_BROWSER_WS") != "" {
		ui, err := i.handler(handler(topologyExample(t, "pilot")), scenarioToken)
		if err != nil {
			t.Fatal(err)
		}
		scenarioBrowser(t, ui, "permission-labels", "2", "1")
	}
	tag([]int{1, 2, 3}, []string{"ops"})
	permissions := []string{"devices", "network", "scan", "qos", "apply"}
	issue := func(s deviceScope, code int) accessKey {
		t.Helper()
		var k accessKey
		var out any
		if code == 201 {
			out = &k
		}
		qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "scope", "Days": 7, "Permissions": permissions, "DeviceScope": s}, code, out)
		return k
	}
	for _, scope := range []deviceScope{
		{Kind: "server", IDs: []int64{1}}, {Kind: "switch", IDs: []int64{2}},
		{Kind: "server", All: true}, {Kind: "invalid", PermissionLabels: []string{"ops"}},
	} {
		issue(scope, 400)
	}
	mixed := issue(deviceScope{IDs: []int64{1, 4}}, 201)
	key := issue(deviceScope{PermissionLabels: []string{"ops"}}, 201)
	if key.DeviceScope == nil || key.DeviceScope.Kind != "" {
		t.Fatal("expected a shared label scope")
	}
	check := func(token string, ids ...int64) {
		t.Helper()
		var assets []asset
		qosCall(t, h, "GET", "devices", token, nil, 200, &assets)
		got := []int64{}
		for _, d := range assets {
			got = append(got, d.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, ids) {
			t.Fatalf("got %v want %v", got, ids)
		}
	}
	check(mixed.Token, 1, 4)
	check(key.Token, 1, 2, 3)
	qosCall(t, h, "GET", "devices/1/ports", key.Token, nil, 200, nil)
	qosCall(t, h, "GET", "network?id=4&name=node-3", key.Token, nil, 403, nil)
	qosCall(t, h, "GET", "network?id=2&name=node-1", key.Token, nil, 200, nil)
	qosCall(t, h, "GET", "network?id=1&name=leaf-1", key.Token, nil, 403, nil)
	qosCall(t, h, "POST", "qos/apply?id=1", key.Token, nil, 403, nil)
	qosCall(t, h, "PUT", "devices/2/plan", key.Token, nil, 403, nil)
	qosCall(t, h, "PUT", "devices/permission-labels", key.Token, nil, 403, nil)
	qosCall(t, h, "PUT", "devices/2", key.Token, deviceInput{Name: "node-12", Driver: "linux-ssh", Target: "192.0.2.3"}, 200, nil)
	var method string
	if err := i.db.QueryRow("SELECT access_method FROM devices WHERE id=2").Scan(&method); err != nil || method != "join" {
		t.Fatal(method, err)
	}
	if _, err := i.db.Exec(`INSERT INTO config_tasks(owner,actor,action,target,state,created,device_id) VALUES
    (?,'scope','config.apply','leaf-1','succeeded',1,1),(?,'scope','config.apply','node-12','succeeded',1,2)`, key.ID, key.ID); err != nil {
		t.Fatal(err)
	}
	qosCall(t, h, "GET", "tasks/1", key.Token, nil, 200, nil)
	qosCall(t, h, "GET", "tasks/2", key.Token, nil, 200, nil)
	tag([]int{2, 3}, []string{})
	check(key.Token, 1)
	tag([]int{1}, []string{})
	check(key.Token)
	check(mixed.Token, 1, 4)
	qosCall(t, h, "GET", "tasks/1", key.Token, nil, 404, nil)
	qosCall(t, h, "POST", "devices/1/scan", key.Token, nil, 403, nil)
	qosCall(t, h, "GET", "tasks/2", key.Token, nil, 404, nil)
	qosCall(t, h, "POST", "devices/2/scan", key.Token, nil, 403, nil)
}

func TestLegacyDeviceScope(t *testing.T) {
	for raw, server := range map[string]bool{
		`{"PermissionLabels":["ops"]}`:                 false,
		`{"Kind":"switch","PermissionLabels":["ops"]}`: false,
		`{"Kind":"server","PermissionLabels":["ops"]}`: true,
	} {
		scope, err := decodeScope(raw)
		if err != nil || scope.encode() != raw {
			t.Fatalf("legacy scope %s changed: %v", raw, err)
		}
		for _, mode := range []string{"fakenos", "linux-ssh"} {
			d := asset{Driver: mode, PermissionLabels: []string{"ops"}}
			if scope.matches(d) != (server == (mode == "linux-ssh")) {
				t.Fatalf("unexpected legacy grant %s for %s", raw, mode)
			}
		}
	}
}
