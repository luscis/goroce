package main

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/probe"
)

// Substitute the OS and command results, without invoking sudo or touching a
// real node. Run the same embedded program that the downloaded binary uses.
func TestJoinDiagnostics(t *testing.T) {
	const fixtures = `
import json, os, shutil, subprocess, sys, types
managers, status = sys.argv[3:5]
shutil.which = lambda name: "/usr/bin/" + name if name == "systemctl" or name in managers.split(",") else None
os.path.isfile = lambda path: status == "running"
def run(cmd, **kwargs):
    if cmd[0:2] == ["sudo", "-n"]:
        cmd = cmd[2:]
    if cmd[0] == "systemctl" and cmd[1].startswith("is-"):
        ok = (cmd[-1] == "lldpd.service" and status == "running") or (cmd[-1] == "lldpad.socket" and status == "conflict")
        return types.SimpleNamespace(returncode=0 if ok else 3)
    print("COMMAND", *cmd)
    return types.SimpleNamespace(returncode=0)
subprocess.run = run
subprocess.check_output = lambda *args, **kwargs: json.dumps({
 "Interfaces":[
   {"Name":"eno1"},
   {"Name":"ib0","RDMA":{"LinkLayer":"InfiniBand"}},
   {"Name":"ens1","State":"up","MAC":"aa:bb","Bond":"bond0","RDMA":{"Device":"mlx5_0","Port":"1","LinkLayer":"Ethernet"}},
   {"Name":"ens2","State":"down","RDMA":{"Device":"mlx5_1","Port":"1","LinkLayer":"Ethernet"}}
 ],
 "Networks":[{"Interface":"bond0","VLAN":852,"VLANDevice":"storage","Alias":"RoCE A","MTU":5500,"Addresses":["9.9.9.13/24","fd00::13/64"]}],
 "LLDP":"lldpcli" if status == "running" else "unavailable",
 "Neighbors":[{"Local":"ens1","Remote":"leaf-a","Port":"Eth1/1"},{"Local":"ens1","Remote":"leaf-b","Port":"Eth1/2"}] if status == "running" else []
})
`
	for _, test := range []struct {
		managers, state, install string
		want                     []string
	}{
		{"", "running", "false", []string{"installed active enabled", "leaf-a / Eth1/1, leaf-b / Eth1/2", "no neighbor", "bond0"}},
		{"", "running", "true", []string{"installed active enabled"}},
		{"yum", "missing", "false", []string{"not installed inactive disabled", "~/.local/bin/goroce join --install-lldpd"}},
		{"yum,dnf", "missing", "true", []string{"yum install -y lldpd", "systemctl enable --now lldpd.service"}},
		{"dnf", "missing", "true", []string{"dnf install -y lldpd", "systemctl enable --now lldpd.service"}},
		{"apt-get,apt", "missing", "true", []string{"apt-get update", "apt-get install -y lldpd", "systemctl enable --now lldpd.service"}},
		{"apt", "missing", "true", []string{"apt update", "apt install -y lldpd", "systemctl enable --now lldpd.service"}},
		{"yum", "conflict", "true", []string{"lldpad is active", "No service changes made"}},
		{"apt", "conflict", "true", []string{"lldpad is active", "No service changes made"}},
		{"", "missing", "true", []string{"No supported package manager found"}},
	} {
		out, err := exec.Command("python3", "-I", "-c", fixtures+joinCheck, "test", test.install, test.managers, test.state).CombinedOutput()
		s := string(out)
		if test.managers == "" && test.state == "missing" {
			if err == nil || !strings.Contains(s, test.want[0]) || strings.Contains(s, "COMMAND") {
				t.Fatalf("%+v %v %s", test, err, out)
			}
			continue
		}
		if err != nil || strings.Contains(s, "ib0") || strings.Contains(s, "eno1") || ((test.install == "false" || test.state != "missing") && strings.Contains(s, "COMMAND")) {
			t.Fatalf("%+v %v %s", test, err, out)
		}
		for _, word := range append(test.want, "ens1", "mlx5_0/1", "ens2", "mlx5_1/1", "down", "bond0  852  5500  9.9.9.13/24, fd00::13/64  storage  RoCE A") {
			if !strings.Contains(s, word) {
				t.Fatalf("missing %q in %s", word, s)
			}
		}
	}
}

func TestJoinWaitForNeighbors(t *testing.T) {
	port := &probe.Port{LinkLayer: "Ethernet"}
	s := driver.Snapshot{LLDP: "lldpcli", Interfaces: []driver.Interface{
		{Name: "up0", State: "up", RDMA: port},
		{Name: "up1", State: "up", RDMA: port},
		{Name: "down0", State: "down", RDMA: port},
		{Name: "mgmt", State: "up"},
	}, Neighbors: []driver.Neighbor{{Local: "up0"}}}
	if !waitingForLLDP(s) {
		t.Fatal("missing peer on an active RoCE port")
	}
	s.LLDP = "unavailable"
	if waitingForLLDP(s) {
		t.Fatal("unavailable LLDP should not schedule a retry")
	}
	s.LLDP = "lldpcli"
	s.Neighbors = append(s.Neighbors, driver.Neighbor{Local: "up1"})
	if waitingForLLDP(s) {
		t.Fatal("unexpected retry on complete scan")
	}
	s.Interfaces[0].Bond = "bond0"
	s.Interfaces = append(s.Interfaces, driver.Interface{Name: "backup", State: "up", Bond: "bond0"})
	if !waitingForLLDP(s) {
		t.Fatal("missing neighbor on the other bond member")
	}
	if err := notifyJoinScan(t.TempDir()); err != nil {
		t.Fatal("local-only check must work without registration", err)
	}
}
