package driver

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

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
fail=True
req.update(Revision=2)
bond.update(Mode="active-backup",Primary="eth1",MIIMon=250)
assert execute(req)==("rolled_back",0)
assert any("mode=802.3ad,miimon=100,xmit_hash_policy=layer3+4,lacp_rate=fast" in spec for spec in actual.values())
fail=False
assert execute(req)==("verified",1)
assert any("mode=active-backup,miimon=250,primary=eth1" in spec for spec in actual.values())
req.update(Action="rollback")
assert execute(req)==("verified",1)
req.update(Action="apply",Revision=3,Target=dict(Bond=dict(Name="bond0",Remove=True)))
assert execute(req)==("verified",1) and not actual
req.update(Action="rollback")
assert execute(req)==("verified",1) and len(actual)==4
`
	if out, err := exec.Command("python3", "-c", program).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	d := device{mode: "linux-inventory", ssh: func(ctx context.Context, host, command string) ([]byte, error) {
		if strings.Contains(command, "untrusted input") {
			t.Fatal("unencoded command")
		}
		return []byte(`{"Status":"rolled_back"}`), nil
	}}
	if _, err := ApplyBond(context.Background(), d, BondRequest{Scope: "untrusted input"}); err == nil || !strings.Contains(err.Error(), "已恢复") {
		t.Fatal(err)
	}
}
