#!/usr/bin/env bash
set -eu
umask 077
# Run as the node's SSH collection account. This file contains a single-use token.
python3 -I -u - "$@" <<'GOROCE'
import argparse, base64, fcntl, hashlib, http.client, json, os, pathlib, pwd, ssl
import subprocess, sys, tempfile

v = json.loads(r'''__INVITATION__''')
parser = argparse.ArgumentParser(prog="join")
parser.add_argument("host_key", nargs="?", default="/etc/ssh/ssh_host_ed25519_key.pub")
parser.add_argument("--install-lldpd", action="store_true", help="install and enable lldpd if needed")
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
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
ctx.load_verify_locations(cadata=base64.b64decode(v["Certificate"]))


def call(path, output=None):
    c = http.client.HTTPSConnection(v["Controller"], context=ctx, timeout=120)
    try:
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
print(v["Name"], v["Target"], account.pw_name, v["Fingerprint"], data["Distro"], data["Version"], arch)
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
    check = [str(tmp), "join"]
    if args.install_lldpd:
        check.append("--install-lldpd")
    subprocess.run(check, stdin=subprocess.DEVNULL, check=True)
    os.replace(tmp, binary)
print("Installed", version, binary)
data["SHA256"] = binding["SHA256"]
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
        keys.write(b"\nrestrict " + pub + b" GoRoCE-controller\n")
result = call("")
print("Registered", result["ID"], "Scan OK" if result["Ready"] else "Check SSH and rescan in GoRoCE")
GOROCE
