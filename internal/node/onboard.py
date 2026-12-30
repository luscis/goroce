#!/usr/bin/env python3
# Run as the node's SSH collection account. This file contains a single-use token.
import os
import sys

# Keep local files beside the download from shadowing standard library modules.
if not sys.flags.isolated:
    os.execv(sys.executable, [sys.executable, "-I", "-u", os.path.abspath(__file__), *sys.argv[1:]])
os.umask(0o077)

import argparse, base64, fcntl, hashlib, http.client, json, pathlib, pwd, ssl
import subprocess, tempfile

v = json.loads(r'''__INVITATION__''')
parser = argparse.ArgumentParser(prog="join")
parser.add_argument("host_key", nargs="?", default="/etc/ssh/ssh_host_ed25519_key.pub")
parser.add_argument("--install-lldpd", action="store_true", help="install and enable lldpd if needed")
parser.add_argument("--no-pty", action="store_true", help="disable Console PTY access when adding a new controller key")
args = parser.parse_args()
account = pwd.getpwuid(os.getuid())
home = pathlib.Path(os.environ.get("HOME") or account.pw_dir)
host = pathlib.Path(args.host_key).read_text().strip().split()
if len(host) < 2 or host[0] != "ssh-ed25519":
    raise SystemExit("Expected the SSH host Ed25519 public key (.pub)")
release = {}
for line in pathlib.Path("/etc/os-release").read_text().splitlines():
    key, _, val = line.partition("=")
    release[key] = val.strip().strip('"').strip("'")
arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(os.uname().machine)
if sys.platform != "linux" or not arch:
    raise SystemExit("Expected Linux x86_64 or aarch64")
data = dict(User=account.pw_name, HostKey=" ".join(host[:2]), Hostname=os.uname().nodename,
            Distro=release.get("ID", "linux"), Version=release.get("VERSION_ID", "unknown"), Arch=arch)
certificate = base64.b64decode(v["Certificate"])
ctx = ssl.create_default_context()
tls_help = ("Join requires TLS 1.3. Run this script with a Python 3 build that supports TLS 1.3 "
            "(current SSL library: " + ssl.OPENSSL_VERSION + ").")
if getattr(ssl, "HAS_TLSv1_3", None) is False:
    raise SystemExit(tls_help)
# Python 3.6 can negotiate TLS 1.3 with a suitable OpenSSL but lacks TLSVersion.
if hasattr(ssl, "TLSVersion"):
    ctx.minimum_version = ssl.TLSVersion.TLSv1_3
ctx.load_verify_locations(cadata=certificate)
ctx.verify_flags |= getattr(ssl, "VERIFY_X509_PARTIAL_CHAIN", 0)


def call(path, output=None):
    c = http.client.HTTPSConnection(v["Controller"], context=ctx, timeout=120)
    try:
        try:
            c.connect()
        except ssl.SSLError as exc:
            if getattr(exc, "reason", "") in ("TLSV1_ALERT_PROTOCOL_VERSION", "UNSUPPORTED_PROTOCOL", "NO_PROTOCOLS_AVAILABLE"):
                raise SystemExit(tls_help) from None
            raise
        # Check each new connection before sending the single-use token.
        if c.sock.version() != "TLSv1.3":
            raise SystemExit(tls_help)
        if c.sock.getpeercert(binary_form=True) != certificate:
            raise SystemExit("Controller certificate changed. Request a new Join script.")
        headers = {"Authorization": "Bearer " + v["Token"]}
        if output is None:
            headers["Content-Type"] = "application/json"
            c.request("POST", "/api/v1/join" + path, json.dumps(data), headers)
        else:
            c.request("GET", "/api/v1/join" + path, headers=headers)
        response = c.getresponse()
        if response.status != 200:
            raise SystemExit(response.read(8192).decode())
        if output is None:
            return json.loads(response.read(8192))
        digest = hashlib.sha256()
        if response.length != binding["Size"]:
            raise SystemExit("Unexpected GoRoCE download size")
        while True:
            block = response.read(256 * 1024)
            if not block:
                break
            output.write(block)
            digest.update(block)
        if output.tell() != binding["Size"] or digest.hexdigest() != binding["SHA256"]:
            raise SystemExit("GoRoCE download verification failed")
    finally:
        c.close()


binding = call("/check")
if (binding["Name"], binding["Target"]) != (v["Name"], v["Target"]):
    raise SystemExit("Registration target mismatch")
upgrade = binding.get("Upgrade", False)
label = binding.get("Label", v["Name"])
print("Upgrade" if upgrade else "Join", "[" + label.upper() + "]", "hostname", data["Hostname"], v["Target"], account.pw_name, "controller", v["Fingerprint"], data["Distro"], data["Version"], arch)
if binding.get("LabelWarning"):
    print("WARNING: Device label does not follow the naming convention. Use NODE-001 or NODE-15-3.")
bindir = home / ".local" / "bin"
bindir.mkdir(mode=0o700, parents=True, exist_ok=True)
binary = bindir / "goroce"
with tempfile.TemporaryDirectory(dir=str(bindir)) as staging:
    tmp = pathlib.Path(staging) / "goroce"
    with tmp.open("xb") as output:
        call("/binary", output)
    tmp.chmod(0o700)
    version = subprocess.check_output([str(tmp), "version"], timeout=10).decode().strip()
    if not version.startswith("GoRoCE "):
        raise SystemExit("Unexpected GoRoCE executable")
    check = [str(tmp), "join", "--local-only", "--install-service"]
    if args.install_lldpd:
        check.append("--install-lldpd")
    subprocess.run(check, stdin=subprocess.DEVNULL, check=True)
    os.replace(tmp, binary)
print("Installed", version, binary)
data["SHA256"] = binding["SHA256"]
if not upgrade:
    folder = home / ".ssh"
    folder.mkdir(mode=0o700, exist_ok=True)
    if folder.is_symlink():
        raise SystemExit("Unexpected SSH directory")
    folder.chmod(0o700)
    fd = os.open(str(folder / "authorized_keys"), os.O_RDWR|os.O_APPEND|os.O_CREAT|os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "a+b") as keys:
        fcntl.flock(keys, fcntl.LOCK_EX)
        os.fchmod(fd, 0o600)
        keys.seek(0)
        pub = v["PublicKey"].encode()
        if not any(pub in line and not line.lstrip().startswith(b"#") for line in keys):
            options = b"restrict" if args.no_pty else b"restrict,pty"
            keys.write(b"\n" + options + b" " + pub + b" GoRoCE-controller\n")
            print("Added controller key with SSH options", options.decode())
        else:
            print("Controller key already present. Preserved existing SSH options.")
# Stage private storage before consuming the invitation. Never save the
# invitation itself or a management API credential on the node.
state = home / ".local" / "share" / "goroce"
state.mkdir(mode=0o700, parents=True, exist_ok=True)
if state.is_symlink() or state.stat().st_uid != os.getuid():
    raise SystemExit("Unexpected GoRoCE state directory")
state.chmod(0o700)
with tempfile.TemporaryDirectory(dir=str(state)) as staging:
    result = call("")
    cfg = pathlib.Path(staging) / "scan.json"
    cfg.write_text(json.dumps(dict(Controller=v["Controller"], Certificate=v["Certificate"],
                                   Token=result["ScanToken"])))
    os.replace(cfg, state / "scan.json")
print("Upgraded" if upgrade else "Registered", result["ID"], "Scan OK" if result["Ready"] else "Check SSH and rescan in GoRoCE")
if result.get("Retry"):
    print("Waiting for LLDP neighbors. The controller will rescan in 35 seconds.")
