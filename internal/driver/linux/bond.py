# NetworkManager profiles are addressed by generated UUID. Never delete a
# connection that was not created by this controller.
import base64
import fcntl
import json
import os
import pathlib
import re
import subprocess
import uuid

ROOT = pathlib.Path("/var/lib/goroce-bonds")
NET = pathlib.Path("/sys/class/net")


def require(ok, reason="preflight"):
    if not ok:
        raise ValueError(reason)


def run(*args):
    return subprocess.check_output(args, timeout=18, stderr=subprocess.DEVNULL,
                                   env=dict(os.environ, LC_ALL="C")).decode().strip()


def nm(*args):
    return run("nmcli", "-w", "12", *args)


def members(state):
    return set(state["Bond"]["Members"] or []) if state else set()


def layers(state):
    if not state:
        return {}
    name = state["Bond"]["Name"]
    result = {name: {}}
    for row in state["Links"] or []:
        tag = row["VLAN"]
        require(row["Interface"] == name and 0 <= tag <= 4094)
        dev = name
        if tag:
            dev = row.get("VLANDevice") or f"{name}.{tag}"
            require(re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}", dev))
            require(dev != "lo" and dev not in result and dev not in members(state))
        else:
            require(not row.get("VLANDevice"))
        result[dev] = row
    return result


def config(state):
    b = state["Bond"]
    name = b["Name"]
    opts = {"mode": b["Mode"], "miimon": str(b["MIIMon"])}
    if b["Mode"] == "802.3ad":
        opts.update(xmit_hash_policy=b["Hash"], lacp_rate=b["Rate"])
    elif b.get("Primary"):
        opts.update(primary=b["Primary"])
    for key in ("UpDelay", "DownDelay"):
        if b.get(key):
            opts[key.lower()] = str(b[key])
    return name, opts


def profile_specs(state):
    if not state:
        return []
    name, opts = config(state)
    nets = layers(state)
    require(nets[name].get("Up") is not False)
    mtu = max([net.get("MTU", 0) for net in nets.values()] + [0])
    if nets[name].get("MTU"):
        require(mtu == nets[name]["MTU"])
    specs = []
    for dev, row in nets.items():
        if dev == name:
            args = ["type", "bond", "bond.options", ",".join(k+"="+v for k,v in opts.items()),
                    "connection.autoconnect-slaves", "1"]
        else:
            args = ["type", "vlan", "dev", name, "id", str(row["VLAN"])]
        if row.get("MTU") or mtu:
            args += ["802-3-ethernet.mtu", str(row.get("MTU") or mtu)]
        for family in ("ipv4", "ipv6"):
            addresses = [a for a in row.get("Addresses") or [] if (":" in a) == (family == "ipv6")]
            args += [family+".method", "manual" if addresses else "disabled", family+".never-default", "yes"]
            if addresses:
                args += [family+".addresses", ",".join(addresses)]
        specs.append((dev, args, row.get("Up") is not False))
    for dev in sorted(members(state)):
        args = ["type", "ethernet", "slave-type", "bond", "master", name]
        if mtu:
            args += ["802-3-ethernet.mtu", str(mtu)]
        specs.insert(1, (dev, args, True))
    return specs


def links():
    return {x["ifname"]: x for x in json.loads(run("ip", "-j", "-d", "address", "show"))}


def addresses(row):
    return {a["local"]+"/"+str(a["prefixlen"]) for a in row.get("addr_info", [])
            if a.get("scope") != "link"}


def verify(name, state):
    rows = links()
    if not state:
        require(name not in rows)
        return
    _, opts = config(state)
    base = NET / name / "bonding"
    require(set((base/"slaves").read_text().split()) == members(state))
    for key, value in opts.items():
        require((base/key).read_text().split()[0] == value)
    for dev, row in layers(state).items():
        if row.get("Up") is False:
            require(dev not in rows or "UP" not in rows[dev]["flags"])
            continue
        cur = rows[dev]
        require("UP" in cur["flags"] and addresses(cur) == set(row.get("Addresses") or []))
        require(not row.get("MTU") or cur["mtu"] == row["MTU"])
        if dev != name:
            require(cur.get("link") == name and cur["linkinfo"]["info_data"]["id"] == row["VLAN"])


def check_pair(target):
    if not target:
        return
    ports = members(target)
    require(len(ports) == len(target["Bond"]["Members"]) == 2)
    cards = {}
    for nic in NET.iterdir():
        dev = nic / "device"
        if not dev.exists() or (dev / "physfn").exists():
            continue
        pci = dev.resolve(strict=True).name
        if not re.fullmatch(r"(?:[0-9a-f]{4}:)?[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]", pci, re.I):
            continue
        try:
            serial = (dev / "serial").read_text().strip()
        except OSError:
            serial = ""
        card = serial or pci.rsplit(".", 1)[0].lower()
        cards.setdefault(card, set()).add(nic.name)
    require(ports in cards.values())


def preflight(req, name, old, target, ids):
    check_pair(target)
    rows = links()
    owned = set(layers(old))
    devices = members(old) | members(target)
    touched = devices | owned | set(layers(target))
    require(old or name not in rows, "unowned")
    require(not ((set(layers(target)) - owned) & rows.keys()), "unowned")
    require(set(ids) == owned | members(old), "unowned")
    try:
        current = nm("-t", "-f", "UUID,DEVICE", "connection", "show", "--active").splitlines()
    except (OSError, subprocess.SubprocessError) as exc:
        raise ValueError("nm_unavailable") from exc
    for line in current:
        uid, _, dev = line.partition(":")
        if dev in touched:
            require(ids.get(dev) == uid, "busy")
    for dev, uid in ids.items():
        require(nm("-g", "connection.id", "connection", "show", "uuid", uid) == "goroce-"+name+"-"+dev, "unowned")
    for dev in devices:
        require(re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}", dev))
        require(req["PCI"][dev] and (NET/dev/"device").resolve(strict=True).name == req["PCI"][dev])
        require(not addresses(rows[dev]), "busy")
        require(rows[dev].get("master") == (name if dev in members(old) else None), "busy")
    for dev, row in rows.items():
        if row.get("link") in touched or row.get("master") in touched:
            require(dev in owned or dev in members(old), "busy")
    client = os.environ["SSH_CONNECTION"].split()[0]
    route = json.loads(run("ip", "-j", "route", "get", client))
    require(route and all(x.get("dev") not in touched for x in route), "busy")
    for family in ("-4", "-6"):
        for r in json.loads(run("ip", "-j", family, "route", "show", "table", "all")):
            if r.get("dev") in touched:
                require(r.get("dst") != "default" and r.get("protocol") == "kernel", "busy")
    verify(name, old)


def delete_profiles(ids):
    existing = set(nm("-g", "UUID", "connection", "show").splitlines())
    # VLANs and slaves are removed before their parent.
    for uid in reversed(list(ids.values())):
        if uid in existing:
            nm("connection", "delete", "uuid", uid)


def install(name, specs, ids):
    for dev, args, up in specs:
        uid = str(uuid.uuid4())
        nm("connection", "add", *args, "ifname", dev, "con-name", "goroce-"+name+"-"+dev,
           "connection.uuid", uid, "connection.autoconnect", "no")
        ids[dev] = uid
    for dev, _, up in specs:
        if up:
            nm("connection", "modify", "uuid", ids[dev], "connection.autoconnect", "yes")
    for dev, _, up in specs:
        if up and ids[dev] not in nm("-g", "UUID", "connection", "show", "--active").splitlines():
            nm("connection", "up", "uuid", ids[dev])


def persist(path, data):
    tmp = path.with_suffix(".new")
    tmp.write_text(json.dumps(data))
    tmp.replace(path)


def execute(req):
    name = req["Target"]["Bond"]["Name"]
    require(re.fullmatch(r"[A-Za-z][A-Za-z0-9_-]{0,14}", name))
    path = ROOT / (name+".json")
    record = json.loads(path.read_text()) if path.exists() else {}
    require(not record or record["scope"] == req["Scope"], "unowned")
    old = record.get("current")
    ids = record.get("ids", {})
    undo = req["Action"] == "rollback"
    if undo:
        require(record.get("revision") == req["Revision"] and record.get("target") == req["Target"], "rollback_missing")
        target = record["previous"]
    else:
        target = None if req["Target"]["Bond"]["Remove"] else req["Target"]
    specs = profile_specs(target)
    backup = profile_specs(old)
    preflight(req, name, old, target, ids)
    if old == target:
        return "verified", 0
    new_ids = {}
    try:
        delete_profiles(ids)
        install(name, specs, new_ids)
        verify(name, target)
        updated = dict(scope=req["Scope"], ids=new_ids, current=target)
        if not undo:
            updated.update(previous=old, revision=req["Revision"], target=req["Target"])
        persist(path, updated)
        return "verified", 1
    except Exception:
        try:
            delete_profiles(new_ids)
            delete_profiles(ids)
            restored = {}
            install(name, backup, restored)
            verify(name, old)
            record["ids"] = restored
            record["scope"] = req["Scope"]
            persist(path, record)
            return "rolled_back", 0
        except Exception:
            return "unknown", 0


def main(payload):
    status, changed = "preflight", 0
    try:
        require(os.geteuid() == 0)
        os.umask(0o077)
        ROOT.mkdir(mode=0o700, exist_ok=True)
        require(not ROOT.is_symlink() and ROOT.stat().st_uid == 0 and not ROOT.stat().st_mode & 0o077)
        with (ROOT/"lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            status, changed = execute(json.loads(base64.b64decode(payload)))
    except ValueError as e:
        if str(e) in ("unowned", "busy", "rollback_missing", "nm_unavailable"):
            status = str(e)
    except Exception:
        pass
    print(json.dumps(dict(Status=status, Changed=changed)))
