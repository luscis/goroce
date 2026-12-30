"""Regenerate the three HCA-sized YAML examples beside this script."""
import argparse
from pathlib import Path


def sections(cards, pods, combined=False):
    total = 256 * cards * pods
    prefix = str(total) if combined else ""
    offset = {512: 0, 2048: 2, 4096: 4}[total] if combined else 0
    switches, links, hosts, networks = [], [], [], []

    def switch(name, role, plane, ports, pod=None):
        scope = f", pod: {pod}" if pod else ""
        switches.append(f"  - {{name: {name}, role: {role}, plane: {plane}, ports: {ports}, naming: nexus-nxos{scope}}}")

    def link(lower, port, upper, remote):
        links.append(f"  - {{leaf: {lower}, leafport: {port}, spine: {upper}, spineport: {remote}}}")

    if pods == 2:
        switch("core-01", "core", "shared", 64)
    for p in range(pods):
        pod = f"pod-{p+1:02}" if not combined else f"hca-{total}-pod-{p+1:02}"
        number = prefix + (str(p+1) if pods == 2 else "")
        group = f"{prefix}-" if prefix else ""
        nodes = [f"node-{group}{p*256+i+1:03}" for i in range(256)]
        for side, plane in enumerate("ab"):
            spines = [f"spine-{plane}{number}{j+1:02}" for j in range(16)]
            for j, spine in enumerate(spines):
                # In the two-Pod plan each Spine needs a dedicated 65th port.
                switch(spine, "spine", plane.upper(), 65 if pods == 2 else 64, pod)
                if pods == 2:
                    link(spine, 65, "core-01", p*32 + side*16 + j+1)
            for i in range(8 * (cards // 2)):
                leaf = f"leaf-{plane}{number}{i+1:02}"
                switch(leaf, "leaf", plane.upper(), 64, pod)
                for j in range(32):
                    link(leaf, 33+j, spines[j//2], 2*i + j%2 + 1)
            for r in range(side, cards, 2):
                tag = 120+r
                networks.extend([
                    f'  - pod: {pod}', f'    rail: "{r}"', f'    vlan: {tag}',
                    f'    subnet: 10.{tag}.{offset+2*p}.0/23',
                    f'    spines: [{", ".join(spines)}]',
                    '    addresses:',
                ])
                for i, node in enumerate(nodes):
                    # Two groups of 128 addresses per /23. Leave room for gateways.
                    ip = f"10.{tag}.{offset+2*p+i//128}.{i%128+1}"
                    networks.append(f"      {node}: {ip}")
        for i, node in enumerate(nodes):
            hosts.append(f"  - name: {node}")
            if combined:
                hosts.append(f"    spec: {{hcas: {cards}}}")
            hosts.append("    connections:")
            for r in range(cards):
                plane = "ab"[r % 2]
                leaf = f"leaf-{plane}{number}{8*(r//2)+i//32+1:02}"
                bus = (65, 129)[r] if cards == 2 else 17+r*32
                card = plane if cards == 2 else r
                hosts.append(f'      - {{card: hca-{card}, rail: "{r}", netdev: enp{bus}s0f0, '
                             f'port: 1, leaf: {leaf}, leafport: {i%32+1}}}')
    return dict(switches=switches, uplinks=links, hosts=hosts, railnetworks=networks)


def inventory(profiles):
    combined = len(profiles) > 1
    cards, pods = profiles[0]
    total = cards * pods * 256
    name = "fabric-01-demo" if cards == 2 else f"hca-{total}"
    lines = ["name: hca-examples"] if combined else [f"name: {name}", f"serverdefaults: {{hcas: {cards}}}"]
    parts = [sections(c, p, combined) for c, p in profiles]
    for section in parts[0]:
        lines.append(section + ":")
        for part in parts:
            lines.extend(part[section])
    return "\n".join(lines) + "\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--combined", action="store_true", help="print one inventory with three isolated environments")
    profiles = [(2, 1), (8, 1), (8, 2)]
    if parser.parse_args().combined:
        print(inventory(profiles), end="")
    else:
        for cards, pods in profiles:
            path = Path(__file__).with_name(f"hca-{256*cards*pods}.yaml")
            path.write_text(inventory([(cards, pods)]))
