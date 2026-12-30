import { onMounted, onUnmounted, ref, watch, computed, type InjectionKey } from 'vue'
import { api, errMessage, type Task } from './api'
import { loadMe, me } from './store'
import { taskCount } from './tasks'

// The next reminder and the checkboxes must use the same server clock and progress.
export function useTaskFeed(week: boolean, enabled = () => true) {
  const saved = computed(() => Object.values(me.value?.prefs.games ?? {}).some(taskCount))
  const items = ref<Task[]>([])
  const at = ref(0),
    loading = ref(false),
    issue = ref('')
  let seq = 0,
    timer: number
  async function refresh() {
    const uid = me.value?.id
    const n = ++seq
    if (!uid || !saved.value || !enabled()) {
      loading.value = false
      issue.value = ''
      items.value = []
      return
    }
    loading.value = true
    try {
      const data = await api<{ items: Task[]; revision: number; at: number }>(
        'me/tasks' + (week ? '?range=week' : ''),
      )
      if (n !== seq || me.value?.id !== uid) return
      if (data.revision > me.value.revision) await loadMe()
      if (n !== seq || me.value?.id !== uid || data.revision !== me.value.revision) return
      items.value = data.items ?? []
      at.value = data.at
      issue.value = ''
    } catch (e) {
      if (n === seq) issue.value = errMessage(e)
    } finally {
      if (n === seq) loading.value = false
    }
  }
  function focus() {
    if (!document.hidden) void refresh()
  }
  onMounted(() => {
    timer = window.setInterval(focus, 30000)
    document.addEventListener('visibilitychange', focus)
  })
  onUnmounted(() => {
    seq++
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', focus)
  })
  watch(
    [() => me.value?.id, () => me.value?.revision, enabled],
    () => {
      items.value = []
      at.value = 0
      void refresh()
    },
    { immediate: true },
  )
  return { saved, items, at, loading, issue, refresh }
}
export const taskFeed: InjectionKey<ReturnType<typeof useTaskFeed>> = Symbol('taskFeed')
