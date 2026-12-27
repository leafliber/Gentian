import { dayOf, localDay, type Item } from './api.ts'
import { shift } from './timeline.ts'

export interface Moment {
  item: Item
  edge: 'start' | 'end'
  day: string
  at: number | null
  text: string
}
export interface DayGroup {
  day: string
  entries: Moment[]
  nowIndex: number
}

// The agenda is about changes on a date. A long-running event contributes
// one row per known boundary, keeping the original ID for its single reminder.
export function moments(items: Item[], onlyEnds: boolean): Moment[] {
  const list: Moment[] = []
  for (const item of items) {
    for (const edge of ['start', 'end'] as const) {
      const raw = item[edge]
      if (!raw || (edge === 'start' && (onlyEnds || raw === item.end))) continue
      const at = raw.length === 10 ? null : Date.parse(raw)
      if (at !== null && !Number.isFinite(at)) continue
      const text =
        edge === 'end'
          ? '截止'
          : item.kind === 'version'
            ? '更新'
            : item.kind === 'live'
              ? '直播'
              : '开始'
      list.push({ item, edge, day: dayOf(raw), at, text })
    }
  }
  return list.sort(
    (a, b) =>
      a.day.localeCompare(b.day) ||
      (a.at ?? Infinity) - (b.at ?? Infinity) ||
      a.item.id.localeCompare(b.item.id),
  )
}

export function agendaWindow(
  list: Moment[],
  now: number,
  days: number,
  selected: string,
  includePast: boolean,
) {
  const today = localDay(new Date(now))
  const start = selected || today
  const end = selected ? shift(selected, 1) : days ? shift(today, days) : ''
  const inRange = list.filter((n) => n.day >= start && (!end || n.day < end))
  const previous = selected ? [] : list.filter((n) => n.day < start)
  const visible = includePast ? previous.concat(inRange) : inRange
  const groups = new Map<string, DayGroup>()
  if (start === today) groups.set(today, { day: today, entries: [], nowIndex: 0 })
  for (const n of visible) {
    let group = groups.get(n.day)
    if (!group) {
      group = { day: n.day, entries: [], nowIndex: -1 }
      groups.set(n.day, group)
    }
    if (n.day === today && n.at !== null && n.at <= now) group.nowIndex++
    group.entries.push(n)
  }
  return {
    groups: [...groups.values()].sort((a, b) => a.day.localeCompare(b.day)),
    past: previous.length,
    more: !!end && !selected && list.some((n) => n.day >= end),
    deadlines: inRange.filter(
      (n) => n.edge === 'end' && n.at !== null && n.at > now && !n.item.cancelled && !n.item.tentative,
    ),
    count: inRange.length,
  }
}

export function countdown(until: number, now: number) {
  const seconds = Math.max(0, Math.ceil((until - now) / 1000))
  const days = Math.floor(seconds / 86400)
  const clock = [Math.floor(seconds / 3600) % 24, Math.floor(seconds / 60) % 60, seconds % 60]
    .map((n) => String(n).padStart(2, '0'))
    .join(':')
  return (days ? days + '天 ' : '') + clock
}
