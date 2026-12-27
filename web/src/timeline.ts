import type { Item } from './api'

const day = 86_400_000

// Day numbers represent local calendar dates, not elapsed 24-hour intervals.
// This keeps adjacent dates equally wide over daylight saving changes.
export function shift(date: string, days: number) {
  return new Date(Date.parse(date) + days * day).toISOString().slice(0, 10)
}

export function firstMonday(anchor: string, weeks: number) {
  const weekday = (new Date(anchor).getUTCDay() + 6) % 7
  return shift(anchor, -weekday - Math.floor((weeks - 1) / 2) * 7)
}

function position(value: string) {
  if (value.length === 10) return Date.parse(value) / day
  const d = new Date(value)
  return (
    Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / day +
    (d.getHours() * 3600 + d.getMinutes() * 60 + d.getSeconds()) / 86400
  )
}

export interface Track {
  item: Item
  left: number
  right: number
  point: boolean
  earlier: boolean
  later: boolean
  order: number
}

export function tracks(
  items: Item[],
  first: string,
  length: number,
  selected: string,
  includeOngoing: boolean,
) {
  const base = position(first)
  const from = selected ? position(selected) - base : 0
  const until = from + (selected ? 1 : length)
  const rows: Track[] = []
  for (const item of items) {
    if (!item.start && !item.end) continue
    const start = position(item.start || item.end) - base
    const end = position(item.end || item.start) - base
    if (!Number.isFinite(start + end) || end < start || end < from || start >= until) continue
    if (!includeOngoing && start < from && end >= until) continue

    // A single known boundary is a milestone. A date with no clock has no
    // exact time, so center a milestone or shade the entire last calendar day.
    const point = !item.start || !item.end || (start === end && item.end.length > 10)
    const left = point && (item.start || item.end).length === 10 ? start + 0.5 : start
    const right = point ? left : end + (item.end.length === 10 ? 1 : 0)
    rows.push({
      item,
      point,
      left: Math.max(0, left / length) * 100,
      right: Math.min(1, right / length) * 100,
      earlier: start < 0,
      later: end >= length,
      // Order by first visible boundary. Put full-window spans last.
      order: start >= 0 ? start : end,
    })
  }
  return rows.sort((a, b) => a.order - b.order || a.item.id.localeCompare(b.item.id))
}
