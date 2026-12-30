import { calendarPage, newSubscription } from './setup.ts'

export const accountPages = {
  channels: { title: '接收设置', path: '/subscriptions?tab=channels' },
  calendar: { title: '私人日历', path: calendarPage },
  ai: { title: 'AI 助手与简报', path: '/subscriptions/ai' },
  keys: { title: '账号与登录', path: '/subscriptions?tab=keys' },
}

// Keep the underlying page mounted only when it has no editor of its own.
export function canOverlay(path: string, search: string) {
  const params = new URLSearchParams(search)
  if (path === '/subscriptions/tasks') return !params.has('edit') && !params.has('game')
  if (path === '/subscriptions') return !params.has('tab') || params.get('tab') === 'alerts'
  return ['/', '/calendar', '/games', '/codes', '/skills/gentian'].includes(path)
}

export function panelFor(route: string, subscribed: Readonly<Record<string, unknown>> = {}) {
  const [path, query] = route.split('?')
  const search = query ? '?' + query : ''
  if (route === '/subscriptions/tasks?edit=1') {
    return { kind: 'tasks' as const, title: '管理周期任务', route, search }
  }
  if (path === newSubscription && (!query || /^game=[^&]+$/.test(query))) {
    const game = new URLSearchParams(query).get('game')
    const editing = game && subscribed[game]
    return { kind: 'game' as const, title: editing ? '编辑订阅' : '添加游戏', route, search }
  }
  for (const kind of Object.keys(accountPages) as (keyof typeof accountPages)[]) {
    const entry = accountPages[kind]
    if (entry.path === route || (kind === 'ai' && path === entry.path)) {
      return { kind, title: entry.title, route, search }
    }
  }
}
