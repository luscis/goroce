#!/bin/sh
# One-time bootstrap. Keep direct Linux enrollment off the permanent controller.
set -eu
umask 077
cd /opt/goroce-lab-128
if systemctl is-active --quiet goroce-lab-128; then
    echo 'Stop goroce-lab-128 before initial enrollment' >&2
    exit 1
fi
./goroce check -inventory plan.yaml
set -a
. ./env
set +a
export GOROCE_TOKEN_FILE="$PWD/device.token"
./goroce serve -allow-legacy-ssh -sync-interval 0 -port 18083 \
    -inventory plan.yaml -db lab.db &
pid=$!
trap 'kill "$pid" 2>/dev/null || true; wait "$pid" || true' EXIT
for attempt in $(seq 1 30); do
    kill -0 "$pid"
    if curl -fsS --noproxy '*' http://127.0.0.1:18083/login >/dev/null 2>&1; then
        ./goroce enroll -file devices.json -scan -parallel 3 -port 18083
        exit 0
    fi
    sleep 1
done
echo 'Controller did not become ready on port 18083' >&2
exit 1
