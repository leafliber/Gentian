import { taskCount } from './tasks.ts'
import { hasCodes, hasCodeRule, hasGameCodes, codeField } from './codes.ts'
import { moments } from './agenda.ts'
import { hasCompletion } from './personal.ts'
import { emptyGameRule, setMuted } from './subscriptions.ts'
import { localDay, type Item, type Rule, type Prefs, type CodeRule, type CodeCategory } from './api.ts'

export const newSubscription = '/subscriptions/new'
export const calendarPage = '/subscriptions/calendar'
export const loginPage = '/subscriptions/login'
export const gameSetup = (id: string) => newSubscription + '?game=' + encodeURIComponent(id)
export const gameCodesSetup = (id: string, kind: CodeCategory = 'live') =>
  gameSetup(id) + '&codes=' + (kind === 'live' ? '1' : kind)
export const dropSetup = (id: string) => newSubscription + '?drop=' + encodeURIComponent(id)

// Re-read the saved game at commit time. A guest may have logged in
// after opening the code form, with schedules and tasks already set.
export function applyGameCodes(p: Prefs, game: string, codes: CodeRule, kind: CodeCategory = 'live') {
  if (kind === 'live' && !hasCodes(game)) return
  const key = codeField(kind)
  const existing = p.games[game]
  if (hasCodeRule(codes)) {
    const rule = existing ?? emptyGameRule()
    p.games[game] = { ...rule, [key]: { ...codes } }
  } else if (existing) {
    delete existing[key]
    if (!existing.types.length && !taskCount(existing) && !hasGameCodes(existing)) delete p.games[game]
  }
}

export function validSelection(picks: string[], rule: Rule) {
  const hasTasks =
    picks.length === 1
      ? taskCount(rule) > 0
      : rule.tasks?.daily !== undefined || rule.tasks?.weekly !== undefined
  return (
    picks.length > 0 &&
    (hasTasks ||
      hasCodeRule(rule.permanent) ||
      hasCodeRule(rule.welfare) ||
      rule.types.length > 0 ||
      (hasCodeRule(rule.codes) && picks.every(hasCodes)))
  )
}

export function newGameIds(picks: string[], prefs: Prefs) {
  return [...new Set(picks)].filter((id) => !prefs.games[id])
}

// An add wizard can outlive a login or a revision conflict. Never turn it
// into an edit or partially apply a stale selection at commit time.
export function addGames(prefs: Prefs, picks: string[], rule: Rule) {
  if (!validSelection(picks, rule) || newGameIds(picks, prefs).length !== picks.length)
    throw new Error('订阅已变化，请重新选择要添加的游戏')
  applyRules(prefs, picks, rule)
}

export function applyRules(prefs: Prefs, picks: string[], rule: Rule) {
  for (const id of picks) {
    const next = { ...rule, types: [...rule.types] }
    if (!hasCodes(id) || !hasCodeRule(rule.codes)) delete next.codes
    else next.codes = { ...rule.codes! }
    for (const key of ['permanent', 'welfare'] as const) {
      if (hasCodeRule(rule[key])) next[key] = { ...rule[key]! }
      else delete next[key]
    }
    const tasksForGame = rule.tasks ?? prefs.games[id]?.tasks
    if (tasksForGame) next.tasks = { ...tasksForGame }
    if (picks.length > 1) {
      // Bulk edits may only apply shared templates. Keep per-game exceptions.
      const tasks = { ...prefs.games[id]?.tasks }
      for (const key of ['daily', 'weekly']) {
        if (rule.tasks?.[key] !== undefined) tasks[key] = tasks[key] ?? rule.tasks[key]
      }
      if (Object.keys(tasks).length) next.tasks = tasks
      else delete next.tasks
    }
    prefs.games[id] = next
  }
}

export function setEventReminder(prefs: Prefs, event: Item, enabled: boolean) {
  setMuted(event, prefs, false)
  for (const id of event.aliases ?? []) delete prefs.overrides[id]
  if (enabled === !!prefs.games[event.game]?.types.includes(event.kind)) delete prefs.overrides[event.id]
  else prefs.overrides[event.id] = enabled
}

export function upcoming(items: Item[], games: string[], rule: Rule, now: number, prefs?: Prefs) {
  const today = localDay(new Date(now))
  const list = items.filter((e) => {
    if (!games.includes(e.game) || e.cancelled || e.tentative || hasCompletion(e, prefs)) return false
    if (e.kind === 'code')
      return e.codeCategory
        ? hasCodeRule(rule[e.codeCategory])
        : hasCodes(e.game) && hasCodeRule(prefs?.dropRules?.[e.id] ?? rule.codes)
    for (const id of [e.id, ...(e.aliases ?? [])]) {
      if (prefs?.overrides[id] !== undefined) return prefs.overrides[id]
    }
    return rule.types.includes(e.kind)
  })
  return moments(list, false)
    .filter((m) => (m.at === null ? m.day >= today : m.at > now))
    .slice(0, 3)
}

export function hasCalendarItems(p: Prefs) {
  return (
    Object.values(p.games).some(
      (r) =>
        r.types.length ||
        r.codes?.calendar ||
        r.welfare?.calendar ||
        (p.routine?.calendar && taskCount(r)),
    ) ||
    Object.values(p.overrides).some(Boolean) ||
    Object.values(p.dropRules ?? {}).some((r) => r.calendar)
  )
}

export function calendarLinks(address: string) {
  let url: URL
  try {
    url = new URL(address)
  } catch {
    return
  }
  if (!/^https?:$/.test(url.protocol) || url.username || url.password || !url.pathname.endsWith('.ics'))
    return
  const native = url.href.replace(/^https?:/, 'webcal:')
  const remote = url.protocol === 'https:' && !['localhost', '127.0.0.1', '[::1]'].includes(url.hostname)
  return {
    native,
    google: remote
      ? 'https://calendar.google.com/calendar/render?cid=' + encodeURIComponent(native)
      : '',
    outlook: remote
      ? 'https://outlook.live.com/calendar/0/addfromweb?url=' +
        encodeURIComponent(url.href) +
        '&name=Gentian'
      : '',
  }
}
