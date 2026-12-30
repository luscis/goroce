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
nic=NET/"p2p1_0"
pci=NET/"0000:02:00.0"
(pci/"infiniband/mlx5_0").mkdir(parents=True)
(pci/"driver").symlink_to(NET/"mlx5_core")
nic.mkdir()
(nic/"device").symlink_to(pci)
(NET/"bond0/bonding").mkdir(parents=True)
(nic/"master").symlink_to(NET/"bond0")
for path,val in [("roce_np/enable/3","0"),("roce_rp/enable/3","0"),("roce_np/enable/6","0"),("roce_rp/enable/6","0"),("roce_np/cnp_dscp","10")]:
    p=nic/"ecn"/path
    p.parent.mkdir(parents=True,exist_ok=True)
    p.write_text(val)
hw=dict(trust="pcp",pfc="1,0,0,0,0,0,0,0",tos="0")
original=hw.copy()
mapping={26:0,48:1,33:4}
initial=mapping.copy()
ignore=False
fail=False
def run(*args):
    if args[0]=="mlnx_qos":
        assert args[2]==nic.name
        if len(args)>3:
            k,v=args[3][2:].split("=")
            if k=="dscp2prio":
                op,dscp,priority=v.split(",")
                assert op=="set" and int(dscp) in (26,48)
                if not ignore: mapping[int(dscp)]=int(priority)
            else:
                hw[k]=v
        table="" if hw["trust"]=="pcp" else "".join("  prio:%d dscp:%02d,\n"%(v,k) for k,v in mapping.items())
        return "Priority trust state: "+hw["trust"]+"\n    enabled  "+hw["pfc"].replace(",","  ")+"\n"+table
    if args[0]=="cma_roce_tos":
        assert args[1:3]==("-d",data["Ports"][0]["IB"])
        if len(args)>3:
            if fail: raise RuntimeError("hardware error")
            hw["tos"]=args[-1]
        return hw["tos"]
    raise RuntimeError("unexpected command")
data=dict(Ports=[dict(Name="p2p1_0",Bond="bond0",IB="mlx5_0",PCI=pci.name)],QoS=dict(NP=True,RP=True,PFC=True))
(pci/"physfn").symlink_to(NET)
assert apply(data)==dict(Status="preflight",Port=1,Stage="pf",Reason="invalid") and hw==original
(pci/"physfn").unlink()
data["Ports"][0]["Bond"]=""
assert apply(data)["Stage"]=="bond" and hw==original
data["Ports"][0]["Bond"]="bond0"
for role in ("np","rp"):
    path=nic/("ecn/roce_"+role+"/enable/3")
    path.unlink()
    assert apply(data)==dict(Status="preflight",Port=1,Stage=role.upper(),Reason="missing")
    assert hw==original and mapping==initial
    path.write_text("0")
real_run=run
for err,code in ((PermissionError("secret"),"denied"), (FileNotFoundError(),"missing"),
                 (subprocess.TimeoutExpired("secret",6),"timeout"), (subprocess.CalledProcessError(1,"secret"),"command")):
    def run(*args): raise err
    assert apply(data)==dict(Status="preflight",Port=1,Stage="qos",Reason=code)
    assert hw==original
run=real_run
fail=True
result=apply(data)
assert result["Status"]=="rolled_back" and result["Stage"]=="tos" and result["Phase"]=="write"
assert hw==original and mapping==initial
assert (nic/"ecn/roce_np/enable/3").read_text().strip()=="0"
fail=False
ignore=True
assert apply(data)["Status"]=="rolled_back" and hw==original and mapping==initial
ignore=False
assert apply(data)==dict(Status="verified",Changed=8)
assert mapping=={26:3,48:6,33:4}
for role in ("np","rp"):
    assert (nic/("ecn/roce_"+role+"/enable/3")).read_text().strip()=="1"
    assert (nic/("ecn/roce_"+role+"/enable/6")).read_text().strip()=="0"
assert hw==dict(trust="dscp",pfc="1,0,0,1,0,0,0,0",tos="106")
assert (nic/"ecn/roce_np/cnp_dscp").read_text().strip()=="48"
assert apply(data)["Changed"]==0
# A RoCE LAG device must still belong to the scanned PCI function.
port=data["Ports"][0]
ib=pci/"infiniband"
hw["tos"]="0"
for name in ("mlx5_bond_0", "mlx5_bond_", "../infiniband/mlx5_0"):
    port["IB"]=name
    assert apply(data)==dict(Status="preflight",Port=1,Stage="ib",Reason="invalid")
    assert hw["tos"]=="0"
(ib/"mlx5_0").rename(ib/"mlx5_bond_0")
port["IB"]="mlx5_bond_0"
assert apply(data)==dict(Status="verified",Changed=1) and hw["tos"]=="106"
# No settings until a successful, explicit apply on a Join-managed node.
CONFIG = NET/"goroce"
CONFIG.mkdir()
UNIT = CONFIG/"goroce.service"
policy = CONFIG/"lossless.json"
assert apply(data, persist=True)["Changed"]==0 and not policy.exists()
UNIT.write_text("ExecStart=/usr/local/libexec/goroce restore-lossless\n")
checker = "not-found"
def show(*args, **kwargs):
    assert args[0][-1]=="roce-checker.service"
    return subprocess.CompletedProcess(args,0,stdout=("LoadState="+checker).encode())
subprocess.run = show
restore()
assert not policy.exists()
policy.write_text(json.dumps(dict(Version=1, Ports=[], QoS=None)))
hw["tos"]="0"
restore()
assert hw["tos"]=="0"
assert apply(data, persist=True)["Status"]=="verified"
saved = policy.read_text()
assert json.loads(saved) == dict(Version=1, **data) and policy.stat().st_mode & 0o777 == 0o600
hw["tos"]="0"
checker="loaded"
restore()
assert hw["tos"]=="0"
checker="not-found"
restore()
assert hw["tos"]=="106" and policy.read_text()==saved
replace=os.replace
def disk_error(*args): raise OSError("full")
os.replace=disk_error
result=apply(dict(data,QoS=dict(NP=False,RP=False)), persist=True)
assert result["Stage"]=="persist" and result["Status"]=="rolled_back"
assert policy.read_text()==saved and (nic/"ecn/roce_np/enable/3").read_text().strip()=="1"
os.replace=replace
(nic/"master").unlink()
hw["tos"]="0"
try:
    restore()
    raise AssertionError("changed Bond must block restore")
except SystemExit as error:
    assert error.code==1 and hw["tos"]=="0"
hw["tos"]="106"
(ib/"mlx5_bond_0").rename(ib/"mlx5_0")
port["IB"]="mlx5_0"
data["Ports"][0]["Bond"]=""
data["QoS"]["PFC"]=False
assert apply(data)["Changed"]==1 and hw["pfc"]==original["pfc"]
del mapping[48]
mapping[26]=0
assert apply(data)["Stage"]=="dscp48" and mapping[26]==0
data["QoS"]=dict(NP=False,RP=False)
assert apply(data)==dict(Status="verified",Changed=2) and mapping[26]==0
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
	q := model.QoS{NP: &on, RP: &on}
	vf := model.Interface{Name: "vf0", RDMA: &probe.Port{Device: "mlx5_1"}, VirtualFunction: true}
	if _, err := ApplyNIC(context.Background(), d, []model.Interface{vf}, q); err == nil {
		t.Fatal("VF alone must not trigger a write")
	}
	result, err := ApplyNIC(context.Background(), d, []model.Interface{{Name: "p2p1_0", RDMA: &probe.Port{Device: "mlx5_0"}}, vf}, q)
	if err != nil || result.Changed != 3 {
		t.Fatal(err, result)
	}
}

func TestRoCEClassification(t *testing.T) {
	prefix, _, ok := strings.Cut(linuxInventory, "\ninterfaces = []")
	if !ok {
		t.Fatal("missing Linux inventory")
	}
	script := prefix + `
import tempfile
work=tempfile.TemporaryDirectory()
net=pathlib.Path(work.name)
for path,val in [("roce_np/enable/3","1"),("roce_rp/enable/3","0"),("roce_np/enable/6","0"),("roce_rp/enable/6","1"),("roce_np/cnp_dscp","48")]:
    p=net/"ecn"/path
    p.parent.mkdir(parents=True,exist_ok=True)
    p.write_text(val)
table="Priority trust state: dscp\n prio:3 dscp:27,26, 25,\n prio:6 dscp:49,48,\n prio:0 dscp:07,00,\n"
def command(*args):
    return {"dcb":"3:on", "mlnx_qos":table, "cma_roce_tos":"106\n"}[args[0]]
config,details=qos(net,"mlx5_0")
assert config==dict(NP=True,RP=False,PFC=True)
assert details==dict(Trust="dscp",ECNPriority=3,CMAToS=106,CNPDSCP=48,
                     DSCPToPriority={26:3,27:3,25:3,48:6,49:6,7:0,0:0})
assert qos(net,"mlx5_bond_1")[1]==details
assert "CMAToS" not in qos(net,"mlx5_bond_1x")[1]
assert not dscp_priorities(table+"prio:5 dscp:26,\n")
table=table.replace("state: dscp","state: pcp")
assert "DSCPToPriority" not in qos(net,"mlx5_0")[1]
(net/"ecn/roce_np/enable/3").unlink()
(net/"ecn/roce_rp/enable/3").write_text("unknown")
assert qos(net,"mlx5_0")[1]["MissingECN"]==["NP"]
(net/"ecn/roce_rp/enable/3").unlink()
config,details=qos(net,"mlx5_0")
assert config==dict(PFC=True) and details["MissingECN"]==["NP","RP"]
`
	if out, err := exec.Command("python3", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

func TestNICFailureDetails(t *testing.T) {
	on := true
	q := model.QoS{NP: &on, RP: &on, PFC: &on}
	ports := []model.Interface{{Name: "p2p1", RDMA: &probe.Port{}}, {Name: "p2p2", RDMA: &probe.Port{}}}
	for _, tc := range []struct {
		reply string
		want  []string
	}{
		{`{"Status":"preflight","Port":1,"Stage":"NP","Reason":"missing","Detail":"secret"}`, []string{"p2p1 预检失败", "缺少优先级 3 的 ECN NP", "/sys/class/net/p2p1/ecn/roce_np/enable/3", "未写入任何网卡配置"}},
		{`{"Status":"preflight","Port":2,"Stage":"RP","Reason":"denied"}`, []string{"p2p2", "roce_rp/enable/3", "权限不足"}},
		{`{"Status":"preflight","Port":1,"Stage":"qos","Reason":"missing"}`, []string{"找不到 mlnx_qos"}},
		{`{"Status":"rolled_back","Port":1,"Stage":"tos","Reason":"timeout"}`, []string{"cma_roce_tos", "超过 6 秒", "已回滚"}},
		{`{"Status":"unknown","Port":2,"Stage":"pfc","Phase":"verify"}`, []string{"PFC", "回读", "无法确认回滚"}},
		{`{"Status":"preflight","Port":123,"Stage":"secret","Reason":"secret"}`, []string{"未返回具体检查项"}},
	} {
		d := device{shell: transport.Shell{Run: func(context.Context, string, string) ([]byte, error) { return []byte(tc.reply), nil }}}
		_, err := ApplyNIC(context.Background(), d, ports, q)
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(err)
		}
		for _, part := range tc.want {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("missing %q in %v", part, err)
			}
		}
	}
}
