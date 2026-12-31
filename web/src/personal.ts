import {
  awaitingMaintenance,
  beforeSeason,
  dayOf,
  format,
  localDay,
  type Item,
  type Prefs,
  type CodeDrop,
} from './api.ts'
import { codeBoard, eventCodeRule, hasCodeRule } from './codes.ts'
import { moments, type Moment } from './agenda.ts'
import { shift } from './timeline.ts'

export function follows(item: Item, p: Prefs) {
  if (item.kind === 'code') return hasCodeRule(eventCodeRule(item, p))
  for (const id of [item.id, ...(item.aliases ?? [])])
    if (p.overrides[id] !== undefined) return p.overrides[id]
  return p.games[item.game]?.types?.includes(item.kind) ?? false
}

export function inCalendar(item: Item, p: Prefs) {
  if (item.tentative) return false
  return item.kind === 'code' ? !!eventCodeRule(item, p)?.calendar : follows(item, p)
}
export function hasCompletion(item: Item, p?: Prefs) {
  return [item.id, ...(item.aliases ?? [])].some((id) => !!p?.completed?.[id])
}
export function setCompletion(item: Item, p: Prefs, done: boolean) {
  p.completed ??= {}
  for (const id of item.aliases ?? []) delete p.completed[id]
  if (done) p.completed[item.id] = true
  else delete p.completed[item.id]
}

// Showing a subscribed game's codes must never opt the user into new notifications.
export function showDrop(drop: CodeDrop, p?: Prefs) {
  return !p || !!p.games[drop.game] || hasCodeRule(p.dropRules?.[drop.id])
}
export function pendingCodes(drops: CodeDrop[], marks: Record<string, boolean>, now: number) {
  return codeBoard(drops, marks, now).pending
}
export function homeCodes(pending: ReturnType<typeof pendingCodes>, signedIn: boolean) {
  return signedIn ? pending : pending.filter(({ drop }) => (drop.category ?? 'live') === 'live')
}

export function phase(e: Item, all: Item[], now: number) {
  if (e.cancelled) return '已取消'
  if (e.tentative) return '待确认'
  const pending = beforeSeason(e, all, now)
  if (pending) return pending
  const today = localDay(new Date(now))
  if (e.start && (e.start.length > 10 ? Date.parse(e.start) > now : e.start > today)) return '即将开始'
  if (awaitingMaintenance(e, all, now)) return '进行中'
  const end = e.end || e.start
  if (end.length > 10 ? Date.parse(end) <= now : end < today)
    return e.end ? '已结束' : e.kind === 'version' ? '已更新' : '已开始'
  if (!e.end) return '今天'
  return '进行中'
}
export function actionable(e: Item, all: Item[], now: number) {
  // A person can confirm their own completion with a known deadline alone.
  // Keep future season gates, uncertain dates and expired entries excluded.
  return (e.kind === 'event' || e.kind === 'banner') && phase(e, all, now) === '进行中'
}
// Use the same seven local dates as the default calendar. Date-only
// announcements have no trustworthy second for a countdown.
export function homeDeadlines(list: Item[], all: Item[], now: number) {
  const end = shift(localDay(new Date(now)), 7)
  return moments(
    list.filter((e) => e.end.length > 10 && actionable(e, all, now)),
    true,
  ).filter((n) => n.day < end && n.at !== null && n.at > now)
}
export function closing(e: Item, all: Item[], now: number) {
  return phase(e, all, now) === '进行中' && e.end.length > 10 && Date.parse(e.end) < now + 48 * 3600000
}
export function byDeadline(a: Item, b: Item) {
  const edge = (e: Item) =>
    !e.end ? Infinity : Date.parse(e.end.length === 10 ? e.end + 'T23:59:59.999' : e.end)
  return edge(a) - edge(b) || a.id.localeCompare(b.id)
}
export function todayFocus(list: Item[], now: number) {
  const today = localDay(new Date(now))
  const nodes = moments(
    list.filter(
      (e) =>
        !e.cancelled &&
        !e.tentative &&
        e.kind !== 'code' &&
        (!e.end || e.end.length === 10 || Date.parse(e.end) > now),
    ),
    false,
  )
  const seen = new Set<string>()
  const priority = (n: Moment) => {
    if (n.edge === 'end') return 0
    if (n.item.kind === 'live' || n.item.kind === 'version') return n.at !== null && n.at <= now ? 3 : 1
    return 2
  }
  const todayNodes = nodes
    .filter((n) => n.day === today && (n.edge === 'start' || n.at === null || n.at > now))
    .sort((a, b) => priority(a) - priority(b))
    .filter((n) => {
      if (seen.has(n.item.id)) return false
      seen.add(n.item.id)
      return true
    })
  // Collapse only simultaneous, timed deadlines. Never let a busy game
  // consume all three slots before other games have a chance to appear.
  const groups = new Map<string, Moment & { key: string; entries: Item[] }>()
  for (const node of todayNodes) {
    const key = node.edge === 'end' && node.at !== null ? node.item.game + ':' + node.at : node.item.id
    const group = groups.get(key)
    if (group) group.entries.push(node.item)
    else groups.set(key, { ...node, key, entries: [node.item] })
  }
  return { today: [...groups.values()].slice(0, 3), next: nodes.find((n) => n.day > today) }
}

// A three-hour overlap makes a day worth highlighting. The shortcut
// names the day, so its count and calendar include the whole day.
export function cluster(list: Item[], now: number) {
  const last = shift(localDay(new Date(now)), 7)
  const ends = list
    .filter(
      (e) =>
        !e.cancelled &&
        !e.tentative &&
        e.kind !== 'code' &&
        e.end.length > 10 &&
        Date.parse(e.end) > now &&
        dayOf(e.end) < last,
    )
    .sort(byDeadline)
  for (const [i, e] of ends.entries()) {
    const start = Date.parse(e.end)
    const day = dayOf(e.end)
    for (let j = i + 1; j < ends.length; j++) {
      const other = ends[j]
      if (dayOf(other.end) !== day || Date.parse(other.end) - start > 3 * 3600000) break
      if (other.game !== e.game) return ends.filter((n) => dayOf(n.end) === day)
    }
  }
  return []
}
export function dayHeading(day: string, now: number) {
  const today = localDay(new Date(now))
  return day === today
    ? '今天'
    : day === shift(today, 1)
      ? '明天'
      : day.slice(5).replace('-', '/') + ' 周' + '日一二三四五六'[new Date(day + 'T12:00').getDay()]
}
export function focusLabel(n: Moment, now: number) {
  const past = n.at !== null && n.at <= now
  const action =
    n.edge === 'end'
      ? '截止'
      : n.item.kind === 'live'
        ? past
          ? '已开播'
          : '开播'
        : n.item.kind === 'version'
          ? past
            ? '已更新'
            : '更新'
          : past
            ? '已开启'
            : '开始'
  return (n.at === null ? '今天 ' : format(n.item[n.edge]).slice(-5) + ' ') + action
}

export function briefs(list: Item[], all: Item[], now: number) {
  const docs = new Set<string>()
  const result = []
  for (const item of [...list].sort(
    (a, b) => Number(!!b.brief) - Number(!!a.brief) || b.updated - a.updated,
  )) {
    if (
      item.kind !== 'event' ||
      docs.has(item.doc) ||
      !['即将开始', '进行中', '今天'].includes(phase(item, all, now))
    )
      continue
    const text = item.brief || (item.method === 'ai' ? item.summary : '')
    if (
      text.length < 10 ||
      text.length > 124 ||
      /https?:|兑换码|版本维护前|[0-9]{1,2}[:：][0-9]{2}/.test(text)
    )
      continue
    const label = /等级|等阶|前置|解锁|条件|主线/.test(text)
      ? '参与条件'
      : /领取|获得|奖励|兑换/.test(text)
        ? '奖励领取'
        : /挑战|玩法|参与|完成|投稿/.test(text)
          ? '玩法说明'
          : ''
    if (!label) continue
    docs.add(item.doc)
    result.push({ item, text, label })
  }
  // Keep the best excerpt first, then give other games a turn.
  const games = new Set<string>()
  const first = result.filter(({ item }) => {
    if (games.has(item.game)) return false
    games.add(item.game)
    return true
  })
  return [...first, ...result.filter((entry) => !first.includes(entry))]
}

type Stamp = Pick<Item, 'id' | 'game' | 'title' | 'kind' | 'start' | 'end' | 'tentative' | 'cancelled'>
export interface Change {
  id: number
  at: number
  reason: string
  previous: Stamp
  current: Stamp
}
export function changeText({ previous: a, current: b, reason }: Change) {
  const when = (s: Stamp) => (s.cancelled ? '已取消' : s.tentative ? '待确认' : format(s.start || s.end))
  if (reason !== '时间变更') return { label: reason, before: when(a), after: when(b) }
  const end = a.end !== b.end
  const before = end ? a.end : a.start,
    after = end ? b.end : b.start
  let label = end ? '截止调整' : '开始调整'
  if (
    before &&
    after &&
    (before.length === 10) === (after.length === 10) &&
    Date.parse(after) !== Date.parse(before)
  ) {
    const sooner = Date.parse(after) < Date.parse(before)
    label = end ? (sooner ? '提前截止' : '延长截止') : sooner ? '提前开始' : '推迟开始'
  }
  return { label, before: format(before) || '待定', after: format(after) || '待定' }
}
