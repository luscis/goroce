#!/bin/sh
# Only run on the Docker host. Archives contain SSH keys and role credentials.
set -eu
umask 077
cd /opt/goroce-lab
dir=$(mktemp -d /opt/goroce-lab-backup.XXXXXXXX)
python3 - "$dir/lab.db" <<'PY'
import sqlite3, sys
with sqlite3.connect("file:lab.db?mode=ro", uri=True) as src, sqlite3.connect(sys.argv[1]) as dst:
    src.backup(dst)
    assert dst.execute("pragma integrity_check").fetchone()[0] == "ok"
    assert dst.execute("select count(*) from devices").fetchone()[0] == 48
PY
deps=vendor
if grep -q 'deps:/deps' compose.json; then deps=deps; fi
tar -czf "$dir/runtime.tar.gz" "$deps" auth client client.pub compose.json devices.json endpoints.json env goroce known node.py nodes operator plan.yaml reviewer setup.py ssh_config verify.py
cd "$dir"
tar -tzf runtime.tar.gz >/dev/null
sha256sum lab.db runtime.tar.gz >SHA256SUMS
sha256sum -c SHA256SUMS
pwd
