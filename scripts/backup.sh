#!/bin/sh
# Offline copy of the entire Compose data volume. This never mounts the Docker
# socket in a container and leaves the source read-only throughout the copy.
set -eu
cd "$(dirname "$0")/.."
if [ -f "${GENTIAN_HOME:-.gentian}/current.json" ]; then
    exec ./scripts/gentian.py backup
fi
id=$(docker compose ps --all --quiet gentian)
if [ -z "$id" ]; then
    echo '找不到 Gentian 容器。请在已有的 Compose 实例上执行。' >&2
    exit 1
fi
src=$(docker inspect --format '{{range .Mounts}}{{if and (eq .Type "volume") (eq .Destination "/data")}}{{.Name}}{{end}}{{end}}' "$id")
if [ -z "$src" ]; then
    echo '仅支持 Docker 命名卷。使用宿主机目录时请停机备份整个数据根目录。' >&2
    exit 1
fi
docker volume inspect "$src" >/dev/null
dst="$src-backup-$(date -u +%Y%m%dT%H%M%SZ)"
if docker volume inspect "$dst" >/dev/null 2>&1; then
    echo "备份已存在，未覆盖 $dst" >&2
    exit 1
fi

helper=debian:trixie-slim
docker image inspect "$helper" >/dev/null 2>&1 || docker pull "$helper" >&2
image=$(docker inspect --format '{{.Image}}' "$id")
# Pin the matching image outside the application repo's tags.
pin_gentian_runtime() (
    # Docker may have dropped the old image after a build replaced :latest.
    # Repackage only the two immutable files of the local scratch image.
    # A container commit would also retain environment credentials.
    test "$(docker inspect --format '{{.HostConfig.ReadonlyRootfs}} {{.Config.User}} {{.Config.WorkingDir}} {{.Config.Entrypoint}}' "$id")" = 'true 10001:10001 /app [/app/gentian]'
    test "$(docker inspect --format '{{range .Mounts}}{{.Destination}}{{end}}' "$id")" = '/data'
    temp=$(mktemp -d)
    verify=''
    trap 'if [ -n "$verify" ]; then docker container rm -v "$verify" >/dev/null; fi; rm -rf -- "$temp"' EXIT
    mkdir -p "$temp/dirs/data"
    docker cp "$id:/app/gentian" "$temp/gentian"
    docker cp "$id:/etc/ssl/certs/ca-certificates.crt" "$temp/ca-certificates.crt"
    for file in gentian ca-certificates.crt; do
        test -s "$temp/$file" && test ! -L "$temp/$file" || exit 1
    done
    docker build --network none --quiet -t "gentian-offline:$dst" -f - "$temp" >&2 <<'DOCKERFILE'
FROM scratch
COPY ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY gentian /app/gentian
COPY --chown=10001:10001 --chmod=0700 dirs/ /
WORKDIR /app
ENV DATA_DIR=/data
VOLUME ["/data"]
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/app/gentian"]
DOCKERFILE
    verify=$(docker create --network none "gentian-offline:$dst" version)
    docker cp "$verify:/app/gentian" "$temp/check-app"
    docker cp "$verify:/etc/ssl/certs/ca-certificates.crt" "$temp/check-ca"
    cmp "$temp/gentian" "$temp/check-app"
    cmp "$temp/ca-certificates.crt" "$temp/check-ca"
    docker run --rm --network none --read-only --cap-drop ALL "gentian-offline:$dst" version >&2
)
if docker image inspect "$image" >/dev/null 2>&1; then
    docker image tag "$image" "gentian-offline:$dst"
else
    echo '原镜像索引已丢失，正在校验并保留本机只读容器的程序和 CA 证书。' >&2
    pin_gentian_runtime
    image=$(docker image inspect --format '{{.Id}}' "gentian-offline:$dst")
fi
docker volume create --label gentian.role=backup --label "gentian.source=$src" \
    --label "gentian.image=$image" "$dst" >/dev/null
restart=false
resume_gentian() {
    if [ "$restart" = true ]; then
        docker start "$id" >&2
    fi
}
trap resume_gentian EXIT
trap 'exit 1' HUP INT TERM
if [ "$(docker inspect --format '{{.State.Running}}' "$id")" = true ]; then
    restart=true
    docker stop --timeout 90 "$id" >&2
fi
if [ -n "$(docker ps --filter "volume=$src" --quiet)" ]; then
    echo '数据卷仍有运行中的容器使用，已停止备份。' >&2
    exit 1
fi

docker run --rm --network none --read-only --security-opt no-new-privileges \
    --cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE --cap-add FOWNER \
    --mount "type=volume,src=$src,dst=/source,readonly" \
    --mount "type=volume,src=$dst,dst=/backup" "$helper" sh -eu -c '
        test -s /source/db/gentian.sqlite
        test -s /source/secrets/master-key
        test -s /source/secrets/vapid
        test -z "$(ls -A /backup)"
        cp -a /source/. /backup/
        diff -qr /source /backup
        chmod 0700 /backup
        sync
    '
printf '%s\n' "$dst"
