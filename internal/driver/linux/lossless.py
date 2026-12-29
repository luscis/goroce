# Executed over authenticated SSH with a fixed set of operations.
import base64
import json
import pathlib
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


def plan(data):
    q = data["QoS"]
    enabled = q["NP"] or q["RP"] or q.get("PFC")
    changes = []
    ibs = set()
    for port in data["Ports"]:
        name, bond, ib = port["Name"], port["Bond"], port["IB"]
        require(re.fullmatch(r"[\w][\w.:-]{0,14}", name, re.ASCII))
        require(re.fullmatch(r"mlx5_[0-9]+", ib))
        net = NET / name
        dev = net / "device"
        require(dev.resolve().name == port["PCI"] and not (dev / "physfn").exists())
        require((dev / "driver").resolve().name == "mlx5_core")
        require((dev / "infiniband" / ib).is_dir())
        master = net / "master"
        actual = master.resolve().name if (master / "bonding").is_dir() else ""
        require(actual == bond)
        trust, mask, mapping = qos_state(name)
        if enabled:
            changes.append(("trust", name, trust, "dscp"))
            for dscp, priority in ((26, 3), (48, 6)):
                # PCP mode may hide the table until DSCP trust is enabled.
                old = mapping[dscp] if trust == "dscp" else None
                changes.append(("mapping", (name, dscp), old, priority))
        if "PFC" in q:
            updated = mask.copy()
            updated[3] = str(int(q["PFC"]))
            changes.append(("pfc", name, mask, updated))
        for role in ("NP", "RP"):
            path = net / "ecn" / ("roce_" + role.lower()) / "enable" / "3"
            old = path.read_text().strip()
            require(old in ("0", "1"))
            changes.append(("sys", path, old, str(int(q[role]))))
        if q["NP"] or q["RP"]:
            path = net / "ecn/roce_np/cnp_dscp"
            old = path.read_text().strip()
            require(0 <= int(old) <= 63)
            changes.append(("sys", path, old, "48"))
            if ib not in ibs:
                ibs.add(ib)
                old = run("cma_roce_tos", "-d", ib)
                require(0 <= int(old) <= 255)
                changes.append(("tos", ib, old, "106"))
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


def apply(data):
    attempted = []
    try:
        steps = plan(data)
        for kind, target, old, new in steps:
            if kind == "mapping" and old is None:
                old = read(kind, target)
            if old == new:
                continue
            require(read(kind, target) == old)
            attempted.append((kind, target, old))
            write(kind, target, new)
        require(all(read(k, t) == new for k, t, _, new in steps))
        return dict(Status="verified", Changed=len(attempted))
    except Exception:
        if not attempted:
            return dict(Status="preflight")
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
            if restored and all(read(k, t) == old for k, t, old, _ in steps if old is not None):
                return dict(Status="rolled_back")
        except Exception:
            pass
        return dict(Status="unknown")


def main(encoded):
    print(json.dumps(apply(json.loads(base64.b64decode(encoded)))))
