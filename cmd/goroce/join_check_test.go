package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Substitute the OS and command results, without invoking sudo or touching a
// real node. Run the same embedded program that the downloaded binary uses.
func TestJoinDiagnostics(t *testing.T) {
	const fixtures = `
import json, os, pathlib, shutil, subprocess, sys, types
shutil.which = lambda name: "/usr/bin/systemctl"
distro, status = sys.argv[3:5]
os.path.isfile = lambda path: status == "running"
pathlib.Path.read_text = lambda self: "ID=" + distro + "\nVERSION_ID=9"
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
 "LLDP":"lldpcli" if status == "running" else "unavailable",
 "Neighbors":[{"Local":"ens1","Remote":"leaf-a","Port":"Eth1/1"},{"Local":"ens1","Remote":"leaf-b","Port":"Eth1/2"}] if status == "running" else []
})
`
	for _, test := range []struct {
		distro, state, install string
		want                   []string
	}{
		{"debian", "running", "false", []string{"installed active enabled", "leaf-a / Eth1/1, leaf-b / Eth1/2", "no neighbor", "bond0"}},
		{"centos", "missing", "false", []string{"not installed inactive disabled", "LLDP unavailable"}},
		{"centos", "missing", "true", []string{"dnf install -y lldpd", "systemctl enable --now lldpd.service"}},
		{"debian", "missing", "true", []string{"apt-get update", "apt-get install -y lldpd", "systemctl enable --now lldpd.service"}},
		{"debian", "conflict", "true", []string{"lldpad is active", "No service changes made"}},
	} {
		out, err := exec.Command("python3", "-I", "-c", fixtures+joinCheck, "test", test.install, test.distro, test.state).CombinedOutput()
		s := string(out)
		if err != nil || strings.Contains(s, "ib0") || strings.Contains(s, "eno1") || ((test.install == "false" || test.state == "conflict") && strings.Contains(s, "COMMAND")) {
			t.Fatalf("%+v %v %s", test, err, out)
		}
		for _, word := range append(test.want, "ens1", "mlx5_0/1", "ens2", "mlx5_1/1", "down") {
			if !strings.Contains(s, word) {
				t.Fatalf("missing %q in %s", word, s)
			}
		}
	}
}
