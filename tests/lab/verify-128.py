"""Read-only acceptance check for the 128x8 lab, run in its private directory."""

from collections import Counter
import json
from pathlib import Path
import time
import urllib.error
import urllib.request

client = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def get(path):
    token = Path("device.token").read_text().strip()
    req = urllib.request.Request("http://127.0.0.1:18083/api/v1/" + path,
                                 headers={"Authorization": "Bearer " + token})
    with client.open(req, timeout=20) as response:
        return json.load(response)


def check(ok, message):
    if not ok:
        raise SystemExit(message)


def expected_links(plan):
    switches = {s["Name"]: s for s in plan["Switches"]}
    counts = Counter((s["Plane"], s["Role"]) for s in switches.values())
    expected = {(p, r): n for p in "AB" for r, n in [("leaf", 16), ("spine", 8)]}
    expected["shared", "core"] = 2
    check(counts == expected, f"Unexpected switches: {counts}")
    check(len(plan["Hosts"]) == 128 and plan["ServerDefaults"]["HCAs"] == 8,
          "Expected 128 hosts with eight HCAs each")
    links = {}

    def connect(a, port, b, remote, plane):
        for local, peer in [((a, port), (b, remote)), ((b, remote), (a, port))]:
            check(local not in links, f"Repeated port: {local}")
            links[local] = (*peer, plane)

    for h in plan["Hosts"]:
        name = h["Name"]
        rows = h["Connections"]
        check(len(rows) == len({c["Card"] for c in rows}) == 8 and
              {c["Rail"] for c in rows} == set("01234567"), f"{name}: check HCAs and rails")
        for c in rows:
            plane = "AB"[int(c["Rail"]) % 2]
            leaf = c["Leaf"]
            check(switches[leaf]["Plane"] == plane, f"{name}: wrong plane for {leaf}")
            connect(name, c["Netdev"], leaf, f'Eth1/{c["LeafPort"]}', plane)
    pairs = Counter()
    gateways = {}
    for u in plan["Uplinks"]:
        a, b = u["Leaf"], u["Spine"]
        plane = switches[a]["Plane"]
        if switches[b]["Plane"] == "shared":
            check((b, plane) not in gateways and switches[a]["Role"] == "spine",
                  f"Unexpected Core uplink: {a} to {b}")
            gateways[b, plane] = (a, u["LeafPort"], u["SpinePort"])
        else:
            check(plane == switches[b]["Plane"], f"Cross-plane uplink: {a} to {b}")
            pairs[a, b] += 1
        connect(a, f'Eth1/{u["LeafPort"]}', b, f'Eth1/{u["SpinePort"]}', plane)
    check(len(pairs) == 256 and set(pairs.values()) == {4}, "Expected four links per Leaf-Spine pair")
    expected_gateways = {
        (core, plane): (f"spine-{plane.lower()}{i}", 65, port)
        for i, core in enumerate(("core-01", "core-02"))
        for port, plane in enumerate("AB", 1)
    }
    check(gateways == expected_gateways, f"Unexpected shared Core wiring: {gateways}")
    for (core, plane), (gateway, _, _) in gateways.items():
        for sw in switches.values():
            if sw["Role"] == "leaf" and sw["Plane"] == plane:
                check(pairs[sw["Name"], gateway] == 4, f'{sw["Name"]}: no path to {core} via {gateway}')
    return links, {s["Name"]: s["Ports"] for s in switches.values()}


# systemctl start can return before the controller has opened its listener.
for attempt in range(30):
    try:
        links, switch_sizes = expected_links(get("topology")["fabric"])
        break
    except urllib.error.URLError as error:
        if not isinstance(error.reason, ConnectionRefusedError) or attempt == 29:
            raise SystemExit(f"Check goroce-lab-128 and device.token: {error}")
        time.sleep(1)

devices = get("devices")
check(len(devices) == 178, f"Expected 178 devices, found {len(devices)}")
seen = set()
for device in devices:
    name, snap = device["Name"], device.get("Snapshot")
    check(snap, f"{name}: missing scan")
    nics = snap["Interfaces"]
    if name.startswith("node-"):
        cards = {nic["Card"] for nic in nics if nic.get("RDMA") and nic["Card"]}
        check(len(nics) == len(cards) == 8, f"{name}: expected eight independent RDMA cards")
    else:
        check(len(nics) == switch_sizes[name], f"{name}: incorrect switch port count")
    for entry in snap["Neighbors"] or []:
        key = (name, entry["Local"])
        check(key not in seen and key in links and
              links[key][:2] == (entry["Remote"], entry["Port"]), f"{key}: LLDP mismatch")
        seen.add(key)
check(seen == links.keys(), f"Missing LLDP reports: {len(links) - len(seen)}")
print("PASS: 128 servers, 1024 HCAs, 32 Leaf, 16 Spine, 2 shared Cores, 2052 reciprocal LLDP links")

# Allow startup to settle, then require three successive valid readings.
consecutive = 0
errors = []
for attempt in range(12):
    metrics = get("performance")
    valid = {(name, r["Port"]): (r["Peer"], r["Remote"], r["Plane"])
             for name, rows in metrics.items() for r in rows
             if r["Valid"] and r.get("LinkGbps") == 100}
    if valid == links and sum(map(len, metrics.values())) == 4104:
        consecutive += 1
        if consecutive == 3:
            print("PASS: 4104 valid 100G endpoints on planes A and B")
            break
    else:
        consecutive = 0
        errors = [p for p in links if valid.get(p) != links[p]]
    time.sleep(2)
else:
    raise SystemExit(f"Unstable telemetry, {len(errors)} missing or mismatched ports: {errors[:5]}")
