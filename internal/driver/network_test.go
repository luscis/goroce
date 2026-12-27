package driver

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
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
 {"ifindex":4,"ifname":"storage","link_index":3,"flags":["UP"],"mtu":8900,
   "linkinfo":{"info_kind":"vlan","info_data":{"id":101}},
   "addr_info":[{"family":"inet6","local":"fd10::1","prefixlen":64}]},
 {"ifindex":5,"ifname":"other","link":"eth1","flags":[],"mtu":1500,
   "linkinfo":{"info_kind":"vlan","info_data":{"id":240}}}
]
def command(*args):
    return json.dumps(rows)
print(json.dumps(networks([{"Name":"eth0","Bond":"bond0"},{"Name":"eth1"}])))
`
	out, err := exec.Command(python, "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	var links []Network
	if err := json.Unmarshal(out, &links); err != nil || len(links) != 3 {
		t.Fatalf("%v %s", err, out)
	}
	if links[0].Interface != "bond0" || links[0].Addresses[0] != "10.2.0.1/24" || links[1].VLAN != 101 || links[1].Interface != "bond0" || links[1].MTU != 8900 || links[1].Addresses[0] != "fd10::1/64" || !*links[1].Up || links[2].Interface != "eth1" || *links[2].Up {
		t.Fatalf("%+v", links)
	}
}
