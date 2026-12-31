import {
  format,
  type CodeDrop,
  type CodeRule,
  type CodeCategory,
  type Rule,
  type Prefs,
  type Item,
} from './api.ts'
export const categories = ['live', 'permanent', 'welfare'] as const
export const codeNames = { live: '前瞻兑换码', permanent: '常驻兑换码', welfare: '活动福利码' }
export const codePath = (kind: CodeCategory = 'live') =>
  kind === 'live' ? '/codes' : '/codes?category=' + kind
export const codeField = (kind: CodeCategory = 'live') => (kind === 'live' ? 'codes' : kind)
export const gameCodeRule = (rule?: Rule, kind?: CodeCategory) => rule?.[codeField(kind)]
export const eventCodeRule = (item: Item, p: Prefs) =>
  item.codeCategory
    ? p.games[item.game]?.[item.codeCategory]
    : (p.dropRules?.[item.drop || item.id] ?? p.games[item.game]?.codes)
export const dropTitle = (d: CodeDrop) => (d.category ? codeNames[d.category] : d.version + ' 版本前瞻')
export function sourceLabel(d: CodeDrop) {
  const community = d.sources.some((s) => s.community)
  const official = d.sources.some((s) => !s.community)
  return community ? (official ? '官方与社区' : '社区整理') : '官方来源'
}
export function sourceCaption(d: CodeDrop) {
  const label = sourceLabel(d)
  const origins = [...new Set(d.sources.map((s) => s.origin).filter(Boolean))]
  return origins.length ? label + ' · ' + origins.join('、') : label
}
export const hasCodes = (id: string) => ['ys', 'sr', 'zzz', 'ww'].includes(id)
export const emptyCodes = (): CodeRule => ({ mode: 'off', deadline: false, calendar: false })
export const hasCodeRule = (r?: CodeRule) =>
  !!r && (r.mode === 'first' || r.mode === 'each' || r.deadline || r.calendar)
export const hasGameCodes = (r?: Rule) => categories.some((k) => hasCodeRule(gameCodeRule(r, k)))
export const gameCodeSummary = (r?: Rule, live = true) =>
  categories
    .filter((k) => (k !== 'live' || live) && hasCodeRule(gameCodeRule(r, k)))
    .map((k) => codeNames[k] + ' · ' + codeSummary(gameCodeRule(r, k), k))
    .join(' / ')
export function codeSummary(r?: CodeRule, kind: CodeCategory = 'live') {
  if (!r) return ''
  return [
    r.mode === 'first'
      ? '首批提醒'
      : r.mode === 'each'
        ? kind === 'live'
          ? '每批提醒'
          : '新码提醒'
        : '',
    r.deadline ? '截止前 1 小时' : '',
    r.calendar ? '日历截止点' : '',
  ]
    .filter(Boolean)
    .join(' · ')
}
// Date-only deadlines expire at the next Beijing midnight. This value
// is for sorting and availability, never for displaying a guessed clock.
function expiry(d: CodeDrop) {
  if (!d.end || d.conflict) return Infinity
  return d.end.length === 10 ? Date.parse(d.end + 'T00:00:00+08:00') + 86400000 : Date.parse(d.end)
}
export function codeCountdownAt(d: CodeDrop) {
  if (d.category === 'permanent' || !d.end || d.end.length <= 10 || d.conflict) return null
  const at = Date.parse(d.end)
  return Number.isFinite(at) ? at : null
}
export function codeState(d: CodeDrop, now: number) {
  if (d.codes.length && d.codes.every((c) => c.revoked)) return '已撤回'
  const until = expiry(d)
  if (until <= now) return '已过期'
  if (!Number.isFinite(until) && d.category !== 'permanent') {
    const last = d.category ? Math.max(d.anchor, d.checked || 0) : d.anchor
    if (now >= (last + (d.category ? 30 : 3) * 86400) * 1000) return '时效未知'
  }
  if (!d.codes.length) return d.start && Date.parse(d.start) > now ? '即将开播' : '等待发码'
  return '已公布'
}
export function codeBoard(drops: CodeDrop[], marks: Record<string, boolean>, now: number) {
  const published: CodeDrop[] = [],
    waiting: CodeDrop[] = [],
    history: CodeDrop[] = []
  for (const d of drops) {
    const state = codeState(d, now)
    if (state === '已公布') published.push(d)
    else if (state === '即将开播' || state === '等待发码') waiting.push(d)
    else history.push(d)
  }
  published.sort((a, b) => expiry(a) - expiry(b) || b.anchor - a.anchor)
  waiting.sort((a, b) => a.anchor - b.anchor)
  history.sort((a, b) => b.anchor - a.anchor)
  const pending = published.flatMap((drop) =>
    drop.codes.filter((c) => !c.revoked && !marks[c.id]).map((code) => ({ drop, code })),
  )
  const open = new Set(pending.map(({ drop }) => drop.id))
  return {
    pending,
    waiting,
    history,
    active: published.filter((d) => open.has(d.id)),
    finished: published.filter((d) => !open.has(d.id)),
  }
}
export function codeDeadline(d: CodeDrop, now: number) {
  if (codeState(d, now) === '已撤回') return d.category ? '兑换码已撤回' : '官方已撤回本场兑换码'
  if (d.conflict) return '截止时间有冲突，正在核对'
  if (d.category === 'permanent') return '长期收录 · 以游戏内为准'
  if (!d.end)
    return codeState(d, now) === '时效未知'
      ? '无法确认当前是否仍可兑换'
      : d.codes.length
        ? d.category
          ? '来源未注明截止时间'
          : '官方暂未注明截止时间'
        : '公布后自动更新'
  if (d.end.length === 10) return d.end + ' 截止 · 北京时间，未注明时刻'
  return format(d.end) + ' 截止 · 本地时间'
}
export function codeExpiry(d: CodeDrop, now: number) {
  const label = codeDeadline(d, now)
  if (!d.end || d.end.length === 10 || d.conflict || codeState(d, now) === '已撤回') return label
  const delta = Date.parse(d.end) - now
  const left =
    delta > 0
      ? delta < 3600000
        ? ' · 剩余 ' + Math.ceil(delta / 60000) + ' 分钟'
        : ' · 剩余 ' + Math.ceil(delta / 3600000) + ' 小时'
      : ''
  return label + left
}
