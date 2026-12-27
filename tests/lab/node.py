"""Isolated lab endpoint. No received command is executed on the host."""

import hmac, json, socket, threading, time
from pathlib import Path
from http.server import HTTPServer, BaseHTTPRequestHandler
import paramiko

cfg = json.loads(Path("/node/node.json").read_text())
name, links = cfg["name"], cfg["neighbors"]
key = paramiko.RSAKey.from_private_key_file("/node/key")
state = Path("/node/state.json")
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


def sample():
    global start
    with lock:
        now = time.monotonic()
        dt = now - start
        start = now
        rows = []
        for i, (port, (peer, remote)) in enumerate(links.items()):
            conf = settings.get(port, {})
            fault = conf.get("fault", "normal")
            if fault == "offline":
                raise ConnectionError()
            q = conf.get("queue", 3)
            busy = fault == "congestion"
            c = counters[port]
            packets = int(dt * 1000000)
            for field, delta in dict(
                rx_bytes=packets * 1024,
                tx_bytes=packets * 960,
                rx_packets=packets,
                ecn_marks=packets // 4 if busy else 0,
                retrans=packets // 10000 if q != 3 else 0,
            ).items():
                c[field] += delta
            rows.append(
                dict(
                    port=port,
                    peer="unexpected" if fault == "miscable" else peer,
                    remote=remote,
                    queue=q,
                    QoS=current_qos(conf),
                    depth=96 if busy else 0,
                    p99_us=85 if busy or q != 3 else 12,
                    counters=c.copy(),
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
            data = json.dumps(dict(name=name, ports=sample(), simulated=True)).encode()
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
            self.rfile.read(min(int(self.headers["Content-Length"]), 4096))
        )
        p = obj["port"]
        if p not in links:
            return self.send_error(400)
        with lock:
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
            tmp = state.with_suffix(".tmp")
            tmp.write_text(json.dumps(settings))
            tmp.replace(state)
        if obj.get("disconnect"):
            return
        self.do_GET()


def inventory():
    ports = []
    neighbors = []
    for i, row in enumerate(sample()):
        dev = row["port"]
        pci = f"0000:{65+64*i:02x}:00.0"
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
                PCI=pci,
                PCIID=chip,
                RDMA=rd,
                QoS=row["QoS"],
                Counters=row["counters"],
            )
        )
        neighbors.append(dict(Local=dev, Remote=row["peer"], Port=row["remote"]))
    return json.dumps(dict(Interfaces=ports, Neighbors=neighbors, LLDP="simulated"))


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
            ch.shutdown_write()
            ch.recv(1)
            ch.close()


threading.Thread(
    target=HTTPServer(("0.0.0.0", 8080), API).serve_forever, daemon=True
).start()
if cfg["server"]:
    with socket.create_server(("0.0.0.0", 2222)) as listener:
        while True:
            threading.Thread(
                target=serve, args=(listener.accept()[0],), daemon=True
            ).start()
else:
    from fakenos import FakeNOS

    net = FakeNOS(
        inventory={
            "default": dict(
                username="pilot",
                password=cfg["secret"],
                server={
                    "configuration": dict(address="0.0.0.0", ssh_key_file="/node/key")
                },
            ),
            "hosts": {name: dict(port=2222, platform="cisco_nxos")},
        }
    )
    net.start()
    cmds = net.hosts[name].nos.commands
    status = ["Port       Status       Vlan Duplex Speed"]
    for n in range(1, 65):
        p = f"Eth1/{n}"
        status.append(
            f'{p:<11}{"connected" if p in links else "notconnect":<13}1 full 100G'
        )
    cmds["show interface status"]["output"] = "\n".join(status)
    cmds["show lldp neighbors"]["output"] = (
        "Device ID Local Port TTL Port ID\n"
        + "\n".join(f"{peer} {p} 120 {r}" for p, (peer, r) in links.items())
        + f"\nTotal entries displayed: {len(links)}"
    )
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
    threading.Event().wait()
