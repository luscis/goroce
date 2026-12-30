package linux

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/driver/internal/transport"
)

func TestBondPhysicalPreflight(t *testing.T) {
	// Recheck the live PCI layout independently of the saved inventory.
	program := bondScript + `
import tempfile
tmp = tempfile.TemporaryDirectory()
NET = pathlib.Path(tmp.name) / "net"
def port(name, pci):
    device = NET.parent / pci
    device.mkdir()
    (NET / name).mkdir(parents=True)
    (NET / name / "device").symlink_to(device)
    return device
def rejected(*names):
    try:
        check_pair({"Bond": {"Members": names}})
    except ValueError:
        return
    raise AssertionError(names)
first = port("p0", "0000:41:00.0")
second = port("p1", "0000:41:00.1")
port("p2", "0000:81:00.0")
target = {"Bond":{"Members":["p0","p1"]}}
check_pair(target)
check_pair(None)
rejected("p0", "p2")
rejected("p0", "p0")
rejected("p0", "p1", "p2")
extra = port("p3", "0000:41:00.2")
rejected("p0", "p1")
(extra / "physfn").symlink_to(first)
check_pair(target)
rejected("p0", "p3")
(first / "serial").write_text("cardA")
(second / "serial").write_text("cardB")
rejected("p0", "p1")
(second / "serial").write_text("cardA")
check_pair(target)
`
	if out, err := exec.Command("python3", "-c", program).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestBondDriver(t *testing.T) {
	// Execute the embedded driver with a temporary state directory and a fake
	// NetworkManager. No test operation opens or modifies a host interface.
	program := bondScript + `
import tempfile
tmp=tempfile.TemporaryDirectory()
ROOT=pathlib.Path(tmp.name)
actual={}
def nm(*args):
    if args[:2]==("connection","add"):
        uid=args[args.index("connection.uuid")+1]
        actual[uid]=args
    elif args[:2]==("connection","delete"):
        del actual[args[-1]]
    elif args[0]=="-g":
        return "\n".join(actual)
    return ""
def preflight(*args):
    pass
fail=False
def verify(name,state):
    if fail and state and state["Bond"]["MIIMon"]==250:
        raise ValueError("link failed")
    if state:
        assert len(actual)==4
    else:
        assert not actual
bond=dict(Name="bond0",Mode="802.3ad",Hash="layer3+4",Rate="fast",MIIMon=100,Members=["eth0","eth1"],Remove=False)
net=dict(Interface="bond0",VLAN=120,MTU=9000,Up=True,Addresses=["10.0.0.4/24"])
state=dict(Bond=bond,Links=[net])
req=dict(Scope="test",Revision=1,Action="apply",Target=state)
assert execute(req)==("verified",1)
assert execute(req)==("verified",0)
assert any("10.0.0.4/24" in spec for spec in actual.values())
assert any("mode=802.3ad,miimon=100,xmit_hash_policy=layer3+4,lacp_rate=fast" in spec for spec in actual.values())
def names():
    return {s[s.index("ifname")+1] for s in actual.values()}
assert "bond0.120" in names()
for bad in ("eth0","bond0","lo","bad/name","0123456789abcdef"):
    try:
        layers(dict(Bond=bond,Links=[dict(net,VLANDevice=bad)]))
    except ValueError:
        continue
    raise AssertionError(bad)
net.update(VLANDevice="ipsan-0")
fail=True
req.update(Revision=2)
bond.update(Mode="active-backup",Primary="eth1",MIIMon=250)
assert execute(req)==("rolled_back",0)
assert "bond0.120" in names() and "ipsan-0" not in names()
assert any("mode=802.3ad,miimon=100,xmit_hash_policy=layer3+4,lacp_rate=fast" in spec for spec in actual.values())
fail=False
assert execute(req)==("verified",1)
assert any("mode=active-backup,miimon=250,primary=eth1" in spec for spec in actual.values())
assert "ipsan-0" in names() and "bond0.120" not in names()
req.update(Action="rollback")
assert execute(req)==("verified",1)
assert "bond0.120" in names() and "ipsan-0" not in names()
req.update(Action="apply",Revision=3,Target=dict(Bond=dict(Name="bond0",Remove=True)))
assert execute(req)==("verified",1) and not actual
req.update(Action="rollback")
assert execute(req)==("verified",1) and len(actual)==4
`
	if out, err := exec.Command("python3", "-c", program).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	d := device{shell: transport.Shell{Run: func(ctx context.Context, host, command string) ([]byte, error) {
		if strings.Contains(command, "untrusted input") {
			t.Fatal("unencoded command")
		}
		return []byte(`{"Status":"rolled_back"}`), nil
	}}}
	if _, err := ApplyBond(context.Background(), d, BondRequest{Scope: "untrusted input"}); err == nil || !strings.Contains(err.Error(), "已恢复") {
		t.Fatal(err)
	}
}

func TestBondWithoutNetworkManager(t *testing.T) {
	program := bondScript + `
import tempfile
tmp = tempfile.TemporaryDirectory()
class TestRoot(type(pathlib.Path())):
    def stat(self, *args, **kwargs):
        info = super().stat(*args, **kwargs)
        return os.stat_result((*info[:4], 0, *info[5:]))
ROOT = TestRoot(tmp.name)
os.geteuid = lambda: 0
check_pair = lambda target: None
links = lambda: {}
def run(*args):
    assert args == ("nmcli", "-w", "12", "-t", "-f", "UUID,DEVICE", "connection", "show", "--active")
    raise subprocess.CalledProcessError(8, args)
bond = dict(Name="bond0", Mode="active-backup", Primary="p0", MIIMon=100, Members=["p0","p1"], Remove=False)
target = dict(Bond=bond, Links=[])
req = dict(Scope="test", Revision=1, Action="apply", Target=target)
main(base64.b64encode(json.dumps(req).encode()))
assert not (ROOT / "bond0.json").exists()
`
	d := device{shell: transport.Shell{Run: func(context.Context, string, string) ([]byte, error) {
		return exec.Command("python3", "-I", "-c", program).CombinedOutput()
	}}}
	result, err := ApplyBond(context.Background(), d, BondRequest{})
	if err == nil || result.Status != "nm_unavailable" || !strings.Contains(err.Error(), "network.service") {
		t.Fatal(result, err)
	}
}
