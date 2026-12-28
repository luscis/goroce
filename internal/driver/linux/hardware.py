# Read-only snapshot of logical CPUs, usable memory and mounted local filesystems.
import json
import os
import pathlib
import time


def proc(name):
    try:
        return pathlib.Path("/proc", name).read_text(errors="replace").splitlines()
    except OSError:
        return []


def cpu_ticks():
    for line in proc("stat"):
        if line.startswith("cpu "):
            # Guest times are already included in the user and nice counters.
            ticks = [int(v) for v in line.split()[1:9] if v.isdigit()]
            if len(ticks) == 8:
                return sum(ticks), ticks[3] + ticks[4]


def hardware():
    before = cpu_ticks()
    info = dict(CPUs=os.cpu_count(), Hostname=os.uname().nodename)
    for line in proc("cpuinfo"):
        key, _, value = line.partition(":")
        if key.strip() in ("model name", "Hardware"):
            info["CPUModel"] = value.strip()
            break
    for line in proc("meminfo"):
        fields = line.split()
        if len(fields) >= 2 and fields[0] in ("MemTotal:", "MemAvailable:"):
            if fields[1].isdigit():
                info[fields[0][:-1]] = int(fields[1]) * 1024

    # Count bind mounts and subvolumes just once. Exclude network and tmpfs mounts.
    seen = set()
    disks = []
    for line in proc("self/mounts"):
        fields = line.split()
        if len(fields) < 3:
            continue
        source, mount, kind = fields[:3]
        if not source.startswith("/dev/") and not (mount == "/" and kind == "overlay"):
            continue
        mount = mount.replace(r"\040", " ").replace(r"\134", "\\")
        try:
            device = os.stat(mount).st_dev
            if device in seen:
                continue
            fs = os.statvfs(mount)
        except OSError:
            continue
        if fs.f_blocks and not fs.f_flag & os.ST_RDONLY:
            seen.add(device)
            disks.append(dict(Mount=mount, Total=fs.f_blocks * fs.f_frsize,
                              Free=fs.f_bfree * fs.f_frsize))
    info["Disks"] = disks
    if before:
        time.sleep(0.15)
        after = cpu_ticks()
        if after and after[0] > before[0]:
            idle = (after[1] - before[1]) / (after[0] - before[0])
            if 0 <= idle <= 1:
                info["CPUBusy"] = round(100 * (1 - idle), 1)
    return info
