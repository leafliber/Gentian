import { ref } from 'vue'
import { hasCodeRule, hasCodes, emptyCodes } from './codes'
import { api, type Rule } from './api'
import {
  defaultRule,
  me,
  selected,
  modal,
  prefs,
  savePrefs,
  loadMe,
  go,
  toast,
  pushToggle,
  signIn,
  run,
  error,
} from './store'

export const step = ref(1)
export const edit = ref('')
export const picks = ref<string[]>([])
export const rule = ref<Rule>(defaultRule())
export const mail = ref(false),
  push = ref(false),
  cal = ref(false)
export const resumed = ref(false)
export function setup(ids: string[] = [], editing = false) {
  step.value = ids.length ? 2 : 1
  picks.value = [...ids]
  edit.value = editing && me.value?.prefs?.games[ids[0]] ? ids[0] : ''
  const base = me.value?.prefs?.games[edit.value]
  rule.value = base ? JSON.parse(JSON.stringify(base)) : defaultRule()
  rule.value.codes ??= emptyCodes()
  mail.value = !!me.value?.prefs?.email
  push.value = !!me.value?.push
  cal.value = !!me.value?.calendar
  resumed.value = false
  modal.value = 'setup'
  error.value = ''
}
export function submit() {
  if (!me.value?.id) {
    signIn('登录以保存订阅', () => {
      resumed.value = true
      mail.value ||= me.value!.prefs.email
      push.value ||= me.value!.push
      cal.value ||= !!me.value!.calendar
    })
    return
  }
  if (mail.value && !me.value.email) {
    signIn('绑定邮箱', () => toast('邮箱已验证，请确认订阅'), 'bind')
    return
  }
  run(async () => {
    const p = prefs()
    for (const id of picks.value) {
      const next = { ...rule.value }
      if (!hasCodes(id) || !hasCodeRule(next.codes)) delete next.codes
      p.games[id] = next
    }
    p.email = mail.value
    await savePrefs(p)
    const failures: string[] = []
    if (push.value !== !!me.value?.push) {
      try {
        await pushToggle(push.value)
      } catch (e) {
        failures.push(e instanceof Error ? e.message : '浏览器通知设置失败')
      }
    }
    if (cal.value && !me.value?.calendar) {
      try {
        await api('me/calendars', 'POST', {})
        await loadMe()
      } catch {
        failures.push('日历链接创建失败')
      }
    }
    selected.value = []
    go('/subscriptions')
    if (failures.length) error.value = '游戏订阅已保存。' + failures.join('。')
    else if (cal.value && me.value?.calendar) modal.value = 'calendar'
    else toast('已保存订阅')
  })
}
