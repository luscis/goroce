"""Generate only management addresses. No topology, snapshots or controller API input."""

import json
import os
import re
from pathlib import Path

lab = os.environ.get("LAB_HOST", "root@goroce-lab")
user, _, host = lab.rpartition("@")
if not re.fullmatch(r"[a-zA-Z0-9_.-]+", user) or not re.fullmatch(r"[a-zA-Z0-9_.:-]+", host):
    raise SystemExit("Set LAB_HOST to user@hostname or user@address")

os.umask(0o077)
switches = [
    dict(
        Name=f"{role}-{plane}{i}",
        Driver="fakenos",
        Target=f"127.0.0.1:{27001+8*j+4*k+i}",
    )
    for j, plane in enumerate("ab")
    for k, role in enumerate(("leaf", "spine"))
    for i in range(4)
]
servers = [
    dict(Name=f"node-{i:03}", Driver="linux-inventory", Target=f"sim-node-{i:03}")
    for i in range(1, 33)
]
for kind, rows in [("servers", servers), ("switches", switches)]:
    Path(kind + ".json").write_text(json.dumps(rows, indent=2))
Path("endpoints.json").write_text(
    json.dumps({a["Name"]: 28001 + i for i, a in enumerate(switches + servers)})
)
Path("ssh_config").write_text(
    "".join(
        f"Host {d['Target']}\n  HostName 127.0.0.1\n  Port {27017+i}\n  User pilot\n"
        for i, d in enumerate(servers)
    )
    + f'Host sim-*\n  IdentityFile "{Path.cwd()}/client"\n  IdentitiesOnly yes\n  UserKnownHostsFile "{Path.cwd()}/known"\nHost *\n  Include ~/.ssh/config\n'
)
Path("forward.conf").write_text(
    f"Host goroce-sim-167-*\n  HostName {host}\n  User {user}\n  BatchMode yes\n  StrictHostKeyChecking yes\n  ExitOnForwardFailure yes\n  ServerAliveInterval 30\n"
    + "".join(
        f"Host goroce-sim-167-{kind}\n"
        + "".join(
            f"  LocalForward 127.0.0.1:{port} 127.0.0.1:{port}\n" for port in ports
        )
        for kind, ports in [
            ("servers", range(27017, 27049)),
            ("switches", range(27001, 27017)),
            ("metrics", range(28001, 28049)),
        ]
    )
)
