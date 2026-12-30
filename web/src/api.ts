export class RequestError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

// An account hint prevents a stale tab from writing into a new cookie session.
let expectedAccount = ''
export function expectAccount(id: string) {
  expectedAccount = id
}
export async function api<T = unknown>(
  path: string,
  method = 'GET',
  data?: unknown,
  admin?: string,
): Promise<T> {
  const headers: Record<string, string> = { 'X-Gentian': '1' }
  if (expectedAccount && path.startsWith('me/')) headers['X-Gentian-Account'] = expectedAccount
  if (admin) headers.Authorization = 'Bearer ' + admin
  if (data !== undefined)
    headers['Content-Type'] = data instanceof Blob ? 'application/octet-stream' : 'application/json'
  const r = await fetch('/api/v1/' + path, {
    method,
    headers,
    signal: /^(me|auth|code-drops|games|events|tasks)(\/|$)/.test(path)
      ? AbortSignal.timeout(20000)
      : undefined,
    body: data === undefined ? undefined : data instanceof Blob ? data : JSON.stringify(data),
  })
  if (!r.ok) throw new RequestError((await r.text()).trim().slice(0, 140) || '服务暂不可用', r.status)
  return r.json()
}

export const labels = {
  event: '限时活动',
  banner: '限时卡池',
  version: '版本更新',
  live: '前瞻直播',
  code: '兑换码',
}
export type Kind = keyof typeof labels
export type ArtSlot = 'icon' | 'cover'
export interface ArtFile {
  url: string
  custom: boolean
  width: number
  height: number
  updated: number
}
export type Artwork = Record<ArtSlot, ArtFile>
export interface Game {
  art?: Artwork
  id: string
  name: string
  studio: string
  region: string
}
export interface Item {
  sourceTitle?: string
  brief?: string
  drop?: string
  id: string
  game: string
  kind: Kind
  codeCategory?: RewardCategory
  title: string
  start: string
  end: string
  cover: string
  summary: string
  evidence: string
  tentative: boolean
  cancelled: boolean
  method: string
  imageVerified?: boolean
  aliases?: string[]
  checks?: { doc: string; title: string; method: string; evidence: string }[]
  reviewNote?: string
  updated: number
  doc: string
}
export interface Routine {
  zone?: string
  daily?: string
  weekly?: string
  weekday?: number
  separate?: boolean
  calendar?: boolean
}
export interface Cycle {
  id: string
  game: string
  title: string
  days: number
  weekday: number
  clock: string
  source: string
  doc?: string
  conflict?: boolean
  skip?: boolean
  from?: number
  until?: number
  evidence?: string
  url?: string
}
export interface Task {
  id: string
  game: string
  task: string
  title: string
  start: number
  end: number
  remind?: number
  done: boolean
  version: number
}
export interface Rule {
  tasks?: Record<string, string>
  codes?: CodeRule
  permanent?: CodeRule
  welfare?: CodeRule
  types: Kind[]
  before: number
  last: number
}
export type CalendarMode = 'full' | 'both' | 'start' | 'end'
export interface Prefs {
  muted?: Record<string, boolean>
  routine?: Routine
  dropRules?: Record<string, CodeRule>
  calendarMode?: CalendarMode
  calendarAlarms?: boolean
  completed?: Record<string, boolean>
  muteChanges?: boolean
  games: Record<string, Rule>
  overrides: Record<string, boolean>
  email: boolean
}
export interface User {
  codeMarks?: Record<string, boolean>
  id: string
  email: string
  keys: { id: string; created: number }[]
  calendar: string
  push: boolean
  otherPush?: boolean
  notificationsPaused?: boolean
  assistantConnected?: boolean
  vapid: string
  smtp: boolean
  prefs: Prefs
  revision: number
}
export type RewardCategory = 'permanent' | 'welfare'
export type CodeCategory = 'live' | RewardCategory
export interface CodeRule {
  mode: 'off' | 'first' | 'each'
  deadline: boolean
  calendar: boolean
}
export interface GiftCode {
  id: string
  value: string
  reward?: string
  released?: number
  found: number
  revoked?: boolean
}
export interface CodeDrop {
  replacedBy?: string
  category?: RewardCategory
  id: string
  game: string
  version: string
  start?: string
  end?: string
  anchor: number
  checked?: number
  updated: number
  conflict?: boolean
  revision: number
  codes: GiftCode[]
  sources: {
    community?: boolean
    origin?: string
    key: string
    label: string
    url?: string
    at: number
    start?: string
    end?: string
    method?: string
    evidence?: string
    values?: string[]
    withdrawn?: boolean
  }[]
}
export interface Article {
  drop?: CodeDrop
  event: Item
  title: string
  text: string
  images: string[] | null
}
export const dateLabel = (at: number) =>
  at
    ? new Date(at * 1000).toLocaleString('zh-CN', {
        month: 'numeric',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      })
    : '等待同步'
export const localDay = (d: Date) =>
  [
    d.getFullYear(),
    String(d.getMonth() + 1).padStart(2, '0'),
    String(d.getDate()).padStart(2, '0'),
  ].join('-')
export const dayOf = (raw: string) => (raw.length > 10 ? localDay(new Date(raw)) : raw)
export function format(raw: string) {
  if (!raw) return ''
  if (raw.length === 10) return raw.slice(5).replace('-', '/')
  const d = new Date(raw)
  return localDay(d).slice(5).replace('-', '/') + ' ' + d.toTimeString().slice(0, 5)
}
export function untilMaintenance(item: Item) {
  return (
    !!item.start &&
    !item.end &&
    (item.kind === 'event' || item.kind === 'banner') &&
    /版本(?:更新)?维护前/.test(item.evidence)
  )
}
// A relative deadline never creates a reminder. Stop listing the item as
// ongoing once a later version maintenance has actually begun.
export function awaitingMaintenance(item: Item, items: Item[], now: number) {
  if (!untilMaintenance(item) || item.tentative || item.cancelled) return false
  const passed = (raw: string) =>
    raw.length === 10 ? raw <= localDay(new Date(now)) : Date.parse(raw) <= now
  return (
    passed(item.start) &&
    !items.some(
      (v) =>
        v.game === item.game &&
        v.kind === 'version' &&
        !v.tentative &&
        !v.cancelled &&
        v.start > item.start &&
        passed(v.start),
    )
  )
}
// A season's gallery may contain a maintenance window and several
// deadlines, with no exact opening times. Do not count those as active
// before the announced update, or synthesize a start reminder.
export function beforeSeason(item: Item, items: Item[], now: number) {
  if (item.game !== 'roco' || item.start || !item.end || item.cancelled || item.tentative) return ''
  const upcoming = items.some(
    (v) =>
      v.game === item.game &&
      v.kind === 'version' &&
      !v.tentative &&
      !v.cancelled &&
      v.start.length > 10 &&
      Date.parse(v.start) > now &&
      v.start < item.end,
  )
  if (!upcoming) return ''
  return /更新(?:完成|维护)?后/.test(item.evidence) ? '更新后开放' : '仅知截止'
}
export const dateOnly = (item: Item) => item.start.length <= 10 && item.end.length <= 10
export function period(item: Item) {
  if (untilMaintenance(item)) return format(item.start) + ' – 版本维护前'
  if (!item.start) return format(item.end) + ' 截止'
  return format(item.start) + (item.end ? ' – ' + format(item.end) : '')
}
// Use the matching announcement, never a version inferred from another game's dates.
export function versionDisplay(e: Item) {
  const source = e.sourceTitle || ''
  const num = /([0-9]+\.[0-9]+)\s*版本/
  const value = source.match(num)?.[1] || e.title.match(num)?.[1]
  const season = source.match(/(S\d+)\s*赛季/i)?.[1]
  const badge = value ? value + ' 版本' : season ? season + ' 赛季' : ''
  const release = /(?:版本|赛季)\s*[|｜—-]*\s*「([^」]+)」|「([^」]+)」\s*(?:\d+\.\d+\s*)?版本/
  const quoted = source.match(release) ?? e.title.match(release)
  const title = quoted?.[1] || quoted?.[2] || (/闪断更新/.test(source) ? '闪断更新' : e.title)
  return { title, badge }
}
export function eventTitle(e: Item) {
  if (e.kind === 'version') {
    const { title, badge } = versionDisplay(e)
    return badge && !title.includes(badge.split(' ')[0]) ? badge + ' · ' + title : title
  }
  const main = e.title.split(' · ')[0]
  const quoted = main.match(/「([^」]+)」/)
  if (e.game === 'planet' && main.startsWith('「星海唤舟」')) {
    const sets = Array.from(main.matchAll(/「([^」]+)」/g), (m) => m[1]).slice(1)
    if (sets.length) return sets.join('、')
  }
  if (e.kind === 'live') {
    const version = main.match(/(\d+\.\d+)\s*版本/)
    if (version && quoted) return version[1] + ' · ' + quoted[1]
  }
  return main.startsWith('「') && quoted ? quoted[1] : main
}
export function eventStage(e: Item) {
  return e.title.split(' · ').slice(1).join(' · ')
}
export function errMessage(e: unknown) {
  if (e instanceof DOMException && e.name === 'TimeoutError') return '连接超时，请检查网络后重试'
  if (e instanceof TypeError && /fetch|network|load failed/i.test(e.message))
    return '网络连接失败，请稍后重试'
  if (e instanceof DOMException && e.name === 'NotAllowedError') return '验证已取消或未获授权'
  return e instanceof Error ? e.message : '操作失败，请稍后再试'
}
