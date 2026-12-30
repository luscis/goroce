# Executed over authenticated SSH with a fixed set of operations.
import base64
from collections import namedtuple
import json
import os
import pathlib
import tempfile
import re
import subprocess

NET = pathlib.Path("/sys/class/net")


def run(*args):
    return subprocess.check_output(args, timeout=6, stderr=subprocess.DEVNULL).decode().strip()


def require(ok):
    if not ok:
        raise ValueError("preflight")


def qos_state(name):
    text = run("mlnx_qos", "-i", name)
    trust = re.search(r"Priority trust[^\n:]*:\s*(dscp|pcp)\b", text, re.I)
    mask = re.search(r"^\s*enabled\s+((?:[01][ \t]+){7}[01])\s*$", text, re.M)
    require(trust and mask)
    return trust.group(1).lower(), mask.group(1).split(), dscp_priorities(text)


Step = namedtuple("Step", "port stage kind target old new")


def plan(data, check):
    q = data["QoS"]
    enabled = q["NP"] or q["RP"] or q.get("PFC")
    changes = []
    ibs = set()
    for index, port in enumerate(data["Ports"], 1):
        def add(kind, target, old, new):
            changes.append(Step(index, check["Stage"], kind, target, old, new))

        check.update(Port=index, Stage="name")
        name, bond, ib = port["Name"], port["Bond"], port["IB"]
        require(re.fullmatch(r"[\w][\w.:-]{0,14}", name, re.ASCII))
        check["Stage"] = "ib"
        require(re.fullmatch(r"mlx5_[0-9]+", ib))
        net = NET / name
        dev = net / "device"
        check["Stage"] = "pci"
        require(dev.resolve().name == port["PCI"])
        check["Stage"] = "pf"
        require(not (dev / "physfn").exists())
        check["Stage"] = "driver"
        require((dev / "driver").resolve().name == "mlx5_core")
        check["Stage"] = "ib"
        require((dev / "infiniband" / ib).is_dir())
        check["Stage"] = "bond"
        master = net / "master"
        actual = master.resolve().name if (master / "bonding").is_dir() else ""
        require(actual == bond)
        check["Stage"] = "qos"
        trust, mask, mapping = qos_state(name)
        if enabled:
            check["Stage"] = "trust"
            add("trust", name, trust, "dscp")
            for dscp, priority in ((26, 3), (48, 6)):
                # PCP mode may hide the table until DSCP trust is enabled.
                check["Stage"] = "dscp%d" % dscp
                old = mapping[dscp] if trust == "dscp" else None
                add("mapping", (name, dscp), old, priority)
        if "PFC" in q:
            check["Stage"] = "pfc"
            updated = mask.copy()
            updated[3] = str(int(q["PFC"]))
            add("pfc", name, mask, updated)
        for role in ("NP", "RP"):
            check["Stage"] = role
            path = net / "ecn" / ("roce_" + role.lower()) / "enable" / "3"
            old = path.read_text().strip()
            require(old in ("0", "1"))
            add("sys", path, old, str(int(q[role])))
        if q["NP"] or q["RP"]:
            check["Stage"] = "cnp"
            path = net / "ecn/roce_np/cnp_dscp"
            old = path.read_text().strip()
            require(0 <= int(old) <= 63)
            add("sys", path, old, "48")
            if ib not in ibs:
                ibs.add(ib)
                check["Stage"] = "tos"
                old = run("cma_roce_tos", "-d", ib)
                require(0 <= int(old) <= 255)
                add("tos", ib, old, "106")
    return changes


def read(kind, target):
    if kind == "sys":
        return target.read_text().strip()
    if kind == "tos":
        return run("cma_roce_tos", "-d", target)
    if kind == "mapping":
        name, dscp = target
        trust, _, mapping = qos_state(name)
        require(trust == "dscp")
        return mapping[dscp]
    return qos_state(target)[int(kind == "pfc")]


def write(kind, target, value):
    if kind == "sys":
        target.write_text(value + "\n")
    elif kind == "mapping":
        name, dscp = target
        run("mlnx_qos", "-i", name, "--dscp2prio=set,%d,%d" % (dscp, value))
    elif kind == "tos":
        run("cma_roce_tos", "-d", target, "-t", value)
    else:
        arg = "--trust=" + value if kind == "trust" else "--pfc=" + ",".join(value)
        run("mlnx_qos", "-i", target, arg)


def reason(exc):
    # No exception text, tool output or user-controlled paths in persisted tasks.
    if isinstance(exc, FileNotFoundError):
        return "missing"
    if isinstance(exc, PermissionError):
        return "denied"
    if isinstance(exc, subprocess.TimeoutExpired):
        return "timeout"
    if isinstance(exc, subprocess.CalledProcessError):
        return "command"
    if isinstance(exc, OSError):
        return "io"
    return "invalid"


CONFIG = pathlib.Path("/etc/goroce")
UNIT = pathlib.Path("/etc/systemd/system/goroce.service")


def save_policy(data):
    # Only Join-managed units opt in. Other SSH targets do not use this unit.
    try:
        if "ExecStart=/usr/local/libexec/goroce restore-lossless" not in UNIT.read_text().splitlines():
            return
    except FileNotFoundError:
        return
    fd, name = tempfile.mkstemp(dir=str(CONFIG))
    try:
        with os.fdopen(fd, "w") as policy:
            json.dump(dict(Version=1, Ports=data["Ports"], QoS=data["QoS"]), policy)
            policy.flush()
            os.fsync(policy.fileno())
        os.replace(name, str(CONFIG / "lossless.json"))
    except Exception:
        os.unlink(name)
        raise


def restore():
    # A checker installed after Join takes precedence on the next boot.
    state = subprocess.run(["systemctl", "show", "-p", "LoadState", "roce-checker.service"],
                           stdout=subprocess.PIPE, timeout=5).stdout.strip()
    if state != b"LoadState=not-found":
        if not state.startswith(b"LoadState="):
            raise SystemExit("Cannot determine roce-checker.service status")
        print("Skipping restore because roce-checker.service is present")
        return
    try:
        data = json.loads((CONFIG / "lossless.json").read_text())
    except FileNotFoundError:
        print("No verified GoRoCE lossless settings yet")
        return
    # Service-only installation writes an empty policy until the first apply.
    if data == dict(Version=1, Ports=[], QoS=None):
        print("GoRoCE installed without a NIC policy")
        return
    require(data["Version"] == 1 and data["Ports"])
    q = data["QoS"]
    require(all(isinstance(q[key], bool) for key in ("NP", "RP")))
    require("PFC" not in q or isinstance(q["PFC"], bool))
    result = apply(data)
    print(json.dumps(result))
    if result["Status"] != "verified":
        raise SystemExit(1)


def apply(data, persist=False):
    attempted = []
    check = {}
    try:
        steps = plan(data, check)
        for port, stage, kind, target, old, new in steps:
            check.update(Port=port, Stage=stage, Phase="compare")
            if kind == "mapping" and old is None:
                old = read(kind, target)
            if old == new:
                continue
            if read(kind, target) != old:
                check["Phase"] = "stale"
                raise ValueError()
            attempted.append((kind, target, old))
            check["Phase"] = "write"
            write(kind, target, new)
        for step in steps:
            check.update(Port=step.port, Stage=step.stage, Phase="verify")
            require(read(step.kind, step.target) == step.new)
        if persist:
            check.update(Port=0, Stage="persist", Phase="write")
            save_policy(data)
        return dict(Status="verified", Changed=len(attempted))
    except Exception as exc:
        check["Reason"] = reason(exc)
        if not attempted:
            return dict(Status="preflight", **check)
        restored = True
        for k, t, old in reversed(attempted):
            try:
                if read(k, t) != old:
                    write(k, t, old)
                # Check mappings before restoring PCP trust hides them again.
                require(read(k, t) == old)
            except Exception:
                restored = False
        try:
            if restored and all(read(s.kind, s.target) == s.old for s in steps if s.old is not None):
                return dict(Status="rolled_back", **check)
        except Exception:
            pass
        return dict(Status="unknown", **check)


def main(encoded):
    print(json.dumps(apply(json.loads(base64.b64decode(encoded)), persist=True)))
