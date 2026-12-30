"""Generate a two-plane GoRoCE lab. Run on the Docker host from a private directory."""

from pathlib import Path
import argparse, json, secrets, subprocess, os

os.umask(0o077)
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--profile", choices=("32x2", "128x8"), default="32x2",
                    help="servers x single-rail HCAs per server (default: 32x2 with LACP)")
parser.add_argument("--plan-only", action="store_true", help="print the inventory without writing files")
parser.add_argument("--model-only", action="store_true", help="print plan and simulated VLAN settings without starting services")
args = parser.parse_args()
large = args.profile == "128x8"
project = "goroce128" if large else "goroce167"
rails, downlinks, spines = (8, 32, 2) if large else (2, 8, 4)
groups = 4
leaves = groups * (rails // 2)
parallel = downlinks // spines
# Keep the original eight Spine address slots per plane on 167.
plane_slots = leaves + (8 if large else spines)
slots = {}
ssh_base, http_base = (29001, 30001) if large else (27001, 28001)


def write(path, obj):
    Path(path).write_text(json.dumps(obj, indent=2))


def key(path, kind):
    if not Path(path).exists():
        subprocess.run(
            ["ssh-keygen", "-q", "-t", kind, "-N", "", "-f", path], check=True
        )
    return " ".join(Path(path + ".pub").read_text().split()[:2])


switches = []
hosts = []
links = []
ports = {}
nics = {}
switch_ports = {}
networks = {}
rail_networks = [
    dict(pod="pod-01", rail=str(r), vlan=120+r, subnet=f"10.{120+r}.0.0/24", addresses={},
         spines=[f"spine-{'ab'[r%2]}{j}" for j in range(spines)])
    for r in range(rails)
]
devices = []
services = {}
known = []
aliases = []
for plane in "ab":
    for role in ("leaf", "spine"):
        for i in range(leaves if role == "leaf" else spines):
            name = f"{role}-{plane}{i}"
            slots[name] = "ab".index(plane) * plane_slots + (leaves if role == "spine" else 0) + i
            switches.append(
                dict(
                    name=name,
                    plane=plane.upper(),
                    pod="pod-01",
                    role=role,
                    ports=leaves * parallel if large and role == "spine" else 64,
                    naming="nexus-nxos",
                )
            )
            ports[name] = {}


def cable(a, p, b, q):
    if p in ports[a] or q in ports[b]:
        raise ValueError(f"duplicate link: {a}/{p} to {b}/{q}")
    ports[a][p] = [b, q]
    ports[b][q] = [a, p]


for i in range(groups * downlinks):
    name = f"node-{i+1:03}"
    slots[name] = 2 * plane_slots + i
    ports[name] = {}
    rows = []
    nics[name] = {}
    networks[name] = []
    for r in range(rails):
        plane = "ab"[r % 2]
        leaf = f"leaf-{plane}{(r // 2) * groups + i // downlinks}"
        bus = 17 + 32 * r if large else (65, 129)[r]
        # Both functions of the first HCA terminate on the same Leaf.
        lacp = not large and name == "node-004" and r == 0
        network = rail_networks[r]
        tag = network["vlan"]
        ip = f"10.{tag}.0.{i+1}"
        network["addresses"][name] = ip
        iface = "bond0" if lacp else f"enp{bus}s0f0"
        networks[name].append(dict(Interface=iface, VLAN=tag, MTU=9000, Up=True,
                                   Addresses=[ip+"/24"]))
        for fn in range(2 if lacp else 1):
            dev = f"enp{bus}s0f{fn}"
            port = downlinks + 1 if fn else i % downlinks + 1
            row = dict(card=f"hca-{r}", rail=str(r), netdev=dev, port=fn + 1,
                       leaf=leaf, leafport=port)
            nic = dict(PCI=f"0000:{bus:02x}:00.{fn}")
            switch_ports.setdefault(leaf, {})[f"Eth1/{port}"] = dict(
                LLDP="on", LACP="active" if lacp else "off",
                Group=10 if lacp else 0, Mode="trunk", VLANs=str(tag))
            if lacp:
                row.update(bond="bond0", bondmode="802.3ad", memberstate="active")
                nic.update(Bond=row["bond"], BondMode=row["bondmode"],
                           MemberState=row["memberstate"])
            nics[name][dev] = nic
            rows.append(row)
            cable(name, dev, leaf, f"Eth1/{port}")
    hosts.append(dict(name=name, connections=rows))
for plane in "ab":
    for i in range(leaves):
        for j in range(downlinks):
            a, b = f"leaf-{plane}{i}", f"spine-{plane}{j//parallel}"
            p, q = 33 + j, parallel * i + j % parallel + 1
            links.append(dict(leaf=a, leafport=p, spine=b, spineport=q))
            cable(a, f"Eth1/{p}", b, f"Eth1/{q}")
            network = rail_networks[2 * (i // groups) + "ab".index(plane)]
            if b in network["spines"]:
                for device, port in ((a, p), (b, q)):
                    switch_ports.setdefault(device, {})[f"Eth1/{port}"] = dict(
                        LLDP="on", LACP="off", Group=0, Mode="trunk", VLANs=str(network["vlan"]))
switch_sizes = {s["name"]: s["ports"] for s in switches}
plan = dict(name="docker-128x8" if large else "docker-167", switches=switches,
            hosts=hosts, uplinks=links, railnetworks=rail_networks,
            serverdefaults=dict(cpus=32, memorygib=128, diskgib=512, hcas=rails))
if args.model_only:
    print(json.dumps(dict(plan=plan, networks=networks, ports=switch_ports)))
    raise SystemExit
if args.plan_only:
    print(json.dumps(plan, indent=2))
    raise SystemExit
if Path("compose.json").exists() and json.loads(Path("compose.json").read_text())["name"] != project:
    raise SystemExit("Use a separate lab directory for each profile")
if large:
    stale = [str(p.parent) for p in Path("nodes/switches").glob("*/node.json")
             if p.parent.name not in switch_sizes]
    if stale:
        raise SystemExit("Move retired switches out of nodes/switches before regenerating: " + ", ".join(stale))
write("plan.yaml", plan)
client = key("client", "ed25519")
for role in ("auth", "operator", "reviewer"):
    if not Path(role).exists():
        Path(role).write_text(secrets.token_hex(24))
secret = Path("auth").read_text()
python = os.getenv("LAB_PYTHON", "/usr/local/bin/python")
common = dict(
    image=os.getenv("LAB_IMAGE", "python:3.13-slim"),
    user="1001:1001",
    environment={"PYTHONPATH": "/deps", "PYTHONDONTWRITEBYTECODE": "1"},
    cap_drop=["ALL"],
    restart="unless-stopped",
)
mounts = ["./vendor:/deps:ro", "./node.py:/lab/node.py:ro"]
if large:
    for group in ("switches", "servers"):
        directory = Path("nodes") / group
        directory.mkdir(parents=True, exist_ok=True)
        os.chown(directory, 1001, 1001)
        services[group] = dict(
            **common, entrypoint=[python, "-u", "/lab/node.py", "--group"],
            volumes=mounts + [f"./{directory}:/nodes"],
            network_mode="host", mem_limit="384m", pids_limit=512,
            healthcheck=dict(test=["CMD-SHELL", "test -f /tmp/ready"],
                             interval="5s", timeout="3s", retries=24),
        )
for name, neighbors in ports.items():
    i = slots[name]
    server = name.startswith("node")
    group = "servers" if server else "switches"
    base = Path("nodes") / (group if large else "") / name
    base.mkdir(parents=True, exist_ok=True)
    sshport = ssh_base + i
    public = key(str(base / "key"), "ed25519" if large and server else "rsa")
    known.append(f"[127.0.0.1]:{sshport} {public}")
    alias = "sim-" + name
    if server:
        aliases.append(
            f"Host {alias}\n  HostName 127.0.0.1\n  User pilot\n  Port {sshport}"
        )
    devices.append(
        dict(
            Name=name,
            Driver="linux-ssh" if server else "fakenos",
            Target=alias if server else f"127.0.0.1:{sshport}",
        )
    )
    write(
        base / "node.json",
        dict(
            name=name, neighbors=neighbors, server=server, client=client, secret=secret,
            ssh_port=sshport, http_port=http_base+i,
            port_count=switch_sizes.get(name, len(neighbors)),
            nics=nics.get(name, {}), switch_ports=switch_ports.get(name, {}),
            networks=networks.get(name, [])
        ),
    )
    if not large:
        services[name] = dict(
            **common, entrypoint=[python, "-u", "/lab/node.py"],
            volumes=mounts + [f"./{base}:/node"],
            ports=[f"127.0.0.1:{sshport}:2222", f"127.0.0.1:{http_base+i}:8080"],
            mem_limit="128m", pids_limit=48,
        )
    for f in base.iterdir():
        os.chown(f, 1001, 1001)
    os.chown(base, 1001, 1001)
write("compose.json", dict(name=project, services=services))
write("devices.json", devices)
write("endpoints.json", {name: http_base + slot for name, slot in slots.items()})
Path("known").write_text("\n".join(known) + "\n")
Path("ssh_config").write_text(
    "\n".join(aliases)
    + f"\nHost sim-*\n  IdentityFile {Path.cwd()}/client\n  IdentitiesOnly yes\n  UserKnownHostsFile {Path.cwd()}/known\n"
)
Path("env").write_text(
    f"GOROCE_FAKENOS_LAB=1\nGOROCE_FAKENOS_USER=pilot\nGOROCE_FAKENOS_PASSWORD={secret}\nGOROCE_FAKENOS_KNOWN_HOSTS={Path.cwd()}/known\nGOROCE_SSH_CONFIG={Path.cwd()}/ssh_config\n"
)
