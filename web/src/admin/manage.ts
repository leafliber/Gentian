import { computed, ref, shallowRef, watch, onUnmounted } from 'vue'
import {
  api,
  errMessage,
  type Game,
  type Cycle,
  type Item,
  type Prefs,
  type CodeDrop,
  type ArtSlot,
  type Artwork,
} from '../api'
import { games } from '../store'

export interface Config {
  enabled: boolean
  images: boolean
  verifyImages: boolean
  permanentAI: boolean
  welfareAI: boolean
  crossCheck: boolean
  endpoint: string
  model: string
  timeout: number
  daily: number
  interval: number
  hasKey: boolean
  revision: number
}

export interface Source extends Game {
  rewards?: Source['codes']
  codes?: {
    enabled: boolean
    busy: boolean
    checked: number
    success: number
    next: number
    failures: number
    note: string
  }
  art: Artwork & {
    provider: string
    release: string
    checked: number
    success: number
    error: string
    refreshing: boolean
  }
  checked: number
  success: number
  total: number
  error: string
  paused: boolean
  documents: number
  events: number
  publicEvents: number
  subscribers: number
  host: string
}
export const states: Record<string, string> = {
  ai: 'AI 已解析',
  rules: '规则解析',
  processing: '解析中',
  queued: '待解析',
  retry: '退避重试',
  skipped: '本轮无结果',
}
export const priorities = ['', '普通', '复杂', '图文', '纯图片']
export interface Summary {
  revision: number
  id: string
  game: string
  title: string
  state: string
  priority: number
  note: string
  at: number
  retry: number
  seen: number
  attempts: number
  events: number
}
export interface StorageReport {
  schema: number
  build: string
  root: string
  database: number
  sidecars: number
  uploads: { files: number; bytes: number }
  cache: { files: number; bytes: number }
}
export interface Status {
  storage: StorageReport
  publicEvents: number
  pending: number
  merged: number
  config: Config
  counts: Record<string, number>
  smtp: boolean
  calls: number
  inputs: number
  outputs: number
  events: number
  documents: number
  users: number
  sources: Source[]
  logs: Summary[]
  week: { day: string; calls: number }[]
  channels: Record<string, number>
}
export const activityLabels = {
  week: '近 7 天活跃',
  month: '7–29 天前活跃',
  service: '仅日历或助手',
  quiet: '30–89 天未活跃',
  inactive: '未活跃 ≥ 90 天',
  observing: '观察中',
}
export type Activity = keyof typeof activityLabels
export interface UserPage extends Page<UserRow> {
  activityCounts: Record<Activity, number>
}
export interface UserRow {
  id: string
  email: string
  devices: number
  calendar: boolean
  keys: number
  created: number
  paused: boolean
  lastSession: number
  activity: Activity
  observedSince: number
  lastLogin: number
  lastActive: number
  lastCalendar: number
  lastAssistant: number
  idleDays: number
  prefs: Partial<Prefs>
}
export interface HistoryItem {
  id: number
  at: number
  state: string
  note: string
  retry: number
  trace: null | {
    revision?: number
    sections?: boolean
    cachedPages?: number[]
    changes?: {
      event: string
      title: string
      reason: string
      before: string
      after: string
      recipients: number
      channels: number
    }[]
    model: string
    duration: number
    retained?: string[]
    results: Item[] | null
    reads:
      | null
      | {
          verification: boolean
          page?: number
          inputs: number
          outputs: number
          images: number
          candidates:
            | null
            | (Pick<Item, 'title' | 'kind' | 'start' | 'end' | 'summary' | 'evidence'> & {
                valid: boolean
                source?: string
                reason?: string
              })[]
        }[]
  }
}
export interface Pagination {
  page: number
  size: number
  total: number
}
export interface Page<T> extends Pagination {
  items: T[]
}
export interface DocumentData extends Pagination {
  cycles?: { method: string; checked: number; rules: Cycle[] }
  info: Summary
  text: string
  original: string
  originalTitle: string
  cover: string
  images: string[] | null
  reference: string
  events: Item[]
  effective: Record<string, Item>
  codeDrops?: CodeDrop[]
  logs: HistoryItem[]
}

export function stamp(at: number, full = false) {
  if (!at) return '—'
  const d = new Date(at * 1000)
  const f = (n: number) => String(n).padStart(2, '0')
  return (
    (full ? d.getFullYear() + '/' : '') +
    f(d.getMonth() + 1) +
    '/' +
    f(d.getDate()) +
    ' ' +
    d.toTimeString().slice(0, full ? 8 : 5)
  )
}

export const status = shallowRef<Status>()
export const error = ref('')
export const notice = ref('')
export const busy = ref(false)
export const updated = ref(0)
export const route = ref(location.pathname + location.search)
export const path = computed(() => route.value.split('?')[0].replace(/\/$/, ''))
export const activeAI = computed(() => status.value?.config.enabled && status.value?.config.hasKey)
export const gameName = (id: string) => status.value?.sources.find((g) => g.id === id)?.name || id
export const profile = (s: Source) =>
  s.paused ? '已暂停' : s.error ? '采集异常' : s.success ? '采集正常' : '等待采集'
export const profileClass = (s: Source) =>
  s.paused ? 'muted' : s.error ? 'retry' : s.success ? 'ai' : 'queued'

let token = '',
  session = 0,
  noticeTimer: number
export function navigate(to: string, replace = false) {
  if (to === route.value) return
  if (replace) history.replaceState(null, '', to)
  else history.pushState(null, '', to)
  onHistory()
  if (!replace) window.scrollTo({ top: 0 })
}
export function onHistory() {
  error.value = ''
  route.value = location.pathname + location.search
}
export function logout() {
  token = ''
  session++
  status.value = undefined
  games.value = []
  error.value = notice.value = ''
  busy.value = false
  updated.value = 0
}
export function report(text: string) {
  notice.value = text
  clearTimeout(noticeTimer)
  noticeTimer = window.setTimeout(() => (notice.value = ''), 4200)
}
export async function refresh() {
  const seq = session
  if (!token) return
  const data = await api<Status>('admin/status', 'GET', undefined, token)
  if (seq !== session) return
  status.value = data
  games.value = data.sources
  updated.value = Date.now()
}

export async function run(task: () => Promise<void>, message = '') {
  if (busy.value) return false
  const seq = session
  busy.value = true
  error.value = notice.value = ''
  try {
    await task()
    if (seq !== session) return false
    if (message) report(message)
    return true
  } catch (e) {
    if (seq === session) error.value = errMessage(e)
    return false
  } finally {
    if (seq === session) busy.value = false
  }
}
export async function login(input: string) {
  token = input.trim()
  const ok = await run(refresh)
  if (!ok) token = ''
  return ok
}
export function updateArtwork(id: string, changes: { slot: ArtSlot; file: File | null }[]) {
  return run(async () => {
    try {
      for (const { slot, file } of changes) {
        await api(
          'admin/games/' + id + '/art/' + slot,
          file ? 'PUT' : 'DELETE',
          file ?? undefined,
          token,
        )
      }
    } finally {
      await refresh()
    }
  }, '游戏图片已更新')
}
export function refreshArtwork(id: string) {
  return run(async () => {
    try {
      await api('admin/games/' + id + '/art/refresh', 'POST', {}, token)
    } finally {
      await refresh()
    }
  }, '已检查最新官方图片，自定义图片保持不变')
}
export function adminRequest<T>(endpoint: string, method: string, body?: unknown) {
  return api<T>('admin/' + endpoint, method, body, token)
}
export function change(endpoint: string, message: string, body: unknown = {}, method = 'POST') {
  return run(async () => {
    await adminRequest(endpoint, method, body)
    await refresh()
  }, message)
}

// Keep filters and open records intact during the dashboard's periodic refresh.
export function useResource<T>(endpoint: () => string) {
  const data = shallowRef<T>()
  const failure = ref('')
  let version = 0
  const url = computed(endpoint)
  async function load(clear = false) {
    const id = ++version
    if (clear) data.value = undefined
    if (!url.value) return
    try {
      const result = await adminRequest<T>(url.value, 'GET')
      if (id === version) {
        data.value = result
        failure.value = ''
      }
    } catch (e) {
      if (id === version) failure.value = errMessage(e)
    }
  }
  watch(url, () => load(true), { immediate: true })
  watch(updated, () => load())
  onUnmounted(() => {
    version++
  })
  function replace(result: T) {
    // A refresh already in flight must not overwrite a successful write.
    version++
    data.value = result
    failure.value = ''
  }
  return { data, failure, load, replace }
}
