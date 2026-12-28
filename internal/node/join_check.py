# Local diagnostics. No invitation or controller credentials are required.
import json
import os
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
            print("LLDP unavailable. After registration, run ~/.local/bin/goroce join --install-lldpd.")
        return
    if not installed:
        manager = next((name for name in ("yum", "dnf", "apt-get", "apt") if shutil.which(name)), None)
        if not manager:
            raise SystemExit("No supported package manager found (yum, dnf, apt-get or apt). Install lldpd manually.")
        if manager in ("apt-get", "apt"):
            admin(manager, "update")
        admin(manager, "install", "-y", "lldpd")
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
    def print_row(fields):
        print("  ".join("".join(c if c.isprintable() else "?" for c in str(field)) for field in fields))

    readable = snapshot.get("LLDP") == "lldpcli"
    print("lldpcli:", "readable" if readable else "unavailable (check service, socket permissions and JSON)")
    peers = {}
    for n in snapshot.get("Neighbors") or []:
        peers.setdefault(n["Local"], []).append(n["Remote"] + " / " + n["Port"])
    print("RoCE interfaces")
    print("NETDEV  RDMA/PORT  STATE  MAC  BOND  LLDP NEIGHBOR / PORT")
    count = matched = 0
    parents = set()
    for nic in snapshot["Interfaces"]:
        rdma = nic.get("RDMA") or {}
        if rdma.get("LinkLayer") != "Ethernet":
            continue
        count += 1
        name = nic["Name"]
        parents.add(nic.get("Bond") or name)
        if name in peers:
            matched += 1
        neighbor = ", ".join(peers.get(name, [])) or ("no neighbor" if readable else "LLDP unavailable")
        row = [name, rdma["Device"] + "/" + str(rdma["Port"]), nic.get("State") or "-",
               nic.get("MAC") or "-", nic.get("Bond") or "-", neighbor]
        # LLDP text is supplied by the neighboring device.
        print_row(row)
    if not count:
        print("No Ethernet RDMA interfaces found")
    elif readable and matched < count:
        print("Some RoCE ports have no LLDP neighbor yet. Waiting for a switch advertisement.")
    networks = [n for n in snapshot.get("Networks") or []
                if n["Interface"] in parents and (n.get("VLAN") or n.get("Addresses"))]
    if networks:
        print("NIC/BOND  VLAN  MTU  IP ADDRESSES  VLAN DEVICE  ALIAS")
        for n in networks:
            print_row([n["Interface"], n.get("VLAN") or "untagged", n.get("MTU") or "-",
                       ", ".join(n.get("Addresses") or []) or "-", n.get("VLANDevice") or "-", n.get("Alias") or "-"])


check_lldpd()
show_roce(sys.argv[1])
