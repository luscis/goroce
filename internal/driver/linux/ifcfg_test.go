package linux

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver/model"
)

func TestIfcfgInventory(t *testing.T) {
	program := ifcfgScript + `
import json, tempfile
with tempfile.TemporaryDirectory() as root:
    directory = pathlib.Path(root)
    def profile(name, body):
        (directory / ("ifcfg-"+name)).write_text("DEVICE="+name+"\nONBOOT=yes\nMTU=5500\n"+body)
    for n, vlan in enumerate(("ipsan-0", "roce-storage"), 1):
        bond = "bond%d-roce" % n
        profile(bond, 'TYPE=bond\nBONDING_MASTER=yes\nBONDING_OPTS="mode=1 miimon=100 updelay=100 downdelay=100"\n')
        for p in range(2):
            profile("enp%ds0f%dnp%d" % (n,p,p), "TYPE=Ethernet\nMASTER="+bond+"\nSLAVE=yes\n")
        profile(vlan, "PHYSDEV="+bond+"\nVID="+str(851+n)+"\nVLAN=yes\nTYPE=Ethernet\nBOOTPROTO=none\nIPADDR=192.0.2."+str(n)+"\nPREFIX=24\n")
    profile("br-mgmt","TYPE=OVSBridge\nPASSWORD=private\n")
    profile("bad","TYPE=bond\nBONDING_OPTS='$(touch "+root+"/ran)'\n")
    profile("invalid","TYPE=bond\nBONDING_OPTS=\"mode=1")
    (directory/"ifcfg-ipsan-0.bak").symlink_to(directory/"ifcfg-ipsan-0")
    entries = ifcfg_inventory(directory)
    assert not (directory/"ran").exists()
    assert len(entries)==2
    (directory/"ifcfg-enp1s0f1np1").unlink()
    assert len(ifcfg_inventory(directory))==1
    print(json.dumps(entries))
`
	out, err := exec.Command("python3", "-I", "-c", program).CombinedOutput()
	var got []model.IfcfgBond
	if err != nil || strings.Contains(string(out), "private") || json.Unmarshal(out, &got) != nil || len(got) != 2 {
		t.Fatalf("%v %s", err, out)
	}
	for i, name := range []string{"ipsan-0", "roce-storage"} {
		row := got[i]
		b := row.Bond
		if b.Primary != "" || b.Mode != "active-backup" || b.UpDelay != 100 || b.DownDelay != 100 || b.MIIMon != 100 || len(b.Members) != 2 || len(row.Ports) != 2 || len(row.Links) != 2 {
			t.Fatal(row)
		}
		for j, p := range row.Ports {
			if p.Interface != b.Members[j] || p.MTU != 5500 || p.Up == nil || !*p.Up {
				t.Fatal(p)
			}
		}
		l := row.Links[1]
		if l.Interface != b.Name || l.VLANDevice != name || l.VLAN != 852+i || len(l.Addresses) != 1 || !strings.HasSuffix(l.Addresses[0], "/24") {
			t.Fatal(l)
		}
	}
}
