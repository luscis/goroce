"""Isolated lab endpoint. No received command is executed on the host."""

import hmac, json, re, runpy, socket, sys, threading, time
from pathlib import Path
from http.server import HTTPServer, BaseHTTPRequestHandler
import paramiko

# Keep a separate module namespace (including locks, counters and API handlers)
# per device while sharing Python and its dependencies within a role.
if __name__ == "__main__" and sys.argv[1:] == ["--group"]:
    Path("/tmp/ready").unlink(missing_ok=True)
    directories = sorted(Path("/nodes").glob("*/node.json"))
    if not directories:
        raise SystemExit("No node configurations in /nodes")
    for config in directories:
        runpy.run_path(__file__, init_globals={"node_dir": config.parent})
    Path("/tmp/ready").touch()
    print(f"Ready: {len(directories)} devices")
    threading.Event().wait()

# Both a standalone directory and grouped containers use loopback only.
local = len(sys.argv) > 1
root = globals().get("node_dir") or (Path(sys.argv[1]) if local else Path("/node"))
cfg = json.loads((root / "node.json").read_text())
address = "127.0.0.1" if local else "0.0.0.0"
ssh_port = cfg["ssh_port"] if local else 2222
http_port = cfg["http_port"] if local else 8080
name, links = cfg["name"], cfg["neighbors"]
link_gbps = 100
state = root / "state.json"
settings = json.loads(state.read_text()) if state.exists() else {}
start = time.monotonic()
counters = {
    p: dict(
        rx_bytes=0,
        tx_bytes=0,
        rx_packets=0,
        queue_drops=0,
        pfc_frames=0,
        ecn_marks=0,
        retrans=0,
    )
    for p in links
}
lock = threading.Lock()

# Explicit synthetic TX streams for the 32-host fixture. Rates are packets/s
# before and during congestion. The sum drives the port counter itself.
streams = {
    "node-001 → leaf-a0 → spine-a0:3 → leaf-a1 → node-009": (260000, 3600000),
    "node-002 → leaf-a0 → spine-a0:5 → leaf-a2 → node-017": (220000, 2100000),
    "node-003 → leaf-a0 → spine-a0:7 → leaf-a3 → node-025": (180000, 1700000),
    "node-005 → leaf-a0 → spine-a0:4 → leaf-a1 → node-012": (150000, 1300000),
    "node-006 → leaf-a0 → spine-a0:6 → leaf-a2 → node-022": (110000, 900000),
    "node-007 → leaf-a0 → spine-a0:8 → leaf-a3 → node-031": (80000, 400000),
}
path_tx = dict.fromkeys(streams, 0)
hot_port = "Eth1/33"
access_ports = [f"Eth1/{n}" for n in range(1, 10)]
source_ports = {links[p][0]: p for p in access_ports if p in links}
model_leaf = (
    name == "leaf-a0"
    and set(links) == set(access_ports) | {f"Eth1/{n}" for n in range(33, 41)}
    and links[hot_port][0] == "spine-a0"
    and all(path.split(" → ", 1)[0] in source_ports for path in streams)
)


def leaf_traffic(dt, packets, busy):
    # Local unicast model for the 32-host lab. Eight uplinks supply eight
    # background streams to hosts. Access RX supplies seven other uplinks
    # and one local stream, plus the six flows heading to the alert port.
    rx = dict.fromkeys(links, packets)
    tx = dict.fromkeys(links, packets)
    tx[hot_port] = 0
    rx["Eth1/8"] = packets // 2
    rx["Eth1/9"] = packets - rx["Eth1/8"]
    for path, rates in streams.items():
        count = int(dt * rates[int(busy)])
        rx[source_ports[path.split(" → ", 1)[0]]] += count
        tx[hot_port] += count
        path_tx[path] += count * 960
    return rx, tx


def current_qos(conf):
    default = (dict(NP=True, RP=True) if cfg["server"] else
               dict(Marking=True, MinKiB=64, MaxKiB=256, Probability=10))
    return conf.get("qos", dict(default, PFC=False))


def valid_qos(q):
    if not isinstance(q, dict) or type(q.get("PFC")) is not bool:
        return False
    if cfg["server"]:
        return set(q) == {"NP", "RP", "PFC"} and all(type(v) is bool for v in q.values())
    if q.get("Marking") is False:
        return set(q) == {"Marking", "PFC"}
    return (q.get("Marking") is True
            and set(q) <= {"Marking", "PFC", "MinKiB", "MaxKiB", "Probability"}
            and all(type(q.get(k, 0)) is int for k in ("MinKiB", "MaxKiB", "Probability"))
            and 0 <= q.get("MinKiB", 0) < q.get("MaxKiB", 0) <= 2**30
            and 1 <= q.get("Probability", 0) <= 100)


def current_port(port):
    default = dict(LLDP="on", LACP="off", Group=0, Mode="access", VLANs="1")
    initial = cfg.get("switch_ports", {}).get(port, default)
    return settings.get(port, {}).get("switch", initial)


def valid_ports(ports):
    groups = {}
    for port, v in ports.items():
        if not isinstance(v, dict) or set(v) != {"LLDP", "LACP", "Mode", "Group", "VLANs"}:
            return False
        if v["LLDP"] not in ("on", "off") or v["Mode"] not in ("access", "trunk"):
            return False
        g = v["Group"]
        if type(g) is not int or not 0 <= g <= 4096:
            return False
        if g:
            if v["LACP"] not in ("active", "passive"):
                return False
            groups.setdefault(g, []).append((links[port][0], v["LACP"], v["Mode"], v["VLANs"]))
        elif v["LACP"] != "off":
            return False
        tags = v["VLANs"]
        if not isinstance(tags, str) or len(tags) > 512:
            return False
        if v["Mode"] == "access" and not tags.isdecimal():
            return False
        last = 0
        for item in tags.split(","):
            pair = item.split("-")
            if len(pair) > 2 or not all(t.isdecimal() for t in pair):
                return False
            if not last < int(pair[0]) <= int(pair[-1]) <= 4094:
                return False
            last = int(pair[-1])
    return all(len(group) >= 2 and len(set(group)) == 1 for group in groups.values())


def initial_bonds():
    result = {}
    for port, nic in cfg.get("nics", {}).items():
        if "Bond" not in nic:
            continue
        key = nic["Bond"]
        initial = dict(
            Bond=dict(Name=key, Mode=nic["BondMode"], Members=[], Hash="layer3+4",
                      Rate="fast", Primary="", MIIMon=100, Remove=False),
            Links=[n for n in cfg.get("networks", []) if n["Interface"] == key]
                  or [dict(Interface=key, VLAN=120, MTU=9000, Up=True, Addresses=None)],
        )
        result.setdefault(key, initial)["Bond"]["Members"].append(port)
    return result


def change_bond(obj):
    if not cfg["server"] or obj.keys() - {"port", "expected_bond", "bond", "disconnect"}:
        return False
    state = obj["bond"]
    bond = state["Bond"]
    key = bond["Name"]
    if not re.fullmatch(r"[A-Za-z][A-Za-z0-9_-]{0,14}", key) or key in links:
        return False
    bonds = settings.get("_bonds", initial_bonds()).copy()
    empty = dict(Bond=dict(Name=key, Mode="", Members=None, Hash="", Rate="",
                           Primary="", MIIMon=0, Remove=True), Links=None)
    current = bonds.get(key, empty)
    if current != obj.get("expected_bond"):
        return False
    if bond["Remove"]:
        if state != empty:
            return False
        bonds.pop(key, None)
    else:
        members = bond["Members"]
        if (len(set(members)) != 2 or len(members) != 2 or
                not set(members) <= links.keys() or not 1 <= bond["MIIMon"] <= 60000):
            return False
        slots = {}
        for port, nic in cfg.get("nics", {}).items():
            pci = nic.get("PCI", "")
            if re.fullmatch(r"[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]", pci, re.I):
                slots.setdefault(pci.rsplit(".", 1)[0].lower(), set()).add(port)
        if set(members) not in slots.values():
            return False
        if bond["Mode"] == "active-backup":
            if bond["Primary"] not in members:
                return False
        elif bond["Mode"] != "802.3ad" or bond["Rate"] not in ("slow", "fast"):
            return False
        if any(set(members).intersection(b["Bond"]["Members"])
               for n, b in bonds.items() if n != key):
            return False
        for net in state["Links"] or []:
            if net["Interface"] != key or not 0 <= net["VLAN"] <= 4094:
                return False
        bonds[key] = state
    settings["_bonds"] = bonds
    return True


def sample():
    global start
    with lock:
        now = time.monotonic()
        dt = now - start
        start = now
        rows = []
        packets = int(dt * 1000000)
        wall_time = time.time()

        def congested(conf):
            return conf.get("fault") == "congestion" and wall_time < conf.get("until", float("inf"))

        if any(settings.get(port, {}).get("fault") == "offline" for port in links):
            raise ConnectionError()
        if model_leaf:
            inputs, outputs = leaf_traffic(dt, packets, congested(settings.get(hot_port, {})))
        for port, (peer, remote) in links.items():
            conf = settings.get(port, {})
            fault = conf.get("fault", "normal")
            q = conf.get("queue", 3)
            busy = congested(conf)
            c = counters[port]
            received = inputs[port] if model_leaf else packets
            tx = (outputs[port] if model_leaf else packets) * 960
            extra = {}
            if model_leaf and port == hot_port:
                extra["PathTX"] = path_tx.copy()
            for field, delta in dict(
                rx_bytes=received * (960 if model_leaf else 1024),
                tx_bytes=tx,
                rx_packets=received,
                ecn_marks=received // 4 if busy else 0,
                retrans=received // 10000 if q != 3 else 0,
            ).items():
                c[field] += delta
            rows.append(
                dict(
                    port=port,
                    peer="unexpected" if fault == "miscable" else peer,
                    remote=remote,
                    queue=q,
                    LinkGbps=link_gbps,
                    QoS=current_qos(conf),
                    Switch=None if cfg["server"] else current_port(port),
                    depth=96 if busy else 0,
                    p99_us=85 if busy or q != 3 else 12,
                    counters=c.copy(),
                    **extra,
                )
            )
        return rows


class API(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        if not hmac.compare_digest(
            self.headers.get("Authorization", ""), "Bearer " + cfg["secret"]
        ):
            return self.send_error(403)
        try:
            response = dict(name=name, ports=sample(), simulated=True)
            if cfg["server"]:
                with lock:
                    response["Bonds"] = settings.get("_bonds", initial_bonds())
            data = json.dumps(response).encode()
        except ConnectionError:
            return self.send_error(503)
        self.send_response(200)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_POST(self):
        if not hmac.compare_digest(
            self.headers.get("Authorization", ""), "Bearer " + cfg["secret"]
        ):
            return self.send_error(403)
        obj = json.loads(
            self.rfile.read(min(int(self.headers["Content-Length"]), 128 * 1024))
        )
        p = obj["port"]
        if p not in links:
            return self.send_error(400)
        with lock:
            if "bond" in obj:
                try:
                    if not change_bond(obj):
                        return self.send_error(409)
                except (ValueError, TypeError, KeyError):
                    return self.send_error(400)
            if "ports" in obj:
                after = obj["ports"]
                if (cfg["server"] or not isinstance(after, dict) or p not in after
                        or not after.keys() <= links.keys()
                        or obj.keys() - {"port", "ports", "expected_ports", "disconnect"}):
                    return self.send_error(400)
                if obj.get("expected_ports") != {k: current_port(k) for k in after}:
                    return self.send_error(409)
                if not valid_ports({k: current_port(k) for k in links} | after):
                    return self.send_error(409)
                for k, value in after.items():
                    settings.setdefault(k, {})["switch"] = value
            conf = settings.setdefault(p, {})
            if "qos" in obj:
                if "queue" in obj or "fault" in obj or not valid_qos(obj["qos"]):
                    return self.send_error(400)
                if (conf.get("queue", 3) != obj.get("expected")
                        or current_qos(conf) != obj.get("expected_qos")):
                    return self.send_error(409)
                conf["qos"] = obj["qos"]
            if "queue" in obj:
                if obj.get("expected") != conf.get("queue", 3) or obj["queue"] not in (
                    0,
                    3,
                ):
                    return self.send_error(409)
                conf["queue"] = obj["queue"]
            if "fault" in obj:
                f = obj["fault"]
                if f in ("queue_drops", "pfc_frames"):
                    counters[p][f] += 1
                else:
                    conf["fault"] = f
                    conf.pop("until", None)
                    if f == "congestion" and obj.get("duration"):
                        conf["until"] = time.time() + obj["duration"]
            tmp = state.with_suffix(".tmp")
            tmp.write_text(json.dumps(settings))
            tmp.replace(state)
        if obj.get("disconnect"):
            return
        self.do_GET()


def inventory():
    ports = []
    neighbors = []
    with lock:
        states = settings.get("_bonds", initial_bonds())
    networks = [n for state in states.values() for n in state["Links"] or []]
    bonds = [state["Bond"] for state in states.values()]
    members = {p: b for b in bonds for p in b["Members"]}
    networks.extend(n for n in cfg.get("networks", [])
                    if n["Interface"] in links and n["Interface"] not in members)
    for i, row in enumerate(sample()):
        dev = row["port"]
        nic = cfg.get("nics", {}).get(dev, {})
        pci = nic.get("PCI", f"0000:{65+64*i:02x}:00.0")
        bond = members.get(dev, {})
        status = "active" if bond else ""
        if bond.get("Mode") == "active-backup" and dev != bond["Primary"]:
            status = "backup"
        chip = "0x15b3:0x1013" if int(name[-3:]) % 2 else "0x15b3:0x1017"
        rd = dict(
            Device=f"mlx5_{i}",
            Port="1",
            PCI=pci,
            PCIID=chip,
            State="4: ACTIVE",
            LinkLayer="Ethernet",
            Netdevs=[dev],
        )
        ports.append(
            dict(
                Name=dev,
                State="up",
                Card=pci.rsplit(".", 1)[0],
                Bond=bond.get("Name", ""),
                BondMode=bond.get("Mode", ""),
                MemberState=status,
                PCI=pci,
                PCIID=chip,
                RDMA=rd,
                QoS=row["QoS"],
                Counters=row["counters"],
            )
        )
        neighbors.append(dict(Local=dev, Remote=row["peer"], Port=row["remote"]))
    return json.dumps(dict(Interfaces=ports, Neighbors=neighbors, LLDP="simulated",
                           Networks=networks, Bonds=bonds, BondLab=True))


class SSH(paramiko.ServerInterface):
    def get_allowed_auths(self, user):
        return "publickey"

    def check_auth_publickey(self, user, k):
        if user == "pilot" and k.get_name() + " " + k.get_base64() == cfg["client"]:
            return paramiko.AUTH_SUCCESSFUL
        return paramiko.AUTH_FAILED

    def check_channel_request(self, kind, id):
        return (
            paramiko.OPEN_SUCCEEDED
            if kind == "session"
            else paramiko.OPEN_FAILED_ADMINISTRATIVELY_PROHIBITED
        )

    def check_channel_exec_request(self, channel, command):
        if not command.startswith(b"python3 -c "):
            return False
        self.ready.set()
        return True


def serve(sock):
    ssh = SSH()
    ssh.ready = threading.Event()
    with paramiko.Transport(sock) as tr:
        tr.add_server_key(key)
        tr.start_server(server=ssh)
        ch = tr.accept(8)
        if ch and ssh.ready.wait(8):
            ch.sendall(inventory().encode())
            ch.send_exit_status(0)
            ch.close()
            # OpenSSH may have sent stdin EOF before reading the snapshot.
            # Let it acknowledge channel close and disconnect before TCP teardown.
            tr.join(timeout=8)


threading.Thread(
    target=HTTPServer((address, http_port), API).serve_forever, daemon=True
).start()


def accept_connections(listener):
    while True:
        threading.Thread(target=serve, args=(listener.accept()[0],), daemon=True).start()


if cfg["server"]:
    key = paramiko.PKey.from_path(root / "key")
    listener = socket.create_server((address, ssh_port))
    threading.Thread(target=accept_connections, args=(listener,), daemon=True).start()
else:
    from fakenos import FakeNOS

    net = FakeNOS(
        inventory={
            "default": dict(
                username="pilot",
                password=cfg["secret"],
                server={
                    "configuration": dict(address=address, ssh_key_file=str(root / "key"))
                },
            ),
            "hosts": {name: dict(port=ssh_port, platform="cisco_nxos")},
        }
    )
    net.start()
    cmds = net.hosts[name].nos.commands
    status = ["Port       Status       Vlan Duplex Speed"]
    for n in range(1, cfg.get("port_count", 64) + 1):
        p = f"Eth1/{n}"
        status.append(
            f'{p:<11}{"connected" if p in links else "notconnect":<13}1 full {link_gbps}G'
        )
    cmds["show interface status"]["output"] = "\n".join(status)
    def lldp(*args, **kwargs):
        with lock:
            rows = [f"{peer} {p} 120 {r}" for p, (peer, r) in links.items()
                    if current_port(p)["LLDP"] == "on"]
        return ("Device ID Local Port TTL Port ID\n" + "\n".join(rows)
                + f"\nTotal entries displayed: {len(rows)}")

    cmds["show lldp neighbors"]["output"] = lldp
    cmds["show interface counters"] = {
        **cmds["show interface status"],
        "output": lambda *a, **kw: json.dumps(
            {x["port"]: x["counters"] for x in sample()}
        ),
    }

    def telemetry(*args, **kwargs):
        try:
            return json.dumps(dict(name=name, ports=sample(), simulated=True))
        except ConnectionError:
            return "{}"

    cmds["show goroce telemetry"] = {
        **cmds["show interface status"],
        "output": telemetry,
    }

if __name__ == "__main__":
    threading.Event().wait()
