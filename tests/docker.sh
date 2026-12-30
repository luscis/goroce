#!/bin/sh
# Test a fresh controller and a recreation using the same private volume.
set -eu
cd "$(dirname "$0")/.."
project="goroce-test-$$-$(date +%s)"
export GOROCE_PORT=0
compose() {
    docker compose -p "$project" -f compose.yaml "$@"
}
controller() {
    compose exec -T goroce "$@"
}
trap 'compose down -v --rmi local' EXIT
compose up -d --build --wait --wait-timeout 90
address=$(compose port goroce 8080)
case "$address" in
    127.0.0.1:*) ;;
    *) echo "Unexpected published address $address" >&2; exit 1 ;;
esac
curl --noproxy '*' -fsS -o /dev/null "http://$address/login"
test "$(controller id -u)" != 0
arches=$(controller goroce api list-join-scripts)
echo "$arches" | grep -q amd64
echo "$arches" | grep -q arm64
identity=$(controller sha256sum /data/admin.token /data/goroce.db.controller-key)
echo '[{"Name":"NODE-01","Target":"192.0.2.50"}]' |
    controller goroce enroll -file /dev/stdin
compose up -d --force-recreate --wait --wait-timeout 90
test "$identity" = "$(controller sha256sum /data/admin.token /data/goroce.db.controller-key)"
controller goroce api list-devices | grep -q NODE-01
echo "PASS: console, Join binaries, credentials and inventory"
