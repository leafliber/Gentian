import type { User } from './api.ts'

export const permissions = [
  { scope: 'completion:write', name: '周期任务', hint: '完成或撤销当前一期的日常、周常任务。' },
  {
    scope: 'events:write',
    name: '活动完成',
    hint: '标记或撤销进行中的已订阅活动与卡池，完成后停止相应提醒。',
  },
  {
    scope: 'codes:write',
    name: '兑换标记',
    hint: '标记或撤销已兑换的口令。只记录进度，不会登录游戏或代为兑换。',
  },
  { scope: 'changes:write', name: '变动已读', hint: '将指定的订阅变动标为已读，未指定的消息保留。' },
]
export const allScopes = ['subscriptions:read', ...permissions.map((p) => p.scope)].join(',')
export const weeklyExample = {
  title: '订阅周常',
  text: '每周日晚上六点提醒我做绝区零周常。',
  hint: '助手会生成预览链接，在本站核对并确认后才会生效。',
}
export const weeklyAssistantPath = '/subscriptions/ai?example=weekly'
export function assistantInvitePath(account?: Pick<User, 'id' | 'assistantConnected'>) {
  if (!account) return ''
  if (!account.id) return '/skills/gentian?example=weekly'
  return account.assistantConnected === false ? weeklyAssistantPath : ''
}

// Only public instance URLs belong in a prompt shared with another application.
export function installPrompt(site: string) {
  const origin = new URL(site).origin
  return [
    '请为我安装 Gentian 游戏订阅 Skill，并连接我的 Gentian 站点。',
    '1. 读取 ' +
      origin +
      '/skills/gentian/SKILL.md，按当前环境支持的 Agent Skills 安装方式安装为 gentian。已有同名 Skill 时先核对来源，避免重复安装或覆盖个人修改。',
    '2. 使用当前环境的远程 MCP 配置方式连接 ' +
      origin +
      '/mcp（Streamable HTTP）。复用同一站点的现有连接，不覆盖其他站点。',
    '3. 如需登录，发起 OAuth 浏览器授权，由我选择游戏和权限。默认只读。支持的权限为 ' +
      allScopes +
      '，每项写入都须由我单独同意。不要索取或输出令牌、验证码、Cookie 或私人日历链接。',
    '4. 授权后调用 list_subscriptions 核对连接和实际权限，告知我安装结果。不要修改订阅、任务或提醒。若缺少安装或连接能力，说明哪一步未完成，并给出适用于当前环境的手动步骤。',
  ].join('\n')
}

export interface Connection {
  id: string
  name: string
  games: string[]
  writable: boolean
  writes: string[]
  expires: number
  connected: boolean
  otherSite?: boolean
  accessed: number
  action: string
}
export function granted(c: Pick<Connection, 'writable' | 'writes'>) {
  return permissions.filter((p) =>
    p.scope === 'completion:write' ? c.writable : c.writes?.includes(p.scope),
  )
}
export const sections = [
  { value: 'daily', label: '未完成日常' },
  { value: 'weekly', label: '未完成周常' },
  { value: 'deadlines', label: '即将截止' },
  { value: 'starts', label: '即将开始' },
  { value: 'codes', label: '未兑换口令' },
  { value: 'changes', label: '未读变动' },
  { value: 'briefs', label: '公告速读' },
]
export const ranges = [
  { value: '24h', label: '未来 24 小时' },
  { value: '3d', label: '未来 3 天' },
  { value: '7d', label: '未来 7 天' },
  { value: 'week', label: '本周剩余时间' },
]
export interface BriefingSettings {
  timezone: string
  time: string
  range: string
  sections: string[]
  skipEmpty: boolean
  dedupe: boolean
}
export function describeBriefing(o: BriefingSettings) {
  return [
    '每天 ' + o.time + ' · ' + o.timezone,
    '日程范围 · ' + ranges.find((r) => r.value === o.range)?.label,
    sections
      .filter((s) => o.sections.includes(s.value))
      .map((s) => s.label)
      .join('、'),
    [o.skipEmpty ? '空简报静默' : '空简报照常发送', o.dedupe ? '仅提醒新增或变动' : '每次完整简报'].join(
      ' · ',
    ),
  ]
}
export function jobPrompt(o: BriefingSettings) {
  return (
    '请在支持计划任务的客户端，每天 ' +
    o.time +
    '（' +
    o.timezone +
    '）执行一次 Gentian 简报。先核对用户是否已有同一计划，避免重复创建。每次仅调用一次 get_briefing，参数为 {"scheduled":true}。遵循网站已保存的栏目和范围。silent 为 true 时不发送消息，否则概括结果，保留游戏名、截止时刻和奖励，不要把仅日期补成时刻。不要标记完成、兑换或已读。若无法定时执行，请明确说明。'
  )
}
