# Gentian HTTP 接口

除标为站点根路径的接口外，以下路径以 `/api/v1` 为前缀。除图片读写和日历下载外，请求和成功响应采用 JSON，错误响应为简短中文文本。站内写请求携带与 `PUBLIC_URL` 完全一致的 `Origin` 和 `X-Gentian: 1`，常规请求体上限 128 KiB，单张游戏图片上限 8 MiB。浏览器从同源发送，自动携带挑战或登录 Cookie。前端实现见 [api.ts](../web/src/api.ts)。

## 公开数据

| 方法与路径 | 响应 |
| --- | --- |
| `GET /healthz`（站点根路径） | 数据库可访问时返回 `{"ok":true}` |
| `GET /games` | 游戏数组，每项包含 `id`、`name`、`studio`、`region` 和 `art`。其中 `icon`、`cover` 各含 `url`、`custom`、`width`、`height`、`updated`。空 URL 表示使用内置图片 |
| `GET /games/{game}/art/{slot}?v={hash}` | `icon` 返回 PNG，`cover` 返回 JPEG。优先返回自定义图。支持 HEAD、ETag 和 If-None-Match，指纹匹配时缓存 1 天，无图片时返回 404 |
| `GET /events` | 日程数组，支持单选 `game`、`type` 和起止日期 `from`、`to`。例如 `/api/v1/events?game=sr&type=banner&from=2027-01-01&to=2027-01-31` |
| `GET /changes` | 最近 24 小时的公开调整，按时间倒序，最多 12 项。每项包含 `id`、`at`、`reason`、`previous` 与 `current`，后两项为变动前后的日程摘要。只提供公开日程信息 |
| `GET /events/{id}` | `event`、公告标题 `title`、纯文本 `text` 和图片地址 `images`，无图片时可为 `null` |
| `GET /code-drops` | 返回近期记录、尚未截止的场次和常驻码，可按 `game` 筛选。前瞻沿用原格式，常驻和活动福利的 `category` 分别为 `permanent` 和 `welfare`，每条记录含一个码。来源的 `origin` 为平台，`community=true` 表示社区收录。包含 `id`、`game`、`version`、`anchor`、可选的 `start`、`end`、`conflict`、`codes`、`sources`、`revision`、`updated`、`checked`。起止采用北京时间 RFC 3339 或仅日期，其他时间为 Unix 秒 |
| `GET /code-drops/{id}` | 单条记录详情。`codes[]` 保存稳定的 `id`、原样 `value`、可选的 `reward`、`released`、`revoked` 及首次发现时间 `found`。`events` 中的 `live` 及 `code` 截止节点用 `drop` 关联兑换码记录，活动福利截止额外包含 `codeCategory=welfare`，通知链接可用 `/?event={记录 ID}` |
| `GET /me` | 游客得到空 `id`、`smtp` 和 VAPID 公钥 `vapid`。登录后还包含 `email`、`keys`、`prefs`、`revision`、当前设备 `push`、其他会话是否登记推送 `otherPush`、账号暂停状态 `notificationsPaused` 及已生成的 `calendar` 地址 |

活动、卡池的公开日程 `title` 将可识别的公告动作与名称分开。例如「现实之上六百米 · 复刻寻访」在开始和截止节点共用同一个标题，节点状态由 `start`、`end` 决定。标题经过处理时，`sourceTitle` 保留解析时的标题供检索。详情顶层 `title` 仍为原公告标题。

国服游戏标识见下表。

| 运营方 | 游戏和标识 |
| --- | --- |
| 米哈游 | 原神 `ys`、崩坏：星穹铁道 `sr`、绝区零 `zzz`、星布谷地 `planet` |
| 库洛游戏 | 鸣潮 `ww` |
| 腾讯游戏 | 洛克王国：世界 `roco` |
| 鹰角网络 | 明日方舟 `ak`、明日方舟：终末地 `endfield` |

版本日程可带原公告标题 `sourceTitle`。可选的 `brief` 为从原公告正文中逐字核对过的摘录，和模型的 `summary` 分开。

事件可选字段 `aliases` 列出合并前的其他事件 ID。`GET /events/{id}` 可通过任一来源 ID 查询合并后的日程。订阅覆盖与完成标记对所有来源 ID 生效。`checks` 中每项提供 `doc`、`title`、`method` 和 `evidence`，记录关联公告、合并原因或独立图片复核。`reviewNote` 说明仍待确认的原因。仅日期的边界按全天导出，不附带闹钟。

事件 `kind` 为 `event`、`banner`、`version`、`live` 或 `code`。`start` 和 `end` 分别为带时差的 RFC 3339 时间、仅日期的 `YYYY-MM-DD` 或未知时的空字符串。`method` 为 `ai`、`rules` 或 `official`。`evidence` 为可核对的时间片段，`imageVerified` 为可选的海报复核标记。`tentative` 的事件只展示，`cancelled` 的事件停止提醒。`sequence` 表示事件修订号，`updated` 为 Unix 秒。

## 无密码账号

| 方法与路径 | 请求与效果 |
| --- | --- |
| `POST /auth/email/request` | `{"email":"player@example.org"}`，成功后保留挑战 Cookie |
| `POST /auth/email/verify` | `{"code":"012345"}`，验证成功创建或登录账号，换发会话 Cookie。登录和绑定邮箱的验证合计每个来源每 5 分钟最多 90 次，每个验证码最多尝试 5 次 |
| `POST /auth/passkeys/{register,login}/options` | 返回标准 `publicKey` 参数，保留挑战 Cookie |
| `POST /auth/passkeys/{register,login}/verify` | 提交对应的 WebAuthn 注册或断言 JSON，成功登录 |
| `POST /auth/logout` | 撤销当前会话及此会话设备推送 |
| `POST /me/email/{request,verify}` | 沿用上述邮箱格式，绑定到当前账号 |
| `POST /me/activity` | 已登录页面在可见时首次打开、恢复可见或有用户交互时发送 `{}`，成功返回 `true`。账号由会话确定，时间由服务端生成。前端同一账号 5 分钟内不重复上报，定时刷新不触发上报 |
| `POST /me/passkeys/register/{options,verify}` | 添加通行密钥，沿用上述注册格式 |
| `DELETE /me/email`、`DELETE /me/passkeys/{id}` | 解绑，至少保留一种登录方式。解绑邮箱同时关闭邮件提醒 |

管理登录方式要求 15 分钟内登录。会话失效返回 401，需要重新认证返回 403，账号或绑定冲突返回 409，限频返回 429。未配置 SMTP 时请求验证码返回 503。

所有按来源计数的接口对 IPv4 使用单个地址，对 IPv6 使用 `/64` 前缀。申请验证码时，每个来源每 10 分钟限 15 次，每个邮箱每分钟限 1 次、每小时限 8 次。全站登录与绑定邮箱共用每分钟 60 次、每小时 300 次的发信额度。被限流拒绝的请求不消耗全站发信额度。

## 私人订阅

`PUT /me/code-marks/{码 ID}` 接受 `{"done":true}` 或 `{"done":false}`，仅修改当前账号的一条标记。`GET /me` 返回账号的 `codeMarks`，公开数据不含个人状态。

游戏规则的 `codes`、`permanent` 和 `welfare` 分别控制前瞻、常驻和活动福利。新增两项相互独立，默认省略。常驻使用 `"permanent":{"mode":"each","deadline":false,"calendar":false}`。活动福利使用相同结构，新码提醒为 `each`，只启用截止或日历时使用 `off`。关闭全部选项时移除对应字段。各类别均统一接收官方和社区来源，没有来源偏好字段。只有前瞻接受单场覆盖和 `first`。

前瞻游戏规则可增加 `"codes":{"mode":"first","deadline":true,"calendar":true}`。`mode` 支持 `off`、`first` 和 `each`。`deadline` 控制截止前一小时提醒，`calendar` 控制私人日历截止节点。缺省均关闭，启用任一项后允许 `types:[]`。`prefs.dropRules` 以场次 ID 为键，值与 `codes` 结构一致，最多 300 个，单场设置优先。`code` 只用于展示日程类型，不放入 `types`。

`PUT /me/subscriptions` 整体替换当前账号的订阅偏好。先取得 `GET /me` 的 `revision`。登录后的请求可带 `X-Gentian-Account` 标明页面正在操作的账号 ID，服务端仍使用会话 Cookie 认证，账号不匹配时拒绝请求并返回 409。新账号的 `prefs` 可为空对象。保存成功直接返回新的 `revision` 和 `calendar` 地址，未生成或已撤销时地址为空字符串。可选的 `ensureCalendar: true` 会在同一条 SQL 更新中创建缺失的私人日历，保留已存在的地址。省略或传 `false` 时不改变日历地址。修订号冲突返回 409，订阅与地址均不修改，应刷新后由用户重新确认。

```json
{
  "revision": 0,
  "ensureCalendar": true,
  "prefs": {
    "games": {
      "ys": {"types": ["event", "banner"], "before": 60, "last": 1440}
    },
    "overrides": {},
    "completed": {},
    "muted": {},
    "muteChanges": false,
    "calendarMode": "full",
    "calendarAlarms": false,
    "email": false
  }
}
```

`before` 为开始前分钟数，可选 0、15、60。`last` 为结束前分钟数，可选 0、60、1440。0 表示关闭该节点。`overrides` 以事件 ID 为键，`true` 单独关注、`false` 取消关注并移出订阅日历，最多 500 条。没有游戏规则的单独关注默认提前 60 分钟和 1440 分钟。新增仅任务或兑换码规则时沿用这组默认值，保留已有规则的明确设置。邮件开关要求已验证邮箱且已配置 SMTP。

`muted` 最多 1000 条，按事件 ID 设置 `true` 只关闭该日程的定时通知、主动变更通知和日历闹钟，保留日程、站内变动与完成状态。移除对应键恢复原规则。普通日程合并后的旧 ID 仍可匹配。兑换码按游戏与单场设置独立处理。

`completed` 最多 1000 条，按事件 ID 记录完成状态。标记完成后跳过定时提醒、变更通知和 ICS 内的 VALARM，保留订阅和日历事件。`muteChanges` 为 true 时关闭此账号的日程变更通知。`calendarMode` 支持 `full`（默认）、`both`（分别导出开始与截止节点）、`start`、`end`。节点以 `-start` 或 `-end` 区分 UID，沿用原事件修订序号。`calendarAlarms` 默认关闭，开启后依据 before 和 last 设置日历提醒。

| 方法与路径 | 请求与效果 |
| --- | --- |
| `GET /me/changes` | 当前账号近 30 天未读变动，最多 50 条，字段与公开变动相同，但 `id` 仅用于个人已读操作。过滤未订阅和已完成的事件 |
| `PUT /me/changes` | 提交 `{"ids":[3,5],"seen":true}` 标为已读，`false` 撤销。最多 50 项，只更新当前账号仍匹配的记录，不修改订阅修订号。连续变动会更换记录 ID，旧请求不影响新记录 |
| `POST /me/push` | 发送 `PushSubscription.toJSON()` 中的 `endpoint` 与 `keys`，替换本会话的设备。无效密钥或不支持的推送服务返回 400。每个账号最多登记 10 台有效设备，超限新增返回 409。会话过期或退出登录后停止投递并清理绑定 |
| `DELETE /me/push` | 停用本会话设备 |
| `PUT /me/calendars` | 缺失时签发，否则复用当前私人链接，返回 `{"calendar":"…"}` |
| `POST /me/calendars` | 显式轮换私人链接，原链接立即失效，返回 `{"calendar":"…"}` |
| `DELETE /me/calendars` | 撤销当前链接，返回 `{"calendar":""}` |
| `GET /cal/{token}.ics`（站点根路径） | 只读 iCalendar，无需会话。支持 ETag 和 `If-None-Match`，未变化时返回 304，无效或已撤销返回 404 |

## 周期任务

`GET /tasks` 公开返回当前和即将开始的周期模板。`id` 在同一游戏中稳定，`days` 为间隔天数，`weekday` 使用 0 至 6 表示星期日到星期六，`clock` 使用北京时间。`source`、`doc`、`evidence` 和 `url` 描述依据。可选 `from` 与 `until` 为 Unix 秒，结束时刻不含在内。`skip` 表示跳过本次刷新，`conflict` 表示来源冲突。

`PUT /me/subscriptions` 沿用原有修订号。例如可以使用下列偏好只订阅任务。

```json
{
  "games": {
    "ys": {"types": [], "before": 0, "last": 0, "tasks": {"daily": "", "weekly": "0@18:00"}}
  },
  "routine": {"zone": "Asia/Shanghai", "daily": "20:00", "weekly": "19:00", "weekday": 6, "calendar": true, "separate": false}
}
```

- `tasks` 以 `daily`、`weekly` 或目录内 `extra-` 开头的 ID 为键。键缺失表示未订阅，空字符串跟随默认值，`-` 关闭提醒，`HH:MM` 或周常的 `星期@HH:MM` 覆盖提醒时刻。每款游戏最多 40 项。
- `routine` 的默认时刻留空表示不提醒。`zone` 是 IANA 时区，默认北京时间。`separate` 为真时分开发送同时到期的任务。`calendar` 单独决定是否写入私人日历。日历闹钟仍受 `calendarAlarms` 控制。
- `GET /me/tasks` 返回 `{at,revision,items}`。默认是当前一期，`?range=week` 可看未来七天。实例包含 `id,game,task,title,start,end,remind,done,version`，时间以 Unix 秒表示，未设提醒时省略 `remind`。
- `PUT /me/tasks` 接受 `{"instance":"实例 ID","version":0,"done":true}`，返回本期实例。重试相同目标幂等，跨期或更新冲突返回 409。任务进度有独立版本号。
- `GET /admin/docs/{id}` 的 `cycles` 给出本版公告的扫描方式、检查时间及已校验规则。

## AI 助手

`GET /assistant` 公开返回站点 `origin` 和 `version`。登录后，`GET /me` 的 `assistantConnected` 表示当前账号在本站是否有已成功查询且授权未过期的助手。以下站内接口需要本人登录会话。

| 方法与路径 | 行为 |
| --- | --- |
| `POST /me/assistants/review` | 提交 `{query}` 检查授权请求，返回客户端、回调、可选写权限及有效期十分钟的请求标识 |
| `POST /me/assistants/consent` | 提交 `{request,games,writable,writes,approve}`，确认或拒绝后返回已核验的回调地址 `location` |
| `GET /me/assistants` | 连接列表、授权范围、首次成功查询标志、最近操作和到期时间。仅其他站点的授权带有 `otherSite: true`，仍可撤销，不计入本站连接 |
| `DELETE /me/assistants/{id}` | 撤销本人的连接和关联预览 |
| `DELETE /me/assistants/{id}/scopes/{scope}` | 立即撤回该连接的一项写入权限，新增权限需重新走 OAuth |
| `GET /me/briefing`、`PUT /me/briefing` | 读取、更新 `{revision,settings}`。站内提交携带简报修订号，冲突返回 409 |
| `POST /me/briefing/preview` | 登录后传 `{settings,grant?}`，按本人连接范围预览。未指定连接时预览全部个人订阅，不推进增量记录 |
| `GET /me/drafts/{id}` | 查看本人订阅调整或简报偏好的前后差异。不会提交变更 |
| `POST /me/drafts/{id}` | 提交 `{approve,allowGame?,reminder?,codes?}` 确认或取消。额外授权游戏需显式选择，空提醒值恢复默认。有效期十分钟。修订冲突返回 409，失效、已处理或其他账号返回 404 |

站点根路径提供 `/.well-known/oauth-authorization-server` 和 `/.well-known/oauth-protected-resource/mcp`。`/oauth/authorize` 是站内授权页。外部注册 `POST /oauth/register` 使用 JSON，`POST /oauth/token` 和 `POST /oauth/revoke` 使用表单，`/mcp` 使用 Streamable HTTP 与 Bearer 令牌。这四个外部端点不使用站内写请求头，会话 Cookie 不能代替 MCP 凭据。

每个来源每小时最多请求注册 24 次，全站每小时最多新增 120 个客户端。已有 10,000 个客户端时停止接受新注册。超限返回 429 和 `slow_down`。注册满 24 小时且没有关联授权或待确认授权请求的客户端会被清理，需要时可重新注册。

授权码绑定回调地址、客户端、PKCE S256 和本站 MCP 资源。`subscriptions:read` 允许查询和生成待确认预览。`writable` 仅代表原周期任务写入权限 `completion:write`。`writes` 是独立勾选的额外权限数组，只接受本次授权页提供的选项。确认前所有写入默认关闭。每次调用在事务内核对授权、账号和游戏范围。

| 工具 | 授权与参数 |
| --- | --- |
| `list_subscriptions` | 返回 `scopes`、`allowed`、`subscriptions`、`dropRules`、`briefing` 等 |
| `list_schedule` | 可选 `game,kind,from,until,timezone,ending`，按本地日期左闭右开。条目有 `event,done,subscribed,actionable,sequence`，账号 `revision` 在顶层 |
| `list_codes` | 可选 `game,category,drop,history,timezone`。`drops[]` 包含类别 `live/permanent/welfare`、修订号、版本、来源、已发布的口令与标记和生效规则。仅已知确切截止才有 `remainingSeconds` |
| `get_briefing` | 可选 `game,date,week,timezone`。`personalized=true` 读取偏好效果，`scheduled=true` 在计划运行中应用偏好和去重，两者均不与 `date,week` 同用。任务时间保留 Unix 秒并增加本地时间，`focus` 按起始日分组 |
| `preview_subscription` | `kind=code` 时按 `category=live/permanent/welfare` 选择类别，默认前瞻。仅前瞻支持 `first` 和 `drop`。使用 `mode=first/each/off`、`deadline`、`calendar` 和可选的 `drop`。指定场次单独保存，关闭单场优先于整款游戏 |
| `preview_briefing` | 覆盖提供的设置项。`time` 为 HH:MM，`timezone` 为 IANA 时区，`range` 可选 `24h,3d,7d,week`，非空 `sections` 整体替换，`dedupe,skipEmpty` 为布尔值 |
| `set_completion` | `completion:write`，需要 `instance,version,done` |
| `set_event_completion` | `events:write`，需要 `id,sequence,revision,done` |
| `set_code_marks` | `codes:write`，需要 `drop,revision,ids,done`。一批 1 到 30 个同场口令 ID，不接受口令本身 |
| `set_changes_seen` | `changes:write`，需要 `ids` 传入 1 到 30 个属于本人的变动回执 ID |

普通增量请求先传 `incremental=true`，后续带相同筛选条件和 `cursor=上次的 nextCursor`。仅返回新增或更新项，游标过期时重新获取完整结果。计划查询单独维护快照，不能指定游标。`empty` 表示没有返回项目，`silent` 表示按偏好应跳过投递。更多示例见 [Skill](../web/public/skills/gentian/SKILL.md)。

## 站点管理

管理看板的 `storage` 包含应用版本 `build`、数据库版本 `schema`、数据根目录 `root`、SQLite 主文件大小 `database`、辅助文件大小 `sidecars`，以及 `uploads`、`cache` 各自的 `files` 和 `bytes`。大小单位为字节。图片统计只计入当前识别的游戏图片。公开接口不返回本机路径或密钥。

全部管理请求须带 `Authorization: Bearer <管理令牌>`，写请求仍需来源和 `X-Gentian`。管理令牌与浏览器登录会话各自独立。同一来源从首次失败起 5 分钟内累计失败 20 次后，后续管理 API 请求在该窗口结束前统一返回 429，`Retry-After` 表示剩余秒数。成功请求不计入失败次数。

| 方法与路径 | 响应或动作 |
| --- | --- |
| `GET /admin/code-drops?game=ww` | 可选 `group=live` 或 `group=rewards`。返回该游戏的 `items` 和最近 50 次修订 `history`，每条 `body` 为该版场次 JSON 字符串。`/admin/status` 的对应来源提供 `codes` 和 `rewards` 的开关和调度状态。公告详情的 `codeDrops` 提供关联场次 |
| `PUT /admin/games/{game}/rewards` | 以 `{"enabled":true}` 开关常驻码和活动福利码的自动采集，独立于前瞻采集 |
| `POST /admin/games/{game}/rewards/sync` | 手动触发一次常驻和活动福利同步，已有任务时返回 409 |
| `PUT /admin/games/{game}/codes` | `{"enabled":true}` 开启自动采集，`false` 暂停并保留记录 |
| `POST /admin/games/{game}/codes/sync` | 手动触发一次后台检查，已有任务时返回 409 |
| `GET /admin/status` | 当前 `config` 含默认关闭的 `permanentAI` 和 `welfareAI`，各游戏 `sources` 和采集状态，`storage` 返回存储概览，`sources[].art` 除公开字段外还有 `provider`、`release`、`checked`、`success`、`error` 和 `refreshing`，近 7 天仍可见的公告状态计数 `counts`，近 7 天请求数 `week`，今日 `calls`、`inputs`、`outputs`，原始日程总数 `events`、去重后的 `publicEvents`、其中待确认的 `pending`、并入其他日程的原始记录数 `merged`、公告数 `documents`、账号数 `users`、渠道统计 `channels`，最近 24 条公告摘要 `logs` 和 `smtp` |
| `GET /admin/docs` | 公告分页列表。可选 `page`、`game`、`state`、`recent=1`、`edited=1`（仅显示有修订的公告）和搜索词 `q`，匹配标题、正文或公告 ID |
| `GET /admin/docs/{id}` | 返回 `info`、正文 `text`、原始内容 `originalTitle` 和 `original`、图片 `cover` 和 `images`、各自的原始 `events`、按原始 ID 索引的 `effective`（有复核或合并时提供实际显示结果）、分页 `logs`。日志的 `trace` 包含模型、结构化提取与复核候选、校验标志、拒绝原因、来源、用量及生效结果。`info.revision` 和 `trace.revision` 分别表示最新来源版号和该次处理的来源版号。分批识图时 `trace.reads[].page` 从 1 开始，`trace.sections` 为真时表示日历分段，否则表示原图序号。`trace.cachedPages` 列出重试复用的序号。`trace.changes` 记录日程调整原因、原时间、新时间和安排通知的人数及渠道数。排队记录的 `trace` 为 `null` |
| `GET /admin/docs/{id}/revisions` | 按采集顺序倒序分页，每页 5 个快照。每项含 `revision`、`at`、标题、正文、保存的原始内容、图片地址和与上一版比对的 `changes` 字段，每个差异含 `field`、`before`、`after` |
| `POST /admin/docs/{id}/reparse` | 对已保存的公告手动重新排队，成功返回 `true`。处理中的任务或重复的手动排队返回 409，找不到公告返回 404 |
| `PUT /admin/games/{game}` | `{"paused":true}` 暂停自动采集，`false` 恢复并安排采集 |
| `POST /admin/games/{game}/sync` | 请求单次采集指定游戏，包括暂停自动采集的游戏 |
| `POST /admin/games/{game}/art/refresh` | 同步更新两张官方图，保留自定义图。重复刷新返回 409，上游不可用或部分失败返回 502。可查询管理状态获取具体结果 |
| `PUT /admin/games/{game}/art/{slot}` | 以原始二进制请求体上传单张 PNG、JPEG 或静态 WebP。位置为 `icon` 或 `cover`。格式或尺寸不符返回 400，超过 8 MiB 返回 413 |
| `DELETE /admin/games/{game}/art/{slot}` | 移除对应位置的自定义图，恢复最近可用的官方图片，无官方图时回退内置图片 |
| `GET /admin/users` | 可选 `page`、`q`（用户 ID 片段或完整邮箱）、`channel`（`email`、`push`、`calendar`、`paused`）、`activity` 和 `minIdleDays`。返回脱敏邮箱、渠道状态、订阅偏好、活跃记录及人数统计，不返回任何登录凭据、推送地址或日历链接 |
| `PUT /admin/users/{id}/notifications` | `{"paused":true}` 暂停邮件和推送，`false` 恢复。订阅偏好和私人日历不变。用户通过 `GET /me` 的 `notificationsPaused` 获取状态 |
| `GET /admin/smtp` | 返回 `enabled`、`host`、`port`、`security`、`user`、`from`、`revision` 和 `hasPassword`。不返回密码。版本 0 代表尚未在后台保存 |
| `GET /admin/smtp/preview` | 返回邮件示例数组，每项含 `name`、`subject`、`preview`、`text` 和 `html`。使用固定示例和站点公开地址，HTML 内嵌图标并停用链接。无需启用 SMTP，不读取收件人或发送邮件 |
| `PUT /admin/smtp` | 提交邮件配置，成功后立即生效，返回格式同读取接口。邮件配置独立于模型配置，版本冲突返回 409 |
| `POST /admin/smtp/test` | 使用同一配置体，额外传入 `to` 指定一个测试收件邮箱。停用时也允许测试。中继接收后返回 `true`，不保存配置。每站每分钟最多 5 次，超限返回 429，投递失败返回 502 |
| `PUT /admin/config` | 保存下列配置并返回最新配置。读取时只给出 `hasKey`，不会返回密钥 |
| `POST /admin/test` | 同样的配置体，用文本样例测试待保存的配置。计入当日额度但不改变配置 |
| `POST /admin/sync` | 异步唤醒所有未暂停的采集任务，成功仅表示已安排 |

分页从 `page=1` 开始，除修订历史外每页 15 条，响应包含 `page`、`size`、`total` 和 `items`（详情页用 `logs`）。公告状态为 `queued`、`processing`、`ai`、`rules`、`retry`、`skipped`。时间戳以 Unix 秒表示，`trace.duration` 的单位是毫秒。

`GET /admin/users` 的 `activityCounts` 按搜索和渠道统计所有分页的账号数。每个账号只属于下表中的一组。`activity` 选择分组，`minIdleDays` 指定连续无记录的最少天数（正整数）。两者同时指定时取交集，影响 `total` 和 `items`，不改变 `activityCounts`。无效分组或天数返回 400。

| `activity` | 判定规则，每天按 86400 秒计算 |
| --- | --- |
| `week` | 距上次主动活跃不足 7 天 |
| `month` | 距上次主动活跃已满 7 天、不足 30 天 |
| `service` | 近 30 天仅有日历同步或助手调用 |
| `quiet` | 连续 30–89 天无上述记录 |
| `inactive` | 连续至少 90 天无上述记录 |
| `observing` | 观察不足 30 天且尚无记录 |

每项附带分组 `activity`、观察起点 `observedSince`、最近登录 `lastLogin`、最近主动活跃 `lastActive`（包含登录）、最近日历同步 `lastCalendar`、最近助手调用 `lastAssistant`，未记录的时间为 0。`lastSession` 仍表示当前有效会话中最晚的创建时间。`idleDays` 从最近一次主动活跃、日历同步、助手调用或观察起点中最晚的一项算起，取已满的天数。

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
