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

func TestNetworkServices(t *testing.T) {
	prefix, _, ok := strings.Cut(linuxInventory, "\ninterfaces = []")
	if !ok {
		t.Fatal("missing inventory entry point")
	}
	script := prefix + `
def run(args, **kwargs):
    if args == ["systemctl", "is-enabled", "network.service"]:
        return subprocess.CompletedProcess(args, 0, stdout=b"enabled\n")
    assert args[:2] == ["systemctl", "show"] and kwargs["timeout"] > 0
    assert "SubState" in args[2]
    if "lldpad.socket" in args:
        assert "ExecMainExitTimestampMonotonic" not in args[2]
        assert set(args[3:]) == {"lldpad.socket","roce-checker.timer","goroce.timer"}
        return subprocess.CompletedProcess(args, 1, stdout=b"""Id=lldpad.socket
ActiveState=active

Id=roce-checker.timer
LoadState=loaded
ActiveState=active
SubState=waiting
UnitFileState=enabled
""")
    assert "ExecMainExitTimestampMonotonic" in args[2]
    assert set(args[3:]) == {"NetworkManager.service","network.service","lldpd.service","lldpad.service",
                           "roce-checker.service","goroce.service"}
    return subprocess.CompletedProcess(args, 1, stdout=b"""Id=lldpd.service
LoadState=not-found
ActiveState=inactive

Id=NetworkManager.service
LoadState=loaded
ActiveState=active
UnitFileState=disabled

Id=network.service
LoadState=loaded
ActiveState=active
SubState=exited
UnitFileState=generated

Id=roce-checker.service
LoadState=loaded
ActiveState=inactive
UnitFileState=static
Result=success
ExecMainExitTimestampMonotonic=1000

Id=goroce.service
LoadState=loaded
ActiveState=active
""")
def command(*args):
    assert args == ("nmcli", "-t", "-f", "STATE", "general", "status")
    return "disconnected\n"
subprocess.run = run
print(json.dumps(dict(NetworkServices=network_services())))
def timeout(*args, **kwargs):
    raise subprocess.TimeoutExpired("systemctl", 2)
command = lambda *args: ""
# systemd 219 omits all subsequent units after an unsupported property.
def legacy(args, **kwargs):
    output = []
    for name in args[3:]:
        state = "not-found" if name.startswith(("roce-checker.", "goroce.")) else "loaded"
        output.append("Id=" + name + "\nLoadState=" + state + "\nActiveState=inactive")
        if not name.endswith(".service") and "ExecMainExitTimestampMonotonic" in args[2]:
            break
    return subprocess.CompletedProcess(args, 1, stdout="\n\n".join(output).encode())
subprocess.run = legacy
absent = network_services()["Lossless"]
assert absent["Name"] == "goroce.service" and absent["LoadState"] == "not-found" and "Timer" not in absent
subprocess.run = timeout
units = {"goroce.service":dict(LoadState="loaded", Result="success", ExecMainExitTimestampMonotonic="0")}
assert not lossless_service(units)
units["roce-checker.service"] = dict(LoadState="not-found")
selected = lossless_service(units)
assert selected["Name"] == "goroce.service" and "LastResult" not in selected
units["roce-checker.service"]["LoadState"] = "masked"
assert lossless_service(units)["Name"] == "roce-checker.service"
missing = network_services()
assert not missing["NetworkManager"] and not missing["Network"] and not missing["LLDPD"] and not missing["NMCLI"]
`
	out, err := exec.Command("python3", "-I", "-c", script).CombinedOutput()
	var snapshot model.Snapshot
	if err != nil || json.Unmarshal(out, &snapshot) != nil || snapshot.NetworkServices == nil {
		t.Fatalf("%v %s", err, out)
	}
	s := snapshot.NetworkServices
	if s.Lossless == nil || s.Lossless.Name != "roce-checker.service" || s.Lossless.ActiveState != "inactive" ||
		s.Lossless.LastResult != "success" || s.Lossless.Timer == nil || s.Lossless.Timer.SubState != "waiting" {
		t.Fatal(s.Lossless)
	}
	if s.NetworkManager.ActiveState != "active" || s.NetworkManager.UnitFileState != "disabled" ||
		s.Network == nil || s.Network.ActiveState != "active" || s.Network.SubState != "exited" || s.Network.BootState != "enabled" ||
		s.LLDPD.LoadState != "not-found" || !s.LLDPADActive || !s.NMCLI {
		t.Fatalf("unexpected services: %+v", s)
	}
}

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

func TestManagedNetworkMetadata(t *testing.T) {
	calls := 0
	d := device{installed: true, shell: transport.Shell{Run: func(_ context.Context, _, cmd string) ([]byte, error) {
		calls++
		if cmd == `"$HOME/.local/bin/goroce" collect` {
			return []byte(`{"Interfaces":[],"Networks":[{"Interface":"bond1","VLAN":852,"MTU":5500},{"Interface":"bond2","VLAN":852},{"Interface":"bond3","VLAN":853}]}`), nil
		}
		if !strings.HasPrefix(cmd, "python3 -c 'network_metadata = ") {
			t.Fatalf("unexpected command")
		}
		if calls == 2 && !strings.Contains(cmd, `network_metadata = ["Networks","NetworkServices"]`) {
			t.Fatal("expected one combined read for the old Join collector")
		}
		return []byte(`{"NetworkServices":{"NetworkManager":{"ActiveState":"active"},"Network":{"LoadState":"not-found"},"Lossless":{"Name":"goroce.service","LoadState":"not-found"},"LLDPD":{"ActiveState":"inactive"}},
          "Networks":[{"Interface":"bond1","VLAN":852,"VLANDevice":"vlanA","Alias":"storage","ConnectedRoutes":[{"Destination":"9.9.9.0/24","Source":"9.9.9.13"}]},
          {"Interface":"bond2","VLAN":852,"VLANDevice":"ambiguous1"},
          {"Interface":"bond2","VLAN":852,"VLANDevice":"ambiguous2"},
          {"Interface":"bond3","VLAN":851,"VLANDevice":"unrelated"}]}`), nil
	}}}
	s, err := d.Snapshot(context.Background())
	if err != nil || len(s.Networks) != 3 || calls != 2 {
		t.Fatal(s, err, calls)
	}
	if s.NetworkServices == nil || s.NetworkServices.NetworkManager.ActiveState != "active" || s.NetworkServices.LLDPD.ActiveState != "inactive" {
		t.Fatal("missing service status", s.NetworkServices)
	}
	n := s.Networks
	if n[0].VLANDevice != "vlanA" || n[0].Alias != "storage" || n[0].MTU != 5500 || len(n[0].ConnectedRoutes) != 1 || n[1].VLANDevice != "" || n[2].VLANDevice != "" {
		t.Fatal(n)
	}
	s.Networks = n[:1]
	d.completeNetworkMetadata(context.Background(), &s)
	if calls != 2 {
		t.Fatal("already enriched snapshot triggered an extra SSH read")
	}
	named := []model.Network{{Interface: "bond1", VLAN: 852, VLANDevice: "vlanA", Alias: "old"}}
	s.Networks = named
	d.completeNetworkMetadata(context.Background(), &s)
	if len(named[0].ConnectedRoutes) != 1 || named[0].Alias != "old" {
		t.Fatal(named)
	}
	named[0].VLANDevice, named[0].ConnectedRoutes = "renamed", nil
	d.completeNetworkMetadata(context.Background(), &s)
	if named[0].ConnectedRoutes != nil || named[0].VLANDevice != "renamed" {
		t.Fatal(named)
	}
}

func TestManagedServiceRead(t *testing.T) {
	calls := 0
	d := device{installed: true, shell: transport.Shell{Run: func(_ context.Context, _, cmd string) ([]byte, error) {
		if cmd == `"$HOME/.local/bin/goroce" collect` {
			return []byte(`{"Interfaces":[],"LLDP":"lldpcli"}`), nil
		}
		calls++
		script := `network_metadata = ["NetworkServices"]` + "\n" + linuxInventory
		if cmd != pythonCommand(script) {
			t.Fatal("expected service status only")
		}
		if calls == 2 {
			return nil, context.DeadlineExceeded
		}
		// Run the actual supplemental script with no system tools available.
		probe := exec.Command("python3", "-I", "-c", script)
		probe.Env = []string{"PATH=/nonexistent"}
		return probe.Output()
	}}}
	for _, want := range []bool{true, false} {
		s, err := d.Snapshot(context.Background())
		if err != nil || s.LLDP != "lldpcli" || (s.NetworkServices != nil) != want {
			t.Fatal("optional service read", s, err)
		}
	}
}

func TestManagedLegacyNetworkService(t *testing.T) {
	d := device{installed: true, shell: transport.Shell{Run: func(_ context.Context, _, cmd string) ([]byte, error) {
		if cmd == `"$HOME/.local/bin/goroce" collect` {
			return []byte(`{"Interfaces":[],"NetworkServices":{"NetworkManager":{"LoadState":"masked"},"LLDPD":{"ActiveState":"active"}}}`), nil
		}
		return []byte(`{"NetworkServices":{"Network":{"ActiveState":"active","SubState":"exited"},"Lossless":{"Name":"goroce.service"}}}`), nil
	}}}
	s, err := d.Snapshot(context.Background())
	n := s.NetworkServices
	if err != nil || n == nil || n.Network == nil || n.Network.SubState != "exited" || n.Lossless == nil || n.Lossless.Name != "goroce.service" || n.NetworkManager.LoadState != "masked" || n.LLDPD.ActiveState != "active" {
		t.Fatal(n, err)
	}
}

func TestManagedEmptyLosslessStatus(t *testing.T) {
	calls := 0
	d := device{installed: true, shell: transport.Shell{Run: func(_ context.Context, _, cmd string) ([]byte, error) {
		calls++
		if cmd == `"$HOME/.local/bin/goroce" collect` {
			return []byte(`{"Interfaces":[],"NetworkServices":{"Network":{"LoadState":"loaded"},"Ifcfg":[],"Lossless":{},"LLDPD":{"ActiveState":"active"}}}`), nil
		}
		if !strings.Contains(cmd, `network_metadata = ["NetworkServices"]`) {
			t.Fatal("expected service metadata read")
		}
		return []byte(`{"NetworkServices":{"Lossless":{"Name":"goroce.service","LoadState":"not-found"}}}`), nil
	}}}
	s, err := d.Snapshot(context.Background())
	n := s.NetworkServices
	if err != nil || n == nil || n.Lossless == nil || n.Lossless.Name != "goroce.service" || n.Lossless.LoadState != "not-found" ||
		n.LLDPD.ActiveState != "active" || n.Network == nil || n.Network.LoadState != "loaded" {
		t.Fatal(n, err)
	}
	d.completeNetworkMetadata(context.Background(), &s)
	if calls != 2 {
		t.Fatalf("expected one supplementary read, got %d", calls-1)
	}
}
