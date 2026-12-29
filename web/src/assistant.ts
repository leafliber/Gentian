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
export interface Connection {
  id: string
  name: string
  games: string[]
  writable: boolean
  writes: string[]
  expires: number
  connected: boolean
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
