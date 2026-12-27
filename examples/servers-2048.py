"""Generate a dual-plane demo inventory as JSON, a YAML-compatible document."""
import argparse
import json
import sys


def inventory(rails):
    planes = ("a", "b")
    leaf_count, downlinks, spine_count = 64, 32, 32
    switches, hosts, uplinks = [], [], []

    def leaf_name(rail, index):
        plane = planes[rail % 2]
        if rails == 2:
            return f"leaf-{plane}{index}"
        return f"leaf-{plane}{rail}-{index:02d}"

    def switch(name, plane, role, ports):
        switches.append({
            "name": name,
            "plane": plane.upper(),
            "role": role,
            "ports": ports,
            "naming": "nexus-nxos",
        })

    # Each spine connects to all leaves in its own plane, across all its rails.
    for plane in planes:
        for spine in range(spine_count):
            switch(f"spine-{plane}{spine}", plane, "spine", leaf_count * (rails // 2))
    for rail in range(rails):
        plane = planes[rail % 2]
        for leaf in range(leaf_count):
            name = leaf_name(rail, leaf)
            switch(name, plane, "leaf", downlinks + spine_count)
            for spine in range(spine_count):
                uplinks.append({
                    "leaf": name,
                    "leafport": downlinks + spine + 1,
                    "spine": f"spine-{plane}{spine}",
                    "spineport": (rail // 2) * leaf_count + leaf + 1,
                })

    for index in range(leaf_count * downlinks):
        leaf, slot = divmod(index, downlinks)
        hosts.append({
            "name": f"node-{index + 1:03d}",
            "connections": [
                {
                    "card": f"hca-{rail}",
                    "rail": str(rail),
                    "netdev": f"enp{65 + rail * 64}s0f0" if rails == 2 else f"enp{17 + rail * 32}s0f0",
                    "port": 1,
                    "leaf": leaf_name(rail, leaf),
                    "leafport": slot + 1,
                }
                for rail in range(rails)
            ],
        })
    return {
        "name": "dual-plane-2048" if rails == 2 else "dual-plane-2048-8rail",
        "serverdefaults": {"cpus": 32, "memorygib": 128, "diskgib": 512, "hcas": rails},
        "switches": switches,
        "hosts": hosts,
        "uplinks": uplinks,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--rails", type=int, choices=(2, 8), default=8)
    json.dump(inventory(parser.parse_args().rails), sys.stdout, indent=2)
    print()
