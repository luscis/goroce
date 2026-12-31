#!/usr/bin/env python3
"""Compare five 2,048-HCA plans and size dual-Pod expansion to 8,192 HCAs."""
import argparse
import csv
import json
import subprocess
import sys
from collections import Counter
from pathlib import Path

import xlsxwriter

ROOT = Path(__file__).resolve().parents[1]
MODELS = {
    "RoFT": ["roft", "--spine", "64x100G"],
    "Rail-only": ["rail-only", "--leaf", "256x100G"],
    "HPN": ["hpn", "--spine", "64x100G"],
    "GoRoCE1": ["goroce", "--inter-pod", "core-core"],
    "GoRoCE2": ["goroce", "--inter-pod", "core-spine"],
}
ITEMS = [
    "单口 HCA · 100G", "双口 HCA · 2 × 100G", "交换机 · 64 × 100G",
    "交换机 · 256 × 100G", "Spine · 64 × 100G + 4 × 400G", "Core · 64 × 400G",
    "100G 接入链路", "100G Leaf–Spine 链路", "400G 本地链路", "400G 跨 Pod 链路",
]


def rows(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(f))


def measure(folder):
    report = json.loads((folder / "summary.json").read_text())
    sw = {r["name"]: r for r in rows(folder / "switches.csv")}
    wires = rows(folder / "cabling.csv")
    counts = Counter(r["kind"] for r in wires)
    dual = counts["access"] == 4096
    cross = [r for r in wires if r["kind"] != "access" and
             sw[r["local"]]["pod"] != sw[r["remote"]]["pod"]]
    zones = report["pods"] == 2
    assert (report["nodes"], report["hcas"]) == (256, 2048)
    assert len(cross) == (256 if zones else 0)
    assert all(int(r["gbps"]) == (100 if r["kind"] in ("access", "leaf-spine") else 400)
               for r in wires)
    units = Counter((r["role"], int(r["ports"])) for r in sw.values())
    bom = [0 if dual else 2048, 2048 if dual else 0,
           units["leaf", 64]+units["spine", 64], units["leaf", 256],
           units["spine", 68], units["core", 64], counts["access"], counts["leaf-spine"],
           counts["spine-core"]+counts["core-core"]-len(cross), len(cross)]
    assert sum(bom[2:6]) == len(sw) and sum(bom[6:]) == len(wires)
    capacity = report["core_egress_gbps"]["both_planes"]/1000 if zones else bom[6]/20
    assert not zones or capacity == sum(int(r["gbps"]) for r in cross)/1000
    endpoints = {r[k] for r in cross for k in ("local", "remote")}
    # Physical port line rate, counted once at the switch end of each port.
    port_units = sum(n*w for n, w in zip(bom[2:6], [64, 256, 80, 256]))
    metrics = [*report["switches"].values(), len(sw), len(wires), report["bgp_sessions"],
               port_units, len(endpoints), bom[6]/10, capacity, 102.4,
               report.get("inter_pod", {}).get("switch_hops", 3 if bom[7] else 1),
               0 if dual else 32 if bom[7] else 256]
    return bom, metrics


def workbook(path, data, reports):
    with xlsxwriter.Workbook(path) as book:
        title = book.add_format(dict(bg_color="#112E46", font_color="white", font_size=15,
                                     bold=True, valign="vcenter", indent=1))
        header = book.add_format(dict(bg_color="#176968", font_color="white", bold=True,
                                      align="center", valign="vcenter"))
        note = book.add_format(dict(font_color="#385469", text_wrap=True, valign="vcenter", indent=1))
        label = book.add_format(dict(font_color="#163852", bg_color="#EAF2F6", valign="vcenter", indent=1))
        number = book.add_format(dict(num_format="#,##0", align="center", valign="vcenter"))
        rate = book.add_format(dict(num_format="#,##0.0", align="center", valign="vcenter"))
        price = book.add_format(dict(bg_color="#FFF0C4", font_color="#124F93", num_format="#,##0.00", valign="vcenter"))
        total = book.add_format(dict(bg_color="#D9F3EE", bold=True, num_format="#,##0.00", valign="vcenter"))
        for tab, desc in [("规模与性能", "01   /   2,048 张 HCA · 256 台服务器 · 每台 8 轨"),
                          ("采购测算", "02   /   设备与链路数量 · 金额按输入单价计算")]:
            sh = book.add_worksheet(tab)
            sh.hide_gridlines(2)
            sh.set_landscape()
            sh.fit_to_pages(1, 1)
            sh.freeze_panes(3, 1)
            sh.set_default_row(24)
            sh.set_column("A:A", 37)
            sh.set_column("B:G", 16)
            sh.set_row(0, 36)
            cost = tab == "采购测算"
            end = 6 if cost else 5
            sh.merge_range(0, 0, 0, end, desc, title)
            hint = ("黄色列填写同币种单价，缺报价时保留空白。无需采购的项目可填 0。链路单价含两端光模块及线缆。" if cost
                    else "同轨单向理论值，假设无阻塞、流量均衡、双口可并发。对分按前 128 台向后 128 台发送。")
            sh.merge_range(1, 0, 1, end, hint, note)
            sh.set_row(1, 35)
            sh.write_row(2, 0, ["物料" if cost else "指标", *data] + (["单价"] if cost else []), header)
            labels = ITEMS if cost else [
                "Leaf / 台", "Spine / 台", "Core / 台", "交换机合计 / 台", "物理链路 / 条",
                "eBGP 邻接 / 对", "交换机额定端口容量 / 100G 当量", "跨 Pod 链路涉及交换机 / 台",
                "全网单向接入上限 / Tb/s", "单向对分上限 / Tb/s", "每卡限 100G 时对分上限 / Tb/s",
                "跨组路径交换机数 / 台", "单 Leaf 故障失去同轨路径的 HCA"]
            for i, text in enumerate(labels, 3):
                sh.write(i, 0, text, label)
                for j, (bom, metrics) in enumerate(data.values(), 1):
                    sh.write(i, j, (bom if cost else metrics)[i-3], rate if not cost and 11 <= i <= 13 else number)
                if cost:
                    sh.write_blank(i, 6, None, price)
            if cost:
                for i, (name, lo, hi) in enumerate([("交换机与链路", 6, 13), ("含 HCA 总计", 4, 13)], 13):
                    sh.write(i, 0, name, label)
                    for j, col in enumerate("BCDEF", 1):
                        q, u = f"{col}{lo}:{col}{hi}", f"$G{lo}:$G{hi}"
                        sh.write_formula(i, j, f'=IF(SUMPRODUCT(--({q}>0),--ISNUMBER({u}))=COUNTIF({q},">0"),SUMPRODUCT({q},{u}),"待报价")', total, "待报价")
                sh.data_validation("G4:G13", {"validate":"decimal", "criteria":">=", "value":0})
                notes = ["单价需按实际规格询价。64 × 100G 的 Leaf 和 Spine 暂按同价，256 × 100G 需确认端口和交换容量。",
                         "GoRoCE1 比 GoRoCE2 增加 8 台 Core 和 256 条本地 400G 线。两者跨 Pod 链路各 256 条。",
                         "不含机柜、电力、服务、税费和备件。若有源线缆已含收发器，请勿重复计价。"]
            else:
                notes = ["GoRoCE1 使用 Core2Core，GoRoCE2 使用 Z1 Core2Spine。两者单 Core 故障后均剩 89.6 Tb/s，单侧失效剩 51.2 Tb/s。",
                         "双口方案的失效接管依赖另一侧可用、成功撤路和端点恢复。整卡故障使该卡的两个端口同时失效。",
                         "100G 当量按交换机额定端口折算，含预留口。Rail-only 单机 256 × 100G 为逻辑规格。"]
            for i, text in enumerate(notes, len(labels)+6):
                sh.set_row(i, 34)
                sh.merge_range(i, 0, i, end, text, note)


        sh = book.add_worksheet("单台接口与扩容")
        sh.hide_gridlines(2)
        sh.set_landscape()
        sh.fit_to_pages(1, 1)
        sh.set_default_row(23)
        sh.set_column("A:H", 12)
        sh.set_column("I:I", 67)
        sh.freeze_panes(3, 2)
        sh.merge_range("A1:I1", "03   /   单台接口与双 Pod 扩容上限 · 8,192 张物理 HCA", title)
        sh.set_row(0, 36)
        sh.merge_range("A2:I2", "按可同时启用的接口计数。GoRoCE 每卡双口，跨 Pod 单向收敛比保持 2:1。面板笼位与端口拆分能力需另核。", note)
        sh.write_row(2, 0, ["方案", "HCA", "设备", "台数", "单台口数", "已用", "空闲", "额定 Tb/s", "接口编号、对端、数量与速率"], header)
        i = 3
        for (name, cards), report in reports.items():
            cfg = report["layout"]
            rates = {"leaf": cfg["down"]*cfg["access_rate"]+cfg["spines"]*cfg["fabric_rate"],
                     "spine": cfg["spine_down"]*cfg["fabric_rate"]+cfg["cores"]*cfg["core_rate"],
                     "core": cfg["core_ports"]*cfg["core_rate"]}
            for spec in report["port_specs"]:
                sh.write(i, 0, name, label)
                sh.write(i, 1, cards, number)
                sh.write(i, 2, spec["role"].title(), label)
                sh.write_row(i, 3, [spec[k] for k in ("count","ports","used","free")], number)
                sh.write(i, 7, rates[spec["role"]]/1000, rate)
                sh.write(i, 8, spec["port_spec"], note)
                i += 1
        sh.autofilter(2, 0, i-1, 8)
        i += 1
        sh.write_row(i, 0, ["方案", "HCA", "Leaf", "Spine", "Core", "交换机", "本地400G", "跨区400G", "跨 Pod 单向理论上限 · 正常 / 单 Core 故障 / 单侧故障"], header)
        for (name, cards), report in reports.items():
            if report["pods"] != 2:
                continue
            i += 1
            switches = report["switches"]
            links = report["links"]
            cross = report["inter_pod"]["links"]
            local = links["spine-core"] + links["core-core"] - cross
            sh.write(i, 0, name, label)
            sh.write_row(i, 1, [cards, *switches.values(), sum(switches.values()), local, cross], number)
            bw = report["core_egress_gbps"]
            sh.write(i, 8, "   /   ".join(f"{bw[k]/1000:g} Tb/s" for k in
                     ("both_planes", "total_after_core_loss", "total_after_plane_loss")), note)
        sh.merge_range(i+1, 0, i+1, 8, "2,048 卡时每台 GoRoCE Spine 的 33–64 口空闲。4,096 卡若沿用 4 个 400G 上联，出口仍为 102.4 Tb/s，收敛比为 4:1。", note)
        sh.merge_range(i+2, 0, i+2, 8, "8,192 卡时每台 Spine 需 128 个 100G 下联与 16 个 400G 上联。额定值为单台所有接口单向速率之和，单位 Tb/s。", note)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True, help="New directory for all five plans")
    parser.add_argument("--goroce", type=Path)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    data, reports = {}, {}
    for cards, spine in [(2048, None), (4096, "64x100G+8x400G"), (8192, "128x100G+16x400G")]:
        for name, spec in MODELS.items():
            if spine and spec[0] != "goroce":
                continue
            folder = args.out/str(cards)/name if spine else args.out/name
            cmd = [sys.executable, ROOT/"examples/ai-topologies.py", "--model", *spec,
                   "--hcas", str(cards), "--hcas-per-node", "8", "--out", folder]
            if spine:
                cmd.extend(["--spine", spine])
            if args.goroce:
                cmd.extend(["--goroce", args.goroce])
            subprocess.run(cmd, check=True)
            reports[name, cards] = json.loads((folder/"summary.json").read_text())
            if not spine:
                data[name] = measure(folder)
    workbook(args.out/"goroce-2048.xlsx", data, reports)
