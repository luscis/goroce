package driver

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestLLDPInventory(t *testing.T) {
	_, code, ok := strings.Cut(linuxInventory, "def lldp_neighbors():")
	if !ok {
		t.Fatal("missing LLDP inventory")
	}
	code, _, _ = strings.Cut(code, "neighbors, status = lldp_neighbors()")
	script := `import json, sys
def command(*args):
    assert args == ("/usr/sbin/lldpcli", "-f", "json0", "show", "neighbors")
    return sys.stdin.read()
def lldp_neighbors():` + code + `
neighbors, status = lldp_neighbors()
print(json.dumps(dict(LLDP=status, Neighbors=neighbors)))`
	for _, tc := range []struct {
		raw, status string
		want        []Neighbor
	}{
		{`{"lldp":[{"interface":[
			{"name":"ens1","chassis":[{"name":[{"value":"leaf-a"}]}],"port":[{"id":[{"type":"ifname","value":"Eth1/1"}]}]},
			{"name":"broken","chassis":[],"port":[{}]},
			{"name":"ens2","chassis":[{"id":[{"value":"aa:bb"}]}],"port":[{"id":[{"value":"Eth1/2"}]}]}
		]}]}`, "lldpcli", []Neighbor{{"ens1", "leaf-a", "Eth1/1"}, {"ens2", "aa:bb", "Eth1/2"}}},
		{`{"lldp":{"interface":[{"name":"p0","chassis":[{"name":"sw"}],"port":[{"id":{"value":"p1"}}]}]}}`, "lldpcli", []Neighbor{{"p0", "sw", "p1"}}},
		{`{"lldp":[{}]}`, "lldpcli", nil},
		{"", "unavailable", nil},
		{"invalid", "unavailable", nil},
		{`{"error":"failed"}`, "unavailable", nil},
	} {
		cmd := exec.Command("python3", "-I", "-c", script)
		cmd.Stdin = strings.NewReader(tc.raw)
		out, err := cmd.CombinedOutput()
		var snap Snapshot
		if err != nil || json.Unmarshal(out, &snap) != nil || snap.LLDP != tc.status || len(snap.Neighbors) != len(tc.want) {
			t.Fatalf("%s: %v %s", tc.raw, err, out)
		}
		for n, want := range tc.want {
			if snap.Neighbors[n] != want {
				t.Fatalf("unexpected neighbor %v", snap.Neighbors[n])
			}
		}
	}
}
