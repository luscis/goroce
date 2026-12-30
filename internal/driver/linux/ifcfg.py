# Read the declarative subset used by network-scripts. Never source a file or
# return raw configuration lines (a profile may contain credentials).
import ipaddress
import os
import pathlib
import re
import shlex
import stat


def ifcfg_fields(path):
    flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK
    with os.fdopen(os.open(path, flags), "rb") as stream:
        if not stat.S_ISREG(os.fstat(stream.fileno()).st_mode):
            return {}
        raw = stream.read(65537)
    if len(raw) > 65536:
        return {}
    fields = {}
    for line in raw.decode().splitlines():
        parts = shlex.split(line, comments=True)
        if not parts:
            continue
        if len(parts) != 1:
            return {}
        key, sep, value = parts[0].partition("=")
        if not sep or key in fields or not re.fullmatch(r"[A-Za-z_][A-Za-z_0-9]*", key):
            return {}
        fields[key] = value
    return fields


def ifcfg_link(parent, row):
    if row.get("ONBOOT", "").lower() not in ("yes", "no") or row.get("BOOTPROTO", "none").lower() not in ("none", "static"):
        raise ValueError()
    mtu = int(row.get("MTU", "0"))
    if mtu and not 68 <= mtu <= 65535:
        raise ValueError()
    link = dict(Interface=parent, VLAN=0, Up=row["ONBOOT"].lower() == "yes", MTU=mtu, Addresses=[])
    if row["DEVICE"] != parent:
        vid = int(row["VID"])
        if not 1 <= vid <= 4094 or row.get("VLAN", "").lower() != "yes":
            raise ValueError()
        link.update(VLAN=vid, VLANDevice=row["DEVICE"])
    for key, addr in row.items():
        if re.fullmatch(r"IPADDR[0-9]*", key):
            index = key[6:]
            prefix = row.get("PREFIX"+index) or row["NETMASK"+index]
            link["Addresses"].append(str(ipaddress.IPv4Interface(addr + "/" + prefix)))
    for key in ("IPV6ADDR", "IPV6ADDR_SECONDARIES"):
        for addr in row.get(key, "").split():
            link["Addresses"].append(str(ipaddress.IPv6Interface(addr)))
    return link


def ifcfg_inventory(directory=pathlib.Path("/etc/sysconfig/network-scripts")):
    profiles = {}
    try:
        paths = sorted(directory.glob("ifcfg-*"))
    except OSError:
        return []
    for path in paths:
        name = path.name[6:]
        if not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}", name):
            continue
        try:
            row = ifcfg_fields(path)
        except (OSError, ValueError):
            continue
        if row.get("DEVICE") == name:
            profiles[name] = row
    result = []
    for name, master in profiles.items():
        if master.get("BONDING_MASTER", "").lower() != "yes" and master.get("TYPE", "").lower() != "bond":
            continue
        try:
            opts = dict(pair.split("=", 1) for pair in master["BONDING_OPTS"].split())
            mode = {"1": "active-backup", "active-backup": "active-backup",
                    "4": "802.3ad", "802.3ad": "802.3ad"}[opts["mode"]]
            members = [dev for dev, row in profiles.items() if row.get("MASTER") == name and
                       row.get("SLAVE", "").lower() == "yes"]
            if len(members) != 2 or opts.get("primary") and opts["primary"] not in members:
                continue
            bond = dict(Name=name, Mode=mode, Members=members)
            for key, field in (("miimon", "MIIMon"), ("updelay", "UpDelay"), ("downdelay", "DownDelay")):
                value = int(opts.get(key, "0"))
                if not 0 <= value <= 60000:
                    raise ValueError()
                bond[field] = value
            if mode == "active-backup":
                bond["Primary"] = opts.get("primary", "")
            else:
                bond["Rate"] = {"0":"slow", "1":"fast", "fast":"fast", "slow":"slow"}[opts.get("lacp_rate", "slow")]
                bond["Hash"] = opts.get("xmit_hash_policy", "layer2")
                if bond["Hash"] not in ("layer2", "layer2+3", "layer3+4", "encap2+3", "encap3+4"):
                    continue
            links = [ifcfg_link(name, master)]
            links.extend(ifcfg_link(name, row) for row in profiles.values() if row.get("PHYSDEV") == name)
            ports = [ifcfg_link(dev, profiles[dev]) for dev in members]
            result.append(dict(Bond=bond, Links=links, Ports=ports))
        except (KeyError, ValueError):
            continue
    return result
