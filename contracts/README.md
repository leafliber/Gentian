# Gentian HTTP 接口

除健康检查和日历订阅外，以下路径以 `/api/v1` 为前缀。除图片读写和日历下载外，请求和成功响应采用 JSON，错误响应为简短中文文本。写请求携带与 `PUBLIC_URL` 完全一致的 `Origin` 和 `X-Gentian: 1`，常规请求体上限 128 KiB，单张游戏图片上限 8 MiB。浏览器从同源发送，自动携带挑战或登录 Cookie。前端实现见 [api.ts](../web/src/api.ts)。

## 公开数据

| 方法与路径 | 响应 |
| --- | --- |
| `GET /healthz`（站点根路径） | 数据库可访问时返回 `{"ok":true}` |
| `GET /games` | 游戏数组，每项包含 `id`、`name`、`studio`、`region` 和 `art`。其中 `icon`、`cover` 各含 `url`、`custom`、`width`、`height`、`updated`。空 URL 表示使用内置图片 |
| `GET /games/{game}/art/{slot}?v={hash}` | `icon` 返回 PNG，`cover` 返回 JPEG。优先返回自定义图。支持 HEAD、ETag 和 If-None-Match，指纹匹配时缓存 1 天，无图片时返回 404 |
| `GET /events` | 日程数组，支持单选 `game`、`type` 和起止日期 `from`、`to`。例如 `/api/v1/events?game=sr&type=banner&from=2027-01-01&to=2027-01-31` |
| `GET /events/{id}` | `event`、公告标题 `title`、纯文本 `text` 和图片地址 `images`，无图片时可为 `null` |
| `GET /code-drops` | 返回最近 60 天以及尚未截止的场次，可用 `game=ys`、`sr`、`zzz`、`ww` 筛选。包含 `id`、`game`、`version`、`anchor`、可选的 `start`、`end`、`conflict`、`codes`、`sources`、`revision`、`updated`、`checked`。起止采用北京时间 RFC 3339 或仅日期，其他时间为 Unix 秒 |
| `GET /code-drops/{id}` | 单场详情。`codes[]` 保存稳定的 `id`、原样 `value`、可选的 `reward`、`released`、`revoked` 及首次发现时间 `found`。`events` 中的 `live` 及 `code` 截止节点用 `drop` 关联场次，通知链接可用 `/?event={场次 ID}` |
| `GET /me` | 游客得到空 `id`、`smtp` 和 VAPID 公钥 `vapid`。登录后还包含 `email`、`keys`、`prefs`、`revision`、当前设备 `push` 及已生成的 `calendar` 地址 |

国服游戏标识见下表。

| 运营方 | 游戏和标识 |
| --- | --- |
| 米哈游 | 原神 `ys`、崩坏：星穹铁道 `sr`、绝区零 `zzz`、星布谷地 `planet` |
| 库洛游戏 | 鸣潮 `ww` |
| 腾讯游戏 | 洛克王国：世界 `roco` |
| 鹰角网络 | 明日方舟 `ak`、明日方舟：终末地 `endfield` |

事件可选字段 `aliases` 列出合并前的其他事件 ID。`GET /events/{id}` 可通过任一来源 ID 查询合并后的日程。订阅覆盖与完成标记对所有来源 ID 生效。`checks` 中每项提供 `doc`、`title`、`method` 和 `evidence`，记录关联公告、合并原因或独立图片复核。`reviewNote` 说明仍待确认的原因。仅日期的边界按全天导出，不附带闹钟。

事件 `kind` 为 `event`、`banner`、`version`、`live` 或 `code`。`start` 和 `end` 分别为带时差的 RFC 3339 时间、仅日期的 `YYYY-MM-DD` 或未知时的空字符串。`method` 为 `ai`、`rules` 或 `official`。`evidence` 为可核对的时间片段，`imageVerified` 为可选的海报复核标记。`tentative` 的事件只展示，`cancelled` 的事件停止提醒。`sequence` 表示事件修订号，`updated` 为 Unix 秒。

## 无密码账号

| 方法与路径 | 请求与效果 |
| --- | --- |
| `POST /auth/email/request` | `{"email":"player@example.org"}`，成功后保留挑战 Cookie |
| `POST /auth/email/verify` | `{"code":"012345"}`，验证成功创建或登录账号，换发会话 Cookie |
| `POST /auth/passkeys/{register,login}/options` | 返回标准 `publicKey` 参数，保留挑战 Cookie |
| `POST /auth/passkeys/{register,login}/verify` | 提交对应的 WebAuthn 注册或断言 JSON，成功登录 |
| `POST /auth/logout` | 撤销当前会话及此会话设备推送 |
| `POST /me/email/{request,verify}` | 沿用上述邮箱格式，绑定到当前账号 |
| `POST /me/passkeys/register/{options,verify}` | 添加通行密钥，沿用上述注册格式 |
| `DELETE /me/email`、`DELETE /me/passkeys/{id}` | 解绑，至少保留一种登录方式。解绑邮箱同时关闭邮件提醒 |

管理登录方式要求 15 分钟内登录。会话失效返回 401，需要重新认证返回 403，账号或绑定冲突返回 409，限频返回 429。未配置 SMTP 时请求验证码返回 503。

## 私人订阅

`PUT /me/code-marks/{码 ID}` 接受 `{"done":true}` 或 `{"done":false}`，仅修改当前账号的一条标记。`GET /me` 返回账号的 `codeMarks`，公开数据不含个人状态。

游戏规则可增加 `"codes":{"mode":"first","deadline":true,"calendar":true}`。`mode` 支持 `off`、`first` 和 `each`。`deadline` 控制截止前一小时提醒，`calendar` 控制私人日历截止节点。缺省均关闭，启用任一项后允许 `types:[]`。`prefs.dropRules` 以场次 ID 为键，值与 `codes` 结构一致，最多 300 个，单场设置优先。`code` 只用于展示日程类型，不放入 `types`。

`PUT /me/subscriptions` 整体替换当前账号的订阅偏好。先取得 `GET /me` 的 `revision`。新账号的 `prefs` 可为空对象。保存成功返回 `true`，再读取最新修订号。冲突返回 409，应刷新后由用户重新确认。

```json
{
  "revision": 0,
  "prefs": {
    "games": {
      "ys": {"types": ["event", "banner"], "before": 60, "last": 1440}
    },
    "overrides": {},
    "completed": {},
    "muteChanges": false,
    "calendarMode": "full",
    "calendarAlarms": false,
    "email": false
  }
}
```

`before` 为开始前分钟数，可选 0、15、60。`last` 为结束前分钟数，可选 0、60、1440。0 表示关闭该节点。`overrides` 以事件 ID 为键，`true` 单独关注、`false` 静音，最多 500 条。邮件开关要求已验证邮箱且已配置 SMTP。

`completed` 最多 1000 条，按事件 ID 记录完成状态。标记完成后跳过定时提醒、变更通知和 ICS 内的 VALARM，保留订阅和日历事件。`muteChanges` 为 true 时关闭此账号的日程变更通知。`calendarMode` 支持 `full`（默认）、`both`（分别导出开始与截止节点）、`start`、`end`。节点以 `-start` 或 `-end` 区分 UID，沿用原事件修订序号。`calendarAlarms` 默认关闭，开启后依据 before 和 last 设置日历提醒。

| 方法与路径 | 请求与效果 |
| --- | --- |
| `POST /me/push` | 发送 `PushSubscription.toJSON()` 中的 `endpoint` 与 `keys`，绑定本会话设备 |
| `DELETE /me/push` | 停用本会话设备 |
| `POST /me/calendars` | 新建或轮换私人链接，再从 `GET /me` 读取 `calendar` |
| `DELETE /me/calendars` | 撤销当前链接 |
| `GET /cal/{token}.ics`（站点根路径） | 只读 iCalendar，无需会话。支持 ETag 和 `If-None-Match`，未变化时返回 304，无效或已撤销返回 404 |

## 站点管理

管理看板的 `storage` 包含应用版本 `build`、数据库版本 `schema`、数据根目录 `root`、SQLite 主文件大小 `database`、辅助文件大小 `sidecars`，以及 `uploads`、`cache` 各自的 `files` 和 `bytes`。大小单位为字节。图片统计只计入当前识别的游戏图片。公开接口不返回本机路径或密钥。

全部管理请求须带 `Authorization: Bearer <管理令牌>`，写请求仍需来源和 `X-Gentian`。管理令牌与浏览器登录会话各自独立。

| 方法与路径 | 响应或动作 |
| --- | --- |
| `GET /admin/code-drops?game=ww` | 返回该游戏的 `items` 和最近 50 次修订 `history`，每条 `body` 为该版场次 JSON 字符串。`/admin/status` 的对应来源提供 `codes` 开关和调度状态。公告详情的 `codeDrops` 提供关联场次 |
| `PUT /admin/games/{game}/codes` | `{"enabled":true}` 开启自动采集，`false` 暂停并保留记录 |
| `POST /admin/games/{game}/codes/sync` | 手动触发一次后台检查，已有任务时返回 409 |
| `GET /admin/status` | 当前 `config`，各游戏 `sources` 和采集状态，`storage` 返回存储概览，`sources[].art` 除公开字段外还有 `provider`、`release`、`checked`、`success`、`error` 和 `refreshing`，近 7 天仍可见的公告状态计数 `counts`，近 7 天请求数 `week`，今日 `calls`、`inputs`、`outputs`，原始日程总数 `events`、去重后的 `publicEvents`、其中待确认的 `pending`、并入其他日程的原始记录数 `merged`、公告数 `documents`、账号数 `users`、渠道统计 `channels`，最近 24 条公告摘要 `logs` 和 `smtp` |
| `GET /admin/docs` | 公告分页列表。可选 `page`、`game`、`state`、`recent=1`、`edited=1`（仅显示有修订的公告）和搜索词 `q`，匹配标题、正文或公告 ID |
| `GET /admin/docs/{id}` | 返回 `info`、正文 `text`、原始内容 `originalTitle` 和 `original`、图片 `cover` 和 `images`、各自的原始 `events`、按原始 ID 索引的 `effective`（有复核或合并时提供实际显示结果）、分页 `logs`。日志的 `trace` 包含模型、结构化提取与复核候选、校验标志、拒绝原因、来源、用量及生效结果。`info.revision` 和 `trace.revision` 分别表示最新来源版号和该次处理的来源版号。分批识图时 `trace.reads[].page` 从 1 开始，`trace.sections` 为真时表示日历分段，否则表示原图序号。`trace.cachedPages` 列出重试复用的序号。`trace.changes` 记录日程调整原因、原时间、新时间和安排通知的人数及渠道数。排队记录的 `trace` 为 `null` |
| `GET /admin/docs/{id}/revisions` | 按采集顺序倒序分页，每页 5 个快照。每项含 `revision`、`at`、标题、正文、保存的原始内容、图片地址和与上一版比对的 `changes` 字段，每个差异含 `field`、`before`、`after` |
| `POST /admin/docs/{id}/reparse` | 对已保存的公告手动重新排队，成功返回 `true`。处理中的任务或重复的手动排队返回 409，找不到公告返回 404 |
| `PUT /admin/games/{game}` | `{"paused":true}` 暂停自动采集，`false` 恢复并安排采集 |
| `POST /admin/games/{game}/sync` | 请求单次采集指定游戏，包括暂停自动采集的游戏 |
| `POST /admin/games/{game}/art/refresh` | 同步更新两张官方图，保留自定义图。重复刷新返回 409，上游不可用或部分失败返回 502。可查询管理状态获取具体结果 |
| `PUT /admin/games/{game}/art/{slot}` | 以原始二进制请求体上传单张 PNG、JPEG 或静态 WebP。位置为 `icon` 或 `cover`。格式或尺寸不符返回 400，超过 8 MiB 返回 413 |
| `DELETE /admin/games/{game}/art/{slot}` | 移除对应位置的自定义图，恢复最近可用的官方图片，无官方图时回退内置图片 |
| `GET /admin/users` | 可选 `page`、`q`（用户 ID 片段或完整邮箱）和 `channel`（`email`、`push`、`calendar`、`paused`）。返回脱敏邮箱、渠道状态、订阅偏好及数量统计，不返回任何登录凭据、推送地址或日历链接 |
| `PUT /admin/users/{id}/notifications` | `{"paused":true}` 暂停邮件和推送，`false` 恢复。订阅偏好和私人日历不变。用户通过 `GET /me` 的 `notificationsPaused` 获取状态 |
| `GET /admin/smtp` | 返回 `enabled`、`host`、`port`、`security`、`user`、`from`、`revision` 和 `hasPassword`。不返回密码。版本 0 代表尚未在后台保存 |
| `PUT /admin/smtp` | 提交邮件配置，成功后立即生效，返回格式同读取接口。邮件配置独立于模型配置，版本冲突返回 409 |
| `POST /admin/smtp/test` | 使用同一配置体，额外传入 `to` 指定一个测试收件邮箱。停用时也允许测试。中继接收后返回 `true`，不保存配置。每站每分钟最多 5 次，超限返回 429，投递失败返回 502 |
| `PUT /admin/config` | 保存下列配置并返回最新配置。读取时只给出 `hasKey`，不会返回密钥 |
| `POST /admin/test` | 同样的配置体，用文本样例测试待保存的配置。计入当日额度但不改变配置 |
| `POST /admin/sync` | 异步唤醒所有未暂停的采集任务，成功仅表示已安排 |

分页从 `page=1` 开始，除修订历史外每页 15 条，响应包含 `page`、`size`、`total` 和 `items`（详情页用 `logs`）。公告状态为 `queued`、`processing`、`ai`、`rules`、`retry`、`skipped`。时间戳以 Unix 秒表示，`trace.duration` 的单位是毫秒。

`trace.reads[].candidates` 是单次模型请求返回的候选，空数组表示没有候选，`null` 表示没有可读的结构化结果。`trace.results` 是本轮处理后、跨公告核对前该公告的日程快照，包含规则结果、历史记录和取消项。`trace.retained` 列出这一轮沿用的日程 ID，旧日志可能没有该字段。即使本轮状态为 `skipped`，快照也可能保留已有日程。

### 邮件配置

```json
{
  "enabled": true,
  "host": "smtp.example.org",
  "port": 587,
  "security": "auto",
  "user": "notices@example.org",
  "from": "",
  "revision": 0,
  "password": "",
  "clearPassword": false
}
```

保存和测试都需使用最近读取的邮件 `revision`。首次认证请填入 `password`，后续留空沿用原密码。变更主机、端口、实际加密方式或账号后须提供新密码或设置 `clearPassword: true`。免认证中继需同时留空用户名和密码。发件邮箱 `from` 留空时使用 `user`。`security` 可取 `auto`、`tls`（隐式 TLS）或 `starttls`。自动模式按端口选择，465 使用隐式 TLS，其他端口使用 STARTTLS。

### 解析配置

```json
{
  "revision": 0,
  "enabled": true,
  "images": true,
  "verifyImages": true,
  "crossCheck": true,
  "endpoint": "https://api.openai.com/v1/responses",
  "model": "gpt-4.1-mini",
  "daily": 120,
  "timeout": 45,
  "interval": 15,
  "key": "",
  "clear": false
}
```

每次写入或测试均基于最近读取的 `config.revision`，旧修订会被拒绝。`key` 留空保留当前密钥，`clear: true` 清除密钥。更换接口时必须重填或清除原密钥。`daily` 单位为请求数，`timeout` 为秒，`interval` 为分钟。取值范围及重新解析条件见[运行指南](../README.md)。
