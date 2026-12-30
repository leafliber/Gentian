# Gentian 存储与恢复

服务器受管部署请根据环境选择 [共享备份](shared.md)或[独立备份、R2 和灾难恢复](production.md)。下方 Compose 备份卷示例用于本机开发实例。

打开[运行看板](http://localhost:8080/admin)的「数据存储」，可核对当前根目录、SQLite 主库与辅助文件合计大小，以及两类图片的文件数和大小。统计只计入应用识别的图片，目录中自行放入的其他文件不会列出。

## 运行时目录

本地 Compose 将命名卷 `gentian-data` 挂至 `/data`。独立部署把各版本命名卷挂至同一位置。共享备份模式使用 `/opt/gentian/data/<版本实例 ID>` 的绑定挂载，备份只导出当前运行版本。两种受管模式下，额外的 `.activated` 只标识当前版本可接收流量，备份不会复制它。实际卷名通常带 Compose 项目前缀。每个实例使用独立的卷，只运行一个写入进程。开发时从 `server/` 执行 `go run .`，默认根目录是 `server/data/`。直接运行程序时可以用环境变量 `DATA_DIR` 指向专用目录，所有命令都读取这个变量。Docker 镜像默认指定 `DATA_DIR=/data`。

```text
/data/
├── db/
│   ├── gentian.sqlite
│   ├── gentian.sqlite-wal       运行时可能存在
│   └── gentian.sqlite-shm       运行时可能存在
├── secrets/
│   ├── master-key
│   ├── vapid
│   └── admin-token              未指定 ADMIN_TOKEN 时生成
├── uploads/games/<游戏 ID>/     管理员上传并规范化的图片
│   ├── icon.png
│   └── cover.jpg
└── cache/games/<游戏 ID>/       上一次成功同步的官方图片
    ├── icon.png
    └── cover.jpg
```

- 数据目录的容器用户为 `10001:10001`，受管子目录权限 `0700`、普通文件 `0600`。使用宿主机绑定挂载时为容器用户预先准备可写目录。前端和程序由只读镜像提供。SQLite 的临时表位于内存，图片和密钥在目标目录内写临时文件再重命名。无需挂载 `/tmp`。
- `db/` 必须整目录保留，包括可能出现的 `-journal` 文件。运行中只拷贝主文件可能遗漏已提交的修改。参见 [SQLite 的 WAL 文件说明](https://www.sqlite.org/wal.html#the_wal_file)。
- `master-key` 用于保护模型密钥、后台保存的完整 SMTP 配置、可恢复的日历令牌和浏览器推送配置。`vapid` 保存推送密钥对。密钥随站点长期保留。数据库和匹配的密钥应从同一时间点恢复，备份按敏感数据保管。账号邮箱、公告正文等普通字段直接保存在库中。
- 运行 `docker compose exec gentian /app/gentian admin-token` 可读取自动生成的管理令牌。显式设置 `ADMIN_TOKEN` 时优先使用环境变量。部署参数、外部令牌、初始 SMTP 环境变量和 `VAPID_CONTACT` 不在开发卷备份里，需要单独保管。首次在后台保存邮件配置后，以数据库为准，原环境变量和部署文件不会被改写。
- 图片优先级依次为自定义图、官方缓存、内置回退图。图标和背景分别生效。后台上传会转码，原始上传文件名和原片不落库。上传需要备份，官方图可以重建。官方图缺失时，下次启动会安排刷新，仍尊重暂停和现有的失败退避。管理页「恢复自动」只移除选中的自定义图。日常维护请使用管理页操作。
- 内置图按游戏放在 `web/public/art/<游戏 ID>/`，站点标志、登录插画和推送脚本在 `web/public/`。前端构建结果 `web/dist/` 可重新生成，Docker 构建时复制到编译阶段的 `static/` 并嵌入 Go 程序。`web/node_modules/`、Go 工具链缓存和测试样本都不参与运行时恢复。

## SQLite 数据清单

第 1 版表定义见 [schema.sql](../server/schema.sql)，后续结构变更按 [migrations/](../server/migrations/) 中的编号执行。[storage.go](../server/storage.go) 管理初始化、密钥检查和中断任务恢复。[art_storage.go](../server/art_storage.go) 管理图片文件。

| 内容 | 表 | 生命周期 |
| --- | --- | --- |
| AI 设置和使用量 | `config`、`usage` | 保存配置版本、加密的模型密钥和每日用量 |
| 邮件服务 | `smtp_settings` | 后台保存的配置、版本及凭据整体加密。测试收件人不写入配置。启动时验证能否解密 |
| 采集和图片同步 | `sources`、`paused_games`、`art_sync` | 保存开关、检查时间、版本信号和重试状态 |
| 公告及历史 | `docs`、`doc_revisions`、`doc_history` | `docs` 记录当前正文和任务状态，`doc_revisions` 保存各版快照及原文，`doc_history` 保存处理日志与结构化结果 |
| 解析中间状态 | `manual_jobs`、`poster_checks`、`poster_pages` | 记录手动重排、上游图片变更校验及分批识图进度 |
| 日历和核对 | `events`、`schedule_reviews` | 保存解析日程和交叉核对依据。对外展示时应用核对与合并 |
| 常驻码与活动福利码 | `reward_feeds`、`code_drops`、`code_history` | 每款游戏的各来源分别记录检查进度。按游戏和原码值保存来源、类别、期限及修订历史，复用兑换标记和投递队列 |
| 前瞻兑换码 | `code_sources`、`code_drops`、`code_history` | 保存各来源开关、检查进度、场次、官方证据和修订历史。按场次和原码值去重，空响应保留历史 |
| 兑换标记与投递 | `code_marks`、`code_jobs`、`code_reads` | 个人标记随账号删除。新码任务与新码一起提交，投递成功或超过 1 小时清理。图文复核结果缓存约 7 天 |
| 用户和订阅 | `accounts`、`passkeys`、`devices`、`paused_notifications` | 保存账号、订阅偏好、日历令牌、通行密钥的公开凭证和通知渠道 |
| 账号活跃监控 | `account_activity` | 每个账号一行，保存观察起点及最近登录、主动活跃、日历同步和助手调用时间。随账号删除，不保存访问轨迹、按键内容、IP 或日历地址 |
| 鉴权临时状态 | `challenges`、`sessions`、`limits` | 邮箱和通行密钥挑战通常 5 分钟，会话 30 天，限流按各自时限。后台清理过期记录 |
| 周期任务 | `cycle_scans`、`task_progress` | 扫描结果按公告覆盖，只有当前内容版本生效。分期按需计算。个人进度及其修订号保留至本期结束后约 90 天，随账号删除。任务选择与时区保存在 `accounts.prefs` |
| 助手连接 | `assistant_clients`、`assistant_grants`、`assistant_codes`、`assistant_used` | 保存客户端、回调、授权游戏、权限、到期时间、最近访问及动作。客户端密钥、授权码和令牌仅存摘要。注册满 24 小时且没有关联授权或待确认授权请求的客户端会被清理。断开、删除账号会级联清理授权数据，过期授权约七天后清理 |
| 助手预览 | `assistant_drafts` | 确认链接的令牌只存摘要。每次只存一项变更、对应规则和订阅或简报修订号，十分钟有效，处理后或断开时删除。浏览器授权挑战沿用 `challenges` |
| 简报偏好 | `assistant_briefings` | 每个账号独立保存时刻、时区、范围、栏目、静默和去重设置，单独维护修订号。删除账号时清除 |
| 增量简报 | `assistant_snapshots` | 按连接保存筛选条件和条目摘要，不保留简报正文。有效期 14 天，普通与计划查询分别最多保留 64 份，撤销连接时级联删除 |
| 首页日程变动 | `recent_changes`、`subscription_changes` | 公开调整保留 24 小时，个人记录保留 30 天，随账号删除。仅存必要的日程对比字段和已读状态，独立于通知队列 |
| 投递与变更通知 | `deliveries`、`change_outbox` | 投递记录保留约 15 天，变更通知完成、重试耗尽或超过 24 小时后清理 |

公告图片在业务记录中保留来源 URL，识图时按需读取。游戏库的官方和自定义图片单独保存为文件。私人日历按请求生成 ICS。应用运行日志写到容器标准错误，可用 `docker compose logs gentian` 查看，长期公告处理记录在 `doc_history`。

游客兑换标记保存在当前浏览器的 `localStorage`，键名为 `gentian.codeMarks`。登录后使用账号标记，随 SQLite 一起备份。前台会话和挑战标识使用 HttpOnly Cookie `gt_session`、`gt_challenge`。Passkey 私钥由用户设备或其凭据管理器保管。推送订阅还依赖浏览器权限和 Service Worker。后台令牌仅保存在当前页面内存，页面刷新后需重新输入。浏览器可按图片指纹缓存游戏图片。

## 订阅读写与升级检查

- [第 8 版迁移](../server/migrations/008_subscription_queries.sql)只创建索引。应用启动时在事务中升级，保留账号、已有授权、订阅、进度和私人日历地址。降级时应配套恢复升级前的数据库和镜像。
- [第 9 版迁移](../server/migrations/009_account_activity.sql)从升级时开始观察已有账号，不用注册日期或历史会话推算活跃。新账号在创建时开始观察。会话过期或助手断开后，最近使用时间仍保留。记录活跃不会修改订阅修订号或暂停状态。
- [第 11 版迁移](../server/migrations/011_device_sessions.sql)为推送设备增加会话外键和失败重试记录。升级只保留账号匹配、会话有效的设备，同一会话有多条记录时保留最新一条。会话过期后，`active_devices` 立即排除相应设备。退出登录或后台清理会话时，SQLite 级联删除设备记录。
- [第 12 版迁移](../server/migrations/012_draft_tokens.sql)增加限流过期索引，清理过期草稿。程序在[同一升级事务](../server/migrations.go)中计算已有草稿令牌的 SHA-256 摘要，仍有效的旧链接无需重新生成。历史备份和旧访问日志需继续按敏感数据保管。
- 成功登录同时记录主动活跃。登录后的网页访问与成功的 `/me/` 写请求共用 5 分钟记录间隔。私人日历的有效 GET（含 304）单独按 5 分钟记录，助手仅在工具调用成功提交时记录。轮询读取和通知投递不计入。
- 生成列 `idle_since` 取观察起点、主动活跃、日历同步和助手调用时间的最大值。`account_idle` 按该时间和账号 ID 建索引。后台的最少未活跃天数筛选使用 [idleCutoff](../server/activity.go)。将来禁用和删除策略可分别传入自己的期限，在执行前重新核对最新记录。当前只有只读筛选。
- 游戏规则按游戏 ID 存放。保存订阅和活动完成状态时校验账号修订号。并发修改会返回 `409`，网页重新读取账号并从添加列表剔除已有订阅。标记完成保留日历条目，移除该项的提醒。第三方日历在下次拉取时取得新状态。
- 周期任务按账号和实例 ID 批量查询进度。官方延长同一期的截止时间时，原完成标记仍有效。投递前再次核对进度。页面倒计时在浏览器内计算。
- 后台按待处理任务逐条查投递主键，按时间索引清理历史。邮件接收者和有效周期规则使用部分索引。保存账号偏好时 SQLite 需要检查邮件开关，评估写入开销时应同时覆盖有大量完成标记的账号。

在 `server/` 目录运行 `go test -race -count=1 ./...` 可复查迁移、查询计划、并发保存、延期、清理边界及日历闹钟。[订阅回归测试](../server/subscription_queries_test.go)使用临时数据库，无需站点密钥或生产数据。

## 初始化和重启

首次部署使用空卷。程序创建私有目录，在缺少密钥时生成密钥，在空库中创建表和索引。也可先放入同一站点的 `secrets/`，再初始化全新数据库。站点密钥不包含模型凭据，模型密钥保存在数据库的 `config.secret` 中，丢失数据库后需重新配置模型。

`docker compose up -d --build --wait` 会保留当前命名卷。重启时会校验密钥，将上次中断的解析重新排队，继续使用已保存的采集开关。已有数据库缺少配套的主密钥或推送密钥、模型密钥无法解密、存在孤立的 SQLite 日志文件时，启动失败。应恢复完整备份。

`docker compose run --rm --no-deps gentian init` 可以离线初始化目录，执行 SQLite 快速检查和外键检查，输出存储概览。它会写入卷，只能在服务停止时运行。它不会启动采集、模型调用或通知任务。应用按 `PRAGMA user_version` 校验并升级数据库。结构不匹配、版本超前或校验失败都会阻止启动。只对符合第 1 版表结构的现有 `/data` 库建立初始版本记录。

## 本地开发实例的离线备份

**默认命名卷**可在项目根目录使用以下命令。备份脚本用一个临时 Debian 容器在本机禁网复制、逐文件比较，在开始前确保本地有辅助镜像。整个过程不向外发送卷内容。脚本会短暂停止服务，结束时恢复执行前的运行状态，并输出新卷名。脚本同时把原镜像标记为 `gentian-offline:<备份卷名>`，将镜像 ID 写入卷标签 `gentian.image`。若容器原本已停止，它会保持停止。

若本地开发时重建镜像导致旧镜像 ID 丢失，脚本只对匹配默认布局的只读容器打包旧程序和 CA 证书，逐文件比对并检查程序能启动。新生成的恢复镜像有独立 ID。运行时环境变量及数据卷不会写入镜像。外部配置的环境变量需另行保留。

```sh
./scripts/backup.sh
docker volume ls --filter label=gentian.role=backup
```

只有脚本成功退出并打印的新卷才是已校验的备份。备份位于同一 Docker 主机，适合快速回滚。长期备份应另做加密的异机副本，避免直接上传含密钥的整卷。定期检查备份保留量。宿主机绑定挂载请停机后自行复制整个数据根目录，保留文件权限。参见 [Docker 卷备份与迁移](https://docs.docker.com/engine/storage/volumes/#back-up-restore-or-migrate-data-volumes)。

## 在副本上检查恢复

替换 `BACKUP` 的值，使用生成备份时的镜像。先复制到一个未使用的独立卷，再在副本上执行 `init`，避免写入备份或运行中的服务卷。

```sh
set -eu
BACKUP='替换为上面输出的备份卷名'
RESTORED="gentian-restore-$(date -u +%Y%m%dT%H%M%SZ)"
docker volume inspect "$BACKUP" >/dev/null
if docker volume inspect "$RESTORED" >/dev/null 2>&1; then exit 1; fi
docker volume create "$RESTORED"
docker run --rm --network none --read-only \
  --mount "type=volume,src=$BACKUP,dst=/source,readonly" \
  --mount "type=volume,src=$RESTORED,dst=/copy" \
  debian:trixie-slim sh -ec '
    test -s /source/db/gentian.sqlite
    test -s /source/secrets/master-key
    test -s /source/secrets/vapid
    cp -a /source/. /copy/
    diff -qr /source /copy
  '
IMAGE=$(docker volume inspect --format '{{index .Labels "gentian.image"}}' "$BACKUP")
docker image inspect "$IMAGE" >/dev/null
docker run --rm --network none --read-only --cap-drop ALL \
  --mount "type=volume,src=$RESTORED,dst=/data" "$IMAGE" init
```

检查通过后若要切换，在独立的 Compose 覆盖文件中将顶层 `volumes.gentian-data` 设为 `external: true` 和 `name: <恢复卷名>`。先停原实例，再带覆盖文件启动并核对配置、账号、订阅和日历。保留原卷和只读备份，直到确认恢复完成。
