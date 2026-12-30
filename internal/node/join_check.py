# Local diagnostics. No invitation or controller credentials are required.
import json
import os
import shutil
import subprocess
import sys
import time

install = sys.argv[2] == "true"


def install_lldpd():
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
        raise SystemExit("Automatic lldpd setup requires systemd")
    running = active("lldpd.service")
    enabled = subprocess.run(["systemctl", "is-enabled", "--quiet", "lldpd.service"],
                             stderr=subprocess.DEVNULL).returncode == 0
    if active("lldpad.service") or active("lldpad.socket"):
        print("WARNING: lldpad is active. Check DCBX ownership. No service changes made.")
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


def service_status(unit):
    if unit.get("LoadState") == "not-found":
        return "unit not found"
    state = unit.get("ActiveState") or "unknown"
    if state == "active" and unit.get("SubState") == "exited":
        state += " (exited)"
    boot = unit.get("BootState") or unit.get("UnitFileState") or ("masked" if unit.get("LoadState") == "masked" else "unknown")
    return state + " " + boot


def show_roce(executable):
    snapshot = json.loads(subprocess.check_output([str(executable), "collect"], timeout=20))
    def print_row(fields):
        print("  ".join("".join(c if c.isprintable() else "?" for c in str(field)) for field in fields))

    services = snapshot.get("NetworkServices") or {}
    network = services.get("Network") or {}
    if network and network.get("LoadState") != "not-found":
        print("network.service:", service_status(network))
    for entry in services.get("Ifcfg") or []:
        bond = entry["Bond"]
        print_row(["ifcfg", bond["Name"], bond["Mode"], *bond["Members"],
                   "MTU", entry["Links"][0]["MTU"]])
    print("NetworkManager:", service_status(services.get("NetworkManager") or {}))
    print("nmcli:", "readable" if services.get("NMCLI") else "unavailable")
    installed = os.path.isfile("/usr/sbin/lldpcli")
    lldpd = services.get("LLDPD") or {}
    print("lldpd:", "installed" if installed else "not installed", service_status(lldpd))
    lossless = services.get("Lossless") or {}
    if lossless.get("Name"):
        print_row([lossless["Name"] + ":", service_status(lossless)])
        if lossless.get("Timer"):
            print_row([lossless["Name"].replace(".service", ".timer") + ":", service_status(lossless["Timer"])])
    readable = snapshot.get("LLDP") == "lldpcli"
    print("lldpcli:", "readable" if readable else "unavailable (check service, socket permissions and JSON)")
    if not install and services.get("LLDPADActive"):
        print("WARNING: lldpad is active. Check DCBX ownership. No service changes made.")
    elif not install and not readable and (not installed or lldpd.get("ActiveState") == "inactive"):
        print("LLDP unavailable. After registration, run ~/.local/bin/goroce join --install-lldpd.")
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


if install:
    install_lldpd()
show_roce(sys.argv[1])
