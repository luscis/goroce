package linux

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

func TestLinuxLogicalInterfaces(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	prefix, _, ok := strings.Cut(linuxInventory, "\ninterfaces = []")
	if !ok {
		t.Fatal("missing inventory entry point")
	}
	// Feed iproute2 JSON into the actual collector without probing this machine.
	script := prefix + `
rows=[
 {"ifindex":2,"ifname":"eth0","flags":["UP"],"mtu":9000},
 {"ifindex":3,"ifname":"bond0","flags":["UP"],"mtu":9000,
   "addr_info":[{"family":"inet","local":"10.2.0.1","prefixlen":24}]},
 {"ifindex":4,"ifname":"storage","ifalias":"RoCE <A>","link_index":3,"flags":["UP"],"mtu":8900,
   "linkinfo":{"info_kind":"vlan","info_data":{"id":101}},
   "addr_info":[{"family":"inet6","local":"fd10::1","prefixlen":64},{"family":"inet","local":"9.9.9.13","prefixlen":24}]},
 {"ifindex":5,"ifname":"other","link":"eth1","flags":[],"mtu":1500,
   "linkinfo":{"info_kind":"vlan","info_data":{"id":240}}}
]
route = dict(dst="9.9.9.0/24",dev="storage",protocol="kernel",scope="link",prefsrc="9.9.9.13")
routes = json.dumps([route, route, dict(route, dev="unrelated"), dict(route, dst="default"),
                     dict(route, dst="9.9.10.0/24", protocol="static"), dict(route, scope="host", dst="9.9.9.13"),
                     dict(route, dst="9.9.11.0/24", gateway="9.9.9.1"), dict(route, prefsrc=None)])
def command(*args):
    return routes if "route" in args else json.dumps(rows)
def read(path):
    assert str(path) == "/sys/class/net/other/ifalias"
    return "from sysfs"
ports = [{"Name":"eth0","Bond":"bond0"},{"Name":"eth1"}]
print(json.dumps(networks(ports)))
routes = "unavailable"
assert networks(ports)[1]["Addresses"][1] == "9.9.9.13/24"
assert networks(ports)[1]["ConnectedRoutes"] == []
`
	out, err := exec.Command(python, "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	var links []model.Network
	if err := json.Unmarshal(out, &links); err != nil || len(links) != 3 {
		t.Fatalf("%v %s", err, out)
	}
	if links[0].Interface != "bond0" || links[0].Addresses[0] != "10.2.0.1/24" || links[1].VLAN != 101 || links[1].Interface != "bond0" || links[1].MTU != 8900 || links[1].Addresses[0] != "fd10::1/64" || !*links[1].Up || links[2].Interface != "eth1" || *links[2].Up {
		t.Fatalf("%+v", links)
	}
	if routes := links[1].ConnectedRoutes; len(routes) != 1 || routes[0].Destination != "9.9.9.0/24" || routes[0].Source != "9.9.9.13" || len(links[2].ConnectedRoutes) != 0 {
		t.Fatalf("unexpected connected routes: %+v", links)
	}
	if links[0].VLANDevice != "" || links[1].VLANDevice != "storage" || links[1].Alias != "RoCE <A>" || links[2].VLANDevice != "other" || links[2].Alias != "from sysfs" {
		t.Fatalf("unexpected VLAN metadata: %+v", links)
	}
}

func TestManagedVLANMetadata(t *testing.T) {
	calls := 0
	d := device{installed: true, shell: transport.Shell{Run: func(_ context.Context, _, cmd string) ([]byte, error) {
		calls++
		if cmd == `"$HOME/.local/bin/goroce" collect` {
			return []byte(`{"Interfaces":[],"Networks":[{"Interface":"bond1","VLAN":852,"MTU":5500},{"Interface":"bond2","VLAN":852},{"Interface":"bond3","VLAN":853}]}`), nil
		}
		if !strings.HasPrefix(cmd, "python3 -c 'vlan_metadata_only = True") {
			t.Fatalf("unexpected command")
		}
		return []byte(`[{"Interface":"bond1","VLAN":852,"VLANDevice":"vlanA","Alias":"storage","ConnectedRoutes":[{"Destination":"9.9.9.0/24","Source":"9.9.9.13"}]},
          {"Interface":"bond2","VLAN":852,"VLANDevice":"ambiguous1"},
          {"Interface":"bond2","VLAN":852,"VLANDevice":"ambiguous2"},
          {"Interface":"bond3","VLAN":851,"VLANDevice":"unrelated"}]`), nil
	}}}
	s, err := d.Snapshot(context.Background())
	if err != nil || len(s.Networks) != 3 || calls != 2 {
		t.Fatal(s, err, calls)
	}
	n := s.Networks
	if n[0].VLANDevice != "vlanA" || n[0].Alias != "storage" || n[0].MTU != 5500 || len(n[0].ConnectedRoutes) != 1 || n[1].VLANDevice != "" || n[2].VLANDevice != "" {
		t.Fatal(n)
	}
	d.completeVLANMetadata(context.Background(), n[:1])
	if calls != 2 {
		t.Fatal("already enriched snapshot triggered an extra SSH read")
	}
	named := []model.Network{{Interface: "bond1", VLAN: 852, VLANDevice: "vlanA", Alias: "old"}}
	d.completeVLANMetadata(context.Background(), named)
	if len(named[0].ConnectedRoutes) != 1 || named[0].Alias != "old" {
		t.Fatal(named)
	}
	named[0].VLANDevice, named[0].ConnectedRoutes = "renamed", nil
	d.completeVLANMetadata(context.Background(), named)
	if named[0].ConnectedRoutes != nil || named[0].VLANDevice != "renamed" {
		t.Fatal(named)
	}
}
