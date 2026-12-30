import type { Prefs, Rule, Routine, Cycle } from './api.ts'
import { emptyGameRule } from './subscriptions.ts'
export const weekdays = ['周日', '周一', '周二', '周三', '周四', '周五', '周六']
export const routineDefaults = (r?: Routine) => ({
  zone: 'Asia/Shanghai',
  daily: '',
  weekly: '',
  weekday: 0,
  calendar: false,
  separate: false,
  ...r,
})
export const taskCount = (r?: Rule) => Object.keys(r?.tasks ?? {}).length
export const cycleLabel = (c: Cycle) =>
  c.days === 1 ? '每日' : c.days === 7 ? weekdays[c.weekday] : '每 ' + c.days + ' 天'
export const cycleReset = (c: Cycle) =>
  c.skip
    ? '本次暂停刷新'
    : cycleLabel(c) + ' ' + c.clock + (c.source === '个人清单' ? ' 清空进度' : ' 刷新')
export function reminderText(value: string | undefined, weekly: boolean, r?: Routine) {
  if (value === undefined) return '未订阅'
  if (value === '-') return '不提醒'
  const [first, second] = value.split('@')
  const clock = second || first || (weekly ? r?.weekly : r?.daily)
  return clock
    ? (weekly ? weekdays[second ? Number(first) : (r?.weekday ?? 0)] + ' ' : '') + clock
    : '不提醒'
}
export function setTasks(p: Prefs, game: string, selection: Record<string, string>) {
  const r = p.games[game] ?? emptyGameRule()
  if (Object.keys(selection).length) r.tasks = { ...selection }
  else delete r.tasks
  if (!r.tasks && !r.types.length && !r.codes && !r.permanent && !r.welfare) delete p.games[game]
  else p.games[game] = r
}
export function taskName(key: string) {
  return key === 'daily' ? '日常' : key === 'weekly' ? '周常' : '其他周期任务'
}
