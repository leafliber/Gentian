# Caddy 和统一备份

当宿主机已有 Caddy、Restic 和统一的备份计划时，可以使用 `shared` 模式。它和[独立部署](production.md)使用相同的应用镜像与检查流程。该模式仅运行一个 Gentian 容器，外部任务负责加密、异地同步和保留策略。无需把对象存储凭据交给 Gentian。

## 首次部署

使用 Linux、systemd、Git、Docker Engine、Compose 2.24.4+、支持 `log_skip` 的 Caddy 和带 sqlite3 的 Python 3.10+。下面以 root 管理的 `/opt/gentian` 为例。部署账号需要能创建由 UID 10001 持有的目录。只有受信任的维护者应能写入仓库和配置。

```sh
git clone --branch v0.1.5 https://github.com/leafliber/Gentian.git /opt/gentian
cd /opt/gentian
./scripts/gentian.py setup --shared
```

- 将 `.gentian/site.env` 的 `PUBLIC_URL` 和 `VAPID_CONTACT` 改为自己的实际域名，配置管理来源 `ADMIN_ALLOWED_CIDRS`。示例默认只允许回环地址访问后台。部署后可在 `/admin/mail` 试发并保存 SMTP 配置。后台保存的凭据随数据库和站点主密钥一起备份，不需要另加挂载。
- 检查 `.gentian/ops.env` 中的项目名、自动更新与签名检查选项。首次部署后保持项目名不变。`.gentian/` 存放配置、版本记录和锁，请保持其私有权限。
- 将示例标签换成 [Releases](https://github.com/leafliber/Gentian/releases) 中需要安装的稳定版本。服务器自动下载对应架构的 Docker 归档，详见[镜像分发与资源限制](production.md#镜像分发与资源限制)。
- 为 Caddy 和 Gentian 建立专用的外部网络。下面的地址仅作示范，请避开主机已有网段。动态地址池预留了 `.2` 给 Caddy。Gentian 通过另一个默认网桥访问外部服务。

```sh
docker network create --internal --driver bridge --subnet 172.28.49.0/29 \
  --gateway 172.28.49.1 --ip-range 172.28.49.4/30 proxy_gentian
```

在现有 Caddy 的 Compose 配置中保留原有网络并加入下列条目。`TRUSTED_PROXIES` 只填写 Caddy 的固定地址加 `/32`。

```yaml
services:
  caddy:
    networks:
      proxy_gentian:
        ipv4_address: 172.28.49.2
networks:
  proxy_gentian:
    external: true
```

```sh
cd /opt/gentian
./scripts/gentian.py deploy
./scripts/gentian.py status
./scripts/gentian.py backup
./scripts/install-timer.sh
./scripts/gentian.py admin-token
```

仅在私有终端读取管理令牌。编辑 [Caddy 站点示例](../deploy/shared/Caddyfile.example)，替换域名后并入已有配置。验证后在合适的维护窗口重建代理容器以应用新增网络。请核对上游代理、CDN 与访问日志对私人日历、OAuth、MCP 和订阅预览路径的处理。已有实例请按站点示例补全 `@private` 和 `log_skip` 以避免记录授权参数和预览标识，参考 [Caddy 请求头说明](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy#defaults)。应用通过 `gentian-web:8080` 接受请求，无需发布宿主机端口。根目录的 `docker compose up` 仅用于开发。

## 统一备份

统一任务先创建权限为 0700 的私有暂存区，再运行下面的命令。`STAGE` 应是绝对路径。将其放在清理旧暂存内容之后、标记本次备份完成和上传之前。任务必须独占暂存区并检查返回值，导出失败时停止上传。不要另外同步活动数据库、WAL 或整个项目目录。

```bash
set -eu
umask 077
: "${STAGE:?Set the private staging directory}"
install -d -m 0700 "$STAGE/opt"
timeout --kill-after=10s 5400s /opt/gentian/scripts/gentian.py \
  stage "$STAGE/opt/gentian" </dev/null >> "$STAGE/container-images.txt"
test -s "$STAGE/opt/gentian/manifest.json"
```

手动验证和定时任务都保留 `</dev/null`。在 SSH 终端中，`timeout` 可能将导出命令放入后台进程组。若 Compose 尝试读取终端，系统会暂停整个进程组。导出不需要交互输入，标准输出仍用于写入镜像清单。

`stage` 等待发布锁，核对镜像与运行目录，使用 `VACUUM INTO` 在线导出 SQLite，校验数据库、外键和文件摘要。导出的 `data.tar` 含数据库、站点密钥、上传和缓存，`site.env` 是对应站点配置，`image.tar` 是运行镜像，`manifest.json` 记录版本与摘要。运行期间图片变更与数据可能相差一次写入。

**暂存区和本机恢复点是明文，必须限制访问。** 统一任务可以把暂存区只读挂载到 Restic 容器的 `/source` 并加密上传。以该任务确认的成功记录为准。另行保管 Restic 密码、异地仓库凭据、`ops.env`、代理配置和维护脚本。

## 更新与恢复

维护定时器每约 15 分钟检查 `origin` 的稳定标签。详细规则见[升级与回滚](production.md#发布与失败回滚)。`data/<实例 ID>/` 挂载到 `/data`，保留当前和上一版本。更新前会短暂停写，生成并验证 `backups/pre-update/`。新版本激活前的检查失败时，自动恢复原镜像、配置和目录。`apply` 应用站点设置，`backup` 更新本机 `backups/manual/`。自动更新只加载经过校验的应用镜像，宿主机脚本变更需另行核对。

```sh
./scripts/gentian.py snapshots
# 确定需要回退时，选择一个恢复点执行
./scripts/gentian.py restore pre-update
```

恢复会替换站点当前状态。恢复点后的新增订阅和投递记录不会合并。迁移主机时先停掉旧实例和定时任务。在同架构新机上准备同名项目、配置和网络，跳过空站部署。用统一备份服务恢复 `/source/opt/gentian` 到私有目录，再将四个文件所在目录的绝对路径交给 `./scripts/gentian.py restore`。恢复后先核对站点和通知设置，再启用定时器。
