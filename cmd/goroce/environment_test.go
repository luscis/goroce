package main

import (
	"testing"

	"github.com/luscis/goroce/internal/fabric"
)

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
		scenarioCall(t, h, "POST", "devices", deviceInput{Name: name, Target: name, Driver: enrolled, Environment: &label}, nil)
	}
	var groups []environment
	scenarioCall(t, h, "GET", path, nil, &groups)
	if len(groups) != 1 || groups[0].Label != label || len(groups[0].Members) != 2 {
		t.Fatal(groups)
	}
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
