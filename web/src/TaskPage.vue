<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { ArrowRight, BellRing, CalendarPlus, Check, Clock3, SlidersHorizontal } from '@lucide/vue'
import { api, errMessage, type Cycle, dateLabel } from './api'
import { busy, games, go, me, prefs, logo, run, savePrefs, shortName, toast } from './store'
import { cycleReset, routineDefaults, weekdays, setTasks } from './tasks'
import TaskList from './TaskList.vue'
import TaskClock from './TaskClock.vue'
import SelectMenu from './SelectMenu.vue'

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
const zones = [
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
].map((value) => ({ value, label: value === 'Asia/Shanghai' ? '北京时间' : value }))
const pendingRules = computed(() => cycles.value.some((c) => c.source === '个人清单'))
const snapshot = () => JSON.stringify([selected.value, routine.value])
const dirty = computed(() => original.value !== snapshot())
const extra = ref('')
const ordered = computed(() =>
  [...games.value].sort(
    (a, b) => Number(!!me.value?.prefs.games[b.id]) - Number(!!me.value?.prefs.games[a.id]),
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
async function init() {
  loading.value = true
  failure.value = ''
  try {
    cycles.value = await api<Cycle[]>('tasks')
    const p = prefs()
    for (const g of games.value) selected.value[g.id] = { ...p.games[g.id]?.tasks }
    routine.value = routineDefaults(p.routine)
    original.value = snapshot()
    ver.value = me.value?.revision
  } catch (e) {
    failure.value = errMessage(e)
  } finally {
    loading.value = false
  }
}
onMounted(init)
function save() {
  run(async () => {
    if (ver.value !== me.value?.revision) throw new Error('订阅已在其他页面更改，请重新载入。')
    const p = prefs()
    for (const [game, list] of Object.entries(selected.value)) setTasks(p, game, list)
    p.routine = { ...routine.value }
    await savePrefs(p, p.routine.calendar && count.value > 0 && !me.value?.calendar)
    ver.value = me.value?.revision
    original.value = snapshot()
    toast('周期任务已保存')
  })
}
</script>
<template>
  <div class="bar task-intro">
    <div>
      <h2>日常与周常</h2>
      <p>按国服时间刷新，完成后本期不再提醒。可只订阅周期任务。</p>
    </div>
    <button class="link" @click="go('/subscriptions/ai')">连接 AI 助手 <ArrowRight /></button>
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
    <aside>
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
        <div class="setting">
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
        <p class="hint" v-if="me?.notificationsPaused || (!me?.push && !(me?.prefs.email && me?.smtp))">
          当前没有可用的通知渠道。可先保存，再前往「订阅管理」开启邮件或浏览器通知。
        </p>
        <button
          class="link"
          v-if="me?.calendar && me.prefs.routine?.calendar"
          @click="go('/subscriptions/calendar')"
        >
          连接私人日历 <ArrowRight />
        </button>
      </section>
      <div class="actions-row">
        <button v-if="ver !== me?.revision" class="outline" @click="init">重新载入</button>
        <button class="primary wide" :disabled="busy || !dirty || !!failure || loading" @click="save">
          <span v-if="busy" class="spinner" /><Check v-else />{{ dirty ? '保存周期任务' : '已保存' }}
        </button>
      </div>
      <TaskList mode="manage" />
    </aside>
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
.task-intro p {
  margin: 5px 0;
  color: var(--muted);
}
.two-panels {
  display: grid;
  grid-template-columns: 1.23fr 1fr;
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
.actions-row {
  margin: 16px 0;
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
@media (max-width: 1080px) {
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
@media (max-width: 800px) {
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
</style>
