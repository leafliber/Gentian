import type { CodeDrop, CodeRule } from './api'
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
export function codeState(d: CodeDrop, now: number) {
  if (d.codes.length && d.codes.every((c) => c.revoked)) return '已撤回'
  if (d.end) {
    const until = Date.parse(d.end.length === 10 ? d.end + 'T23:59:59.999+08:00' : d.end)
    if (until <= now) return '已过期'
  } else if (now >= (d.anchor + 3 * 86400) * 1000) return '时效未知'
  if (!d.codes.length) return d.start && Date.parse(d.start) > now ? '即将开播' : '等待发码'
  return '已公布'
}
export function codeExpiry(d: CodeDrop, now: number) {
  const state = codeState(d, now)
  if (state === '已撤回') return '官方已撤回本场兑换码'
  if (d.conflict) return '官方截止时间有冲突，正在核对'
  if (!d.end)
    return state === '时效未知'
      ? '无法确认当前是否仍可兑换'
      : d.codes.length
        ? '官方暂未注明截止时间'
        : '公布后自动更新'
  if (d.end.length === 10) return d.end + ' 截止 · 官方未注明时刻'
  const delta = Date.parse(d.end) - now
  const left =
    delta > 0
      ? delta < 3600000
        ? ' · 剩余 ' + Math.ceil(delta / 60000) + ' 分钟'
        : ' · 剩余 ' + Math.ceil(delta / 3600000) + ' 小时'
      : ''
  return d.end.slice(0, 16).replace('T', ' ') + ' 截止（北京时间）' + left
}
