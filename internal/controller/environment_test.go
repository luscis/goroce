package controller

import (
	"compress/gzip"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/fabric"
)

func TestNavigationView(t *testing.T) {
	_, h := testController(t)
	qosCall(t, h, "GET", "navigation", "", nil, 401, nil)
	label := "Stage"
	scenarioCall(t, h, "POST", "devices", deviceInput{Name: "node-1", Target: "node-1", Driver: "linux-ssh", AccessMethod: accessJoin, Environment: &label}, nil)
	var devices []asset
	var groups []environment
	scenarioCall(t, h, "GET", "devices", nil, &devices)
	scenarioCall(t, h, "GET", "topology/labels", nil, &groups)
	r := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/v1/navigation", nil)
	r.Header.Set("Authorization", "Bearer "+scenarioToken)
	r.Header.Set("Accept-Encoding", "br, gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code, w.Header())
	}
	reader, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var view inventoryView
	if err := json.NewDecoder(reader).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(view.Devices, devices) || !reflect.DeepEqual(view.Environments, groups) || view.Fabric == nil || len(view.Fabric.Issues) != 1 {
		t.Fatalf("inconsistent navigation view: %+v", view)
	}
}

func TestEnvironmentGroups(t *testing.T) {
	assets := []asset{
		{ID: 1, Name: "leaf-a", LLDPPeers: map[string]lldpPeer{"p1": {Name: "worker", Reciprocal: true}}},
		{ID: 2, Name: "worker"}, {ID: 3, Name: "pending"}, {ID: 4, Name: "leaf-b"},
	}
	labels := map[string]string{"device:1": "实网", "device:3": "实网", "device:4": "仿真"}
	groups := environments(assets, &fabric.Plan{}, labels)
	if len(groups) != 2 || assets[1].Environment != "实网" || assets[2].EnvironmentID != assets[1].EnvironmentID {
		t.Fatal("failed to group an unconnected device or inherit", groups)
	}
	assets[3].LLDPPeers = map[string]lldpPeer{"p2": {Name: "worker", Reciprocal: true}}
	groups = environments(assets, &fabric.Plan{}, labels)
	if len(groups) != 3 || assets[1].Environment != "" || assets[0].Environment != "实网" || assets[3].Environment != "仿真" {
		t.Fatal("unexpected merge", groups)
	}
}

func TestEnvironmentTags(t *testing.T) {
	i, h := testController(t)
	const path = "topology/labels"
	label := "预部署"
	for _, name := range []string{"node-1", "node-2"} {
		scenarioCall(t, h, "POST", "devices", deviceInput{Name: name, Target: name, Driver: "linux-ssh", AccessMethod: accessJoin, Environment: &label}, nil)
	}
	var groups []environment
	scenarioCall(t, h, "GET", path, nil, &groups)
	if len(groups) != 1 || groups[0].Label != label || len(groups[0].Members) != 2 {
		t.Fatal(groups)
	}
	qosCall(t, h, "POST", path, scenarioToken, map[string]string{"Label": label}, 409, nil)
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "Reader", "Days": 1, "Permissions": []string{"scan"}}, 201, &key)
	put := func(body any, status int) { t.Helper(); qosCall(t, h, "PUT", path, scenarioToken, body, status, nil) }
	rename := map[string]any{"ID": groups[0].ID, "Count": 2, "Label": "机房 A"}
	qosCall(t, h, "PUT", path, key.Token, rename, 403, nil)
	put(rename, 204)
	put(rename, 409)
	put(map[string]any{"Devices": []int{1, 1000}, "Label": "wrong"}, 409)
	put(map[string]any{"Devices": []int{1}, "Label": "a\nb"}, 400)
	var devices []asset
	scenarioCall(t, h, "GET", "devices", nil, &devices)
	for _, d := range devices {
		if d.Environment != "机房 A" || d.Revision != 0 || d.Snapshot != nil {
			t.Fatal(d)
		}
	}
	put(map[string]any{"Devices": []int{1}, "Label": "机房 B"}, 204)
	scenarioCall(t, h, "GET", path, nil, &groups)
	if len(groups) != 2 {
		t.Fatal(groups)
	}
	put(map[string]any{"Devices": []int{1, 2}, "Label": ""}, 204)
	var n int
	if err := i.db.QueryRow("SELECT count(*) FROM environment_labels").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestCreateEnvironment(t *testing.T) {
	_, h := testController(t)
	const path = "topology/labels"
	var reader accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "Reader", "Days": 1, "Permissions": []string{"scan"}}, 201, &reader)
	input := map[string]string{"Label": "  机房 A  "}
	qosCall(t, h, "POST", path, reader.Token, input, 403, nil)
	for _, label := range []string{"", "  ", "a\nb", strings.Repeat("字", 49)} {
		qosCall(t, h, "POST", path, scenarioToken, map[string]string{"Label": label}, 400, nil)
	}
	var created environment
	qosCall(t, h, "POST", path, scenarioToken, input, 201, &created)
	if created.ID != "label:机房 A" || created.Label != "机房 A" || created.Members == nil || len(created.Members) != 0 {
		t.Fatal(created)
	}
	qosCall(t, h, "POST", path, scenarioToken, input, 409, nil)
	check := func(label string, count int) {
		t.Helper()
		var groups []environment
		scenarioCall(t, h, "GET", path, nil, &groups)
		if len(groups) != 1 || groups[0].ID != "label:"+label || groups[0].Members == nil || len(groups[0].Members) != count {
			t.Fatal(groups)
		}
	}
	check(created.Label, 0)
	scenarioCall(t, h, "POST", "devices", deviceInput{Name: "node-1", Target: "node-1", Driver: "linux-ssh", AccessMethod: accessJoin, Environment: &created.Label}, nil)
	check(created.Label, 1)
	put := func(body any, status int) {
		t.Helper()
		qosCall(t, h, "PUT", path, scenarioToken, body, status, nil)
	}
	put(map[string]any{"ID": created.ID, "Count": 0, "Label": ""}, 409)
	put(map[string]any{"ID": created.ID, "Count": 1, "Label": "机房 B"}, 204)
	check("机房 B", 1)
	put(map[string]any{"Devices": []int{1}, "Label": ""}, 204)
	check("机房 B", 0)
	put(map[string]any{"ID": "label:机房 B", "Count": 0, "Label": ""}, 204)
	var groups []environment
	scenarioCall(t, h, "GET", path, nil, &groups)
	if len(groups) != 0 {
		t.Fatal(groups)
	}
}
