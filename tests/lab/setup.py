"""Generate a two-plane lab with a dual-port LACP example. Run on the Docker host from a private directory."""

from pathlib import Path
import json, secrets, subprocess, os

os.umask(0o077)


def write(path, obj):
    Path(path).write_text(json.dumps(obj, indent=2))


def key(path, kind):
    if not Path(path).exists():
        subprocess.run(
            ["ssh-keygen", "-q", "-t", kind, "-N", "", "-f", path], check=True
        )
    return " ".join(Path(path + ".pub").read_text().split()[:2])


client = key("client", "ed25519")
for role in ("auth", "operator", "reviewer"):
    if not Path(role).exists():
        Path(role).write_text(secrets.token_hex(24))
secret = Path("auth").read_text()
switches = []
hosts = []
links = []
ports = {}
nics = {}
switch_ports = {}
devices = []
services = {}
known = []
aliases = []
for plane in "ab":
    for role in ("leaf", "spine"):
        for i in range(4):
            name = f"{role}-{plane}{i}"
            switches.append(
                dict(
                    name=name,
                    plane=plane.upper(),
                    role=role,
                    ports=64,
                    naming="nexus-nxos",
                )
            )
            ports[name] = {}


def cable(a, p, b, q):
    if p in ports[a] or q in ports[b]:
        raise ValueError(f"duplicate link: {a}/{p} to {b}/{q}")
    ports[a][p] = [b, q]
    ports[b][q] = [a, p]


for i in range(32):
    name = f"node-{i+1:03}"
    ports[name] = {}
    rows = []
    nics[name] = {}
    for r, plane in enumerate("ab"):
        leaf = f"leaf-{plane}{i//8}"
        bus = (65, 129)[r]
        # Both functions of the first HCA terminate on the same Leaf.
        lacp = name == "node-004" and r == 0
        for fn in range(2 if lacp else 1):
            dev = f"enp{bus}s0f{fn}"
            port = 9 if fn else i % 8 + 1
            row = dict(card=f"hca-{r}", rail=str(r), netdev=dev, port=fn + 1,
                       leaf=leaf, leafport=port)
            nic = dict(PCI=f"0000:{bus:02x}:00.{fn}")
            if lacp:
                switch_ports.setdefault(leaf, {})[f"Eth1/{port}"] = dict(
                    LLDP="on", LACP="active", Group=10, Mode="trunk", VLANs="120"
                )
                row.update(bond="bond0", bondmode="802.3ad", memberstate="active")
                nic.update(Bond=row["bond"], BondMode=row["bondmode"],
                           MemberState=row["memberstate"])
            nics[name][dev] = nic
            rows.append(row)
            cable(name, dev, leaf, f"Eth1/{port}")
    hosts.append(dict(name=name, connections=rows))
for plane in "ab":
    for i in range(4):
        for j in range(8):
            a, b = f"leaf-{plane}{i}", f"spine-{plane}{j//2}"
            p, q = 33 + j, 2 * i + j % 2 + 1
            links.append(dict(leaf=a, leafport=p, spine=b, spineport=q))
            cable(a, f"Eth1/{p}", b, f"Eth1/{q}")
write(
    "plan.yaml", dict(name="docker-167", switches=switches, hosts=hosts, uplinks=links,
                      serverdefaults=dict(cpus=32, memorygib=128, diskgib=512, hcas=2))
)
for i, (name, neighbors) in enumerate(ports.items()):
    server = name.startswith("node")
    base = Path("nodes") / name
    base.mkdir(parents=True, exist_ok=True)
    sshport = 27001 + i
    public = key(str(base / "key"), "rsa")
    known.append(f"[127.0.0.1]:{sshport} {public}")
    alias = "sim-" + name
    if server:
        aliases.append(
            f"Host {alias}\n  HostName 127.0.0.1\n  User pilot\n  Port {sshport}"
        )
    devices.append(
        dict(
            Name=name,
            Driver="linux-inventory" if server else "fakenos",
            Target=alias if server else f"127.0.0.1:{sshport}",
        )
    )
    write(
        base / "node.json",
        dict(
            name=name, neighbors=neighbors, server=server, client=client, secret=secret,
            nics=nics.get(name, {}), switch_ports=switch_ports.get(name, {})
        ),
    )
    services[name] = dict(
        image=os.getenv("LAB_IMAGE", "python:3.13-slim"),
        entrypoint=["/usr/local/bin/python", "-u", "/lab/node.py"],
        user="1001:1001",
        environment={"PYTHONPATH": "/deps", "PYTHONDONTWRITEBYTECODE": "1"},
        volumes=["./vendor:/deps:ro", "./node.py:/lab/node.py:ro", f"./{base}:/node"],
        ports=[f"127.0.0.1:{sshport}:2222", f"127.0.0.1:{28001+i}:8080"],
        mem_limit="128m",
        pids_limit=48,
        cap_drop=["ALL"],
        restart="unless-stopped",
    )
    for f in base.iterdir():
        os.chown(f, 1001, 1001)
    os.chown(base, 1001, 1001)
write("compose.json", dict(name="goroce167", services=services))
write("devices.json", devices)
write("endpoints.json", {d["Name"]: 28001 + i for i, d in enumerate(devices)})
Path("known").write_text("\n".join(known) + "\n")
Path("ssh_config").write_text(
    "\n".join(aliases)
    + f"\nHost sim-*\n  IdentityFile {Path.cwd()}/client\n  IdentitiesOnly yes\n  UserKnownHostsFile {Path.cwd()}/known\n"
)
Path("env").write_text(
    f"GOROCE_FAKENOS_LAB=1\nGOROCE_FAKENOS_USER=pilot\nGOROCE_FAKENOS_PASSWORD={secret}\nGOROCE_FAKENOS_KNOWN_HOSTS={Path.cwd()}/known\nGOROCE_SSH_CONFIG={Path.cwd()}/ssh_config\n"
)
