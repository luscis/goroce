"""Build and check the 8083 GoRoCE deployment workbook from the showcase."""
import argparse
import csv
import hashlib
import subprocess
import sys
from collections import Counter
from datetime import datetime
from ipaddress import IPv4Address, IPv4Network
from pathlib import Path
from tempfile import TemporaryDirectory

import xlsxwriter
import yaml

ROOT = Path(__file__).resolve().parents[1]


def require(condition, item):
    if not condition:
        raise ValueError(f"GoRoCE 8083 规划不一致，请检查 {item}")


def short(name):
    return name.replace("-g2-", "-").replace("-g1-", "-")


def generate(directory, mode):
    paired = mode == "core-core"
    prefix, label = ("g1", "goroce1") if paired else ("g2", "goroce2")
    generator = ROOT / "examples/ai-topologies.py"
    plan = subprocess.check_output([sys.executable, generator, "--showcase", "--csv-dir", directory])
    data = yaml.load(plan, Loader=getattr(yaml, "CSafeLoader", yaml.SafeLoader))
    switches = {s["name"]: s for s in data["switches"] if f"-{prefix}-" in s["name"]}
    nets = {n["leaf"]: n for n in data["railnetworks"] if n.get("leaf") in switches}
    wires = {(u["leaf"], u["leafport"], u["spine"], u["spineport"]): u["linkgbps"]
             for u in data["uplinks"] if u["leaf"] in switches}
    hosts = {(h["name"], c["netdev"]): c for h in data["hosts"] if h["name"].startswith(f"node-{prefix}-")
             for c in h["connections"]}
    require((len(switches), len(nets), len(wires), len(hosts)) == (272 if paired else 264, 128, 4864 if paired else 4608, 4096), "设备规模")

    # A server and both ports of every card must belong to exactly one Pod.
    cards = {}
    for (host, _), c in hosts.items():
        leaf = switches[c["leaf"]]
        pod = f"pod-{prefix}-{1 + (int(host[-3:]) - 1) // 128:02}"
        require(leaf["role"] == "leaf" and leaf["pod"] == nets[c["leaf"]]["pod"] == pod, host)
        cards.setdefault((pod, host, c["card"]), set()).add(leaf["plane"])
    require(all(planes == {"A", "B"} for planes in cards.values())
            and Counter(key[0] for key in cards) == {f"pod-{prefix}-01": 1024, f"pod-{prefix}-02": 1024},
            "各 Pod 必须分别有 1,024 张双口 HCA")
    for a, _, b, _ in wires:
        lower, upper = switches[a], switches[b]
        if lower["role"] == "core":
            require(paired and upper["role"] == "core" and lower["pod"] != upper["pod"], (a,b))
        elif upper["role"] == "core":
            require(lower["role"] == "spine" and (lower["pod"] == upper["pod"] or
                    (not paired and lower["pod"] == upper.get("remotepod"))), (a,b))
        else:
            require(lower["role"] == "leaf" and upper["role"] == "spine"
                    and lower["pod"] == upper["pod"], f"跨 Pod 必须经过 Core，检查 {a} → {b}")

    def read(name):
        with (directory / f"{label}-{name}.csv").open(newline="") as stream:
            return list(csv.DictReader(stream))

    devices, vlans, access, prefixes, ls, sc = [], [], [], [], [], []
    cc = []
    sessions, tags, asns, ips = Counter(), set(), {}, set()
    for row in read("bgp"):
        a, b = row["local"], row["remote"]
        x, y = int(row["local_port"]), int(row["remote_port"])
        wire = a, x, b, y
        speed = int(row["physical_gbps"])
        src, dst = row["local_ip"], row["remote_ip"]
        vrf, tag = row["vrf"], row["vlan"]
        plane = switches[a]["plane"]
        require(wires.get(wire) == speed and switches[b]["plane"] == plane == vrf[0], wire)
        require(row["prefix"] == "31" and IPv4Network(src + "/31")[1] == IPv4Address(dst)
                and not ips.intersection((src, dst)) and (wire, tag) not in tags, row)
        ips.update((src, dst))
        tags.add((wire, tag))
        for device, field in [(a, "local_as"), (b, "remote_as")]:
            number = int(row[field])
            require(asns.setdefault(device, number) == number, device)
            sessions[device] += 1
        if a in nets:
            net = nets[a]
            require(not tag and net["leafips"][b] == src and net["spineips"][b] == dst
                    and vrf == f'{plane}-R{net["rail"]}', row)
        else:
            require(vrf in [f"{plane}-R{i}" for i in range(8)]
                    and tag == str(3000 + int(vrf[-1])), row)
        (ls if a in nets else cc if switches[a]["role"] == "core" else sc).append([
            switches[a]["pod"], vrf, a, x, src, asns[a], b, y, dst, asns[b],
            src + "/31", int(tag) if tag else "", speed])
    require(len(ls) == len(sc) == 4096 and len(cc) == (2048 if paired else 0) and len({w for w, _ in tags}) == len(wires), "上联")

    for name, sw in sorted(switches.items()):
        role = sw["role"]
        require(sessions[name] == {"core": 512, "spine": 64, "leaf": 32}[role], name)
        devices.append([name, short(name), role, sw.get("pod", "跨 Pod"),
                        f'Z{int(sw["pod"][-2:])}-P' + sw["plane"],
                        sw["ports"], asns[name], sessions[name]])
        if name in nets:
            n = nets[name]
            subnet = IPv4Network(n["subnet"])
            require(subnet.prefixlen == 25 and str(subnet[1]) == n["gateway"]
                    and len(n["addresses"]) == 32, name)
            vlans.append([n["pod"], sw["plane"] + "-R" + n["rail"], name, short(name), n["vlan"],
                          n["subnet"], n["gateway"], sw["proxymac"], "1–32", str(subnet[40]),
                          str(subnet[71]), asns[name]])
    for col in (4, 5, 7):
        require(len({v[col] for v in vlans}) == 128, "VLAN、子网、代理 MAC")

    ports, services = set(), set()
    for row in read("failover"):
        host, rail, card = row["host"], row["rail"], row["card"]
        service = row["service_prefix"]
        require(service not in services, service)
        services.add(service)
        for port, side in enumerate("ab", 1):
            leaf, dev = row[side+"_leaf"], row[side+"_netdev"]
            ip, gateway = row[side+"_ip"], row[side+"_gateway"]
            c, n = hosts[host, dev], nets[leaf]
            x = c["leafport"]
            require((c["leaf"], c["port"], c["rail"], c["card"], c["serviceip"] + "/32")
                    == (leaf, port, rail, card, service), c)
            require(n["rail"] == rail and switches[leaf]["plane"] == side.upper()
                    and n["addresses"][host] == ip == str(IPv4Network(n["subnet"])[39+x])
                    and n["gateway"] == gateway and switches[leaf]["proxymac"] == row[side+"_proxy_mac"]
                    and 1 <= x <= 32 and (leaf, x) not in ports, row)
            ports.add((leaf, x))
            access.append([n["pod"], side.upper()+"-R"+rail, host, short(host), card, port, dev,
                           leaf, x, n["vlan"], ip+"/25", gateway, service, row[side+"_proxy_mac"]])
        prefixes.append([nets[row["a_leaf"]]["pod"], "R"+rail, service, host, card,
                         row["a_leaf"], row["a_netdev"], row["b_leaf"], row["b_netdev"]])
    require(len(services) == 2048 and len(ports) == len(hosts), "HCA 绑定")

    def peers(lower, upper):
        return f"Pod VRF {lower} 本端口 本端IP 本端ASN {upper} 对端口 对端IP 对端ASN 互联子网 标签 物理Gbps"

    sheets = [
        ("设备", "设备名8083 独立清单 角色 Pod 平面 端口数 ASN 会话数", devices),
        ("接入VLAN", "Pod VRF Leaf 独立清单 VLAN 接入子网 SVI网关 代理MAC 接入口 首地址 末地址 ASN", vlans),
        ("HCA端口", "Pod VRF 主机 独立清单 HCA 卡口 网口 Leaf 接入口 VLAN 接入IP 网关 业务前缀 代理MAC", access),
        ("业务前缀", "Pod Rail 业务前缀 主机 HCA A侧Leaf A侧网口 B侧Leaf B侧网口", prefixes),
        ("Leaf-Spine", peers("Leaf", "Spine"), ls),
        ("Spine-Core", peers("Spine", "Core"), sc),
    ]
    if paired:
        sheets.append(("Core-Core", peers("Z1Core", "Z2Core"), cc))
    hashes = {"plan.yaml": hashlib.sha256(plan).hexdigest()}
    for name in (f"{label}-bgp.csv", f"{label}-failover.csv"):
        hashes[name] = hashlib.sha256((directory / name).read_bytes()).hexdigest()
    return hashes, sheets


def write(path, hashes, sheets, csv_dir, mode):
    paired = mode == "core-core"
    info = [
        ["规划版本", ("GoRoCE1 · Core2Core" if paired else "GoRoCE2 · Core2Spine") + " · 每 Pod 128 台八卡服务器，1,024 张 HCA，双 Pod 共 2,048 张"],
        ["四个平面", "POD1-A、POD1-B、POD2-A、POD2-B。每平面 32 台 Leaf 和 32 台 Spine。"],
        ["跨轨边界", "仅在端节点内部完成数据搬运。每段网络传输都使用同一轨道，禁止 VRF 互通。"],
        ["跨 Pod 边界", "主机只接本 Pod 的 Leaf。跨 Pod 必经同侧 Core，所有 Core 隔离后两 Pod 之间不可达。"],
        ["来源", "examples/ai-topologies.py --showcase，以下为各输入文件 SHA-256"],
        *hashes.items(),
        ["设备", "按 8083 名称查独立清单短名、ASN 和本机预期会话数。按 Pod 和同侧配对核线。"],
        ["单台规格", "Leaf 64×100G。Spine 64×100G 下联，1–32 已用，33–64 预留，65–68 为 4×400G 上联。Core 64×400G。"],
        ["接入VLAN", "仅在 Leaf 本地建 SVI。1–32 口接 HCA，33–64 口用三层 /31。"],
        ["HCA端口", "一行一个物理口。网口名和代理 MAC 为规划值，开通前核实。"],
        ["业务前缀", "一行一张卡。按 Pod 和 Rail 筛选许可集合，实际发布还须验证邻居。"],
        ["Leaf-Spine", "一行一条无标签 /31 会话。标签列留空。"],
        ["Spine-Core", "八个子接口共用一条 400G 线。统计带宽须按物理端口去重。"],
        ["跨区互联", "Core 33–64 口接对端同侧 Core。AS 65000 ↔ 65001。" if paired else "Z1 Core 33–64 口直连 Z2 同侧 Spine。"],
        ["验收", ("8,960 条物理线，10,240 条会话。" if paired else "8,704 条物理线，8,192 条会话。") +
         "服务切换和 RDMA 恢复需另做真机试验。"],
    ]
    path.parent.mkdir(parents=True, exist_ok=True)
    with xlsxwriter.Workbook(path, {"constant_memory": True}) as book:
        book.set_properties({"created": datetime(2026, 12, 31)})
        title = book.add_format({"bg_color": "#163453", "font_color": "white", "bold": True,
                                 "valign": "vcenter", "indent": 1})
        for name, fields, rows in [("使用说明", "GoRoCE 部署核对表", info)] + sheets:
            sheet = book.add_worksheet(name)
            sheet.set_tab_color("#087F87" if name in ("业务前缀", "HCA端口", "接入VLAN") else "#225584")
            headers = fields.split()
            sheet.freeze_panes(1, 1 if name == "使用说明" else 3)
            sheet.set_row(0, 26)
            sheet.write_row(0, 0, headers, title)
            for i, key in enumerate(headers):
                width = max(12, 2*len(key)+5, max(len(str(r[i])) for r in rows)+4)
                sheet.set_column(i, i, 94 if name == "使用说明" and i == 1 else width)
            for i, row in enumerate(rows, 1):
                sheet.write_row(i, 0, row)
            if name != "使用说明":
                sheet.autofilter(0, 0, len(rows), len(headers)-1)
                if csv_dir:
                    csv_dir.mkdir(parents=True, exist_ok=True)
                    with (csv_dir / (name + ".csv")).open("w", encoding="utf-8-sig", newline="") as f:
                        csv.writer(f).writerows([headers] + rows)
                print(name, len(rows))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--inter-pod", choices=("core-core","core-spine"), default="core-core")
    parser.add_argument("--out", type=Path)
    parser.add_argument("--csv-dir", type=Path)
    args = parser.parse_args()
    with TemporaryDirectory() as temp:
        hashes, sheets = generate(Path(temp), args.inter_pod)
    print("showcase SHA-256", hashes)
    default = "goroce-core-core.xlsx" if args.inter_pod == "core-core" else "goroce-deployment.xlsx"
    write(args.out or ROOT/"docs"/default, hashes, sheets, args.csv_dir, args.inter_pod)
