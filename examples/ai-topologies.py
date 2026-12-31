#!/usr/bin/env python3
"""Plan and check a GoRoCE, HPN, ROFT or Rail-only topology, or reproduce the repository's fixed examples."""
import argparse
import csv
import json
import re
import runpy
import shutil
import subprocess
import sys
import tempfile
from collections import Counter
from dataclasses import asdict, dataclass
from ipaddress import IPv4Address, IPv4Network
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
MAX_GOROCE_HCAS = 8192
# Defaults preserve the independent demo inventories, including switch capacities.
PROFILES = {
    "roft": (128, "64x100G", "32x100G"),
    "hpn": (128, "64x100G", "32x100G"),
    "dual-pod-ha": (512, "64x100G", "64x100G+4x400G"),
    "rail-only": (64, "64x100G", None),
}
NAMES = tuple(PROFILES)
# Equal physical cards per Pod. Keep the original profiles for offline comparisons.
SHOWCASE = {**PROFILES, "rail-only": (128, "128x100G", None),
            "dual-pod-ha": (256, "64x100G", "64x100G+4x400G")}


def require(ok, message):
    if not ok:
        raise ValueError(message)


def ports(spec, role):
    """Parse one homogeneous port bank or two explicit down/up banks."""
    banks = []
    for part in re.split(r"\s*\+\s*", spec.strip().lower()):
        m = re.fullmatch(r"([1-9]\d*)\s*[x×*]\s*([1-9]\d*)g(?:bps)?", part)
        require(m, f"{role} 规格 {spec!r} 无效，请用 64x100G 或 64x100G+4x400G")
        banks.append(tuple(map(int, m.groups())))
    require(len(banks) <= 2, f"{role} 最多指定下联、上联两组端口")
    return banks


def capacity(label, have, need):
    require(have >= need, f"{label} 端口不足，需 {need}，现有 {have}，缺 {need-have}")


def power_two(n):
    return 1 << (n-1).bit_length()


@dataclass(frozen=True)
class Layout:
    model: str
    nodes: int
    rails: int
    pods: int
    planes: int
    down: int
    access_rate: int
    spines: int
    fabric_rate: int
    spine_down: int
    cores: int
    core_rate: int
    core_ports: int
    groups: int
    subnet_size: int
    host_offset: int
    inter_pod: str = ""

    @property
    def leaves(self):
        return self.rails * self.groups  # per Pod per plane

    @property
    def block_size(self):
        return self.subnet_size * max(8, power_two(self.groups))

    def block(self, pod, side, rail, pool):
        stride = max(8, self.rails) * self.block_size
        base = IPv4Address(f"10.{pool}.0.0") if stride*4 <= 65536 else IPv4Address("10.0.0.0")
        start = base + (2*pod + side)*stride + rail*self.block_size
        return IPv4Network((start, 33-self.block_size.bit_length()))


def size(model, nodes, rails, leaf, spine, core=None, leaf_up=None, spine_up=None, inter_pod=None):
    pods = 2 if model == "dual-pod-ha" else 1
    require(pods == 2 or inter_pod is None, "--inter-pod 仅适用于双 Pod")
    planes = 2 if model in ("hpn", "dual-pod-ha") else 1
    require(nodes > 0 and rails > 0, "服务器数和每台 HCA 数必须为正数")
    if pods == 2:
        require(nodes*rails <= MAX_GOROCE_HCAS,
                f"GoRoCE 双 Pod 合计最多 {MAX_GOROCE_HCAS} 张物理 HCA，当前 {nodes*rails} 张")
    if planes == 2:
        require(nodes*rails < 2**20, "双端口业务 /32 地址池不足")
    require(nodes % pods == 0, f"{model} 采用对称分组，服务器数 {nodes} 必须能被 {pods} 整除")
    local = nodes // pods
    banks = ports(leaf, "Leaf")
    down, rate = banks[0]
    if model == "rail-only":
        require(len(banks) == 1 and not spine and not core and leaf_up is None and spine_up is None,
                "Rail-only 仅使用一组 Leaf 接入口，不能指定 Spine、Core 或上联")
        capacity("每轨 Leaf 接入", down, nodes)
        require(rails <= 4094-1600, "Rail-only VLAN 超出 1601–4094")
        subnet = power_two(nodes+2)
        require(subnet*rails <= 2**23, "Rail-only 业务地址池不足")
        return Layout(model, nodes, rails, 1, 1, down, rate, 0, 0, 0, 0, 0, 0, 1, subnet, 1)

    if len(banks) == 2:
        require(leaf_up is None, "Leaf 已指定上联端口组，请移除 --leaf-uplinks")
        spines, fabric_rate = banks[1]
    else:
        spines = down//2 if leaf_up is None else leaf_up
        down -= spines
        fabric_rate = rate
    require(down > 0 and spines > 0, "每台 Leaf 至少需要 1 个下联口和 1 个上联口")
    groups = (local+down-1)//down
    leaves = groups*rails
    banks = ports(spine, "Spine")
    spine_down, speed = banks[0]
    require(speed == fabric_rate, f"Leaf 上联 {fabric_rate}G 与 Spine 下联 {speed}G 不匹配")
    cores = core_rate = core_ports = 0
    if pods == 2:
        if len(banks) == 2:
            require(spine_up is None, "Spine 已指定上联端口组，请移除 --spine-uplinks")
            cores, core_rate = banks[1]
        else:
            cores = 4 if spine_up is None else spine_up
            spine_down -= cores
            core_rate = speed
        require(cores >= 2, "双 Pod 高可用每平面至少需要 2 台 Core")
        capacity("每台 Spine 上联及最低下联", spine_down+cores, cores+1)
        if core:
            cb = ports(core, "Core")
            require(len(cb) == 1 and cb[0][1] == core_rate, f"Core 应为同速 {core_rate}G 端口")
            core_ports = cb[0][0]
        else:
            core_ports = pods*spines
        capacity("每台 Core 本地及跨 Pod 端口", core_ports, pods*spines)
        require(rails <= 1095, "Spine–Core 子接口标签超过 4094")
        require(2*pods*planes*spines*cores*rails <= 65536, "10.161.0.0/16 的 /31 互联地址不足")
    else:
        require(len(banks) == 1 and core is None and spine_up is None,
                f"{model} 为单 Pod，Spine 仅有下联，不能配置 Core")
    capacity("每台 Spine 下联", spine_down, leaves)
    require(pods*planes*leaves <= 4094, "每 Leaf 一个 VLAN，所需 VLAN 数超过 4094")
    if planes == 2:
        require(pods*planes*leaves*spines*2 <= 65536, "Leaf–Spine /31 地址池不足")
    # Retain reference IPs. Routed /31s consume no access subnet addresses.
    offset = 40 if down == spines == 32 else (2 if planes == 2 else spines+2)
    subnet = power_two(offset+min(local, down)+1)
    layout = Layout(model, nodes, rails, pods, planes, down, rate, spines, fabric_rate,
                    spine_down, cores, core_rate, core_ports, groups, subnet, offset,
                    (inter_pod or "core-core") if pods == 2 else "")
    require(4*max(8, rails)*layout.block_size <= 2**23, "业务地址池不足，请减少规模")
    return layout


def generate(cfg, combined=False, custom=False, extra_pair=False, host_bgp=False):
    name = cfg.model
    prefix = {"roft": "roft-", "hpn": "hpn-", "dual-pod-ha": "ha-", "rail-only": "rail-"}[name] if combined else ""
    pool = {"roft": 162, "hpn": 163}.get(name, 160) if combined else 160
    vlan_start = {"roft": 1301, "hpn": 1401}.get(name, 1101) if combined else 1101
    # Preserve existing environment identifiers and keep each address pool disjoint.
    if extra_pair:
        prefix, pool, vlan_start = "g1-", 166, 1801
    if combined and cfg.inter_pod == "core-spine":
        prefix = "g2-"
    separate = host_bgp and combined
    if separate:
        prefix, pool, vlan_start = "g3-", 168, 3201
    sc_pool = 169 if separate else 167 if extra_pair else 161
    ls_pool = 173 if separate else 172 if extra_pair else 170 if cfg.cores else 171
    service_pool = 194 if separate else 193 if extra_pair else 192 if cfg.cores else 176
    switches, uplinks, hosts, networks = [], [], [], []
    rated = custom or cfg.planes == 2
    peers = [["vrf", "local", "local_as", "local_ip", "remote", "remote_as",
              "remote_ip", "prefix", "vlan", "local_port", "remote_port"]]
    if rated:
        peers[0].append("physical_gbps")
    cables = [["kind", "local", "local_port", "remote", "remote_port", "gbps",
               "rail", "plane", "vlan", "host_ip", "gateway"]]
    fields = ["netdev", "ip", "gateway", "leaf", "local_rail", "remote_rail"]
    failover = [["host", "rail", "card"] + [side+"_"+k for side in "ab" for k in fields]]
    if cfg.planes == 2:
        failover[0].append("service_prefix")
        if not host_bgp:
            failover[0].extend(["a_proxy_mac", "b_proxy_mac"])
    direct = cfg.inter_pod == "core-spine"
    proxy, leaf_asns = {}, {}
    physical = {}
    bindings = {}

    def switch(device, role, plane, count, pod=None):
        field = f", pod: {pod}" if pod else ""
        if role == "core" and direct:
            field += f", remotepod: pod-{prefix}02"
        if role == "leaf" and cfg.planes == 2 and not host_bgp:
            index = len(proxy)+1
            proxy[device] = f"02:47:{cfg.pods:02x}:{int(extra_pair):02x}:{index//256:02x}:{index%256:02x}"
            field += f', proxymac: "{proxy[device]}"'
        switches.append(f"  - {{name: {device}, role: {role}, plane: {plane}, "
                        f"ports: {count}, naming: nexus-nxos{field}}}")
        physical[device] = (role, plane, pod or "", count)

    def wire(lower, port, upper, remote, speed, plane, rail="", vlan=""):
        field = f", linkgbps: {speed}" if rated else ""
        uplinks.append(f"  - {{leaf: {lower}, leafport: {port}, spine: {upper}, spineport: {remote}{field}}}")
        kind = {"leaf": "leaf-spine", "spine": "spine-core", "core": "core-core"}[physical[lower][0]]
        cables.append([kind, lower, port, upper, remote, speed, rail, plane, vlan, "", ""])

    def core_name(p, side, k):
        # Keep the first Pod's names stable for existing environment links.
        return f"core-{prefix}{'ab'[side]}{p*cfg.cores+k+1:02}"

    for side in range(cfg.planes):
        plane = "AB"[side]
        for k in range(cfg.cores):
            for p in range(1 if direct else cfg.pods):
                switch(core_name(p, side, k), "core", plane, cfg.core_ports, f"pod-{prefix}{p+1:02}")
            if direct:
                continue
            a, b = core_name(0, side, k), core_name(1, side, k)
            # Match the local Spine fan-in with equally many peer links.
            for j in range(cfg.spines):
                port = cfg.spines+j+1
                wire(a, port, b, port, cfg.core_rate, plane)
                for rail in range(cfg.rails):
                    index = ((side*cfg.cores+k)*cfg.spines+j)*cfg.rails+rail
                    ip = IPv4Address("10.165.0.0") + 2*index
                    peers.append([f"{plane}-R{rail}", a, 65000, ip, b, 65001, ip+1,
                                  31, 3000+rail, port, port, cfg.core_rate])

    local_nodes = cfg.nodes//cfg.pods
    for p in range(cfg.pods):
        pod = "pod-rail-01" if not cfg.spines else f"pod-{prefix}{p+1:02}"
        nodes = [f"node-{prefix}{p*local_nodes+i+1:03}" for i in range(local_nodes)]
        for side in range(cfg.planes):
            plane = "AB"[side]
            bank = 2*p + side
            spine_as = 65011 + 10*p + side
            spines = [f"spine-{prefix}{'ab'[side]}{p+1}{j+1:02}" for j in range(cfg.spines)]
            for j, spine in enumerate(spines):
                switch(spine, "spine", plane, cfg.spine_down+cfg.cores, pod)
                for k in range(cfg.cores):
                    core = core_name(0 if direct else p, side, k)
                    local, remote = cfg.spine_down+k+1, j+1+(p*cfg.spines if direct else 0)
                    wire(spine, local, core, remote, cfg.core_rate, plane)
                    for rail in range(cfg.rails):
                        link = ((bank*cfg.spines+j)*cfg.cores+k)*cfg.rails+rail
                        ip = IPv4Address(f"10.{sc_pool}.0.0") + 2*link
                        peers.append([f"{plane}-R{rail}", spine, spine_as, ip, core,
                                      65000 if direct else 65000+p, ip+1, 31, 3000+rail, local, remote, cfg.core_rate])
            for rail in range(cfg.rails):
                block = cfg.block(p, side, rail, pool) if spines else None
                other = cfg.block(1-p, side, rail, pool) if cfg.cores else ""
                for group in range(cfg.groups):
                    i = rail*cfg.groups+group
                    idx = bank*cfg.leaves+i
                    if spines:
                        tor = f"leaf-{prefix}{'ab'[side]}{p+1}{i+1:02}"
                        vlan = vlan_start+p*(200 if separate else 1000)+side*100+i if cfg.leaves <= 100 else 1+idx
                        base = block.network_address + group*cfg.subnet_size
                    else:
                        tor = f"leaf-{prefix}{rail+1:02}"
                        vlan = 1601+rail
                        if cfg.rails <= 256 and cfg.subnet_size <= 256:
                            base = IPv4Address(f"10.164.{rail}.0")
                        else:
                            base = IPv4Address("10.0.0.0") + rail*cfg.subnet_size
                    net = IPv4Network((base, 33-cfg.subnet_size.bit_length()))
                    switch(tor, "leaf", plane, cfg.down+cfg.spines, pod)
                    networks.extend([f"  - pod: {pod}", f'    rail: "{rail}"'])
                    if spines:
                        networks.append(f"    leaf: {tor}")
                    networks.extend([f"    vlan: {vlan}", f"    subnet: {net}"])
                    if spines:
                        networks.append(f"    gateway: {net[1]}")
                    networks.append(f"    spines: [{', '.join(spines)}]")
                    if cfg.planes == 2:
                        start = IPv4Address(f"10.{ls_pool}.0.0") + idx*cfg.spines*2
                        networks.append("    leafips:")
                        networks.extend(f"      {spine}: {start+2*j}" for j, spine in enumerate(spines))
                    if spines:
                        networks.append("    spineips:")
                    leaf_as = 65101+bank*64+i if cfg.leaves <= 64 else 4200000000+idx
                    leaf_asns[tor] = leaf_as
                    for j, spine in enumerate(spines):
                        port = cfg.down+j+1
                        if cfg.planes == 2:
                            source, peer, prefixlen, tag = start+2*j, start+2*j+1, 31, ""
                        else:
                            source, peer, prefixlen, tag = net[1], net[j+2], net.prefixlen, vlan
                        wire(tor, port, spine, i+1, cfg.fabric_rate, plane, rail, tag)
                        networks.append(f"      {spine}: {peer}")
                        peers.append([f"{plane}-R{rail}", tor, leaf_as, source,
                                      spine, spine_as, peer, prefixlen, tag, port, i+1])
                        if rated:
                            peers[-1].append(cfg.fabric_rate)
                    networks.append("    addresses:")
                    for t, node in enumerate(nodes[group*cfg.down:(group+1)*cfg.down]):
                        addr = net[cfg.host_offset+t]
                        networks.append(f"      {node}: {addr}")
                        bindings[node, rail, side] = (addr, net[1] if spines else "", tor, block, other, vlan)

        rate = f", linkgbps: {cfg.access_rate}" if rated else ""
        for i, node in enumerate(nodes):
            hosts.append(f"  - name: {node}")
            if combined:
                hosts.append(f"    spec: {{hcas: {cfg.rails}}}")
            if host_bgp:
                host_as = 4200000001+p*local_nodes+i
                hosts.extend([f"    bgpasn: {host_as}", "    bfd: true"])
            hosts.append("    connections:")
            for rail in range(cfg.rails):
                pair = [node, rail, f"hca-{rail}"]
                service = ""
                if cfg.planes == 2:
                    base = IPv4Address(f"10.{service_pool}.0.0")
                    service = base + (p*local_nodes+i)*cfg.rails + rail + 1
                binding = f", serviceip: {service}" if service else ""
                for side in range(cfg.planes):
                    ip, gw, tor, block, other, vlan = bindings.pop((node, rail, side))
                    port = i%cfg.down+1
                    dev = f"enp{17+32*rail}s0f{side}" if rail < 8 else f"nic{rail}p{side}"
                    hosts.append(f'      - {{card: hca-{rail}, rail: "{rail}", netdev: {dev}, '
                                 f'port: {side+1}, leaf: {tor}, leafport: {port}{rate}{binding}}}')
                    cables.append(["access", node, dev, tor, port, cfg.access_rate, rail, "AB"[side], vlan, ip, gw])
                    if host_bgp:
                        peers.append([f"{'AB'[side]}-R{rail}", node, host_as, ip, tor, leaf_asns[tor], gw,
                                      33-cfg.subnet_size.bit_length(), vlan, dev, port, cfg.access_rate,
                                      "enabled", f"{service}/32"])
                    pair.extend([dev, ip, gw, tor, block, other])
                if cfg.planes == 2:
                    pair.append(f"{service}/32")
                    if not host_bgp:
                        pair.extend([proxy[pair[6]], proxy[pair[12]]])
                    failover.append(pair)
    if host_bgp:
        peers[0].extend(["bfd", "node_export"])
        for row in peers[1:]:
            if len(row) < len(peers[0]):
                row.extend(["", ""])
    sections = dict(switches=switches, uplinks=uplinks, hosts=hosts, railnetworks=networks)
    return sections, peers, cables, failover, physical


def inventory(cfg, sections, host_bgp=False):
    names = {"core-core": "GoRoCE1 Core2Core", "core-spine": "GoRoCE2 Core2Spine"}
    title = "GoRoCE3 Per-Node BGP" if host_bgp else names.get(cfg.inter_pod, cfg.model)
    lines = ["name: " + title, f"serverdefaults: {{hcas: {cfg.rails}}}"]
    if not cfg.spines:
        lines.append("railonlypods: [pod-rail-01]")
    elif cfg.planes == 2:
        lines.append("dualplanerails: true")
    for section, entries in sections.items():
        lines.append(section + (":" if entries else ": []"))
        lines.extend(entries)
    return "\n".join(lines) + "\n"


def write_csv(path, rows):
    with path.open("w", newline="", encoding="utf-8") as f:
        csv.writer(f).writerows(rows)


def examples(args):
    combined = args.combined or args.showcase
    parts = []
    if args.combined:
        hca = runpy.run_path(str(Path(__file__).with_name("hca-plans.py")))
        parts = [hca["sections"](cards, pods, True) for cards, pods in [(2, 1), (8, 1), (8, 2)]]
    showcase_all = args.showcase and not args.inter_pod
    profiles = [args.profile] if args.profile else list(NAMES)
    if showcase_all:
        profiles.extend(["goroce1", "goroce3"])
    for profile in profiles:
        extra_pair = combined and profile == "goroce1"
        host_bgp = profile == "goroce3"
        name = "dual-pod-ha" if profile.startswith("goroce") else profile
        sizes = SHOWCASE if args.showcase or profile.startswith("goroce") else PROFILES
        nodes, leaf, spine = sizes[name]
        label = profile
        mode = args.inter_pod if name == "dual-pod-ha" else None
        if showcase_all and profile == "dual-pod-ha":
            label, mode = "goroce2", "core-spine"
        elif args.showcase and profile == "dual-pod-ha":
            label = "goroce"
        if host_bgp or profile == "goroce2":
            mode = "core-spine"
        cfg = size(name, nodes, 8, leaf, spine, inter_pod=mode)
        sections, peers, _, pairs, _ = generate(cfg, combined, extra_pair=extra_pair, host_bgp=host_bgp)
        if combined:
            parts.append(sections)
        elif args.profile:
            print(inventory(cfg, sections, host_bgp), end="")
        else:
            Path(__file__).with_name(name+".yaml").write_text(inventory(cfg, sections), encoding="utf-8")
        if args.csv_dir and len(peers) > 1:
            args.csv_dir.mkdir(parents=True, exist_ok=True)
            write_csv(args.csv_dir / (label+"-bgp.csv"), peers)
            if cfg.planes == 2:
                write_csv(args.csv_dir / (label+"-failover.csv"), pairs)
    if combined:
        print("name: hca-examples")
        extra = ", pod-g1-01, pod-g1-02, pod-g3-01, pod-g3-02" if showcase_all else ""
        prefix = "g2" if showcase_all or args.inter_pod == "core-spine" else "ha"
        print(f"dualplanepods: [pod-hpn-01, pod-{prefix}-01, pod-{prefix}-02{extra}]")
        print("railonlypods: [pod-rail-01]")
        for section in parts[0]:
            print(section + ":")
            for part in parts:
                print("\n".join(part[section]))


def port_spec(cfg, role, pod):
    """Describe installed port banks in the same order as the wiring plan."""
    direct = cfg.inter_pod == "core-spine"
    if role == "leaf":
        banks = [(cfg.down, cfg.access_rate, "HCA"), (cfg.spines, cfg.fabric_rate, "Spine")]
    elif role == "spine":
        peer = "跨区 Z1 Core" if direct and pod.endswith("02") else "本地 Core"
        banks = [(cfg.spine_down, cfg.fabric_rate, "Leaf"), (cfg.cores, cfg.core_rate, peer)]
    else:
        peer = "跨区 Z2 Spine" if direct else "跨区同侧 Core"
        banks = [(cfg.spines, cfg.core_rate, "本地 Spine"), (cfg.spines, cfg.core_rate, peer),
                 (cfg.core_ports-2*cfg.spines, cfg.core_rate, "预留")]
    end = 0
    specs = []
    for count, rate, peer in banks:
        if count:
            specs.append(f"{end+1}–{end+count} {peer} {count}×{rate}G")
            end += count
    return " / ".join(specs)


def audit(cfg, peers, cables, pairs, physical):
    # Check the export itself against the sizing model before publishing files.
    direct = cfg.inter_pod == "core-spine"
    occupied, links, sessions = set(), {}, set()
    counts = Counter()
    for kind, lower, port, upper, remote, rate, rail, *_ in cables[1:]:
        for device, index in ((lower, port), (upper, remote)):
            require((device, index) not in occupied, f"端口重复占用 {device}/{index}")
            if device in physical:
                require(1 <= index <= physical[device][3], f"端口超出规格 {device}/{index}")
            occupied.add((device, index))
        require(upper in physical, f"交换机未定义 {upper}")
        if kind != "access":
            require(lower in physical, f"交换机未定义 {lower}")
            left, right = physical[lower], physical[upper]
            cross = (kind == "spine-core" and left[2].endswith("02")) if direct else kind == "core-core"
            require(kind == left[0]+"-"+right[0] and left[1] == right[1] and
                    (left[2] != right[2]) == cross, f"跨 Pod 接线错误 {lower} → {upper}")
            links[lower, port, upper, remote] = (rate, rail)
        counts[kind] += 1
    for vrf, a, as_a, ip_a, b, as_b, ip_b, prefix, vlan, p, q, speed in peers[1:]:
        link = a, p, b, q
        require(link in links and links[link][0] == speed, f"BGP 邻居与物理线不匹配 {a} → {b}")
        rail = links[link][1]
        allowed = range(cfg.rails) if rail == "" else (rail,)
        plane = physical[a][1]
        require(plane == physical[b][1] and vrf.startswith(plane+"-R") and int(vrf[3:]) in allowed,
                f"会话越过允许的轨道或平面 {a} → {b} {vrf}")
        require((link, vrf) not in sessions and as_a != as_b and ip_a != ip_b and
                ip_b in IPv4Network((ip_a, prefix), strict=False), f"BGP 邻居无效 {a} → {b}")
        sessions.add((link, vrf))
    scale = cfg.pods * cfg.planes
    require(counts["access"] == cfg.nodes*cfg.rails*cfg.planes and
            counts["leaf-spine"] == scale*cfg.leaves*cfg.spines and
            counts["spine-core"] == scale*cfg.spines*cfg.cores and
            counts["core-core"] == (0 if direct else cfg.planes*cfg.spines*cfg.cores), "物理链路数量不匹配")
    require(len(sessions) == counts["leaf-spine"] + (counts["spine-core"]+counts["core-core"])*cfg.rails,
            "BGP 邻居数量不匹配")
    require(len(pairs)-1 == cfg.nodes*cfg.rails*(cfg.planes-1), "双端口地址对缺失")

    access = cfg.nodes//cfg.pods*cfg.rails*cfg.access_rate
    report = dict(model="GoRoCE" if cfg.cores else cfg.model, nodes=cfg.nodes, hcas=cfg.nodes*cfg.rails,
                  hcas_per_node=cfg.rails, pods=cfg.pods, planes=scale,
                  planes_per_pod=cfg.planes,
                  pod_planes=[f"POD{p+1}-{side}" for p in range(cfg.pods) for side in "AB"[:cfg.planes]],
                  switches=dict(leaf=scale*cfg.leaves, spine=scale*cfg.spines,
                                core=(cfg.planes if direct else scale)*cfg.cores),
                  links={k: counts[k] for k in ("access", "leaf-spine", "spine-core")},
                  vlan_count=scale*cfg.leaves, bgp_sessions=len(sessions),
                  host_prefixes=len(pairs)-1, host_route_origins=2*(len(pairs)-1),
                  access_gbps_per_pod_plane=access, layout=asdict(cfg), warnings=[])
    warnings = report["warnings"]
    if cfg.planes == 1:
        warnings.append("单端口模型，接入 Leaf 故障时受影响端点没有同轨备用口")
    if cfg.spines:
        fan_in = min(cfg.down, cfg.nodes//cfg.pods)*cfg.access_rate
        fan_out = cfg.spines*cfg.fabric_rate
        report["max_leaf_oversubscription"] = round(fan_in/fan_out, 4)
        if fan_in > fan_out:
            warnings.append(f"单 Leaf 接入峰值 {fan_in}G 超过上联 {fan_out}G")
    if cfg.cores:
        report["links"]["core-core"] = counts["core-core"]
        report["inter_pod"] = dict(model=cfg.inter_pod, switch_hops=5 if direct else 6,
                                    links=cfg.planes*cfg.spines*cfg.cores)
        normal = cfg.spines*cfg.cores*cfg.core_rate
        remaining = cfg.spines*(cfg.cores-1)*cfg.core_rate
        report["core_egress_gbps"] = dict(per_plane=normal, both_planes=normal*2,
                                           affected_plane_after_core_loss=remaining,
                                           total_after_core_loss=normal+remaining,
                                           total_after_plane_loss=normal)
        if access > normal:
            warnings.append(f"跨 Pod 出口收敛比 {access/normal:.3g}:1，按单方向和故障余量核对业务峰值")
    used = Counter(device for device, _ in occupied if device in physical)
    switches = [["name", "role", "plane", "pod", "ports", "used", "free", "port_spec"]]
    specs = Counter()
    for name, (role, plane, pod, total) in physical.items():
        spec = port_spec(cfg, role, pod)
        switches.append([name, role, plane, pod, total, used[name], total-used[name], spec])
        specs[role, total, used[name], spec] += 1
    report["port_specs"] = [
        dict(role=role, count=count, ports=total, used=n, free=total-n, port_spec=spec)
        for (role, total, n, spec), count in sorted(specs.items(), key=lambda item: ("leaf", "spine", "core").index(item[0][0]))]
    return report, switches


def verify(path, binary):
    if binary:
        command = [str(binary.resolve())]
    elif (ROOT/"go.mod").is_file() and shutil.which("go"):
        command = ["go", "run", "./cmd/goroce"]
    else:
        command = ["goroce"]
    result = subprocess.run([*command, "check", "-inventory", str(path.resolve())],
                            cwd=ROOT, text=True, capture_output=True)
    require(result.returncode == 0, "GoRoCE 校验失败\n"+(result.stderr or result.stdout).strip())
    return result.stdout.strip()


def custom(args):
    model = args.model
    _, leaf, spine = PROFILES[model]
    rails = 8 if args.hcas_per_node is None else args.hcas_per_node
    require(rails > 0, "--hcas-per-node 必须为正数")
    nodes = args.nodes
    if args.hcas is not None:
        require(args.hcas > 0 and args.hcas % rails == 0,
                f"HCA 总数 {args.hcas} 必须是每台 {rails} 张卡的正整数倍")
        require(nodes is None or nodes*rails == args.hcas,
                f"数量冲突，{nodes} 台 × {rails} 张卡与 {args.hcas} 张 HCA 不一致")
        nodes = args.hcas//rails
    require(nodes is not None, "请指定 --nodes 服务器数或 --hcas 物理卡总数")
    if model == "dual-pod-ha" and nodes*rails > 4096 and args.spine is None:
        spine = "128x100G+16x400G"
    cfg = size(model, nodes, rails, args.leaf or leaf, args.spine or spine,
               args.core, args.leaf_uplinks, args.spine_uplinks, args.inter_pod)
    dest = args.out or ROOT/"build"/"topologies"/("goroce" if cfg.cores else model)
    if not args.check_only:
        require(not dest.exists(), f"输出目录已存在 {dest}，请用 --out 选择新目录")
        dest.parent.mkdir(parents=True, exist_ok=True)
    sections, peers, cables, pairs, physical = generate(cfg, custom=True)
    report, switches = audit(cfg, peers, cables, pairs, physical)
    with tempfile.TemporaryDirectory(dir=None if args.check_only else dest.parent) as tmp:
        folder = Path(tmp)/"result"
        folder.mkdir()
        path = folder/"plan.yaml"
        path.write_text(inventory(cfg, sections), encoding="utf-8")
        report["goroce_check"] = verify(path, args.goroce)
        result = json.dumps(report, ensure_ascii=False, indent=2)
        if not args.check_only:
            write_csv(folder/"cabling.csv", cables)
            write_csv(folder/"switches.csv", switches)
            if len(peers) > 1:
                write_csv(folder/"bgp.csv", peers)
            if len(pairs) > 1:
                write_csv(folder/"failover.csv", pairs)
            (folder/"summary.json").write_text(result+"\n", encoding="utf-8")
            folder.rename(dest)
    if args.json:
        print(result)
    else:
        sw = report["switches"]
        print(f"校验通过 · {report['model']} · {nodes} 台服务器 · {report['hcas']} 张 HCA · {report['links']['access']} 个接入口")
        print(f"Leaf {sw['leaf']} · Spine {sw['spine']} · Core {sw['core']} · "
              f"VLAN {report['vlan_count']} · eBGP {report['bgp_sessions']} · 物理链路 {len(cables)-1}")
        for spec in report["port_specs"]:
            print(f"{spec['role'].title()} × {spec['count']} 台 · 每台 {spec['ports']} 口 · "
                  f"{spec['port_spec']} · 已用 {spec['used']}，空闲 {spec['free']}")
        if cfg.cores:
            print("跨 Pod · " + cfg.inter_pod)
            print("Pod 平面 · " + " / ".join(report["pod_planes"]))
            bw = report["core_egress_gbps"]
            print(f"跨 Pod 单向出口 {bw['both_planes']/1000:g} Tb/s · "
                  f"单 Core 故障 {bw['total_after_core_loss']/1000:g} Tb/s · "
                  f"单个 Pod 平面故障 {bw['total_after_plane_loss']/1000:g} Tb/s")
        for warning in report["warnings"]:
            print("提示 · "+warning)
        if not args.check_only:
            print(f"输出目录 {dest}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--combined", action="store_true", help="print all seven demo environments")
    mode.add_argument("--showcase", action="store_true", help="print all six AI environments, or four with --inter-pod")
    mode.add_argument("--profile", choices=(*NAMES, "goroce", "goroce1", "goroce2", "goroce3"), type=str.lower, help="print one fixed example")
    mode.add_argument("--model", choices=(*NAMES, "goroce"), type=str.lower, help="按输入规格生成并检查拓扑")
    parser.add_argument("--inter-pod", choices=("core-core", "core-spine"),
                        help="双 Pod 互联，默认两侧 Core 对接，可选 Z1 Core 直连 Z2 Spine")
    parser.add_argument("--csv-dir", type=Path, help="export fixed example CSV files")
    group = parser.add_argument_group("自定义拓扑，配合 --model")
    group.add_argument("--nodes", type=int, help="服务器总数")
    group.add_argument("--hcas", type=int, help=f"物理 HCA 总数，双口卡只计一张，GoRoCE 上限 {MAX_GOROCE_HCAS}")
    group.add_argument("--hcas-per-node", type=int, help="每台 HCA 张数，默认 8")
    for role in ("leaf", "spine", "core"):
        group.add_argument("--"+role, help="端口数×速率，比如 64x100G 或 64x100G+4x400G")
    group.add_argument("--leaf-uplinks", type=int, help="同速 Leaf 中的上联口数，默认一半")
    group.add_argument("--spine-uplinks", type=int, help="双 Pod 同速 Spine 中的上联口数，默认 4")
    group.add_argument("--out", type=Path, help="新的输出目录")
    group.add_argument("--check-only", action="store_true", help="只校验，不写入输出目录")
    group.add_argument("--json", action="store_true", help="输出 JSON 校验报告")
    group.add_argument("--goroce", type=Path, help="指定已编译的 GoRoCE 二进制文件")
    args = parser.parse_args()
    if args.model == "goroce":
        args.model = "dual-pod-ha"
    try:
        if args.inter_pod:
            require(args.model == "dual-pod-ha" or args.profile in ("dual-pod-ha", "goroce") or
                    args.showcase or args.combined, "--inter-pod 仅适用于双 Pod")
        if args.model:
            require(args.csv_dir is None, "--model 使用 --out 指定输出目录")
            custom(args)
        else:
            require(not args.check_only and not args.json and all(v is None for v in
                    (args.nodes, args.hcas, args.hcas_per_node, args.leaf, args.spine, args.core,
                     args.leaf_uplinks, args.spine_uplinks, args.out, args.goroce)),
                    "自定义参数需同时指定 --model")
            examples(args)
    except (OSError, ValueError) as exc:
        if args.json:
            parser.exit(2, json.dumps({"error": str(exc)}, ensure_ascii=False)+"\n")
        parser.error(str(exc))


if __name__ == "__main__":
    main()
