import { ref, computed, watch, onUnmounted, toRef, nextTick } from 'vue'
import { canOverlay, panelFor, settingFor } from './panels'
import { emptyGameRule, channels, isMuted, setMuted } from './subscriptions'
import {
  api,
  expectAccount,
  RequestError,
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

import { follows, showDrop, hasCompletion, setCompletion } from './personal'
export const drops = ref<CodeDrop[]>([])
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
    toast(
      done ? '已在此设备标记为已兑换' : '已撤销标记',
      done
        ? () => {
            if (!me.value?.id && guestCodeMarks.value[id]) markGuestCode(id, false)
          }
        : undefined,
    )
  } catch {
    toast('浏览器限制存储，标记仅本次浏览有效')
  }
}
export const games = ref<Game[]>([])
export const items = ref<Item[]>([])
export const latestVersion = (id: string) =>
  items.value.filter((e) => e.game === id && e.kind === 'version' && !e.cancelled && !e.tentative).at(-1)
export const me = ref<User>()
export const alertText = ref('')
export const busy = ref(false)
export const error = ref('')
export const modal = ref<'detail' | ''>('')
export const page = ref(location.pathname)
export const routeSearch = ref(location.search)
// The URL belongs to the topmost view. Preserve the page behind the game editor.
export const panel = ref<ReturnType<typeof panelFor>>()
export const setting = computed(() => settingFor(page.value, routeSearch.value))
export const tab = computed(() => {
  if (setting.value) return setting.value
  if (page.value === '/subscriptions/tasks') return 'tasks'
  return new URLSearchParams(routeSearch.value).get('tab') === 'alerts' ? 'alerts' : 'manage'
})
export const sources = ref({ games: false, events: false, codes: false })
export const kinds = Object.keys(labels) as Kind[]
export function choicesFor<K extends string>(labels: Record<K, string>, all: string) {
  return [
    { value: '' as const, label: all },
    ...(Object.keys(labels) as K[]).map((value) => ({ value, label: labels[value] })),
  ]
}
export const kindChoices = choicesFor(labels, '全部类型')
export const defaultRule = (): Rule => ({
  ...emptyGameRule(),
  types: kinds.filter((k) => k !== 'code'),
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
export const match = (ev: Item) => !!me.value?.id && follows(ev, me.value.prefs)
export const subscribedGames = computed(() =>
  games.value.filter((g) => !me.value?.id || !!me.value.prefs.games[g.id]),
)
export const availableGames = computed(() =>
  games.value.filter((g) => !me.value?.id || !me.value.prefs.games[g.id]),
)
export const personalDrops = computed(() =>
  drops.value.filter((d) => showDrop(d, me.value?.id ? me.value.prefs : undefined)),
)
export const marks = computed(() => (me.value?.id ? (me.value.codeMarks ?? {}) : guestCodeMarks.value))
export function completed(ev: Item) {
  if (ev.kind === 'code') {
    const codes = drops.value.find((d) => d.id === (ev.drop || ev.id))?.codes.filter((c) => !c.revoked)
    return !!codes?.length && codes.every((c) => marks.value[c.id])
  }
  return hasCompletion(ev, me.value?.prefs)
}
export const reminders = ref('')
export const completing = ref('')
export function toggleMuted(ev: Item) {
  const uid = me.value?.id
  if (!uid || ev.kind === 'code' || !match(ev)) return
  run(async () => {
    const p = prefs()
    const mute = !isMuted(ev, p)
    setMuted(ev, p, mute)
    await savePrefs(p)
    if (me.value?.id !== uid) return
    toast(mute ? '已关闭此项提醒，保留关注和日历' : '已恢复此项的原提醒设置', () => {
      if (uid === me.value?.id && isMuted(ev, me.value.prefs) === mute) toggleMuted(ev)
    })
  })
}
export function toggleCompleted(ev: Item) {
  const uid = me.value?.id
  if (!uid || ev.kind === 'code') return
  run(async () => {
    completing.value = ev.id
    try {
      const p = prefs()
      const done = !completed(ev)
      setCompletion(ev, p, done)
      await savePrefs(p)
      if (me.value?.id !== uid) return
      toast(
        done ? '已完成，仅停止这项提醒' : '已撤销完成，恢复原提醒设置',
        done
          ? () => {
              if (uid === me.value?.id && completed(ev)) toggleCompleted(ev)
            }
          : undefined,
      )
    } finally {
      completing.value = ''
    }
  })
}
export function fallback(evt: Event, id: string) {
  const img = evt.target as HTMLImageElement
  if (!img.getAttribute('src')?.startsWith('/')) img.src = cover(id)
}
let timer: number
export const undoAction = ref<(() => void) | undefined>()
export function toast(msg: string, undo?: () => void) {
  clearTimeout(timer)
  alertText.value = msg
  undoAction.value = undo
  timer = window.setTimeout(
    () => {
      alertText.value = ''
      undoAction.value = undefined
    },
    undo ? 6000 : 3600,
  )
}
export function undoToast() {
  if (busy.value) return
  const fn = undoAction.value
  alertText.value = ''
  undoAction.value = undefined
  fn?.()
}
// Keep the undo action live if the user leaves the overview and comes back.
const hiddenInvites = ref<Record<string, boolean>>({})
export function useAssistantInvite() {
  const key = 'gentian.assistantInvite.' + (me.value?.id || 'guest')
  const inviteDismissed = toRef(hiddenInvites.value, key)
  if (inviteDismissed.value === undefined) {
    try {
      inviteDismissed.value = sessionStorage.getItem(key) === 'hidden'
    } catch {
      inviteDismissed.value = false
    }
  }
  function setHidden(hidden: boolean) {
    inviteDismissed.value = hidden
    try {
      if (hidden) sessionStorage.setItem(key, 'hidden')
      else sessionStorage.removeItem(key)
    } catch {
      // The in-memory choice still works when browser storage is disabled.
    }
  }
  function dismissInvite() {
    setHidden(true)
    toast('已隐藏 AI 订阅提示', () => setHidden(false))
  }
  return { inviteDismissed, dismissInvite }
}
const guards = new Set<(route: string) => boolean>()
export function useDraft(dirty: () => boolean, label: string, stays?: (route: string) => boolean) {
  const inPanel = !!panel.value
  const check = (route: string) =>
    (!inPanel && route === page.value + routeSearch.value) ||
    !dirty() ||
    stays?.(route) ||
    confirm(label + '尚未保存。要放弃更改并离开吗？')
  guards.add(check)
  const unload = (e: BeforeUnloadEvent) => {
    if (dirty()) {
      e.preventDefault()
      e.returnValue = true
    }
  }
  window.addEventListener('beforeunload', unload)
  onUnmounted(() => {
    guards.delete(check)
    window.removeEventListener('beforeunload', unload)
  })
}
export function canLeave(route: string) {
  return (
    route === (panel.value?.route ?? page.value + routeSearch.value) ||
    [...guards].every((check) => check(route))
  )
}
export function openPanel(route: string) {
  const next = panelFor(route, me.value?.prefs.games)
  if (!next || !me.value?.id || !canOverlay(page.value, routeSearch.value)) return go(route)
  if (panel.value && !canLeave(route)) return false
  const state = { panelFrom: page.value + routeSearch.value }
  if (panel.value) history.replaceState(state, '', route)
  else history.pushState(state, '', route)
  error.value = ''
  panel.value = next
  return true
}
export function closePanel() {
  if (panel.value) history.back()
}
export function syncLocation() {
  panel.value = undefined
  page.value = location.pathname
  routeSearch.value = location.search
}
export function go(route: string, replace = false) {
  if (!canLeave(route)) return false
  if (location.pathname + location.search !== route) {
    if (replace) history.replaceState(null, '', route)
    else history.pushState(null, '', route)
  }
  syncLocation()
  modal.value = ''
  error.value = ''
  window.scrollTo({ top: 0 })
  return true
}
export const accountEpoch = ref(0)
export const sessionEnded = ref(false)
watch(
  () => me.value?.id,
  (id, prev) => {
    expectAccount(id || '')
    if (id) sessionEnded.value = false
    if (!prev || prev === id) return
    if (panel.value) syncLocation()
    accountEpoch.value++
    sessionEnded.value = id === ''
    modal.value = ''
    alertText.value = ''
    undoAction.value = undefined
    error.value = ''
  },
  { flush: 'sync' },
)
export function normalizeUser(data: User) {
  data.prefs ??= { games: {}, overrides: {}, email: false }
  data.prefs.games ??= {}
  data.prefs.overrides ??= {}
  data.prefs.email ??= false
  data.keys ??= []
  return data
}
let read = 0
export async function loadMe() {
  const n = ++read
  const current = me.value
  const revision = current?.revision
  const data = normalizeUser(await api<User>('me'))
  if (read !== n || current !== me.value || current?.revision !== revision) return
  me.value = data
}
export async function savePrefs(prefs: Prefs, ensureCalendar = false) {
  const account = me.value
  if (!account?.id) throw new Error('请先登录')
  try {
    const result = await api<{ revision: number; calendar: string }>('me/subscriptions', 'PUT', {
      prefs,
      revision: account.revision,
      ensureCalendar,
    })
    Object.assign(account, result, { prefs })
  } catch (e) {
    if (e instanceof RequestError && [401, 409].includes(e.status)) await loadMe()
    throw e
  }
}
export async function run(task: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await task()
  } catch (e) {
    if (e instanceof RequestError && e.status === 401 && me.value?.id) {
      await loadMe().catch(() => {})
    }
    error.value = errMessage(e)
  } finally {
    busy.value = false
  }
}
export const prefs = (): Prefs => JSON.parse(JSON.stringify(me.value?.prefs))
export function closeModal() {
  if (busy.value) return
  error.value = ''
  modal.value = ''
}

export function pushSupported() {
  return 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
}
export const pushAllowed = ref(pushSupported() && Notification.permission === 'granted')
export const activeChannels = computed(() => (me.value?.id ? channels(me.value, pushAllowed.value) : ''))

function withTimeout<T>(request: Promise<T>, ms: number, message: string) {
  let timer: number | undefined
  const timeout = new Promise<never>((_, reject) => {
    timer = window.setTimeout(() => reject(new Error(message)), ms)
  })
  return Promise.race([request, timeout]).finally(() => clearTimeout(timer))
}

export async function allowPush() {
  if (!pushSupported()) throw new Error('当前浏览器不支持推送，请检查 HTTPS 或系统权限')
  if (Notification.permission === 'granted') {
    pushAllowed.value = true
    return
  }
  const permission = await withTimeout(
    Notification.requestPermission(),
    30000,
    '等待浏览器授权超时，请重试或改用其他方式',
  )
  pushAllowed.value = permission === 'granted'
  if (!pushAllowed.value) throw new Error('请在浏览器的网站设置中允许通知')
}

async function deviceSubscription(vapid: string) {
  await navigator.serviceWorker.register('/sw.js')
  const reg = await navigator.serviceWorker.ready
  return (
    (await reg.pushManager.getSubscription()) ||
    reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: vapid })
  )
}

export async function pushToggle(on: boolean) {
  const account = me.value
  if (!account?.id) throw new Error('请先登录')
  if (!on) {
    await api('me/push', 'DELETE')
  } else {
    await allowPush()
    // ServiceWorker.ready can wait forever. Keep the server write outside the race.
    const sub = await withTimeout(
      deviceSubscription(account.vapid),
      15000,
      '连接推送服务超时，请稍后重试',
    )
    const { endpoint, keys } = sub.toJSON()
    await api('me/push', 'POST', { endpoint, keys })
  }
  account.push = on
}
export async function logout() {
  if (!canLeave('/')) return
  await api('auth/logout', 'POST')
  me.value = undefined
  // Unmount any editor before navigating so its discard prompt runs only once.
  await nextTick()
  go('/')
  await loadMe()
  toast('已退出，此设备不再接收提醒')
}
