package controller

import (
	"database/sql"
	"net/http"
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/probe"
)

func TestInterfaceDiagnostics(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	total, marks := uint64(1<<53+1), uint64(0)
	f := &fixtureDevice{snap: driver.Snapshot{
		LLDP: "lldpcli", Neighbors: []driver.Neighbor{{Local: "p0", Remote: "leaf", Port: "Eth1/1"}},
		Interfaces: []driver.Interface{
			{Name: "p0", State: "up", Counters: map[string]*uint64{"rx_bytes": &total, "rx_errors": nil},
				RDMA: &probe.Port{Device: "mlx5_0", Counters: map[string]*uint64{"np_cnp_sent": &marks}}},
			{Name: "mgmt0", State: "down"},
		},
	}}
	inv := inventory{db: db, open: func(mode, target string) (driver.Driver, error) { return f, nil }}
	h, err := inv.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO devices(name,driver,access_method,target,snapshot,revision)
 VALUES ('node-001','linux-ssh','ssh','test','{}',7)`); err != nil {
		t.Fatal(err)
	}
	const path = "devices/1/diagnostics"
	qosCall(t, h, "GET", path, "", nil, 401, nil)
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "Team", "Days": 1, "Permissions": []string{"devices"}}, 201, &key)
	qosCall(t, h, "GET", path, key.Token, nil, 403, nil)
	for _, expected := range []string{"9007199254740993", "9007199254740994"} {
		var out diagnosticSample
		scenarioCall(t, h, "GET", path, nil, &out)
		if out.Time.IsZero() || out.Revision != 7 || len(out.Neighbors) != 1 || len(out.Interfaces) != 2 ||
			out.Interfaces[1].State != "down" || out.Interfaces[0].RDMA == nil {
			t.Fatalf("bad sample: %+v", out)
		}
		c := out.Interfaces[0].Counters
		if v, ok := c["rx_errors"]; !ok || v != nil || c["rx_bytes"] == nil || *c["rx_bytes"] != expected ||
			c["np_cnp_sent"] == nil || *c["np_cnp_sent"] != "0" {
			t.Fatalf("bad counters: %v", c)
		}
		total++
	}
	var snapshot string
	var revision int
	if err := db.QueryRow("SELECT snapshot, revision FROM devices").Scan(&snapshot, &revision); err != nil || snapshot != "{}" || revision != 7 {
		t.Fatalf("diagnostics modified inventory: %v %s %d", err, snapshot, revision)
	}
}
