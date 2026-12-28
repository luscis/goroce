package linux

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"github.com/luscis/goroce/internal/probe"
)

func TestApplyNIC(t *testing.T) {
	// Run the deployed Python with fake sysfs and command responses.
	script := losslessScript + `
import tempfile
work=tempfile.TemporaryDirectory()
NET=pathlib.Path(work.name)
nic=NET/"ens1"
pci=NET/"0000:02:00.0"
(pci/"infiniband/mlx5_0").mkdir(parents=True)
(pci/"driver").symlink_to(NET/"mlx5_core")
nic.mkdir()
(nic/"device").symlink_to(pci)
(NET/"bond0/bonding").mkdir(parents=True)
(nic/"master").symlink_to(NET/"bond0")
for path,val in [("roce_np/enable/3","0"),("roce_rp/enable/3","0"),("roce_np/cnp_dscp","10")]:
    p=nic/"ecn"/path
    p.parent.mkdir(parents=True,exist_ok=True)
    p.write_text(val)
hw=dict(trust="pcp",pfc="1,0,0,0,0,0,0,0",tos="0")
original=hw.copy()
vlan=5
fail=False
def run(*args):
    if args[0]=="ip":
        return json.dumps([dict(ifname="storage",ifindex=3,link="bond0",flags=["UP"],linkinfo=dict(info_kind="vlan",info_data=dict(id=vlan)))])
    if args[0]=="mlnx_qos":
        if len(args)>3:
            k,v=args[3][2:].split("=")
            hw[k]=v
        return "Priority trust state: "+hw["trust"]+"\n    enabled  "+hw["pfc"].replace(",","  ")+"\n"
    if args[0]=="cma_roce_tos":
        if len(args)>3:
            if fail: raise RuntimeError("hardware error")
            hw["tos"]=args[-1]
        return hw["tos"]
    raise RuntimeError("unexpected command")
data=dict(Ports=[dict(Name="ens1",Bond="bond0",IB="mlx5_0",PCI=pci.name,VLANs=[120])],QoS=dict(NP=True,RP=True,PFC=True))
assert apply(data)["Status"]=="preflight" and hw==original
vlan=120
fail=True
assert apply(data)["Status"]=="rolled_back" and hw==original
assert (nic/"ecn/roce_np/enable/3").read_text().strip()=="0"
fail=False
assert apply(data)==dict(Status="verified",Changed=6)
assert hw==dict(trust="dscp",pfc="1,0,0,1,0,0,0,0",tos="106")
assert (nic/"ecn/roce_np/cnp_dscp").read_text().strip()=="48"
assert apply(data)["Changed"]==0
data["QoS"]["PFC"]=False
assert apply(data)["Changed"]==1 and hw["pfc"]==original["pfc"]
`
	if out, err := exec.Command("python3", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	on := true
	d := device{shell: transport.Shell{Target: "example", Run: func(ctx context.Context, target, cmd string) ([]byte, error) {
		if !strings.HasPrefix(cmd, "python3 -c ") || !strings.Contains(cmd, "main(") {
			t.Fatal("missing fixed script")
		}
		return []byte(`{"Status":"verified","Changed":3}`), nil
	}}}
	result, err := ApplyNIC(context.Background(), d, []model.Interface{{Name: "ens1", RDMA: &probe.Port{Device: "mlx5_0"}}}, map[string][]int{"ens1": {120}}, model.QoS{NP: &on, RP: &on})
	if err != nil || result.Changed != 3 {
		t.Fatal(err, result)
	}
}
