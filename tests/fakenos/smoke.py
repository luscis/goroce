"""Exercise the Go driver against a loopback-only FakeNOS SSH server."""

import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import tempfile
import sys
import signal
from fakenos import FakeNOS
from paramiko import RSAKey

with tempfile.TemporaryDirectory() as tmp:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    demo = sys.argv[1:] == ["--demo"]
    if demo:
        port = 26401
    key = RSAKey.generate(2048)
    private = str(Path(tmp) / "key")
    key.write_private_key_file(private)
    known = Path(tmp) / "known_hosts"
    known.write_text(f"[127.0.0.1]:{port} ssh-rsa {key.get_base64()}\n")
    direct = demo and Path("direct/auth").exists()
    password = (
        Path("direct/auth").read_text().strip() if direct else secrets.token_urlsafe(18)
    )
    if direct:
        known.write_text(known.read_text() + Path("direct/known").read_text())
    net = FakeNOS(
        inventory={
            "default": {
                "username": "pilot",
                "password": password,
                "server": {
                    "configuration": {"address": "127.0.0.1", "ssh_key_file": private}
                },
            },
            "hosts": {"leaf-a01": {"port": port, "platform": "cisco_nxos"}},
        }
    )
    try:
        net.start()
        env = dict(
            os.environ,
            GOROCE_FAKENOS_USER="pilot",
            GOROCE_FAKENOS_PASSWORD=password,
            GOROCE_FAKENOS_KNOWN_HOSTS=str(known),
        )
        data = subprocess.check_output(
            [
                "./goroce",
                "inspect",
                "-driver",
                "fakenos",
                "-target",
                f"127.0.0.1:{port}",
            ],
            env=env,
            timeout=20,
        )
        snap = json.loads(data)["snapshot"]
        assert len(snap["Interfaces"]) == 54 and len(snap["Neighbors"]) == 3
        assert snap["Interfaces"][0]["Name"] == "Eth1/1"
        assert snap["Neighbors"][0]["Port"] == "Eth1/1"
        print("FakeNOS NX-OS: 54 interfaces, 3 LLDP neighbors", flush=True)
        if demo:
            print(f"FakeNOS 127.0.0.1:{port}", flush=True)
            opts = ["-inventory", "examples/hca-512.yaml", "-db", "goroce-512.db"]
            if direct:
                opts = ["-discover", "-db", "direct.db"]
                env.update(
                    GOROCE_SSH_CONFIG=str(Path("direct/ssh_config").resolve()),
                    GOROCE_FAKENOS_LAB="1",
                    GOROCE_LAB_SSH="1",
                    GOROCE_STANDARD_FAKENOS=f"127.0.0.1:{port}",
                )
                if Path("direct/monitor").exists():
                    opts.extend(["-lab-dir", "direct"])
            with subprocess.Popen(["./goroce", "serve", *opts], env=env) as proc:
                signal.signal(signal.SIGTERM, lambda *_: proc.terminate())
                try:
                    proc.wait()
                finally:
                    proc.terminate()
    finally:
        net.stop()
