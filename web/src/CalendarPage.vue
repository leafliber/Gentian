<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { CalendarClock, CalendarPlus, ChartNoAxesGantt, ListClock, Search, X } from '@lucide/vue'
import { labels, type Item, type Kind } from './api'
import { games, items, me, match, completed, name, go, openPanel, routeSearch } from './store'
import { calendarPage, newSubscription } from './setup'
import { actionable, phase, closing, inCalendar } from './personal'
import TaskList from './TaskList.vue'
import Agenda from './Agenda.vue'
import Timeline from './Timeline.vue'
import SelectMenu from './SelectMenu.vue'

const props = defineProps<{ now: number; expired: (e: Item) => boolean }>()
const emit = defineEmits<{ detail: [id: string]; remind: [item: Item]; refresh: [] }>()
const params = computed(() => new URLSearchParams(routeSearch.value))
const horizontal = computed(() => params.value.get('view') === 'timeline')
const all = computed(() => !me.value?.id || params.value.get('scope') === 'all')
const selectedIds = computed(() => new Set(params.value.getAll('event')))
const modes = { any: '全部日程', todo: '待完成', done: '已完成' }
const progress = computed(() => {
  const key = params.value.get('progress')
  return me.value?.id && (key === 'todo' || key === 'done') ? key : 'any'
})
const date = ref('')
const category = ref<Kind | ''>('')
const selectedGames = ref<string[]>([])
const status = ref('全部状态')
const statuses = ['全部状态', '进行中', '即将开始', '即将结束'].map((label) => ({ label, value: label }))
const term = ref('')
function update(values: Record<string, string>, replace = true) {
  const q = new URLSearchParams(routeSearch.value)
  for (const [k, v] of Object.entries(values)) {
    if (v) q.set(k, v)
    else q.delete(k)
  }
  const next = q.toString() ? '?' + q : ''
  if (next === routeSearch.value) return
  if (replace) history.replaceState(null, '', '/calendar' + next)
  else history.pushState(null, '', '/calendar' + next)
  routeSearch.value = next
}
const base = computed(() =>
  all.value ? items.value : items.value.filter((e) => inCalendar(e, me.value!.prefs)),
)
const pool = computed(() =>
  all.value
    ? games.value
    : games.value.filter((g) => me.value?.prefs.games[g.id] || base.value.some((e) => e.game === g.id)),
)
watch(
  [all, () => params.value.get('game')],
  ([, game]) => {
    selectedGames.value = game && pool.value.some((g) => g.id === game) ? [game] : []
    date.value = category.value = term.value = ''
    status.value = '全部状态'
  },
  { immediate: true },
)
watch(progress, () => {
  status.value = '全部状态'
  date.value = ''
  if (progress.value === 'todo' && category.value !== 'event' && category.value !== 'banner')
    category.value = ''
})
function clear() {
  term.value = category.value = date.value = ''
  selectedGames.value = []
  status.value = '全部状态'
  update({ event: '', game: '', progress: '' })
}
function changeScope(showAll: boolean) {
  if (showAll !== all.value) update({ scope: showAll ? 'all' : '', game: '', event: '', progress: '' })
}
const filtered = computed(() =>
  base.value.filter((e) => {
    if (selectedGames.value.length && !selectedGames.value.includes(e.game)) return false
    if (category.value && e.kind !== category.value) return false
    if (
      selectedIds.value.size &&
      !selectedIds.value.has(e.id) &&
      !e.aliases?.some((id) => selectedIds.value.has(id))
    )
      return false
    if (
      term.value &&
      !(name(e.game) + e.title + (e.sourceTitle || '') + labels[e.kind] + e.summary)
        .toLowerCase()
        .includes(term.value.toLowerCase())
    )
      return false
    if (progress.value === 'todo')
      return match(e) && !completed(e) && actionable(e, items.value, props.now)
    if (progress.value === 'done') return e.kind !== 'code' && completed(e)
    if (status.value === '即将结束') return closing(e, items.value, props.now)
    return status.value === '全部状态' || phase(e, items.value, props.now) === status.value
  }),
)
const flat = computed(() =>
  progress.value !== 'any'
    ? modes[progress.value]
    : selectedIds.value.size
      ? '截止事项'
      : term.value
        ? '搜索结果'
        : status.value !== '全部状态'
          ? status.value
          : '',
)
</script>
<template>
  <div class="bar calendar-head">
    <h1>日历</h1>
    <div class="calendar-mode" role="group" aria-label="日历视图">
      <button :aria-pressed="!horizontal" @click="update({ view: '' }, false)"><ListClock />日程</button>
      <button :aria-pressed="horizontal" @click="update({ view: 'timeline' }, false)">
        <ChartNoAxesGantt />时间轴
      </button>
    </div>
    <button class="outline" @click="go(calendarPage)"><CalendarPlus />订阅日历</button>
  </div>
  <div class="calendar-tools">
    <div v-if="me?.id" class="segments" role="group" aria-label="日历范围">
      <button :aria-pressed="!all" @click="changeScope(false)">已订阅</button>
      <button :aria-pressed="all" @click="changeScope(true)">全部游戏</button>
    </div>
    <template v-if="pool.length || all">
      <div v-if="me?.id" class="segments tasks" role="group" aria-label="完成状态">
        <button
          v-for="(label, key) in modes"
          :key="key"
          :aria-pressed="progress === key"
          @click="update({ progress: key === 'any' ? '' : key })"
        >
          {{ label }}
        </button>
      </div>
      <SelectMenu
        v-if="progress === 'any'"
        class="status"
        label="日程状态"
        v-model="status"
        :options="statuses"
      />
      <label class="lookup"
        ><Search /><input type="search" aria-label="搜索日程" placeholder="搜索日程" v-model.trim="term"
      /></label>
    </template>
  </div>
  <TaskList
    v-if="!all && !selectedIds.size"
    mode="calendar"
    :games="selectedGames"
    :progress="progress"
  />
  <div v-if="selectedIds.size && (horizontal || progress !== 'any')" class="batch panel">
    <CalendarClock />截止事项<button class="link" @click="update({ event: '' })">清除筛选<X /></button>
  </div>
  <section v-if="!pool.length && !all" class="panel empty">
    <h2>还没有订阅游戏</h2>
    <p>订阅你玩的游戏，或切换到全部游戏浏览。</p>
    <button class="primary" @click="openPanel(newSubscription)">选择游戏</button>
  </section>
  <KeepAlive v-else :key="String(all)">
    <component
      :is="horizontal ? Timeline : Agenda"
      v-model:selected="date"
      v-model:category="category"
      v-model:selected-games="selectedGames"
      :pool="pool"
      :all="all"
      :now="now"
      :events="filtered"
      :expired="expired"
      :flat="flat"
      @detail="emit('detail', $event)"
      @remind="emit('remind', $event)"
      @refresh="emit('refresh')"
      @clear="clear"
    />
  </KeepAlive>
</template>
<style scoped>
.calendar-tools,
.lookup,
.batch {
  display: flex;
  align-items: center;
  gap: 12px;
}
.calendar-tools {
  flex-wrap: wrap;
  margin-bottom: 16px;
  --select-height: 37px;
}
.status {
  min-width: 116px;
}
.lookup {
  margin: 0 0 0 auto;
  gap: 7px;
  height: var(--select-height);
  color: var(--muted);
  border: 1px solid var(--line);
  background: var(--paper);
  border-radius: 10px;
  min-width: 0;
  padding: 0 10px;
  max-width: 230px;
  flex: 1 1 145px;
}
.lookup:focus-within {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.lookup input {
  width: 100%;
  height: 100%;
  margin: 0;
  padding: 0;
  min-width: 0;
  border: 0;
  outline: none;
  background: none;
  color: var(--ink);
  font-size: 13px;
}
.lookup input::placeholder {
  color: var(--muted);
}
.lookup svg {
  width: 16px;
}
.batch {
  color: var(--accent);
  padding: 12px 16px;
  margin-bottom: 16px;
  font-weight: 550;
}
.batch button {
  margin-left: auto;
}
@media (max-width: 870px) {
  .calendar-tools {
    gap: 9px;
  }
  .lookup {
    flex-basis: 120px;
  }
}
@media (max-width: 740px) {
  .lookup {
    max-width: none;
  }
  .calendar-tools .tasks {
    margin-left: auto;
  }
}
@media (max-width: 490px) {
  .calendar-tools {
    gap: 8px 6px;
    --select-height: 34px;
    --select-size: 12px;
    --select-pad: 9px;
  }
  .status {
    min-width: 102px;
  }
  .calendar-tools .segments {
    flex: 1;
    white-space: nowrap;
  }
  .calendar-tools .segments button {
    flex: 1;
    min-height: 29px;
    font-size: 12px;
    padding: 0 5px;
  }
}
@media (max-width: 355px) {
  .calendar-tools .segments button {
    font-size: 11px;
    padding: 0 3px;
  }
}
</style>
