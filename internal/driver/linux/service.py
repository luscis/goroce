# The same installer runs locally at Join and over bound SSH after confirmation.
import hashlib
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import time

UNIT = pathlib.Path("/etc/systemd/system/goroce.service")
PROGRAM = pathlib.Path("/usr/local/libexec/goroce")
CONFIG = pathlib.Path("/etc/goroce/lossless.json")


def load_state(unit):
    result = subprocess.run(["systemctl", "show", "-p", "LoadState", unit],
                            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=5)
    for line in result.stdout.decode().splitlines():
        if line.startswith("LoadState="):
            return line.split("=", 1)[1]
    return ""


def availability():
    try:
        for name in ("roce-checker.service", "goroce.service"):
            state = load_state(name)
            if not state:
                return "unknown"
            if state != "not-found":
                return name
    except (OSError, subprocess.SubprocessError):
        return "unknown"
    return {"x86_64": "amd64", "aarch64": "arm64"}.get(os.uname().machine, "unsupported")


def write_file(path, content, mode):
    fd, tmp = tempfile.mkstemp(dir=str(path.parent))
    try:
        with os.fdopen(fd, "wb") as out:
            out.write(content)
            os.fchmod(out.fileno(), mode)
            os.fsync(out.fileno())
        # Never overwrite existing programs, units or configuration.
        os.link(tmp, str(path))
    finally:
        os.unlink(tmp)


def service_failure(report, started):
    try:
        result = subprocess.run(["systemctl", "show", "-p", "Result", "-p", "ExecMainStatus",
                                 "goroce.service"], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                timeout=4, check=True)
        for line in result.stdout.decode().splitlines():
            key, _, value = line.partition("=")
            if key == "Result":
                report[key] = value
            if key == "ExecMainStatus":
                report[key] = int(value)
    except (OSError, ValueError, subprocess.SubprocessError):
        pass
    # systemd 219 has no invocation ID. Restrict the query to this boot and
    # check microseconds as --since on older nodes has second precision.
    try:
        result = subprocess.run(["journalctl", "-b", "_SYSTEMD_UNIT=goroce.service",
                                 "--since=@%d" % started, "-n", "20", "-o", "json", "--no-pager"],
                                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=4, check=True)
    except (OSError, subprocess.SubprocessError):
        return
    for line in reversed(result.stdout.splitlines()):
        try:
            entry = json.loads(line)
            if int(entry["__REALTIME_TIMESTAMP"]) < int(started * 1000000):
                continue
            data = json.loads(entry["MESSAGE"])
            if data["Status"] in ("preflight", "rolled_back", "unknown") and isinstance(data["Port"], int):
                report["Restore"] = {k: data[k] for k in ("Status", "Port", "Stage", "Phase", "Reason") if k in data}
                return
        except (ValueError, KeyError, TypeError, RecursionError, OverflowError):
            continue


def install_service(unit, source, remote):
    report = {"Step": "availability"}
    try:
        install_files(unit, source, remote, report)
    except (Exception, SystemExit) as exc:
        if remote:
            if isinstance(exc, OSError):
                report["Errno"] = exc.errno
            if isinstance(exc, subprocess.CalledProcessError):
                report["Exit"] = exc.returncode
            print(json.dumps(report), flush=True)
        raise


def install_files(unit, source, remote, report):
    arch = availability()
    if arch not in ("amd64", "arm64"):
        if remote:
            raise SystemExit("Service availability changed")
        if arch.endswith(".service"):
            print(arch + " present. Keeping the existing lossless service.")
        else:
            print("WARNING: Cannot verify service availability. Skipping installation.", file=sys.stderr)
        return
    report["Step"] = "permission"
    if os.geteuid():
        raise SystemExit(os.EX_NOPERM)
    policy = None
    if remote:
        report["Step"] = "header"
        header = json.loads(source.readline(1024 * 1024))
        if header["Arch"] != arch:
            raise SystemExit("Unexpected architecture")
        policy = json.dumps(header["Policy"]).encode()
    report["Step"] = "digest"
    program = source.read()
    if not program or remote and hashlib.sha256(program).hexdigest() != header["SHA256"]:
        raise SystemExit("Invalid GoRoCE binary")
    for folder in (CONFIG.parent, PROGRAM.parent):
        report["Step"] = "config_dir" if folder == CONFIG.parent else "program_dir"
        folder.mkdir(mode=0o700 if folder == CONFIG.parent else 0o755, exist_ok=True)
        st = folder.lstat()
        if folder.is_symlink() or st.st_uid != 0 or st.st_mode & 0o022:
            raise SystemExit("Unsafe GoRoCE installation directory")
    for path, step in ((UNIT, "unit"), (PROGRAM, "program"), (CONFIG, "config")):
        if os.path.lexists(str(path)):
            report.update(Step=step, Conflict=True)
            raise SystemExit("Existing GoRoCE files found. Review before installing.")
    created = []
    try:
        report["Step"] = "program"
        write_file(PROGRAM, program, 0o755)
        created.append(PROGRAM)
        if policy:
            report["Step"] = "config"
            write_file(CONFIG, policy, 0o600)
            created.append(CONFIG)
        report["Step"] = "unit"
        write_file(UNIT, unit.encode(), 0o644)
        created.append(UNIT)
        report["Step"] = "reload"
        subprocess.run(["systemctl", "daemon-reload"], check=True)
        report["Step"] = "enable"
        started = time.time()
        subprocess.run(["systemctl", "enable", "--now", "goroce.service"], check=True)
    except Exception:
        if remote and report["Step"] == "enable":
            service_failure(report, started)
        # Keep the original cause even when a cleanup command fails.
        def cleanup(*args):
            try:
                subprocess.run(["systemctl"] + list(args), check=True)
            except (OSError, subprocess.SubprocessError):
                report["CleanupFailed"] = True

        if UNIT in created:
            cleanup("disable", "--now", "goroce.service")
        for path in reversed(created):
            try:
                path.unlink()
            except OSError:
                report["CleanupFailed"] = True
        if UNIT in created:
            cleanup("daemon-reload")
        report["Removed"] = bool(created) and not report.get("CleanupFailed")
        if not remote and report.get("CleanupFailed"):
            print("WARNING: Could not finish cleanup. Check goroce.service and its files.", file=sys.stderr)
        raise
    print("installed" if remote else "goroce.service installed and enabled")
