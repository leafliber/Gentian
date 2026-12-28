import { ref, computed } from 'vue'
import {
  api,
  errMessage,
  labels,
  type Prefs,
  type User,
  type Game,
  type Item,
  type Rule,
  type Kind,
  type CodeDrop,
} from './api'

import { hasCodeRule } from './codes'
export const drops = ref<CodeDrop[]>([])
export const pendingCodeSettings = ref('')
const guestMarkKey = 'gentian.codeMarks'
function readGuestMarks(): Record<string, boolean> {
  try {
    const parsed = JSON.parse(localStorage.getItem(guestMarkKey) || '{}')
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {}
  } catch {
    return {}
  }
}
export const guestCodeMarks = ref(readGuestMarks())
export function markGuestCode(id: string, done: boolean) {
  if (done) guestCodeMarks.value[id] = true
  else delete guestCodeMarks.value[id]
  try {
    localStorage.setItem(guestMarkKey, JSON.stringify(guestCodeMarks.value))
    toast(done ? '已在此设备标记为已兑换' : '已撤销标记')
  } catch {
    toast('浏览器限制存储，标记仅本次浏览有效')
  }
}
export const games = ref<Game[]>([])
export const items = ref<Item[]>([])
export const me = ref<User>()
export const alertText = ref('')
export const pending = ref(false)
export const busy = ref(false)
export const error = ref('')
export const modal = ref<'detail' | 'setup' | 'login' | 'calendar' | 'codes' | 'remove' | ''>('')
export const tab = ref('manage')
export const page = ref(location.pathname)
export const selected = ref<string[]>([])
export const kinds = Object.keys(labels) as Kind[]
export function choicesFor<K extends string>(labels: Record<K, string>, all: string) {
  return [
    { value: '' as const, label: all },
    ...(Object.keys(labels) as K[]).map((value) => ({ value, label: labels[value] })),
  ]
}
export const kindChoices = choicesFor(labels, '全部类型')
export const defaultRule = (): Rule => ({
  types: kinds.filter((k) => k !== 'code'),
  before: 60,
  last: 1440,
})
export const name = (id: string) => games.value.find((g) => g.id === id)?.name || id
const abbreviations: Record<string, string> = { sr: '星穹铁道', roco: '洛克王国', endfield: '终末地' }
export const shortName = (id: string) => abbreviations[id] ?? name(id)
const localArt = import.meta.env.GENTIAN_BUNDLED_ART as Record<string, string>
export const bundledLogo = (id: string) => localArt[id + '/icon'] ?? bundledPlaceholder(id, 'icon')
export const bundledCover = (id: string) => localArt[id + '/cover'] ?? bundledPlaceholder(id, 'cover')
export function bundledPlaceholder(id: string, slot: string) {
  return '/art/' + id + '/' + slot + '.svg'
}
const artwork = computed(() => new Map(games.value.map((g) => [g.id, g.art])))
export const logo = (id: string) => artwork.value.get(id)?.icon.url || bundledLogo(id)
export const cover = (id: string) => artwork.value.get(id)?.cover.url || bundledCover(id)
export const gameChoices = computed(() => [
  { label: '全部游戏', value: '' },
  ...games.value.map((g) => ({ value: g.id, label: g.name, image: logo(g.id) })),
])
export const match = (ev: Item) => {
  const p = me.value?.prefs
  if (!p) return false
  if (ev.kind === 'code') return hasCodeRule(p.dropRules?.[ev.id] ?? p.games[ev.game]?.codes)
  for (const id of [ev.id, ...(ev.aliases ?? [])])
    if (p.overrides[id] !== undefined) return p.overrides[id]
  return p.games[ev.game]?.types.includes(ev.kind) ?? false
}
export const completed = (ev: Item) =>
  ev.kind === 'code'
    ? !!drops.value
        .find((d) => d.id === ev.id)
        ?.codes.every((c) => c.revoked || me.value?.codeMarks?.[c.id])
    : [ev.id, ...(ev.aliases ?? [])].some((id) => !!me.value?.prefs.completed?.[id])
export const scope = ref<'all' | 'mine' | 'todo' | 'done'>('all')
export function inScope(ev: Item) {
  if (!me.value?.id || scope.value === 'all') return true
  if (scope.value === 'done') return completed(ev)
  return match(ev) && (scope.value === 'mine' || !completed(ev))
}
export function toggleCompleted(ev: Item) {
  run(async () => {
    const p = prefs()
    p.completed ??= {}
    const done = !completed(ev)
    for (const id of ev.aliases ?? []) delete p.completed[id]
    if (done) p.completed[ev.id] = true
    else delete p.completed[ev.id]
    await savePrefs(p)
    toast(done ? '已完成，此项不再发送提醒' : '已撤销完成标记')
  })
}
export function fallback(evt: Event, id: string) {
  const img = evt.target as HTMLImageElement
  if (!img.getAttribute('src')?.startsWith('/')) img.src = cover(id)
}
let timer: number
export function toast(msg: string) {
  clearTimeout(timer)
  alertText.value = msg
  timer = window.setTimeout(() => (alertText.value = ''), 3600)
}
export function go(route: string) {
  if (page.value !== route || location.search) history.pushState(null, '', route)
  page.value = route
  tab.value = 'manage'
  modal.value = ''
  error.value = ''
  window.scrollTo({ top: 0 })
}
export async function loadMe() {
  const data = await api<User>('me')
  data.prefs ??= { games: {}, overrides: {}, email: false }
  data.prefs.games ??= {}
  data.prefs.overrides ??= {}
  data.prefs.email ??= false
  data.keys ??= []
  me.value = data
}
export async function savePrefs(prefs: Prefs) {
  if (!me.value?.id) throw new Error('请先登录')
  try {
    await api('me/subscriptions', 'PUT', { prefs, revision: me.value.revision })
  } catch (e) {
    await loadMe()
    throw e
  }
  await loadMe()
}
export async function run(task: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await task()
  } catch (e) {
    error.value = errMessage(e)
  } finally {
    busy.value = false
  }
}
export const prefs = (): Prefs => JSON.parse(JSON.stringify(me.value?.prefs))
export const authMode = ref<'login' | 'bind' | 'add'>('login')
let success: () => void = () => {}
let returning: typeof modal.value = ''
export const loginTitle = ref('')
export const loginHint = ref('')
export function signIn(
  title = '登录 Gentian',
  next = () => toast('已登录'),
  mode: typeof authMode.value = 'login',
  hint = '',
) {
  loginHint.value = hint
  authMode.value = mode
  loginTitle.value = title
  success = next
  returning = modal.value
  modal.value = 'login'
  error.value = ''
}
export function closeModal() {
  if (busy.value) return
  error.value = ''
  modal.value = modal.value === 'login' ? returning : ''
}
export async function authenticated() {
  await loadMe()
  modal.value = returning
  error.value = ''
  success()
}
export async function pushToggle(on: boolean) {
  if (!on) {
    await api('me/push', 'DELETE')
  } else {
    if (!('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window))
      throw new Error('当前浏览器不支持推送，请检查 HTTPS 或系统权限')
    const permission = await Notification.requestPermission()
    if (permission !== 'granted') throw new Error('请在浏览器的网站设置中允许通知')
    await navigator.serviceWorker.register('/sw.js')
    const reg = await navigator.serviceWorker.ready
    const sub =
      (await reg.pushManager.getSubscription()) ||
      (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: me.value!.vapid }))
    const { endpoint, keys } = sub.toJSON()
    await api('me/push', 'POST', { endpoint, keys })
  }
  await loadMe()
}
export async function logout() {
  await api('auth/logout', 'POST')
  me.value = undefined
  selected.value = []
  scope.value = 'all'
  go('/')
  await loadMe()
  toast('已退出，此设备不再接收提醒')
}
