# Sourced by rehearse.sh. Use only this rehearsal's private networks and data.
test -z "$(docker port "$project-gentian-1")"
test ! -d .gentian/repository
sed 's/^calendar[.]example[.]com /:8090 /' deploy/shared/Caddyfile.example > "$base/Caddyfile"
docker run -d --network "$project-proxy" --ip 172.30.123.2 --name "$project-proxy" \
    -v "$base/Caddyfile:/etc/caddy/Caddyfile:ro" caddy:2-alpine >/dev/null
sleep 1
docker exec "$project-proxy" wget -qO- http://127.0.0.1:8090/healthz
docker exec "$project-proxy" wget -qO /dev/null http://127.0.0.1:8090/admin
docker run --rm --network "$project-proxy" --entrypoint wget caddy:2-alpine \
    -SO /dev/null "http://$project-proxy:8090/admin" 2>&1 | grep '404'
docker exec "$project-proxy" wget -qO- http://127.0.0.1:8090/cal/private-canary.ics 2>/dev/null || true
docker exec "$project-proxy" wget -qO /dev/null 'http://127.0.0.1:8090/oauth/authorize?state=private-canary'
docker exec "$project-proxy" wget -qO /dev/null 'http://127.0.0.1:8090/subscriptions/confirm?id=private-canary'
docker exec "$project-proxy" wget -qO /dev/null 'http://127.0.0.1:8090/api/v1/me/drafts/private-canary' 2>/dev/null || true
docker logs "$project-proxy" > "$base/proxy.log" 2>&1
grep -q '/healthz' "$base/proxy.log"
if grep -q 'private-canary' "$base/proxy.log"; then
    echo 'Private URL exposed in proxy logs' >&2
    exit 1
fi
mkdir -p "$base/stage/opt" "$base/restore"
timeout --kill-after=10s 120s scripts/gentian.py stage "$base/stage/opt/gentian" \
    </dev/null > "$base/stage/container-images.txt"
test -s "$base/stage/opt/gentian/manifest.json"
test "$(wc -l < "$base/stage/container-images.txt")" -eq 2
date -u > "$base/stage/COMPLETE"
python3 -c 'import secrets;print(secrets.token_hex(24))' > "$base/password"
# Use a Linux filesystem for the read-only source. Restic on Docker Desktop
# can return EIO on regular host files residing on macOS file shares.
docker volume create "$project-stage" >/dev/null
docker run --rm --network none -v "$base/stage:/in:ro" -v "$project-stage:/out" \
    --entrypoint /bin/sh restic/restic:0.19.1 -ec 'cp -a /in/. /out/'
docker run --rm --network none --read-only --tmpfs /tmp --tmpfs /repo --tmpfs /restore \
    -v "$base/password:/run/secrets/restic-password:ro" \
    -v "$project-stage:/source:ro" -v "$base/restore:/output" \
    -e RESTIC_PASSWORD_FILE=/run/secrets/restic-password -e RESTIC_REPOSITORY=/repo \
    -e RESTIC_CACHE_DIR=/tmp/cache --entrypoint /bin/sh restic/restic:0.19.1 -ec '
    restic init
    restic backup --host shared-vps --tag shared-services /source
    restic tag --add shared-complete --tag shared-services
    restic restore latest --host shared-vps --tag shared-complete --verify \
        --include /source/opt/gentian --target /restore
    cp -a /restore/source /output/
'
diff -qr "$base/stage/opt/gentian" "$base/restore/source/opt/gentian"
echo 'Caddy, staged image inventory and external Restic recovery passed.'
