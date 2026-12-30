import { dateOnly, localDay, type CodeDrop, type Item, type Prefs, type Rule, type User } from './api.ts'
import { codeNames, categories, codeField, emptyCodes, eventCodeRule, hasCodeRule } from './codes.ts'
import { dayHeading, follows, hasCompletion } from './personal.ts'

// Also used for a single event when there is no game-level subscription.
export const emptyGameRule = (): Rule => ({ types: [], before: 60, last: 1440 })

export function eventOverride(e: Item, p: Prefs) {
  for (const id of [e.id, ...(e.aliases ?? [])]) {
    if (p.overrides[id] !== undefined) return p.overrides[id]
  }
}

export function isMuted(e: Item, p: Prefs) {
  return [e.id, ...(e.aliases ?? [])].some((id) => p.muted?.[id])
}
export function setMuted(e: Item, p: Prefs, on: boolean) {
  for (const id of [e.id, ...(e.aliases ?? [])]) delete p.muted?.[id]
  if (on) (p.muted ??= {})[e.id] = true
}

export function ruleTime(rule: Rule) {
  return (
    [
      rule.before ? '开始前 ' + (rule.before === 60 ? '1 小时' : rule.before + ' 分钟') : '',
      rule.last ? '截止前 ' + (rule.last === 1440 ? '1 天' : '1 小时') : '',
    ]
      .filter(Boolean)
      .join(' · ') || '未设定时提醒'
  )
}

export function channels(u: User, pushAllowed: boolean) {
  if (u.notificationsPaused) return ''
  return [
    u.prefs.email && u.email && u.smtp ? '邮件' : '',
    u.push && pushAllowed ? '本机推送' : '',
    u.otherPush ? '其他设备推送' : '',
  ]
    .filter(Boolean)
    .join('、')
}

export function localReminder(at: number, now: number) {
  const d = new Date(at)
  return dayHeading(localDay(d), now) + ' ' + d.toTimeString().slice(0, 5)
}

// Scheduled estimates only. Changes and newly released codes are reactive.
export function reminderPlan(
  e: Item,
  p: Prefs,
  now: number,
  drop?: CodeDrop,
  marks: Record<string, boolean> = {},
) {
  const off = (reason: string) => ({ at: 0, reason })
  if (e.cancelled || e.tentative || !follows(e, p)) return off('暂无提醒')
  if (e.kind === 'code') {
    const code = eventCodeRule(e, p)
    if (!code?.deadline) return off(code?.mode !== 'off' ? '新码公布时提醒' : '仅同步兑换截止')
    if (!drop || drop.conflict || !drop.end) return off('截止时间待确认')
    if (drop.end.length === 10) return off('仅公布日期')
    if (!drop.codes.some((c) => !c.revoked && !marks[c.id] && (!c.released || c.released * 1000 <= now)))
      return off('暂无待兑换口令')
    const at = Date.parse(drop.end) - 3600000
    return at > now ? { at, reason: '兑换截止前' } : off('已进入截止前 1 小时')
  }
  if (hasCompletion(e, p)) return off('已完成')
  if (isMuted(e, p)) return off('已关闭此项提醒')
  if (dateOnly(e)) return off('仅公布日期')
  const rule = p.games[e.game] ?? emptyGameRule()
  const edges = [
    { raw: e.start, minutes: rule.before, reason: '开始前' },
    { raw: e.end, minutes: rule.last, reason: '截止前' },
  ]
    .filter(({ raw, minutes }) => raw.length > 10 && minutes > 0)
    .map(({ raw, minutes, reason }) => ({ at: Date.parse(raw) - minutes * 60000, reason }))
    .filter(({ at }) => Number.isFinite(at))
    .sort((a, b) => a.at - b.at)
  return edges.find(({ at }) => at > now) ?? off(edges.length ? '已过本次提醒时间' : '未设定时提醒')
}

// A saved game can change while its editor is open. Only write fields this
// editor changed. A concurrent removal must never resurrect the old game.
export function mergeGame(base: Rule, draft: Rule, latest: Rule) {
  const conflicts: string[] = []
  function merge<T>(a: T, b: T, c: T, field: string): T {
    if (b === a) return c
    if (c !== a && c !== b) conflicts.push(field)
    return b
  }
  const types = [...new Set([...latest.types, ...draft.types])].filter((k) =>
    merge(base.types.includes(k), draft.types.includes(k), latest.types.includes(k), '日程类型'),
  )
  const rule: Rule = {
    types,
    before: merge(base.before, draft.before, latest.before, '开始前'),
    last: merge(base.last, draft.last, latest.last, '截止前'),
  }
  const keys = new Set([base, draft, latest].flatMap((r) => Object.keys(r.tasks ?? {})))
  for (const key of keys) {
    const clock = merge(base.tasks?.[key], draft.tasks?.[key], latest.tasks?.[key], '周期任务')
    if (clock !== undefined) (rule.tasks ??= {})[key] = clock
  }
  for (const kind of categories) {
    const key = codeField(kind)
    const [a, b, c] = [base, draft, latest].map((r) => r[key] ?? emptyCodes())
    const codes = {
      mode: merge(a.mode, b.mode, c.mode, codeNames[kind] + '新码提醒'),
      deadline: merge(a.deadline, b.deadline, c.deadline, '兑换截止'),
      calendar: merge(a.calendar, b.calendar, c.calendar, '兑换码日历'),
    }
    if (hasCodeRule(codes)) rule[key] = codes
  }
  return { rule, conflicts: [...new Set(conflicts)] }
}
