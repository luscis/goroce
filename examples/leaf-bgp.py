"""Generate the design workbook for the physical cabling in hca-4096.yaml.

Run with Python 3, PyYAML and XlsxWriter. The current railnetworks address
assignments are deliberately replaced in the workbook only.
"""
from collections import defaultdict
from ipaddress import IPv4Network, IPv4Address
from pathlib import Path

import xlsxwriter
import yaml

ROOT = Path(__file__).resolve().parent
OUT = ROOT.parent / "docs" / "dual-pod-leaf-bgp.xlsx"


def check(ok, message):
    if not ok:
        raise ValueError(message)


def plan():
    data = yaml.safe_load((ROOT / "hca-4096.yaml").read_text(encoding="utf-8"))
    switches = {sw["name"]: sw for sw in data["switches"]}
    check(len(switches) == len(data["switches"]) == 194, "switch count")
    check(len(data["hosts"]) == 512, "host count")
    ports = set()
    links = defaultdict(list)
    attached = defaultdict(list)

    def occupy(name, port):
        check(1 <= port <= switches[name]["ports"] and (name, port) not in ports,
              f"invalid or duplicate port {name}/{port}")
        ports.add((name, port))

    for u in data["uplinks"]:
        occupy(u["leaf"], u["leafport"])
        occupy(u["spine"], u["spineport"])
        links[u["leaf"], u["spine"]].append((u["leafport"], u["spineport"]))
    for host in data["hosts"]:
        cards = host["connections"]
        check({int(c["rail"]) for c in cards} == set(range(8)) and len(cards) == 8, host["name"])
        for c in cards:
            occupy(c["leaf"], c["leafport"])
            attached[c["leaf"]].append((c["leafport"], host["name"], c))
    check(len(ports) == sum(s["ports"] for s in switches.values()), "incomplete wiring")

    groups, devices, vlans, hcas, access, transit = [], [], [], [], [], []
    used = set()

    def assign(ip):
        check(ip not in used, f"duplicate IP {ip}")
        used.add(ip)
        return str(ip)

    def device(name, role, index, asn, pod="", plane="shared"):
        sw = switches[name]
        check((sw.get("pod", ""), sw["plane"], sw["role"]) == (pod, plane, role), name)
        rid = assign(IPv4Address("10.128.36.0") + index)
        devices.append([name, role, pod or "共享", plane, asn, rid, {"core": 256, "spine": 40, "leaf": 16}[role]])

    for k in range(2):
        device(f"core-0{k+1}", "core", 193+k, 65000)

    for p in range(2):
        pod = f"pod-0{p+1}"
        for side, plane in enumerate("AB"):
            block = 2*p + side
            suffix = plane.lower() + str(p+1)
            spine_as = 65011 + 10*p + side
            spines = [f"spine-{suffix}{j+1:02}" for j in range(16)]
            for j, spine in enumerate(spines):
                device(spine, "spine", 129+16*block+j, spine_as, pod, plane)
            for q in range(4):
                rail = 2*q + side
                vrf = f"ROCE-R{rail}"
                pool = IPv4Network(f"10.128.{8*block+2*q}.0/23")
                vlan0 = 1000*(p+1) + 100*(side+1) + 8*q + 1
                groups.append([pod, plane, rail, vrf, f"{vlan0}–{vlan0+7}", str(pool),
                               f"{spines[0]} … {spines[-1]}", spine_as, 3000+rail])
                for g, net in enumerate(pool.subnets(new_prefix=26)):
                    i = 8*q + g
                    leaf = f"leaf-{suffix}{i+1:02}"
                    idx = 32*block+i+1
                    device(leaf, "leaf", idx, 65100+idx, pod, plane)
                    vlan = vlan0+g
                    gw = assign(net[1])
                    vlans.append([pod, plane, rail, leaf, vlan, str(net), gw, str(net[20]),
                                  str(net[51]), str(net[2]), str(net[17]), vrf])
                    check(len(attached[leaf]) == 32, leaf)
                    for port, name, c in sorted(attached[leaf]):
                        check(int(c["rail"]) == rail and 1 <= port <= 32, name)
                        check(name == f"node-{256*p+32*g+port:03}", name)
                        hcas.append([name, rail, c["card"], c["netdev"], leaf, port, vlan,
                                     assign(net[19+port]) + "/26", gw, vrf, pod, plane])
                    for j, spine in enumerate(spines):
                        pair = sorted(links[leaf, spine])
                        check(pair == [(33+2*j+t, 1+2*i+t) for t in range(2)], (leaf, spine))
                        access.append([leaf, f"{33+2*j}–{34+2*j}", gw, 65100+idx, spine,
                                       f"{1+2*i}–{2+2*i}", assign(net[2+j]), spine_as,
                                       vlan, str(net), vrf, pod, plane])
                for j, spine in enumerate(spines):
                    for k in range(2):
                        core = f"core-0{k+1}"
                        port = block*16+j+1
                        check(links[spine, core] == [(65+k, port)], (spine, core))
                        base = IPv4Address("10.128.32.0") + 128*rail + 64*p + 4*j + 2*k
                        transit.append([spine, 65+k, assign(base), spine_as, core, port,
                                        assign(base+1), 65000, 3000+rail, f"{base}/31", vrf, pod, plane])
    check(len({v[4] for v in vlans}) == 128, "duplicate VLAN")
    check(len({(h[0], h[3]) for h in hcas}) == 4096, "duplicate HCA")
    check(len(access) == 2048 and len(transit) == 512, "session count")
    check(len(used) == 4096+128+2048+1024+194, "address count")
    return groups, sorted(devices), vlans, sorted(hcas), access, transit


def workbook():
    groups, devices, vlans, hcas, access, transit = plan()
    with xlsxwriter.Workbook(OUT) as book:
        title = book.add_format(dict(bold=True, font_color="white", bg_color="#143454", font_size=15, valign="vcenter", indent=1))
        note = book.add_format(dict(font_color="#17445A", bg_color="#DCF2F1", valign="vcenter", indent=1))
        head = book.add_format(dict(bold=True, font_color="white", bg_color="#116F75", valign="vcenter", indent=1))
        bands = [book.add_format(dict(bg_color=color, font_color="#183653", valign="vcenter", indent=1))
                 for color in ("#FFFFFF", "#EDF4FA")]

        def sheet(name, caption, fields, widths, rows, frozen=2):
            ws = book.add_worksheet(name)
            ws.hide_gridlines(2)
            ws.set_tab_color("#126D78" if name != "HCA" else "#EB9246")
            ws.set_row(0, 36)
            ws.set_row(1, 28)
            ws.set_row(2, 26)
            ws.merge_range(0, 0, 0, len(fields)-1, f"双 Pod  /  {name}     {len(rows):,} 条", title)
            ws.merge_range(1, 0, 1, len(fields)-1, caption, note)
            ws.write_row(2, 0, fields, head)
            for i, width in enumerate(widths):
                ws.set_column(i, i, width)
            for i, row in enumerate(rows, 3):
                check(len(fields) == len(row) == len(widths), name)
                ws.set_row(i, 21)
                ws.write_row(i, 0, row, bands[i % 2])
            ws.autofilter(2, 0, len(rows)+2, len(fields)-1)
            ws.freeze_panes(3, frozen)
            ws.set_landscape()
            ws.fit_to_pages(1, 0)
            ws.repeat_rows(0, 2)

        sheet("轨道总览", "4096 HCA  ·  每行 8 台 Leaf，业务地址池拆为 8 个 /26。仅为设计，未下发。设备名采用独立清单。",
              ["Pod", "平面", "Rail", "VRF", "业务 VLAN", "地址池", "上联 Spine", "Spine AS", "互联标签"],
              [15, 10, 10, 16, 18, 22, 34, 16, 15], groups)
        sheet("Leaf 子网", "网关为 Leaf SVI。每个 VLAN 只连接本 Leaf 的 32 张 HCA 和 16 个 Spine SVI。",
              ["Pod", "平面", "Rail", "Leaf", "VLAN", "子网", "网关", "HCA 首址", "HCA 末址", "Spine 首址", "Spine 末址", "VRF"],
              [14, 10, 10, 17, 11, 22, 18, 18, 18, 18, 18, 15], vlans, 4)
        sheet("HCA", "按服务器名筛选查看八张卡。网关只用于本轨道的远端子网，不覆盖管理默认路由。",
              ["服务器", "Rail", "卡", "网口", "Leaf", "接入口", "VLAN", "HCA 地址", "网关", "VRF", "Pod", "平面"],
              [16, 10, 12, 18, 17, 12, 11, 22, 18, 15, 14, 10], hcas)
        sheet("路由设备", "Router ID 按设备唯一。邻居数按所有 VRF 合计，两侧合计为实际会话数的两倍。",
              ["设备", "角色", "Pod", "平面", "本地 AS", "Router ID", "邻居数"],
              [21, 15, 15, 12, 15, 21, 15], devices)
        sheet("Leaf-Spine", "每行一个单跳 eBGP 邻居。两条线按顺序配对并组成独立 LACP 聚合，只放行所列业务 VLAN。",
              ["Leaf", "上联口", "Leaf IP", "Leaf AS", "Spine", "下联口", "Spine IP", "Spine AS", "VLAN", "子网", "VRF", "Pod", "平面"],
              [17, 13, 18, 14, 18, 13, 18, 14, 11, 22, 15, 14, 10], access)
        sheet("Spine-Core", "每行一个 /31 和一条 eBGP 会话。每条物理线承载同平面四个带标签的三层子接口，标签只在该链路有效。",
              ["Spine", "上联口", "Spine IP", "Spine AS", "Core", "下联口", "Core IP", "Core AS", "标签", "点对点子网", "VRF", "Pod", "平面"],
              [18, 13, 18, 14, 16, 13, 18, 14, 11, 22, 15, 14, 10], transit)
    print(OUT)


if __name__ == "__main__":
    workbook()
