package linux

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestInstallLosslessService(t *testing.T) {
	// Run the embedded Join and SSH installer with an isolated filesystem.
	code := installService + `
import io
import contextlib
from types import SimpleNamespace
base = pathlib.Path(sys.argv[1])
unit = sys.argv[2]
CONFIG = base / "etc" / "lossless.json"
PROGRAM = base / "libexec" / "goroce"
UNIT = base / "goroce.service"
checker, existing = "loaded", "not-found"
calls = []
fail = False
def run(args, **kwargs):
    if args[0] == "journalctl":
        assert "_SYSTEMD_UNIT=goroce.service" in args and calls[-1][0] == "enable"
        def entry(at, data):
            return json.dumps({"__REALTIME_TIMESTAMP":str(at), "MESSAGE":json.dumps(data)})
        log = [entry(1000000, dict(Status="preflight", Port=2, Stage="RP", Reason="denied"))]
        if fail == "journal":
            raise subprocess.TimeoutExpired(args, 4)
        if fail == "np":
            log += [entry(1600000, dict(Status="preflight", Port=1, Stage="NP", Reason="missing", Detail="secret")),
                    entry(1700000, "unrelated"), "bad json"]
        return SimpleNamespace(stdout="\n".join(log).encode())
    assert args[0] == "systemctl"
    if args[1] == "show":
        if "ExecMainStatus" in args:
            return SimpleNamespace(stdout=b"Result=exit-code\nExecMainStatus=1\n")
        val = checker if args[-1] == "roce-checker.service" else existing
        return SimpleNamespace(stdout=("LoadState=" + val).encode() if val else b"")
    calls.append(args[1:])
    if fail and args[1] == "enable":
        raise subprocess.CalledProcessError(1, args)
    if fail == "cleanup" and args[1] == "disable":
        raise subprocess.CalledProcessError(5, args)
subprocess.run = run
time.time = lambda: 1.5
os.geteuid = lambda: 0
os.uname = lambda: SimpleNamespace(machine="x86_64")
real_lstat = pathlib.Path.lstat
def lstat(path):
    original = real_lstat(path)
    return SimpleNamespace(st_uid=0, st_mode=original.st_mode)
pathlib.Path.lstat = lstat
binary = b"test-executable"
policy = dict(Ports=[dict(Name="eth0")], Version=1, QoS=dict(NP=True, RP=False))
def install(remote=False, arch="amd64", content=binary):
    header = dict(Arch=arch, SHA256=hashlib.sha256(binary).hexdigest(), Policy=policy)
    prefix = (json.dumps(header)+"\n").encode() if remote else b""
    install_service(unit, io.BytesIO(prefix+content), remote)
for checker in ("loaded", "masked", ""):
    install()
    assert not calls and not CONFIG.exists()
checker, existing = "not-found", "loaded"
install()
assert not calls and not CONFIG.exists()
existing = "not-found"
os.geteuid = lambda: 1000
try:
    install()
    raise AssertionError("unprivileged installer must request elevation")
except SystemExit as exc:
    assert exc.code == 77 and not calls and not CONFIG.exists()
os.geteuid = lambda: 0
for arch, content in [("arm64", binary), ("amd64", b"truncated")]:
    try:
        install(True, arch, content)
        raise AssertionError("invalid package")
    except SystemExit:
        assert not calls and not PROGRAM.exists()
for fail in ("np", "stale", "journal", "cleanup"):
    out = io.StringIO()
    try:
        with contextlib.redirect_stdout(out):
            install(True)
        raise AssertionError("unexpected success")
    except subprocess.CalledProcessError:
        assert not UNIT.exists() and not PROGRAM.exists() and not CONFIG.exists()
    report = json.loads(out.getvalue())
    assert report["Step"] == "enable" and report["Exit"] == 1
    assert report["Removed"] == (fail != "cleanup")
    assert report.get("CleanupFailed", False) == (fail == "cleanup")
    assert report["Result"] == "exit-code" and report["ExecMainStatus"] == 1
    if fail == "np":
        assert report["Restore"] == dict(Status="preflight", Port=1, Stage="NP", Reason="missing")
    else:
        assert "Restore" not in report
calls.clear()
fail = False
CONFIG.write_text("existing")
out = io.StringIO()
try:
    with contextlib.redirect_stdout(out):
        install(True)
    raise AssertionError("overwrote existing configuration")
except SystemExit:
    assert json.loads(out.getvalue()) == dict(Step="config", Conflict=True)
    assert CONFIG.read_text() == "existing" and not calls
CONFIG.unlink()
for remote in (True, False):
    existing = "not-found"
    install(remote)
    assert UNIT.read_text() == unit and "After=network-online.target" in unit
    assert "ExecStart=/usr/local/libexec/goroce restore-lossless" in unit
    assert PROGRAM.read_bytes() == binary and PROGRAM.stat().st_mode & 0o777 == 0o755
    if remote:
        assert json.loads(CONFIG.read_text()) == policy and CONFIG.stat().st_mode & 0o777 == 0o600
        CONFIG.unlink()
    else:
        assert not CONFIG.exists()
    assert calls == [["daemon-reload"], ["enable", "--now", "goroce.service"]]
    existing = "loaded"
    install()
    assert len(calls) == 2
    calls.clear()
    UNIT.unlink()
    PROGRAM.unlink()
`
	out, err := exec.Command("python3", "-I", "-c", code, t.TempDir(), losslessUnit).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

func TestServiceFailureLog(t *testing.T) {
	for _, tc := range []struct{ response, want string }{
		{`{"Step":"config","Conflict":true}`, "未覆盖"},
		{`{"Step":"program","Errno":28}`, "磁盘空间不足"},
		{`{"Step":"enable","Exit":1,"CleanupFailed":true}`, "清理未完成"},
		{`{"Step":"enable","Result":"secret","Restore":{"Status":"preflight","Port":1,"Stage":"secret"}}`, "journalctl"},
		{`{"Step":"enable","Restore":{"Status":"rolled_back","Port":1,"Stage":"pfc","Phase":"write","Reason":"command"}}`, "已回滚并核验原配置"},
	} {
		var report serviceReport
		if err := json.Unmarshal([]byte(tc.response), &report); err != nil {
			t.Fatal(err)
		}
		err := report.failure([]nicTarget{{Name: "p2p1"}})
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", tc.response, err)
		}
	}
}
