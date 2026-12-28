package controller

import (
	"net/http"
	"testing"

	"github.com/luscis/goroce/internal/driver"
)

func TestDeviceLabels(t *testing.T) {
	for _, test := range []struct {
		mode      string
		good, bad []string
	}{
		{"linux-ssh", []string{"node-001", "NODE-15-3", "Node-1-2-3"}, []string{"host.test", "node-a1", "NODE-", "[NODE-001]", "leaf-a0"}},
		{"fakenos", []string{"leaf-a0", "SPINE-B0", "Core-001", "leaf-15-3"}, []string{"NODE-001", "spine-", "leaf-abc", "switch1"}},
	} {
		for _, label := range test.good {
			if labelWarning(test.mode, label) != "" {
				t.Errorf("rejected %s", label)
			}
		}
		for _, label := range test.bad {
			if labelWarning(test.mode, label) == "" {
				t.Errorf("accepted %s", label)
			}
		}
	}
	_, api := testController(t)
	qosCall(t, api, "POST", "devices", scenarioToken, deviceInput{Name: "worker", Driver: "linux-ssh", AccessMethod: accessJoin, Target: "node1"}, 400, nil)
	qosCall(t, api, "POST", "join-scripts", scenarioToken, []nodeSpec{{Name: "worker", Target: "node1"}}, 400, nil)
	scenarioCall(t, api, "POST", "devices", deviceInput{Name: "NODE-001", Driver: "linux-ssh", AccessMethod: accessJoin, Target: "node1"}, nil)
	qosCall(t, api, "POST", "devices", scenarioToken, deviceInput{Name: "node-001", Driver: "linux-ssh", AccessMethod: accessJoin, Target: "node2"}, 409, nil)
}

func TestDefaultDeviceLabel(t *testing.T) {
	for _, mode := range []string{"linux-ssh", "fakenos"} {
		t.Run(mode, func(t *testing.T) {
			i, _ := testController(t)
			i.legacy = true
			test := &fixtureDevice{mode: mode, snap: driver.Snapshot{Hostname: "Rack01.example.org", Interfaces: []driver.Interface{}}}
			i.open = func(string, string) (driver.Driver, error) { return test, nil }
			h, err := i.handler(http.NotFoundHandler(), scenarioToken)
			if err != nil {
				t.Fatal(err)
			}
			in := deviceInput{Driver: mode, Target: "an-alias"}
			scenarioCall(t, h, "POST", "devices", in, nil)
			var rows []asset
			scenarioCall(t, h, "GET", "devices", nil, &rows)
			if !rows[0].PendingHostname {
				t.Fatal("expected pending hostname")
			}
			scenarioCall(t, h, "POST", "devices/1/scan", nil, nil)
			rows = nil
			scenarioCall(t, h, "GET", "devices", nil, &rows)
			if rows[0].Name != test.snap.Hostname || rows[0].Hostname != test.snap.Hostname || rows[0].LabelWarning == "" || rows[0].PendingHostname {
				t.Fatal(rows)
			}
			in.Name = "leaf-a0"
			if mode == "linux-ssh" {
				in.Name = "node-15-3"
			}
			scenarioCall(t, h, "PUT", "devices/1", in, nil)
			test.snap.Hostname = "Changed.example.org"
			scenarioCall(t, h, "POST", "devices/1/scan", nil, nil)
			rows = nil
			scenarioCall(t, h, "GET", "devices", nil, &rows)
			if rows[0].Name != in.Name || rows[0].Hostname != test.snap.Hostname || rows[0].LabelWarning != "" {
				t.Fatal(rows)
			}
			in.Name = ""
			scenarioCall(t, h, "PUT", "devices/1", in, nil)
			scenarioCall(t, h, "GET", "devices", nil, &rows)
			if rows[0].Name != test.snap.Hostname {
				t.Fatal(rows)
			}
		})
	}
}
