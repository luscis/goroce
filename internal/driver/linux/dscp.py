# Shared by the read-only collector and the confirmed PF writer.
import re


# RoCE LAG exposes a shared mlx5_bond_N device instead of mlx5_N.
def mlx5_device(name):
    return re.fullmatch(r"mlx5_(?:bond_)?[0-9]+", name) is not None


def dscp_priorities(text):
    mapping = {}
    for line in text.splitlines():
        match = re.fullmatch(r"\s*prio:\s*([0-7])\s+dscp:\s*([0-9, \t]+)", line, re.I)
        if not match:
            continue
        priority = int(match[1])
        for value in match[2].strip().rstrip(",").split(","):
            value = value.strip()
            if not value.isdigit() or len(value) > 2 or int(value) > 63:
                return {}
            dscp = int(value)
            if mapping.get(dscp, priority) != priority:
                return {}
            mapping[dscp] = priority
    return mapping
