# Read-only Linux inventory over SSH, using only the Python standard library.
import json
import pathlib
import subprocess


def read(p):
    try:
        return p.read_text().strip()
    except OSError:
        return ""


def number(v):
    return int(v) if v.isdigit() else None


def command(*args):
    try:
        return subprocess.check_output(
            args, timeout=3, stderr=subprocess.DEVNULL
        ).decode()
    except (OSError, subprocess.SubprocessError, UnicodeError):
        return ""


def qos(net):
    config = {}
    for role in ("np", "rp"):
        flag = read(net / "ecn" / ("roce_" + role) / "enable" / "3")
        if flag in ("1", "0"):
            config[role.upper()] = flag == "1"
    pfc = command("dcb", "pfc", "show", "dev", net.name, "prio-pfc")
    for field in pfc.split():
        if field in ("3:on", "3:off"):
            config["PFC"] = field == "3:on"
    return config or None


def networks(interfaces):
    # Keep logical devices out of the physical HCA and cable counts.
    try:
        rows = json.loads(command("ip", "-j", "-d", "address", "show"))
        parents = {i.get("Bond") or i["Name"] for i in interfaces}
        names = {r["ifindex"]: r["ifname"] for r in rows}
        result = []
        for row in rows:
            name = row["ifname"]
            vid = 0
            info = row.get("linkinfo", {})
            if info.get("info_kind") == "vlan":
                name = row.get("link") or names.get(row.get("link_index"))
                vid = info.get("info_data", {}).get("id")
                if not isinstance(vid, int) or not 1 <= vid <= 4094:
                    continue
            if name not in parents:
                continue
            addresses = [
                "{}/{}".format(a["local"], a["prefixlen"])
                for a in row.get("addr_info", [])
                if a.get("family") in ("inet", "inet6") and "local" in a
            ]
            result.append(dict(Interface=name, VLAN=vid, MTU=row.get("mtu", 0),
                               Up="UP" in row["flags"] if "flags" in row else None,
                               Addresses=addresses))
        return result
    except (ValueError, KeyError, TypeError, AttributeError):
        return []


interfaces = []
for net in sorted(pathlib.Path("/sys/class/net").iterdir()):
    dev = net / "device"
    if not dev.exists():
        continue
    pci = dev.resolve().name
    pciid = read(dev / "vendor") + ":" + read(dev / "device")
    counters = {
        k: number(read(net / "statistics" / k))
        for k in (
            "rx_bytes",
            "tx_bytes",
            "rx_dropped",
            "tx_dropped",
            "rx_errors",
            "tx_errors",
        )
    }
    row = dict(
        Name=net.name,
        State=read(net / "operstate"),
        PCI=pci,
        PCIID=pciid,
        MAC=read(net / "address"),
        Counters=counters,
    )
    row["Card"] = read(dev / "serial") or pci.rsplit(".", 1)[0]
    master = net / "master"
    if (master / "bonding").exists():
        bond = master / "bonding"
        mode = read(bond / "mode").split()
        row["Bond"] = master.resolve().name
        row["BondMode"] = mode[0] if mode else "unknown"
        row["MemberState"] = read(net / "bonding_slave/state") or "unknown"
        if row["BondMode"] == "active-backup":
            active = read(bond / "active_slave")
            if active:
                row["MemberState"] = "active" if active == net.name else "backup"
            if read(net / "bonding_slave/mii_status") == "down":
                row["MemberState"] = "down"
        if mode and mode[0] == "802.3ad":
            group = read(net / "bonding_slave/ad_aggregator_id")
            active = read(bond / "ad_aggregator")
            if active and group and group != active:
                row["MemberState"] = "inactive"
            elif read(net / "bonding_slave/mii_status") != "up":
                row["MemberState"] = "down"
    for rd in (dev / "infiniband").glob("*"):
        for port in (rd / "ports").glob("*"):
            names = set(read(f) for f in (port / "gid_attrs/ndevs").glob("*"))
            # A disconnected RoCE port can have an empty GID table.
            names.discard("")
            if names and net.name not in names:
                continue
            if not names:
                dev_port = number(read(net / "dev_port"))
                if dev_port is None or str(dev_port + 1) != port.name:
                    continue
            hw = {
                k: number(read(port / "hw_counters" / k))
                for k in (
                    "np_ecn_marked_roce_packets",
                    "np_cnp_sent",
                    "rp_cnp_handled",
                    "roce_adp_retrans",
                    "local_ack_timeout_err",
                    "out_of_sequence",
                )
            }
            row["RDMA"] = dict(
                Device=rd.name,
                Port=port.name,
                PCI=pci,
                PCIID=pciid,
                LinkLayer=read(port / "link_layer"),
                State=read(port / "state"),
                Netdevs=[net.name],
                Counters=hw,
            )
            stats = command("ethtool", "-S", net.name)
            for key in (
                "rx_prio3_bytes",
                "tx_prio3_bytes",
                "rx_prio3_discards",
                "rx_prio3_pause",
                "tx_prio3_pause",
            ):
                counters[key] = None
            for line in stats.splitlines():
                key, _, value = line.strip().partition(":")
                if key.startswith(("rx_prio3_", "tx_prio3_")):
                    counters[key] = number(value.strip())
    if "RDMA" in row:
        row["QoS"] = qos(net)
    interfaces.append(row)
neighbors = []
status = "unavailable"
raw = command("lldpcli", "-f", "json0", "show", "neighbors")
if raw:
    for dev in json.loads(raw)["lldp"].get("interface", []):
        for port in dev.get("port", []):
            peer = dev["chassis"][0]
            neighbors.append(
                dict(
                    Local=dev["name"],
                    Remote=peer.get("name") or peer["id"]["value"],
                    Port=port["id"]["value"],
                )
            )
    status = "lldpcli"
else:
    raw = command("env", "LC_ALL=C", "networkctl", "lldp", "--no-pager", "--no-legend")
    if raw.strip():
        for line in raw.splitlines():
            f = line.split()
            if len(f) >= 5:
                neighbors.append(
                    dict(Local=f[0], Remote=f[2] if f[2] != "-" else f[1], Port=f[4])
                )
        status = "networkctl"
    elif "0 neighbors listed" in command(
        "env", "LC_ALL=C", "networkctl", "lldp", "--no-pager"
    ):
        status = "networkctl"
print(json.dumps(dict(Interfaces=interfaces, Networks=networks(interfaces), Neighbors=neighbors, LLDP=status, Hardware=hardware())))
