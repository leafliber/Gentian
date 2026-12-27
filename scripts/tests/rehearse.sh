#!/bin/sh
# End-to-end, isolated, no production project, credentials, API calls or uploads.
set -eu
cd "$(dirname "$0")/../.."
unset GENTIAN_HOME
umask 077
base=$(mktemp -d)
project="gentiancheck$(python3 -c 'import secrets;print(secrets.token_hex(5))')"
cleanup() {
    # Only this invocation's randomly named test resources are eligible.
    docker container rm -f "$project-gentian-1" >/dev/null 2>&1 || true
    docker network rm "${project}_default" >/dev/null 2>&1 || true
    docker volume ls -q --filter "name=^${project}-data-" | while read -r name; do
        case "$name" in "$project"-data-*) docker volume rm "$name" >/dev/null;; esac
    done
    docker image ls --format '{{.Repository}}:{{.Tag}}' --filter "reference=$project:release-*" | while read -r name; do
        case "$name" in "$project":release-*) docker image rm "$name" >/dev/null;; esac
    done
    cd /
    rm -rf -- "$base"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
git clone --no-local -q . "$base/app"
cd "$base/app"
git config user.email rehearsal@example.invalid
git config user.name rehearsal
git remote set-url origin .
git tag -l | while read -r tag; do git tag -d "$tag" >/dev/null; done
git tag v0.1.0
scripts/gentian.py setup
# The test network has no external route. All checks run inside the container.
printf '\n    internal: true\n' >> deploy/managed.yaml
printf 'PROJECT=%s\nAUTO_UPDATE=true\nREQUIRE_SIGNED_TAGS=false\n' "$project" > .gentian/ops.env
cat > .gentian/site.env <<'SITE'
PUBLIC_URL=http://localhost:8080
PORT=0
GENTIAN_SUBNET=172.30.122.0/28
GENTIAN_GATEWAY=172.30.122.1
SITE
scripts/gentian.py deploy
scripts/gentian.py admin-token > "$base/token"
test -s "$base/token"
snap=$(python3 -c 'import json;print(json.load(open(".gentian/last-backup"))["id"])')
steps=$(find server/migrations -name '*.sql' | wc -l)
normal=$(printf 'server/migrations/%03d_smoke.sql' "$((steps+2))")
bad=$(printf 'server/migrations/%03d_fail.sql' "$((steps+3))")
printf 'CREATE TABLE rehearsal(id INTEGER PRIMARY KEY);\n' > "$normal"
git add "$normal"
git commit -qm 'Test successful upgrade'
git tag v0.1.1
scripts/gentian.py maintain
grep -q 'v0.1.1' .gentian/current.json
scripts/gentian.py apply
grep -q 'v0.1.1' .gentian/current.json
cp .gentian/current.json "$base/known-good"
printf 'CREATE TABLE rejected(id INTEGER PRIMARY KEY);\n' > "$bad"
python3 - <<'PY'
from pathlib import Path
p = Path("server/release.go")
text = p.read_text()
target = "func probe() error {"
assert target in text
p.write_text(text.replace(target, target + '\n if buildVersion != "" { return fmt.Errorf("deliberate probe failure") }'))
PY
git add server/release.go "$bad"
git commit -qm 'Test failed probe after migration'
git tag v0.1.2
if scripts/gentian.py maintain; then echo 'Expected probe failure' >&2; exit 1; fi
cmp "$base/known-good" .gentian/current.json
test ! -f .gentian/transaction.json
test -s .gentian/failed.json
scripts/gentian.py maintain
scripts/gentian.py admin-token > "$base/recovered"
cmp "$base/token" "$base/recovered"
scripts/gentian.py restore "$snap"
grep -q 'v0.1.0' .gentian/current.json
scripts/gentian.py admin-token > "$base/recovered"
cmp "$base/token" "$base/recovered"
echo 'Rehearsal passed. Upgrade, automatic rollback, failed release skip, snapshot recovery and token continuity.'
