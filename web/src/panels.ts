import { calendarPage, newSubscription } from './setup.ts'

export const accountPages = {
  channels: { title: '接收设置', path: '/subscriptions?tab=channels' },
  calendar: { title: '私人日历', path: calendarPage },
  ai: { title: 'AI 助手与简报', path: '/subscriptions/ai' },
  keys: { title: '账号与登录', path: '/subscriptions?tab=keys' },
}

export const settingsPages = {
  games: { title: '我的游戏', path: '/subscriptions?tab=games' },
  tasks: { title: '周期任务', path: '/subscriptions/tasks?edit=1' },
  ...accountPages,
}
export type SettingsSection = keyof typeof settingsPages

// Keep shared links, OAuth returns and the read-only task list on their original URLs.
export function settingFor(path: string, search: string): SettingsSection | undefined {
  const params = new URLSearchParams(search)
  if (path === calendarPage) return 'calendar'
  if (path === accountPages.ai.path) return 'ai'
  if (path === '/subscriptions/tasks' && (params.get('edit') === '1' || params.get('game')))
    return 'tasks'
  const tab = params.get('tab')
  if (path === '/subscriptions' && (tab === 'games' || tab === 'keys' || tab === 'channels')) return tab
}

export function settingsPath(section: SettingsSection, connected?: boolean) {
  return settingsPages[section].path + (section === 'ai' && connected ? '?tab=briefing' : '')
}

// Only game edits are modal. Keep the underlying page and its draft mounted.
export function canOverlay(path: string, search: string) {
  if (settingFor(path, search)) return true
  const params = new URLSearchParams(search)
  if (path === '/subscriptions/tasks') return !params.has('edit') && !params.has('game')
  if (path === '/subscriptions') return !params.has('tab') || params.get('tab') === 'alerts'
  return ['/', '/calendar', '/games', '/codes', '/skills/gentian'].includes(path)
}

export function panelFor(route: string, subscribed: Readonly<Record<string, unknown>> = {}) {
  const [path, query] = route.split('?')
  const search = query ? '?' + query : ''
  if (path === newSubscription && (!query || /^game=[^&]+$/.test(query))) {
    const game = new URLSearchParams(query).get('game')
    const editing = game && subscribed[game]
    return { title: editing ? '编辑订阅' : '添加游戏', route, search }
  }
}
