import { format, type CodeDrop, type CodeRule } from './api.ts'
export const hasCodes = (id: string) => ['ys', 'sr', 'zzz', 'ww'].includes(id)
export const emptyCodes = (): CodeRule => ({ mode: 'off', deadline: false, calendar: false })
export const hasCodeRule = (r?: CodeRule) =>
  !!r && (r.mode === 'first' || r.mode === 'each' || r.deadline || r.calendar)
export function codeSummary(r?: CodeRule) {
  if (!r) return ''
  return [
    r.mode === 'first' ? '首批提醒' : r.mode === 'each' ? '每批提醒' : '',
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
export function codeState(d: CodeDrop, now: number) {
  if (d.codes.length && d.codes.every((c) => c.revoked)) return '已撤回'
  const until = expiry(d)
  if (until <= now) return '已过期'
  if (!Number.isFinite(until) && now >= (d.anchor + 3 * 86400) * 1000) return '时效未知'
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
  if (codeState(d, now) === '已撤回') return '官方已撤回本场兑换码'
  if (d.conflict) return '官方截止时间有冲突，正在核对'
  if (!d.end)
    return codeState(d, now) === '时效未知'
      ? '无法确认当前是否仍可兑换'
      : d.codes.length
        ? '官方暂未注明截止时间'
        : '公布后自动更新'
  if (d.end.length === 10) return d.end + ' 截止 · 北京时间，官方未注明时刻'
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
