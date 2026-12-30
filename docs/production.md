# Gentian 单容器生产部署

> 本文面向独立部署。已有 Caddy 和集中备份任务的主机可使用[共享备份模式](shared.md)。

部署前请将 `https://calendar.example.com` 替换为自己的域名。服务端只运行一个 Gentian 容器。应用由 Go、Vue 和 SQLite 组成，使用一个挂到 `/data` 的活动卷。更新时由宿主机调用 Docker，离线导入等任务用同镜像的短命令完成。网站容器不持有 Docker 套接字、仓库凭据、备份密码或 R2 凭据。

## 首次部署

准备 Linux、systemd、Git、Python 3.10+、Docker Engine、Compose v2.24.4+ 和 Restic 0.17 或更高版本。用同一个部署账号管理仓库、Docker 和计划任务。该账号应能无交互读取 Git 的 `origin` 并下载公开 GitHub Releases 附件。请使用独立目录、本地持久磁盘以及与生产机分开的备份位置。

从 [Releases](https://github.com/leafliber/Gentian/releases) 选取提供 Docker 归档的稳定版本。首次部署请保留完整 Git 历史和标签。下例使用首个提供预构建镜像的版本。

```sh
git clone --branch v0.1.5 https://github.com/leafliber/Gentian.git gentian
cd gentian
```

以下命令均在项目根目录运行。不要将本机的 `.gentian/`、开发数据和凭据提交到仓库。正式部署和开发 Compose 使用独立的项目名和数据卷，请勿让二者同时占用同一端口。

1. 初始化配置目录。

```sh
docker compose version
restic version
./scripts/gentian.py setup
```

2. 检查 `.gentian/site.env` 和 `.gentian/ops.env`，将 `.gentian/password` 单独保存到密码管理器或离线介质。密码由初始化脚本随机生成。**丢失它将无法解密任何备份。** 配置目录使用 0700，文件使用 0600。重新执行 `setup` 不覆盖已有配置。
3. 按下文处理反向代理和管理员来源地址。根据需要填写 R2 信息。SMTP 可在部署后从后台配置。
4. 启动、创建第一份加密快照并启用定时维护。安装定时器使用当前部署账号运行，脚本在写入系统服务时使用 sudo。

```sh
./scripts/gentian.py deploy
./scripts/gentian.py status
./scripts/install-timer.sh
./scripts/gentian.py admin-token
```

管理令牌仅在私有终端读取。通过 `/admin/settings` 配置并测试 Responses 模型。通过 `/admin/mail` 试发邮件并保存 SMTP 设置，立即生效。首次保存后以数据库为准，停用不会重新启用环境变量中的账号。全新服务器使用独立的站点密钥和数据库。如需重建已有服务，先按「整机恢复」恢复快照，跳过空站部署。配置 LLM 或邮件服务后可执行 `./scripts/gentian.py backup` 立即备份，不必等待下一次定时任务。

## 镜像分发与资源限制

自 `v0.1.4` 起，受管部署没有本地构建步骤。脚本根据 Docker 服务端架构选择 `gentian-vX.Y.Z-linux-amd64.tar.gz` 或 `gentian-vX.Y.Z-linux-arm64.tar.gz`。它从 GitHub 仓库 `origin` 的同名 Release 下载 `SHA256SUMS` 和镜像包，核对文件摘要、版本、提交、架构和入口，拒绝含镜像标签的包。导入后核对 Docker 返回的镜像 ID，再给当前项目分配唯一标签。临时下载完成后清理。下载或验证失败时不会在服务器编译。

- 旧服务器先停用已有维护定时器，确认没有运行中的发布。通过 Git 检出对应版本的管理脚本，保留 `.gentian/`、数据目录和恢复点。删除 `ops.env` 中不再使用的 `GOPROXY` 行。若已部署过，请核对状态后执行 `./scripts/gentian.py update`，首次部署用 `deploy`。检查完成后再次运行 `./scripts/install-timer.sh`。
- 受管服务默认限制内存 512 MiB，容器内存加交换空间的总额度也设为 512 MiB。Go 软目标为 360 MiB。在 `.gentian/site.env` 中通过 `GENTIAN_MEMORY_LIMIT` 与 `GENTIAN_GO_MEMORY_LIMIT` 修改，再执行 `apply`。软目标应为其他开销留出余量。监控容器内存，尤其是大量图片入库时。
- 若主机不能直接下载附件，可将从可信发布页取得的清单和对应镜像包放入 `/path/to/assets/vX.Y.Z/`，检出同一版本后执行 `GENTIAN_RELEASE_DIR=/path/to/assets ./scripts/gentian.py deploy`。使用相同的校验步骤。离线主机请关闭 `AUTO_UPDATE`。校验清单和归档来自同一发布渠道，摘要用于检查完整性。请保护仓库、标签和发布权限。
- 本地开发仍可手动从源码构建。小内存服务器请使用受管脚本，避免直接执行 `docker compose up --build`。

## 域名和管理入口

- 参考 [Nginx 配置](../deploy/nginx.conf.example)，在宿主机同机反代到 `127.0.0.1:8080`。先配置域名、证书和证书续期。若外部已有反代，不需要另起 Nginx 容器。保持 `PUBLIC_URL` 与浏览器实际来源一致。切换域名会影响 Passkey 与私人日历地址。
- [站点模板](../deploy/site.env.example)指定了网桥子网、网关和可信代理。若地址冲突，需要同时修改 `GENTIAN_SUBNET`、`GENTIAN_GATEWAY` 与 `TRUSTED_PROXIES`。确认应用看到的反代直连地址与可信网段一致。直连请求忽略转发头，来自可信代理的地址链从右向左处理。不要信任所有来源。[MDN 转发地址说明](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/X-Forwarded-For)
- 受管部署模板默认仅允许回环地址访问管理入口。远程管理前将自己的固定公网 IP 或 VPN 网段加入 `ADMIN_ALLOWED_CIDRS`，例如单个 IPv4 使用 `/32`，多个网段用逗号分隔。拒绝的请求返回 404，通过来源检查后管理 API 仍要求令牌。清空此值会取消来源限制。
- 来源限流按单个 IPv4 地址或 IPv6 的 `/64` 前缀计数，后台白名单仍按完整地址匹配。可信代理链从右向左最多检查 16 跳，遇到第一个非代理地址即停止。同一出口的管理员可能共享失败次数。
- 管理令牌从首次失败起按 5 分钟计数。累计失败 20 次后，该来源的管理 API 请求在窗口结束前统一返回 429，即使令牌正确也需等待。响应头 `Retry-After` 给出剩余秒数。超限请求不会延长等待时间。
- 公告、图片和兑换码采集直接连接经检查的公网地址，禁用自动跳转，忽略 `HTTP_PROXY`、`HTTPS_PROXY` 等环境代理。升级前请确认容器可直连所需上游。地址检查参考 IANA 的 [IPv4 特殊用途地址表](https://www.iana.org/assignments/iana-ipv4-special-registry/iana-ipv4-special-registry.xhtml) 和 [IPv6 地址空间](https://www.iana.org/assignments/ipv6-address-space/ipv6-address-space.xhtml)。部署时指定的 SMTP 中继仍可使用内网地址。
- 代理应覆盖浏览器传入的 `X-Forwarded-For`。如果域名额外启用 CDN 反代，在代理层先配置可信 CDN 来源和真实客户端地址。仅使用 R2 备份无需开启 CDN 代理。对私人日历 `/cal/`、授权 `/oauth/`、`/mcp`、`/subscriptions/confirm`、`/api/v1/me/assistants/` 和 `/api/v1/me/drafts/` 禁用日志和共享缓存，同时检查 CDN、APM 和上游代理。避免记录完整日历地址、令牌、Cookie 和验证码。

## Cloudflare R2 异地备份

在 Cloudflare 创建私有 R2 桶，为当前站点分配独立前缀。创建仅限目标桶的 Object Read & Write 凭据，包含列举、读取、写入和清理历史对象的权限。详细步骤见 [Cloudflare R2 认证](https://developers.cloudflare.com/r2/api/tokens/) 和 [S3 接口说明](https://developers.cloudflare.com/r2/api/s3/api/)。无需公开桶或绑定域名。

编辑 **宿主机** 的 `.gentian/ops.env`，使用单行 `KEY=value`，不要加引号。留空全部四项连接参数时仅启用本机加密仓库。

```dotenv
R2_ACCOUNT_ID=
R2_BUCKET=
R2_ACCESS_KEY_ID=
R2_SECRET_ACCESS_KEY=
R2_PREFIX=gentian
R2_JURISDICTION=
```

普通桶保持管辖区域为空，指定区域的桶可填 `eu` 或 `fedramp`。程序只拼接 Cloudflare 官方 S3 地址，区域设为 `auto`。首次同步自动初始化该前缀下的 Restic 仓库。不要给 Restic 对象加独立的过期删除规则，以免删除仍被其他快照引用的数据。建议独立保管 R2 凭据、仓库密码、项目名和前缀。

```sh
./scripts/gentian.py sync
./scripts/gentian.py snapshots --remote
```

## 维护策略

| 项目 | 行为 |
| --- | --- |
| 定时任务 | 开机约 90 秒后启动，任务结束约 15 分钟后再次运行。文件锁保证只有一个维护进程 |
| 日常备份 | 每 24 小时在线创建一次。SQLite 通过 VACUUM INTO 获取一致副本，逐文件读取密钥、上传和缓存。与上传同时进行时，图片和数据库可能相差一个写入瞬间 |
| 备份内容 | 已部署镜像、提交号和镜像 ID、该版本的站点环境文件、数据库、站点密钥、上传与缓存。不会写入当前容器启动标记、R2 管理凭据或仓库密码 |
| 校验 | 先写入本机 Restic 加密仓库，再恢复到独立目录并核对文件摘要。备份或校验失败时禁止继续切换版本 |
| 远端 | 本地成功后增量复制到 R2 并核对最新快照。远端故障不撤回已上线的健康应用，保留待同步标记并自动重试，暂缓清理。可能有一段时间最新备份只在本机 |
| 保留 | 按项目保留最近 5 份、7 个日备份、4 个周备份、6 个月备份的并集。每周检查仓库并清理无引用数据。详见 [Restic 保留规则](https://restic.readthedocs.io/en/stable/060_forget.html) |
| 存储空间 | 宿主机需容纳当前和上一版镜像与卷、下载的归档、本地加密仓库以及校验用临时副本。受限目录 `.gentian/work/` 在备份时会暂存明文，建议使用加密磁盘。正常结束自动删除，中断残留在下次维护时清理 |

日常运维命令如下。

```sh
./scripts/gentian.py status
./scripts/gentian.py snapshots
./scripts/gentian.py backup
./scripts/gentian.py update
./scripts/gentian.py apply
journalctl -u gentian-maintenance.service -n 100 --no-pager
```

`apply` 用当前已安装的镜像应用修改后的站点配置，沿用更新时的备份、检查与回滚流程。`ops.env` 在每轮维护时读取。不要修改项目名、手动覆盖活动卷，也不要混用开发用的 `docker compose up` 或 `down -v`。

## 发布与失败回滚

1. 维护者先把提交推到 `main`，等 [CI](../.github/workflows/ci.yml) 完成前后端测试、双架构构建和恢复演练，再对同一提交推送稳定标签。自动[发布任务](../.github/workflows/release.yml)复核这个提交的 CI 结果并生成两份 Linux 镜像包和校验清单，直接发布到 GitHub Releases。请限制稳定标签的创建权限。若提前创建标签，请在 CI 成功后重跑发布任务。
2. 定时器读取 `origin`，只选择数字版本最高的 `vX.Y.Z`，忽略预发布标签，要求更新提交是当前提交的后代。服务器本地工作树保持不变。若已为部署账号配好签名验证，可设 `REQUIRE_SIGNED_TAGS=true` 强制核对签名标签。设置 `AUTO_UPDATE=false` 可仅保留定时备份。手动执行 `update` 仍可检查发布。
3. 服务继续运行时下载和校验镜像。若标签已存在但附件尚未发布，下次检查会重试。导入成功后固定当前镜像和配置、停写并备份，克隆到新卷。新版本自动迁移并校验，检查首页、Service Worker、游戏和日历接口。验证期间外部访问暂时不可用，解析和投递工作线程尚未启动。
4. 激活前失败会恢复原镜像、原配置、原卷，记录失败提交并跳过重复尝试。发布修复提交和新标签即可继续。下载或备份等临时失败在后续维护时重试。宿主机意外中断后按事务记录和卷内激活标记恢复，无法确定激活状态时保留双方数据。
5. 成功后保留上一版卷和镜像。开放写入后发生的普通运行故障由 Docker 重启处理，系统不会自行覆盖新增订阅或撤回已发通知。需要回退已上线的数据时，应按下节选定快照并确认恢复点后的数据损失。
6. 发布控制程序、Compose 模板和 systemd 单元位于宿主机。应用标签不会直接执行远端提交里的宿主机维护脚本。若发布说明要求更新这些文件，先核对变更，再更新宿主机检出版本，并重新运行安装定时器脚本。

## 整机恢复

在同架构主机上使用相同项目名、同一个 Restic 密码及相同的仓库配置。先运行 `setup`，恢复妥善保存的原密码文件和 `ops.env`，确保文件权限为 0600。可把完整本地仓库放回 `.gentian/repository`，或直接从 R2 恢复。

```sh
./scripts/gentian.py snapshots --remote
./scripts/gentian.py restore latest --remote
./scripts/gentian.py status
```

本地恢复省略 `--remote`。支持使用 `snapshots` 列出的快照 ID 代替 `latest`。在已有服务上恢复会先备份当前数据，随后用选定快照的镜像、配置和数据新建卷。先停原主机的服务和定时器，避免两台机器重复发送通知。恢复点后的新增数据不会自动合并。确认恢复后再启用维护任务。恢复不包含 Git 仓库本身、反向代理配置、域名证书及 systemd 安装状态。

## 数据库变更规范

保留 [schema.sql](../server/schema.sql) 和已发布的编号脚本不变。从 `003_描述.sql` 开始依次加入 [migrations](../server/migrations/) 目录。迁移由程序按顺序在事务里执行，脚本不要自行提交、切换日志模式或修改 `user_version`。在空库回放和存量库升级中都要通过测试。禁止让多个进程共享同一个写入卷。

## 正式域名验收

- [ ] 确认 HTTPS、证书续期、来源限制、代理地址以及日历、OAuth、MCP 和助手确认链接的日志脱敏。
- [ ] 验证普通访客能浏览，未授权来源无法打开管理入口，授权管理端能登录。
- [ ] 完成 Passkey 注册、登录、退出，启用邮件后验证验证码登录与订阅退订。
- [ ] 在测试设备验证浏览器通知、改期通知、取消通知和私人日历导入、轮换、撤销。
- [ ] 连续观察至少两个采集周期，检查各官方来源、图片、模型识图和交叉复核，确认本机与已配置的远端快照均可枚举。
- [ ] 确认正式使用的素材范围，核对非官方说明、公告来源、订阅数据用途及用户删除数据的途径。
