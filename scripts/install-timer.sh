#!/bin/sh
# Run as the same Linux user that owns the checkout and the deployment.
set -eu
cd "$(dirname "$0")/.."
root=$(pwd -P)
user=$(id -un)
case "$root$user" in *[!a-zA-Z0-9_./-]*) echo 'Unsupported path or username' >&2; exit 1;; esac
if [ -n "${GENTIAN_HOME:-}" ]; then
    echo 'Use the default .gentian directory with the supplied timer.' >&2
    exit 1
fi
test -f .gentian/current.json || { echo 'Deploy the service first.' >&2; exit 1; }
if ! grep -qx 'PROFILE=shared' .gentian/ops.env; then
    command -v restic >/dev/null
fi
command -v systemctl >/dev/null
docker compose version >/dev/null
docker info >/dev/null
privileged() {
    if [ "$(id -u)" -eq 0 ]; then "$@"; else sudo "$@"; fi
}
unit=$(mktemp)
trap 'rm -f "$unit"' EXIT
sed -e "s|@ROOT@|$root|g" -e "s|@USER@|$user|g" deploy/gentian-maintenance.service > "$unit"
privileged install -m 0644 "$unit" /etc/systemd/system/gentian-maintenance.service
privileged install -m 0644 deploy/gentian-maintenance.timer /etc/systemd/system/
privileged systemctl daemon-reload
privileged systemctl enable --now gentian-maintenance.timer
privileged systemctl start --no-block gentian-maintenance.service
systemctl list-timers gentian-maintenance.timer
