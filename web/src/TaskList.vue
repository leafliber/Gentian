<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ChevronDown, Circle, CircleCheck, ListChecks, ArrowRight } from '@lucide/vue'
import { api, dateLabel, errMessage, type Task } from './api'
import { busy, me, logo, shortName, toast, go, run, loadMe } from './store'
import { taskCount } from './tasks'

const props = defineProps<{
  mode: 'home' | 'calendar' | 'manage'
  games?: string[]
  progress?: string
}>()
const saved = computed(() => Object.values(me.value?.prefs.games ?? {}).some(taskCount))
const items = ref<Task[]>([])
const at = ref(0),
  loading = ref(false),
  issue = ref(''),
  pending = ref('')
const open = ref(props.mode !== 'calendar')
const range = ref(false)
let seq = 0,
  timer: number
const current = computed(() =>
  items.value.filter(
    (t) =>
      t.start <= at.value && t.end > at.value && (!props.games?.length || props.games.includes(t.game)),
  ),
)
const done = computed(() => current.value.filter((t) => t.done).length)
const includeLater = ref(false)
const laterCount = computed(() =>
  props.mode === 'home' ? current.value.filter((t) => t.end > at.value + 86400).length : 0,
)
const visible = computed(() =>
  current.value
    .filter(
      (t) =>
        includeLater.value ||
        laterCount.value === 0 ||
        laterCount.value === current.value.length ||
        t.end <= at.value + 86400,
    )
    .filter((t) => (props.progress === 'done' ? t.done : props.progress === 'todo' ? !t.done : true)),
)
const future = computed(() =>
  items.value.filter(
    (t) => t.start > at.value && (!props.games?.length || props.games.includes(t.game)),
  ),
)
const allDone = computed(() => current.value.length > 0 && done.value === current.value.length)
watch(allDone, (flag) => {
  if (props.mode === 'home') open.value = !flag
})
watch(
  () => props.progress,
  (v) => {
    if (v && v !== 'any') open.value = true
  },
  { immediate: true },
)
async function refresh() {
  const uid = me.value?.id
  if (!uid || !saved.value) {
    seq++
    loading.value = false
    items.value = []
    return
  }
  const n = ++seq
  loading.value = true
  try {
    const data = await api<{ items: Task[]; revision: number; at: number }>(
      'me/tasks' + (props.mode === 'calendar' ? '?range=week' : ''),
    )
    if (n !== seq || me.value?.id !== uid) return
    if (data.revision !== me.value.revision && props.mode !== 'manage') await loadMe()
    if (n !== seq || me.value?.id !== uid) return
    items.value = data.items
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
watch(() => [me.value?.id, me.value?.revision], refresh, { immediate: true })
function set(t: Task, value: boolean) {
  if (busy.value) return
  const uid = me.value?.id
  pending.value = t.id
  run(async () => {
    try {
      const result = await api<Task>('me/tasks', 'PUT', {
        instance: t.id,
        version: t.version,
        done: value,
      })
      if (uid !== me.value?.id) return
      const index = items.value.findIndex((x) => x.id === t.id)
      if (index >= 0) items.value[index] = result
      toast(
        value ? '已完成 · 本期不再提醒' : '已撤销完成',
        value
          ? () => {
              if (uid === me.value?.id) set(result, false)
            }
          : undefined,
      )
    } finally {
      await refresh()
    }
  }).finally(() => (pending.value = ''))
}
</script>
<template>
  <section class="panel task-list" :class="mode" v-if="me?.id && (mode === 'manage' || saved)">
    <div class="bar">
      <button class="task-heading" @click="open = !open" :aria-expanded="open">
        <ListChecks />{{ mode === 'calendar' ? '周期任务' : '我的任务' }}
        <span v-if="current.length">{{ done }} / {{ current.length }}</span
        ><ChevronDown :class="{ reverse: open }" />
      </button>
      <button v-if="mode !== 'manage'" class="link" @click="go('/subscriptions/tasks')">
        管理任务 <ArrowRight />
      </button>
      <small v-else>本地时间</small>
    </div>
    <p v-if="issue" role="alert">{{ issue }} <button class="link" @click="refresh">重试</button></p>
    <div v-else-if="loading && !items.length" class="inline" role="status">
      <span class="spinner" />正在同步进度…
    </div>
    <template v-else-if="open">
      <p v-if="!saved">选择任务并保存后，这里会显示本期清单。</p>
      <template v-else>
        <progress
          v-if="current.length"
          :value="done"
          :max="current.length"
          aria-label="任务完成进度"
        ></progress>
        <p class="hint" v-if="!visible.length">当前没有符合条件的本期任务。</p>
        <div class="task-grid">
          <button
            class="task-line"
            v-for="t in visible"
            :key="t.id"
            @click="set(t, !t.done)"
            :disabled="busy"
            :class="{ done: t.done }"
            :aria-pressed="t.done"
            :aria-label="(t.done ? '撤销完成' : '标为完成') + ' ' + shortName(t.game) + ' ' + t.title"
          >
            <img :src="logo(t.game)" alt="" />
            <span
              ><b>{{ t.title }}</b
              ><small>{{ shortName(t.game) }} · {{ dateLabel(t.end) }} 刷新</small></span
            >
            <span class="spinner" v-if="pending === t.id" /><CircleCheck v-else-if="t.done" /><Circle
              v-else
            />
          </button>
        </div>
        <button
          v-if="laterCount && laterCount < current.length"
          class="link future"
          :aria-expanded="includeLater"
          @click="includeLater = !includeLater"
        >
          {{ includeLater ? '收起后续任务' : '还有 ' + laterCount + ' 项稍后刷新'
          }}<ChevronDown :class="{ reverse: includeLater }" />
        </button>
        <button v-if="future.length" class="link future" :aria-expanded="range" @click="range = !range">
          未来 7 天 <ChevronDown :class="{ reverse: range }" />
        </button>
        <div v-if="range" class="task-grid">
          <div v-for="t in future" :key="t.id" class="task-line">
            <img :src="logo(t.game)" alt="" /><span
              >{{ shortName(t.game) }} · {{ t.title
              }}<small>{{ dateLabel(t.start) }} 至 {{ dateLabel(t.end) }}</small></span
            >
          </div>
        </div>
      </template>
    </template>
    <small v-else-if="allDone">本期已全部完成，展开可撤销</small>
  </section>
</template>
<style scoped>
.task-list {
  padding: 16px 22px;
  margin: 18px 0;
}
.task-list.manage {
  margin: 0;
}
.task-list .bar {
  gap: 8px;
  flex-wrap: wrap;
}
.task-heading {
  gap: 9px;
  font-weight: 650;
  font-size: 16px;
  padding: 0;
  color: var(--ink);
  min-height: 34px;
}
.task-heading span {
  font-size: 13px;
  color: var(--accent);
  background: var(--tint);
  padding: 3px 10px;
  border-radius: 30px;
}
.task-heading svg:first-child {
  color: var(--accent);
}
.reverse {
  transform: rotate(180deg);
}
progress {
  width: 100%;
  height: 6px;
  border: 0;
  appearance: none;
  border-radius: 8px;
  background: var(--soft);
  overflow: hidden;
  margin: 10px 0;
}
progress::-webkit-progress-bar {
  background: var(--soft);
}
progress::-webkit-progress-value {
  background: var(--fill);
  border-radius: 8px;
}
progress::-moz-progress-bar {
  background: var(--fill);
}
.task-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(255px, 100%), 1fr));
  gap: 0 24px;
}
.task-line {
  color: var(--text);
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: flex-start;
  text-align: left;
  white-space: normal;
  min-height: 65px;
  border-bottom: 1px solid var(--line);
  padding: 10px 0;
}
.task-line img {
  width: 35px;
  height: 35px;
  border-radius: 11px;
}
.task-line span:not(.spinner) {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.task-line small {
  font-size: 12px;
}
.task-line b {
  font-size: 14px;
  color: var(--ink);
}
.task-line.done svg {
  color: var(--good);
}
.task-line.done b {
  text-decoration: line-through;
  color: var(--muted);
}
.task-line:hover svg {
  color: var(--accent);
}
.future {
  margin-top: 10px;
}
@media (max-width: 550px) {
  .task-list {
    padding: 12px 14px;
  }
  .task-heading {
    gap: 6px;
    font-size: 14px;
  }
  .link {
    font-size: 12px;
  }
  .link svg {
    display: none;
  }
}
</style>
