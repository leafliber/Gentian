<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { BellRing, CalendarPlus, Check, Clock3, SlidersHorizontal } from '@lucide/vue'
import { api, errMessage, type Cycle, type Prefs, dateLabel } from './api'
import {
  activeChannels,
  busy,
  error,
  games,
  go,
  me,
  panel,
  prefs,
  logo,
  run,
  savePrefs,
  setting,
  shortName,
  toast,
  routeSearch,
  useDraft,
} from './store'
import { cycleReset, routineDefaults, weekdays, setTasks } from './tasks'
import { settingsPath } from './panels'
import { newSubscription } from './setup'
import TaskList from './TaskList.vue'
import TaskClock from './TaskClock.vue'
import SelectMenu from './SelectMenu.vue'

const focusGame = computed(() => new URLSearchParams(routeSearch.value).get('game') || '')
const editing = computed(() => setting.value === 'tasks')
const cycles = ref<Cycle[]>([]),
  failure = ref(''),
  loading = ref(false)
const selected = ref<Record<string, Record<string, string>>>({})
const routine = ref(routineDefaults(me.value?.prefs.routine))
const original = ref(''),
  ver = ref(me.value?.revision)
const count = computed(() =>
  Object.values(selected.value).reduce((n, t) => n + Object.keys(t).length, 0),
)
const zones = computed(() =>
  [
    ...new Set([
      'Asia/Shanghai',
      Intl.DateTimeFormat().resolvedOptions().timeZone,
      routine.value.zone,
      'Asia/Hong_Kong',
      'Asia/Tokyo',
      'Asia/Singapore',
      'Europe/London',
      'Europe/Berlin',
      'America/New_York',
      'America/Los_Angeles',
      'Australia/Sydney',
      'UTC',
    ]),
  ].map((value) => ({ value, label: value === 'Asia/Shanghai' ? '北京时间' : value })),
)
const pendingRules = computed(() => cycles.value.some((c) => c.source === '个人清单'))
const taskSelection = (p: Prefs) =>
  Object.fromEntries(games.value.map(({ id }) => [id, { ...p.games[id]?.tasks }]))
const snapshot = (tasks = selected.value, defaults = routine.value) => JSON.stringify([tasks, defaults])
const dirty = computed(() => !!original.value && original.value !== snapshot())
useDraft(() => editing.value && dirty.value, '周期任务')
const stale = computed(() => !!original.value && ver.value !== me.value?.revision)
const extra = ref('')
const ordered = computed(() =>
  [...games.value].sort(
    (a, b) =>
      Number(b.id === focusGame.value) - Number(a.id === focusGame.value) ||
      Number(!!me.value?.prefs.games[b.id]) - Number(!!me.value?.prefs.games[a.id]),
  ),
)
function options(game: string) {
  return cycles.value
    .filter((c) => c.game === game)
    .sort(
      (a, b) => Number(a.id.startsWith('extra')) - Number(b.id.startsWith('extra')) || a.days - b.days,
    )
}
function toggle(c: Cycle) {
  const list = selected.value[c.game]
  if (list[c.id] === undefined) list[c.id] = ''
  else delete list[c.id]
}
function staleKeys(game: string) {
  return Object.keys(selected.value[game] || {}).filter((id) => !options(game).some((c) => c.id === id))
}
let request = 0
async function init() {
  const seq = ++request
  loading.value = true
  failure.value = ''
  try {
    const catalog = await api<Cycle[]>('tasks')
    if (seq !== request) return
    cycles.value = catalog
    const p = prefs()
    selected.value = taskSelection(p)
    extra.value = focusGame.value
    routine.value = routineDefaults(p.routine)
    original.value = snapshot()
    ver.value = me.value?.revision
  } catch (e) {
    if (seq === request) failure.value = errMessage(e)
  } finally {
    if (seq === request) loading.value = false
  }
}
watch(
  [editing, focusGame],
  () => {
    original.value = ''
    if (editing.value) void init()
  },
  { immediate: true },
)
watch(
  [() => me.value?.revision, () => me.value?.prefs],
  ([revision, current], [previousRevision, previous]) => {
    if (!stale.value || !editing.value || loading.value || !current || !previous) return
    if (!dirty.value) return void init()
    if (panel.value?.route !== newSubscription || ver.value !== previousRevision) return

    // Adding a game can also add tasks. Keep this draft only when the rest of
    // the task settings still match its saved baseline.
    const added = Object.keys(current.games).filter((id) => !previous.games[id])
    if (!added.length) return
    const latest = taskSelection(current)
    const baseline = { ...latest }
    for (const id of added) baseline[id] = {}
    const defaults = routineDefaults(current.routine)
    if (snapshot(baseline, defaults) !== original.value) return
    for (const id of added) selected.value[id] = { ...latest[id], ...selected.value[id] }
    original.value = snapshot(latest, defaults)
    ver.value = revision
  },
)
function reload() {
  if (!dirty.value || confirm('载入最新设置会放弃当前修改，继续吗？')) void init()
}
function save() {
  run(async () => {
    if (ver.value !== me.value?.revision) throw new Error('订阅已在其他页面更改，请重新载入。')
    const p = prefs()
    for (const [game, list] of Object.entries(selected.value)) setTasks(p, game, list)
    p.routine = { ...routine.value }
    await savePrefs(p, p.routine.calendar && count.value > 0 && !me.value?.calendar)
    ver.value = me.value?.revision
    original.value = snapshot()
    go('/subscriptions/tasks', true)
    toast('周期任务已保存')
  })
}
</script>
<template>
  <div v-if="!editing">
    <div class="bar task-intro">
      <div>
        <h2>日常与周常</h2>
      </div>
      <button class="outline" :disabled="busy" @click="go(settingsPath('tasks'))">
        <SlidersHorizontal />管理任务
      </button>
    </div>
    <TaskList mode="manage" />
    <div class="bar task-links">
      <small>按国服时间刷新，完成后本期不再提醒。</small>
    </div>
  </div>
  <div v-else class="task-form">
    <div class="bar task-intro">
      <h1>管理周期任务</h1>
      <button class="quiet" :disabled="busy" @click="go('/subscriptions/tasks')">本期清单</button>
    </div>
    <div class="two-panels">
      <section class="panel task-editor" :inert="busy">
        <div class="bar">
          <h2>选择周期任务</h2>
          <small>{{ count }} 项已选</small>
        </div>
        <div v-if="loading" class="inline"><span class="spinner" />正在获取规则…</div>
        <p v-else-if="failure" role="alert">
          {{ failure }} <button class="link" @click="init">重试</button>
        </p>
        <template v-else>
          <template v-for="g in ordered" :key="g.id">
            <div v-if="selected[g.id]" class="game-tasks">
              <div class="game-name">
                <img :src="logo(g.id)" alt="" /><b>{{ shortName(g.id) }}</b>
                <button
                  class="quiet"
                  :aria-label="shortName(g.id) + '任务详情'"
                  :aria-expanded="extra === g.id"
                  @click="extra = extra === g.id ? '' : g.id"
                >
                  <SlidersHorizontal />
                </button>
              </div>
              <div class="choices">
                <label v-for="c in options(g.id)" :key="c.id">
                  <input
                    type="checkbox"
                    :checked="c.id in selected[g.id]"
                    :disabled="busy"
                    :aria-label="shortName(g.id) + ' ' + c.title"
                    @change="toggle(c)"
                  />
                  <span
                    >{{ c.title }}<small>{{ cycleReset(c) }}</small
                    ><small v-if="c.conflict">公告时间有冲突</small
                    ><small v-if="c.until && c.id.startsWith('extra')"
                      >至 {{ dateLabel(c.until) }}</small
                    ></span
                  >
                </label>
              </div>
              <button
                class="link"
                v-for="id of staleKeys(g.id)"
                :key="id"
                @click="delete selected[g.id][id]"
              >
                已结束或撤下 · 移除订阅
              </button>
              <div class="details" v-if="extra === g.id">
                <div v-for="c in options(g.id)" :key="c.id">
                  <b>{{ c.title }}</b>
                  <small
                    >{{ c.source }} {{ c.doc }}
                    <a class="link" v-if="c.url" :href="c.url" rel="noreferrer" target="_blank"
                      >查看参考</a
                    >
                    {{ c.evidence || '' }}</small
                  >
                  <TaskClock
                    v-if="c.id in selected[g.id] && c.source !== '个人清单'"
                    :weekly="c.days === 7"
                    :settings="routine"
                    :label="c.title"
                    v-model="selected[g.id][c.id]"
                  />
                </div>
              </div>
            </div>
          </template>
          <small
            >游戏名旁的调节按钮可查看依据、单独设置提醒。<span v-if="pendingRules"
              >个人清单使用北京时间零点分期，等待官方规则时不发送提醒。</span
            ></small
          >
        </template>
      </section>
      <aside v-if="!failure && !loading">
        <section class="panel task-editor" :inert="busy">
          <div class="bar">
            <h2><Clock3 />提醒设置</h2>
            <SelectMenu label="提醒时区" v-model="routine.zone" :options="zones" />
          </div>
          <div class="setting">
            <span>日常提醒</span
            ><input
              v-if="routine.daily"
              type="time"
              aria-label="日常提醒时间"
              v-model="routine.daily"
            /><input
              class="switch"
              aria-label="启用日常提醒"
              type="checkbox"
              :checked="!!routine.daily"
              @change="routine.daily = routine.daily ? '' : '20:00'"
            />
          </div>
          <div class="setting weekly">
            <span>周常提醒</span
            ><template v-if="routine.weekly"
              ><SelectMenu
                label="周常提醒日"
                v-model="routine.weekday"
                :options="weekdays.map((label, value) => ({ label, value }))" /><input
                type="time"
                aria-label="周常提醒时间"
                v-model="routine.weekly" /></template
            ><input
              class="switch"
              type="checkbox"
              aria-label="启用周常提醒"
              :checked="!!routine.weekly"
              @change="routine.weekly = routine.weekly ? '' : '18:00'"
            />
          </div>
          <label class="setting"
            ><BellRing /><span>合并同一时刻的提醒<small>只提醒尚未完成的任务</small></span
            ><input
              type="checkbox"
              class="switch"
              :checked="!routine.separate"
              @change="routine.separate = !routine.separate"
          /></label>
          <label class="setting"
            ><CalendarPlus /><span
              >同步到私人日历<small>滚动同步未来 14 天，完成后取消本期闹钟</small></span
            ><input type="checkbox" class="switch" v-model="routine.calendar"
          /></label>
          <p class="hint" v-if="!activeChannels">
            当前没有可用的通知渠道。保存后可点头像，在「接收设置」中查看通知状态。
          </p>
          <small v-if="routine.calendar">保存后可点头像，进入「私人日历」获取订阅地址。</small>
        </section>
      </aside>
    </div>
    <div v-if="!loading && !failure && (dirty || stale)" class="actions-row panel">
      <div v-if="stale" class="warning" role="alert">订阅已在其他页面更改，请载入最新设置后核对。</div>
      <div v-else-if="error && dirty" role="alert" class="warning">{{ error }}</div>
      <small v-else>已选 {{ count }} 项</small>
      <button v-if="stale" class="outline" :disabled="busy" @click="reload">载入最新设置</button>
      <button v-else class="primary" :disabled="busy || !dirty" @click="save">
        <span v-if="busy" class="spinner" /><Check v-else />保存周期任务
      </button>
    </div>
  </div>
</template>
<style scoped>
.task-intro {
  margin-bottom: 18px;
  flex-wrap: wrap;
  gap: 10px;
}
.task-intro h2 {
  font-size: 23px;
}
.task-intro button {
  min-height: 40px;
}
@media (max-width: 600px) {
  .task-intro h2 {
    font-size: 18px;
  }
  .task-intro button {
    font-size: 13px;
    padding-inline: 10px;
  }
  .task-intro {
    margin-bottom: 12px;
  }
}
.task-form {
  container-type: inline-size;
}
.two-panels {
  display: grid;
  grid-template-columns: minmax(0, 1.23fr) minmax(0, 1fr);
  align-items: start;
  gap: 20px;
}
.task-editor {
  padding: 22px;
  min-width: 0;
}
.game-tasks {
  display: grid;
  grid-template-columns: 30% 1fr;
  align-items: center;
  gap: 10px;
  padding: 18px 0;
  border-bottom: 1px solid var(--line);
}
.game-name,
.choices label,
.actions-row {
  display: flex;
  align-items: center;
  gap: 9px;
}
.game-name b {
  font-size: 13px;
  flex: 1;
}
.game-name img {
  width: 34px;
  height: 34px;
  border-radius: 11px;
}
.game-name button {
  color: var(--muted);
  padding: 5px;
  min-width: 30px;
}
.choices {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
}
.choices label {
  margin: 0;
  cursor: pointer;
  font-weight: 550;
  color: var(--ink);
  overflow-wrap: anywhere;
}
.choices input {
  flex: none;
}
.choices small {
  font-size: 12px;
}
.details {
  grid-column: 1/-1;
  border-radius: 12px;
  background: var(--soft);
  padding: 12px;
  display: grid;
  gap: 14px;
}
.details small {
  overflow-wrap: anywhere;
  margin-bottom: 7px;
}
.task-links {
  margin: 16px 0;
  flex-wrap: wrap;
}
.actions-row {
  position: sticky;
  bottom: 0;
  z-index: 2;
  margin: 16px 0 0;
  justify-content: space-between;
  padding: 12px 16px calc(12px + env(safe-area-inset-bottom));
  box-shadow: 0 -5px 22px #2135650a;
}
.actions-row > button {
  flex: none;
  min-height: 42px;
}
.actions-row .warning {
  font-size: 13px;
  color: var(--warn);
}
.task-editor .setting > span {
  min-width: 60px;
}
.task-editor :deep(.select-menu) {
  min-width: 0;
  max-width: 100%;
}
.task-editor :deep(.select-trigger) {
  max-width: 100%;
}
.task-editor .bar,
.setting {
  flex-wrap: wrap;
  gap: 8px;
}
.setting input[type='time'] {
  width: 110px;
  padding: 7px;
  background: var(--soft);
  border-radius: 8px;
  border: 1px solid var(--line);
  color: var(--ink);
}
.task-editor > small {
  margin-top: 14px;
}
@container (max-width: 1080px) {
  .game-tasks {
    grid-template-columns: 1fr;
  }
  .game-name b {
    font-size: 14px;
  }
  .two-panels {
    grid-template-columns: 1fr 1fr;
  }
}
@container (max-width: 800px) {
  .two-panels {
    grid-template-columns: 1fr;
  }
  .task-editor {
    padding: 16px;
  }
  .game-tasks {
    padding: 11px 0;
  }
  .choices {
    gap: 10px;
    font-size: 13px;
  }
  .choices label {
    gap: 7px;
  }
  .choices small {
    font-size: 11px;
  }
  .setting {
    font-size: 13px;
  }
  .setting input[type='time'] {
    width: 96px;
  }
}
.task-form :deep(input),
.task-form :deep(button) {
  scroll-margin-bottom: 92px;
}
@container (max-width: 410px) {
  .weekly:has(input[type='time']) {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
  }
  .weekly:has(input[type='time']) span {
    grid-column: 1 / 3;
  }
  .weekly:has(input[type='time']) .switch {
    grid-column: 3;
    grid-row: 1;
  }
  .weekly :deep(.select-menu) {
    grid-column: 1;
  }
  .weekly input[type='time'] {
    grid-column: 2 / -1;
    width: 100%;
  }
}
</style>
