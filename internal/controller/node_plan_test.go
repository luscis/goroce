package controller

import (
	"flag"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnrollPlanIsolation(t *testing.T) {
	i, h := testController(t)
	web := httptest.NewServer(h)
	defer web.Close()
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte(scenarioToken), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "nodes.json")
	run := func(raw string, args ...string) error {
		t.Helper()
		if err := os.WriteFile(manifest, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		return Enroll(flag.NewFlagSet("enroll", flag.ContinueOnError), append([]string{"-port", strings.TrimPrefix(web.URL, "http://127.0.0.1:"), "-file", manifest, "-token-file", token}, args...))
	}
	add := `[{"Name":"node-001","Target":"10.0.0.1","Plan":{"Connections":[{"Local":"eth0","Remote":"leaf1","Port":"Eth1/1"}]}}]`
	for _, bad := range []string{
		strings.Replace(add, "Plan", "Snapshot", 1),
		strings.Replace(add, "Connections", "Neighbours", 1),
		strings.Replace(add, "Eth1/1", "", 1),
		`[{"Name":"node-001","Target":"10.0.0.1","Plan":{"Interfaces":[{"Name":"p1"},{"Name":"p1"}]}}]`,
		`[{"Name":"node-001","Target":"10.0.0.1","Plan":{"Interfaces":[{"Name":"p1","MAC":"bad"}]}}]`,
		strings.Replace(add, `"Connections":`, `"Interfaces":[{"Name":"p1"}],"Connections":`, 1),
	} {
		if run(bad) == nil {
			t.Fatal("invalid plan accepted", bad)
		}
	}
	if err := run(add, "-scan"); err != nil {
		t.Fatal(err)
	}
	second := strings.Replace(add, "leaf1", "leaf2", 1)
	if err := run(second); err == nil || !strings.Contains(err.Error(), "plan conflict") {
		t.Fatal("silent overwrite", err)
	}
	var list []asset
	scenarioCall(t, h, "GET", "devices", nil, &list)
	if len(list) != 1 || list[0].Snapshot != nil || list[0].Plan == nil || len(list[0].Plan.Interfaces) != 1 || list[0].Plan.Interfaces[0].Name != "eth0" || list[0].Plan.Connections[0].Remote != "leaf1" {
		t.Fatal("unexpected plan", list)
	}
	p, err := discover(i.db)
	if err != nil || len(p.Hosts) != 0 || len(p.Switches) != 0 {
		t.Fatal("plan leaked into topology", err)
	}
	var reader accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "reader", "Days": 1, "Permissions": []string{"scan"}}, 201, &reader)
	edit := planEdit{Revision: &list[0].Revision, Plan: &nodePlan{}}
	qosCall(t, h, "PUT", "devices/1/plan", reader.Token, edit, 403, nil)
	qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, edit, 409, nil)
	edit.ConfirmPort = "wrong"
	qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, edit, 409, nil)
	edit.ConfirmPort = "eth0"
	qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, edit, 204, nil)
	var n int
	if err := i.db.QueryRow("SELECT count(*) FROM operations WHERE action='device.plan' AND status=204 AND target LIKE '%人工确认 eth0%'").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestPlanConfirmationOnlyChangesOnePort(t *testing.T) {
	_, h := testController(t)
	plan := func(p1, p2 string) *nodePlan {
		return &nodePlan{Interfaces: []plannedInterface{{Name: "p1", RDMA: p1}, {Name: "p2", RDMA: p2}}}
	}
	scenarioCall(t, h, "POST", "devices", deviceInput{Name: "node-15-3", Driver: "linux-ssh", AccessMethod: accessJoin, Target: "worker", Plan: plan("mlx5_0", "mlx5_1")}, nil)
	var revision int64
	edit := planEdit{Revision: &revision, ConfirmPort: "p1", Plan: plan("mlx5_2", "mlx5_3")}
	qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, edit, 409, nil)
	edit.Plan = plan("mlx5_2", "mlx5_1")
	qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, edit, 204, nil)
	var list []asset
	scenarioCall(t, h, "GET", "devices", nil, &list)
	if len(list) != 1 || list[0].Revision != 1 || list[0].Plan.Interfaces[1].RDMA != "mlx5_1" || list[0].Plan.Interfaces[0].RDMA != "mlx5_2" {
		t.Fatal(list)
	}
}
