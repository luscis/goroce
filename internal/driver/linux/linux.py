# Read-only Linux inventory over SSH, using only the Python standard library.
import json
import pathlib
import re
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


def lossless_service(units):
    # An inactive checker may be between timer runs. Fall back only if absent.
    name = "roce-checker"
    if units.get(name + ".service", {}).get("LoadState") == "not-found":
        name = "goroce"
    service = units.get(name + ".service")
    if not service:
        return {}
    status = dict(service, Name=name + ".service")
    # systemd also reports Result=success before the first run.
    if number(service.get("ExecMainExitTimestampMonotonic", "")):
        status["LastResult"] = service.get("Result", "")
    timer = units.get(name + ".timer")
    if timer and timer.get("LoadState") != "not-found" and service.get("LoadState") != "not-found":
        status["Timer"] = timer
    return status


def systemd_units(names, properties):
    # A missing unit can cause a nonzero exit despite usable output.
    units = {}
    try:
        result = subprocess.run(
            ["systemctl", "show", "--property=" + properties] + names,
            timeout=2, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        for block in result.stdout.decode().split("\n\n"):
            fields = dict(line.split("=", 1) for line in block.splitlines() if "=" in line)
            if "Id" in fields:
                units[fields.pop("Id")] = fields
    except (OSError, subprocess.SubprocessError, UnicodeError):
        pass
    return units


def network_services():
    # systemd 219 stops listing units at the first socket or timer when
    # ExecMainExitTimestampMonotonic is requested. Only services have it.
    common = "Id,LoadState,ActiveState,SubState,UnitFileState"
    units = systemd_units(
        ["NetworkManager.service", "network.service", "lldpd.service", "lldpad.service",
         "roce-checker.service", "goroce.service"],
        common + ",Result,ExecMainExitTimestampMonotonic")
    units.update(systemd_units(["lldpad.socket", "roce-checker.timer", "goroce.timer"], common))
    network = units.get("network.service", {})
    if network.get("UnitFileState") == "generated":
        # The SysV generator creates a unit even for a disabled init script.
        try:
            boot = subprocess.run(["systemctl", "is-enabled", "network.service"], timeout=2,
                                  stdout=subprocess.PIPE, stderr=subprocess.DEVNULL).stdout.decode().strip()
            if boot in ("enabled", "disabled"):
                network["BootState"] = boot
        except (OSError, subprocess.SubprocessError, UnicodeError):
            pass
    lossless = lossless_service(units)
    for unit in list(units.values()) + [lossless]:
        unit.pop("Result", None)
        unit.pop("ExecMainExitTimestampMonotonic", None)
    return dict(NetworkManager=units.get("NetworkManager.service", {}),
                Network=network, Ifcfg=ifcfg_inventory() if network.get("LoadState") == "loaded" else [],
                Lossless=lossless,
                LLDPD=units.get("lldpd.service", {}),
                LLDPADActive=any(units.get(unit, {}).get("ActiveState") == "active"
                                 for unit in ("lldpad.service", "lldpad.socket")),
                NMCLI=bool(command("nmcli", "-t", "-f", "STATE", "general", "status").strip()))


def roce_classification(net, ib, text):
    details = {"ECNPriority": 3}
    cnp = number(read(net / "ecn/roce_np/cnp_dscp"))
    if cnp is not None and cnp <= 63:
        details["CNPDSCP"] = cnp
    if re.fullmatch(r"mlx5_[0-9]+", ib):
        tos = number(command("cma_roce_tos", "-d", ib).strip())
        if tos is not None and tos <= 255:
            details["CMAToS"] = tos
    trust = re.search(r"Priority trust[^\n:]*:\s*(dscp|pcp)\b", text, re.I)
    if trust:
        details["Trust"] = trust.group(1).lower()
    if details.get("Trust") == "dscp":
        mapping = dscp_priorities(text)
        if mapping:
            details["DSCPToPriority"] = mapping
    return details


def qos(net, ib):
    config = {}
    missing = []
    for role in ("np", "rp"):
        try:
            flag = (net / "ecn" / ("roce_" + role) / "enable" / "3").read_text().strip()
        except FileNotFoundError:
            missing.append(role.upper())
            continue
        except OSError:
            continue
        if flag in ("1", "0"):
            config[role.upper()] = flag == "1"
    pfc = command("dcb", "pfc", "show", "dev", net.name, "prio-pfc")
    for field in pfc.split():
        if field in ("3:on", "3:off"):
            config["PFC"] = field == "3:on"
    text = command("mlnx_qos", "-i", net.name)
    if "PFC" not in config:
        enabled = re.search(r"^\s*enabled\s+((?:[01][ \t]+){7}[01])\s*$", text, re.M)
        if enabled:
            config["PFC"] = enabled.group(1).split()[3] == "1"
    details = roce_classification(net, ib, text)
    if missing:
        details["MissingECN"] = missing
    return config or None, details


def connected_routes():
    try:
        rows = json.loads(command("ip", "-j", "-4", "route", "show"))
    except ValueError:
        return {}
    routes = {}
    if not isinstance(rows, list):
        return routes
    for row in rows:
        if not isinstance(row, dict) or row.get("protocol") != "kernel":
            continue
        if row.get("scope") != "link" or row.get("gateway") or row.get("dst") == "default":
            continue
        dev, dst, src = (row.get(k) for k in ("dev", "dst", "prefsrc"))
        if not all(isinstance(v, str) and v for v in (dev, dst, src)):
            continue
        route = {"Destination": dst, "Source": src}
        entries = routes.setdefault(dev, [])
        if route not in entries:
            entries.append(route)
    return routes


def networks(interfaces):
    # Keep logical devices out of the physical HCA and cable counts.
    try:
        metadata_only = interfaces is None
        rows = json.loads(command("ip", "-j", "-d", "link" if metadata_only else "address", "show"))
        parents = {i.get("Bond") or i["Name"] for i in interfaces or []}
        names = {r["ifindex"]: r["ifname"] for r in rows}
        result = []
        routes = None
        for row in rows:
            name = row["ifname"]
            vid = 0
            info = row.get("linkinfo", {})
            if info.get("info_kind") == "vlan":
                name = row.get("link") or names.get(row.get("link_index"))
                vid = info.get("info_data", {}).get("id")
                if not isinstance(vid, int) or not 1 <= vid <= 4094:
                    continue
            if metadata_only and not vid:
                continue
            if not metadata_only and name not in parents:
                continue
            metadata = {}
            if vid:
                device = row["ifname"]
                metadata["VLANDevice"] = device
                if routes is None:
                    routes = connected_routes()
                metadata["ConnectedRoutes"] = routes.get(device, [])
                alias = row.get("ifalias") or read(pathlib.Path("/sys/class/net") / device / "ifalias")
                if alias:
                    metadata["Alias"] = alias
            addresses = [
                "{}/{}".format(a["local"], a["prefixlen"])
                for a in row.get("addr_info", [])
                if a.get("family") in ("inet", "inet6") and "local" in a
            ]
            result.append(dict(Interface=name, VLAN=vid, MTU=row.get("mtu", 0),
                               Up="UP" in row["flags"] if "flags" in row else None,
                               Addresses=addresses, **metadata))
        return result
    except (ValueError, KeyError, TypeError, AttributeError):
        return []


if globals().get("network_metadata"):
    extra = {}
    if "Networks" in network_metadata:
        extra["Networks"] = networks(None)
    if "NetworkServices" in network_metadata:
        extra["NetworkServices"] = network_services()
        # Older Join collectors lack physical MTUs and bond delay counters.
        # Only return values for parsed profiles; never invent live devices.
        extra["Interfaces"], extra["Bonds"] = [], []
        for entry in extra["NetworkServices"]["Ifcfg"]:
            name = entry["Bond"]["Name"]
            base = pathlib.Path("/sys/class/net") / name / "bonding"
            if base.is_dir():
                extra["Bonds"].append(dict(Name=name, UpDelay=number(read(base / "updelay")) or 0,
                                          DownDelay=number(read(base / "downdelay")) or 0))
            for dev in entry["Bond"]["Members"]:
                mtu = number(read(pathlib.Path("/sys/class/net") / dev / "mtu"))
                if mtu:
                    extra["Interfaces"].append(dict(Name=dev, MTU=mtu))
    print(json.dumps(extra))
    raise SystemExit(0)

interfaces_only = globals().get("interfaces_only", False)
interfaces = []
bonds = {}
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
            "rx_packets",
            "tx_packets",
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
        Description=read(net / "ifalias"),
        Counters=counters,
    )
    row["Card"] = read(dev / "serial") or pci.rsplit(".", 1)[0]
    if not interfaces_only:
        row["MTU"] = number(read(net / "mtu")) or 0
    if (dev / "physfn").exists():
        row["VirtualFunction"] = True
    master = net / "master"
    if (master / "bonding").exists():
        bond = master / "bonding"
        mode = read(bond / "mode").split()
        row["Bond"] = master.resolve().name
        row["BondMode"] = mode[0] if mode else "unknown"
        row["MemberState"] = read(net / "bonding_slave/state") or "unknown"
        cfg = bonds.setdefault(row["Bond"], dict(Name=row["Bond"], Mode=row["BondMode"],
                                MIIMon=number(read(bond / "miimon")) or 0, Members=[]))
        cfg["Members"].append(net.name)
        if not interfaces_only:
            cfg["UpDelay"] = number(read(bond / "updelay")) or 0
            cfg["DownDelay"] = number(read(bond / "downdelay")) or 0
        if row["BondMode"] == "802.3ad":
            cfg["Hash"] = read(bond / "xmit_hash_policy").split(" ")[0]
            cfg["Rate"] = read(bond / "lacp_rate").split(" ")[0]
        elif row["BondMode"] == "active-backup":
            cfg["Primary"] = read(bond / "primary")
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
            # A VLAN-only GID can name an upper device instead of the physical NIC.
            parent = row.get("Bond", net.name)
            if names and not names.intersection((net.name, parent)):
                if not any((pathlib.Path("/sys/class/net") / n / ("lower_" + parent)).exists()
                           for n in names):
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
            # IB port data counters are in four-byte units. A bonded RDMA
            # port can only be assigned to one active-backup member.
            if not row.get("VirtualFunction") and (
                not row.get("Bond") or
                (row.get("BondMode") == "active-backup" and row.get("MemberState") == "active")
            ):
                for direction, key in (("rx", "port_rcv_data"), ("tx", "port_xmit_data")):
                    words = number(read(port / "counters" / key))
                    if words is not None and words < (1 << 62):
                        hw[direction + "_rdma_bytes"] = words * 4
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
                if key.startswith(("rx_prio3_", "tx_prio3_")) or key in (
                    "rx_bytes_phy", "tx_bytes_phy", "rx_packets_phy", "tx_packets_phy"
                ):
                    counters[key] = number(value.strip())
    # RoCE can bypass Linux netdev accounting. Use the port totals, never
    # add them to netdev or per-priority counters for the same traffic.
    for key in ("rx_bytes", "tx_bytes", "rx_packets", "tx_packets"):
        physical = counters.get(key + "_phy")
        if physical is not None:
            counters[key] = physical
    if "RDMA" in row and not row.get("VirtualFunction") and not interfaces_only:
        row["QoS"], row["RoCEQoS"] = qos(net, row["RDMA"]["Device"])
    interfaces.append(row)


def lldp_neighbors():
    # Non-interactive SSH sessions may omit /usr/sbin from PATH.
    raw = command("/usr/sbin/lldpcli", "-f", "json0", "show", "neighbors")
    if not raw:
        return [], "unavailable"

    # json0 wraps elements (including id and name) in arrays, even for one
    # neighbor. Attributes such as the local interface name are scalars.
    def items(value):
        if isinstance(value, dict):
            return [value]
        return value if isinstance(value, list) else []

    def value(field):
        if isinstance(field, str):
            return field.strip()
        for obj in items(field):
            if isinstance(obj, dict) and isinstance(obj.get("value"), str):
                return obj["value"].strip()
        return ""

    try:
        roots = items(json.loads(raw).get("lldp"))
    except (ValueError, AttributeError):
        return [], "unavailable"
    if not roots or not all(isinstance(root, dict) for root in roots):
        return [], "unavailable"
    neighbors = []
    for root in roots:
        for dev in items(root.get("interface")):
            if not isinstance(dev, dict):
                continue
            local = value(dev.get("name"))
            peers = items(dev.get("chassis"))
            if not local or not peers or not isinstance(peers[0], dict):
                continue
            peer = peers[0]
            remote = value(peer.get("name")) or value(peer.get("id"))
            for port in items(dev.get("port")):
                name = value(port.get("id")) if isinstance(port, dict) else ""
                if remote and name:
                    neighbors.append(dict(Local=local, Remote=remote, Port=name))
    return neighbors, "lldpcli"


neighbors, status = lldp_neighbors()
snapshot = dict(Interfaces=interfaces, Neighbors=neighbors, LLDP=status)
if not interfaces_only:
    snapshot.update(Bonds=list(bonds.values()), Networks=networks(interfaces), Hardware=hardware(),
                    NetworkServices=network_services())
if not globals().get("batch_mode"):
    print(json.dumps(snapshot))
