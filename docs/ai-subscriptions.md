# Gentian 周期任务与 AI 助手

本页对应数据库版本 7。链接使用本机开发地址，部署后请从自己的 Gentian 站点进入。站点的公告解析模型和玩家选择的助手分别工作。玩家无需在 Gentian 填写模型密钥，也无需绑定游戏账号。

## 开始使用

1. 登录后打开[我的订阅 → 周期任务](http://localhost:8080/subscriptions/tasks)，勾选想跟踪的项目。也可在「添加订阅」的内容选择页仅选择日常或周常。旧账号升级时全部默认关闭。
2. 选择提醒时区、日常时刻、周常提醒日及时间。游戏旁的调节按钮可查看刷新依据，单独设定时刻或静音。同一时刻的提醒默认合并。只想勾选时可保持提醒关闭。
3. 需要主动通知时，在「订阅管理」启用邮件或浏览器通知。选择「同步到私人日历」会使用现有私人日历或生成一条新链接。启用日历闹钟后，设置过提醒时刻的任务会附上闹钟。外部日历客户端可能延后刷新。
4. 首页「我的任务」显示本期进度，全完成时收起。日历可展开查看未来七天。勾选和撤销只作用于当前一期。每期从刷新时刻算起，到下一次刷新前结束。Gentian 无法自行判断玩家在游戏里是否已完成任务。

## 国服基础规则

每款游戏先提供一项日常和一项周常。以下是可订阅的基础清单及参考资料，包含第三方攻略。时刻为北京时间，周常基线为周一。覆盖范围不代表每项子玩法都有独立条目。星布谷地的周常是每周检查补签机会，具体活动是否开放仍以游戏内为准。

| 游戏 | 日常 | 周常 | 基础分界 |
| --- | --- | --- | --- |
| 原神 | [每日委托](https://wiki.biligame.com/ys/委托) | [每周征讨](https://game8.jp/genshin/667771) | 04:00 |
| 崩坏：星穹铁道 | 每日实训 | 模拟宇宙每周积分 | [04:00](https://esports.gg/news/honkai-star-rail/what-time-does-the-honkai-star-rail-daily-reset-happen/) |
| 绝区零 | [每日活跃](https://senseos.gg/guides/zenless-zone-zero/zenless-zone-zero-daily-and-weekly-resets/) | [丽都周纪](https://www.taptap.cn/moment/618185972844069885) | 04:00 |
| 星布谷地 | [每日星球事务](https://askpetitplanet.com/zh-hans/wiki/daily-reset) | [每周补签检查](https://mumu-petitplanet.com/zh-cn/footprints/) | 06:00 |
| 鸣潮 | [每日活跃](https://wutheringwaves.wiki.gg/wiki/Daily_Reset) | [每周战歌重奏](https://nod.wiki/zh-cn/wuthering-waves/wiki/dungeons/20010008) | 04:00 |
| 洛克王国：世界 | [每日材料采集](https://gl.ali213.net/html/2026-4/1761179.html) | [赛季作业](https://news.17173.com/content/04122026/124104654.shtml) | 04:00 |
| 明日方舟 | 日常任务 | 周常任务 | [04:00](https://wiki.biligame.com/arknights/任务) |
| 明日方舟：终末地 | [每日活跃](https://www.gamersky.com/handbook/202601/2079685_5.shtml) | [危境再现](https://endfield.wiki.gg/) | 04:00 |

## 自动维护

- 新游戏接入游戏目录和官方公告采集器后，系统会自动提供每日和每周清单。没有可信规则时标记为「个人清单」，按北京时间零点分期并暂停发送定时提醒。识别到有效公告后沿用原任务 ID 和用户的选择。新增独立玩法仍由玩家自行订阅。
- 后台按公告内容、校验逻辑和模型配置版本扫描，自动补扫历史公告。已暂停的游戏暂不扫描。优先用站点的 Responses 接口摘录规则。图片证据需要同一模型两次独立读取且结果一致。服务端校验原文、适用范围、时刻和期限，共用站点的模型预算。模型明确因输出上限截断时，在预算内用更高上限重试一次。失败时先用文本规则，暂时不可用时安排重试。平日刷新直接计算，无需逐人调用模型。
- 识别常驻玩法、明确的全服调整、限时循环、延期和暂停一次刷新。限时循环需要明确的起止日期、时分、名称和周期。若同一公告反复提到成对的每日及每周目标，明确写有每周重置，且唯一活动窗口的两端与该游戏基础刷新点吻合，系统会按活动边界分期，在来源中单独标明。相同生效时间的规则发生冲突时回退到可用的历史规则并暂停相关新提醒。公告修订时旧版证据自动失效。可在后台「公告数据 → 公告详情 → 周期任务」查阅依据。
- 游戏分期使用国服时区，提醒按用户时区落到本期内。完成后停止本期后续提醒，投递前复查订阅与进度。私人日历使用独立 UID，向前保留一天，向后生成 14 天，已完成保留勾选并取消该期闹钟。

## 连接助手

[安装说明](http://localhost:8080/skills/gentian)可公开分享，包含 [SKILL.md](../web/public/skills/gentian/SKILL.md) 和实例的 MCP 地址。链接中没有登录凭据。登录后从[我的订阅 → AI 助手](http://localhost:8080/subscriptions/ai)选择客户端，复制安装指令交给助手，按提示安装并在浏览器确认。支持只添加远程 MCP。复制链接不会立刻授权。

以本机 Codex 为例，下载 Skill 文件到 `~/.agents/skills/gentian/SKILL.md`，添加服务。客户端自动发起登录时按提示完成。需要另行登录或请求进度写权限时使用第二条命令。

```sh
codex mcp add gentian --url http://localhost:8080/mcp
codex mcp login gentian --scopes subscriptions:read,completion:write,events:write,codes:write,changes:write
```

登录命令列出了可以申请的权限。在浏览器选择游戏，写入开关默认都关闭。可只允许其中任一项，或只读连接。已有连接继续按原来的范围工作。已安装旧版 Skill 的用户需要更新 [SKILL.md](../web/public/skills/gentian/SKILL.md) 并重新打开会话。需要新增写权限时，从客户端重新发起授权，核对新连接后可以断开旧连接。

| 工具 | 能做什么 |
| --- | --- |
| `list_subscriptions` | 查看实际授权、订阅、发码单场设置、可选任务及简报偏好 |
| `get_briefing` | 聚合同款游戏同一时刻的截止事项，返回个人日程、清单、变动、口令和公告速读 |
| `list_schedule` | 按游戏、种类、时区和日期筛选，最多 31 天。`ending=true` 只列出区间内截止的项目，包含已完成项 |
| `list_codes` | 按场次查询版本、奖励、剩余秒数、来源、标记和实际生效规则。精度不足或来源冲突时不显示倒计时 |
| `preview_subscription` | 一次预览一个目标，包括整款游戏或单场的首批、每批、截止前一小时和日历订阅 |
| `preview_briefing` | 预览简报偏好。与订阅调整一样，须用户在十分钟内回站确认。并发修改后需要重新预览 |
| `set_completion` | `completion:write` 仅完成或撤销当前一期周期任务 |
| `set_event_completion` | `events:write` 仅标记或撤销进行中的已订阅活动和卡池 |
| `set_code_marks` | `codes:write` 仅记录或撤销同场的兑换标记，不执行游戏兑换 |
| `set_changes_seen` | `changes:write` 仅将指定的变动标为已读，不会隐藏后续更新 |

### 试用简报

1. 打开[我的简报](http://localhost:8080/subscriptions/ai?tab=briefing)，选时区、时间和关注内容。日程范围可以是未来 24 小时、3 天、7 天或本周剩余时间。周一零点为新一周的起点。周期任务按游戏服务器分期。未勾选的栏目不会进入定时简报。
2. 预览按当前时间计算。多条连接可分别预览，未连接时展示本人全部订阅。预览不修改已读或去重记录。也可以请助手“每天晚上八点告诉我本周将截止的活动、未完成日常、没有兑换的口令和未读变动，有变化再发”，核对偏好后在网页确认。
3. 把定时指令交给支持计划任务的助手。每次运行调用一次 `get_briefing`，参数为 `{"scheduled":true}`。时刻和时区修改后需同步助手的计划。其他栏目和范围下次查询立即生效。临时按偏好查看用 `{"personalized":true}`。单纯调用查询不会勾选任务、标记兑换或将变动设为已读。
4. 去重按每条连接的上次成功查询比较，保留新增、变更和新一期任务。倒计时的自然递减不会导致重复提醒。没有内容时选择静默，助手收到 `silent=true` 应跳过消息。如果客户端取到结果后投递失败，后续可通过临时查询找回完整清单。定时计划需在助手端停用。

连接管理可逐项撤销写入权限。断开立即使该连接及待确认预览失效，已保存的订阅和任务进度保留。定时简报需要客户端具备调度能力并由用户启用。安装 Skill 不会自动开启推送。客户端保留的对话和查询结果由该客户端管理。

安装格式见 [Agent Skills](https://agentskills.io/specification) 和 [Codex MCP](https://developers.openai.com/codex/mcp/)。本机验证了 Codex CLI 授权，以及 Claude Code 的服务注册、授权页面和拒绝回调。页面还提供 [Claude Code](https://code.claude.com/docs/en/mcp)、[Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)、[ChatGPT](https://developers.openai.com/plugins/build/auth) 与 VS Code 的配置指引，具体版本和账户权限仍需在客户端验证。云端助手需要可达的 HTTPS 地址。

## 部署与维护

继续使用单个 Gentian 容器。反向代理需保留 `/.well-known/`、`/oauth/`、`/mcp`、`/skills/` 和网页/API 路径，`PUBLIC_URL` 与对外地址一致。避免记录授权请求的完整查询串、请求体或 Authorization 头。只允许注册本地回调或指定服务的回调地址。授权码使用 PKCE S256，访问令牌有效期最多 30 分钟，刷新令牌轮换，授权最长 90 天。[授权协议](https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization)与[接口说明](../contracts/README.md)。

升级先备份原卷和对应的程序。恢复时使用同一恢复点的数据库与镜像，详见[存储与恢复](storage.md)。不要让旧程序直接打开升级后的数据库。
