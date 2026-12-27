# Local diagnostics. No invitation or controller credentials are required.
import json
import os
import pathlib
import shutil
import subprocess
import sys
import time

install = sys.argv[2] == "true"


def check_lldpd():
    def active(unit):
        return subprocess.run(["systemctl", "is-active", "--quiet", unit]).returncode == 0

    def admin(*cmd):
        args = (["sudo", "-n"] if os.geteuid() else []) + list(cmd)
        try:
            subprocess.run(args, stdin=subprocess.DEVNULL, check=True)
        except (OSError, subprocess.CalledProcessError):
            raise SystemExit("Ask an administrator to run: " + " ".join(cmd) +
                             " and retry as the collection user")

    cli = "/usr/sbin/lldpcli"
    installed = os.path.isfile(cli)
    if not shutil.which("systemctl"):
        print("lldpd:", "installed" if installed else "not installed", "systemctl unavailable")
        if install:
            raise SystemExit("Automatic lldpd setup requires systemd")
        return
    running = active("lldpd.service")
    enabled = subprocess.run(["systemctl", "is-enabled", "--quiet", "lldpd.service"],
                             stderr=subprocess.DEVNULL).returncode == 0
    print("lldpd:", "installed" if installed else "not installed",
          "active" if running else "inactive", "enabled" if enabled else "disabled")
    if active("lldpad.service") or active("lldpad.socket"):
        print("WARNING: lldpad is active. Check DCBX ownership. No service changes made.")
        return
    if not install:
        if not installed or not running:
            print("LLDP unavailable. Run goroce join --install-lldpd to install and enable lldpd.")
        return
    if not installed:
        release = {}
        for line in pathlib.Path("/etc/os-release").read_text().splitlines():
            key, _, val = line.partition("=")
            release[key] = val.strip().strip('"').strip("'")
        if release.get("ID") == "debian":
            admin("apt-get", "update")
            admin("apt-get", "install", "-y", "lldpd")
        elif release.get("ID") == "centos" and release.get("VERSION_ID", "").split(".")[0] == "9":
            admin("dnf", "install", "-y", "lldpd")
        else:
            raise SystemExit("Install lldpd and enable lldpd.service before onboarding")
    if not running or not enabled:
        admin("systemctl", "enable", "--now", "lldpd.service")
        print("lldpd: enabled and started")
        for _ in range(10):
            if subprocess.run([cli, "-f", "json0", "show", "neighbors"],
                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5).returncode == 0:
                break
            time.sleep(0.5)


def show_roce(executable):
    snapshot = json.loads(subprocess.check_output([str(executable), "collect"], timeout=20))
    readable = snapshot.get("LLDP") == "lldpcli"
    print("lldpcli:", "readable" if readable else "unavailable (check service, socket permissions and JSON)")
    peers = {}
    for n in snapshot.get("Neighbors") or []:
        peers.setdefault(n["Local"], []).append(n["Remote"] + " / " + n["Port"])
    print("RoCE interfaces")
    print("NETDEV  RDMA/PORT  STATE  MAC  BOND  LLDP NEIGHBOR / PORT")
    count = matched = 0
    for nic in snapshot["Interfaces"]:
        rdma = nic.get("RDMA") or {}
        if rdma.get("LinkLayer") != "Ethernet":
            continue
        count += 1
        name = nic["Name"]
        if name in peers:
            matched += 1
        neighbor = ", ".join(peers.get(name, [])) or ("no neighbor" if readable else "LLDP unavailable")
        row = [name, rdma["Device"] + "/" + str(rdma["Port"]), nic.get("State") or "-",
               nic.get("MAC") or "-", nic.get("Bond") or "-", neighbor]
        # LLDP text is supplied by the neighboring device.
        print("  ".join("".join(c if c.isprintable() else "?" for c in field) for field in row))
    if not count:
        print("No Ethernet RDMA interfaces found")
    elif readable and matched < count:
        print("Some RoCE ports have no LLDP neighbor yet. Rescan after the next switch advertisement.")


check_lldpd()
show_roce(sys.argv[1])
