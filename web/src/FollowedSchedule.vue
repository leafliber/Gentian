<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { CalendarDays, ChevronRight, Clock3, BellOff, BellRing } from '@lucide/vue'
import { dateOnly, eventTitle, labels, period, type Item } from './api'
import {
  activeChannels,
  busy,
  go,
  items,
  logo,
  me,
  name,
  routeSearch,
  sources,
  toggleMuted,
} from './store'
import { actionable, phase } from './personal'
import { eventOverride, isMuted, localReminder, type reminderPlan } from './subscriptions'
import SelectMenu from './SelectMenu.vue'
import EventAction from './EventAction.vue'

const props = defineProps<{
  alerts: Item[]
  now: number
  excluded: Item[]
  finished: Item[]
  plans: Map<string, ReturnType<typeof reminderPlan>>
}>()
const emit = defineEmits<{ detail: [id: string]; remind: [e: Item] }>()
const p = computed(() => me.value!.prefs)
const visible = ref(8)
const game = ref('')
const options = [
  { value: '', label: '全部关注' },
  { value: 'timed', label: '有定时提醒' },
  { value: 'off', label: '无定时提醒' },
  { value: 'date', label: '仅公布日期' },
  { value: 'single', label: '单独关注' },
  { value: 'done', label: '已完成' },
  { value: 'excluded', label: '已取消关注' },
]
const filter = computed({
  get: () => {
    const key = new URLSearchParams(routeSearch.value).get('filter')
    return options.find((o) => o.value === key)?.value || ''
  },
  set: (value: string) => go('/subscriptions?tab=alerts' + (value ? '&filter=' + value : ''), true),
})
function showAll() {
  game.value = ''
  filter.value = ''
}
function single(e: Item) {
  return e.kind !== 'code' && eventOverride(e, p.value) === true
}
function source(e: Item) {
  if (filter.value === 'excluded') return '已取消关注'
  if (single(e)) return '单独关注'
  if (e.kind === 'code' && p.value.dropRules?.[e.drop || e.id]) return '单场设置'
  return '来自游戏订阅'
}
const pool = computed(() =>
  filter.value === 'done' ? props.finished : filter.value === 'excluded' ? props.excluded : props.alerts,
)
const games = computed(() => [
  { value: '', label: '全部游戏' },
  ...Array.from(
    new Set([...pool.value.map((e) => e.game), ...(game.value ? [game.value] : [])]),
    (value) => ({ value, label: name(value), image: logo(value) }),
  ),
])
const plan = (e: Item) => props.plans.get(e.id)
const edge = (e: Item) => (phase(e, items.value, props.now) === '即将开始' ? e.start : e.end || e.start)
const list = computed(() =>
  pool.value
    .filter((e) => {
      if (game.value && game.value !== e.game) return false
      switch (filter.value) {
        case 'timed':
          return !!plan(e)?.at && !!activeChannels.value
        case 'off':
          return !plan(e)?.at || !activeChannels.value
        case 'single':
          return single(e)
        case 'date':
          return dateOnly(e)
        default:
          return true
      }
    })
    .sort((a, b) =>
      filter.value === 'timed' ? plan(a)!.at - plan(b)!.at : edge(a).localeCompare(edge(b)),
    ),
)
watch([filter, game], () => (visible.value = 8))
function timing(e: Item) {
  if (filter.value === 'done') return e.kind === 'code' ? '已兑换' : '已完成 · 保留日历记录'
  if (filter.value === 'excluded') return '恢复关注后重新加入订阅日历'
  const notice = plan(e)
  if (e.kind === 'code' && sources.value.codes) return '兑换信息暂不可用'
  if (notice?.reason === '仅同步兑换截止') {
    if (p.value.calendarMode === 'start') return '私人日历仅显示开始，未同步截止'
    if (!me.value?.calendar) return '仅设置日历截止点，尚未生成私人地址'
  }
  if (!notice?.at) return notice?.reason
  if (!activeChannels.value)
    return me.value?.notificationsPaused ? '通知已暂停' : '定时已设置 · 接收方式未开启'
  return '预计' + localReminder(notice.at, props.now) + ' · ' + activeChannels.value
}
</script>
<template>
  <section>
    <div class="bar controls">
      <SelectMenu label="筛选关注日程" v-model="filter" :options="options" />
      <SelectMenu label="按游戏筛选" v-model="game" :options="games" />
      <span v-if="!sources.events && !sources.codes" class="muted">{{ list.length }} 条</span>
    </div>
    <article class="panel entry" v-for="e in list.slice(0, visible)" :key="e.id">
      <button class="open" @click="emit('detail', e.id)">
        <img :src="logo(e.game)" alt="" />
        <span>
          <small>{{ name(e.game) }} · {{ labels[e.kind] }} · {{ source(e) }}</small>
          <b>{{ e.kind === 'version' ? eventTitle(e) : e.title }}<ChevronRight /></b>
          <small><Clock3 />{{ period(e) }} · {{ phase(e, items, now) }}</small>
          <small :class="{ scheduled: plan(e)?.at && activeChannels }">{{ timing(e) }}</small>
        </span>
      </button>
      <div class="operations">
        <button
          v-if="e.kind !== 'code' && filter !== 'done' && filter !== 'excluded'"
          class="quiet"
          :disabled="busy"
          :aria-label="(isMuted(e, p) ? '恢复提醒 ' : '关闭提醒 ') + e.title"
          @click="toggleMuted(e)"
        >
          <BellRing v-if="isMuted(e, p)" /><BellOff v-else />{{
            isMuted(e, p) ? '恢复提醒' : '关闭此项提醒'
          }}
        </button>
        <EventAction
          v-if="
            e.kind === 'code' ||
            filter === 'done' ||
            (filter !== 'excluded' && actionable(e, items, now))
          "
          :item="e"
          :now="now"
          :expired="false"
          @remind="emit('remind', $event)"
        />
        <button
          v-else-if="filter === 'excluded'"
          class="outline"
          :disabled="busy"
          @click="emit('remind', e)"
        >
          恢复关注
        </button>
        <button v-else class="unfollow" :disabled="busy" @click="emit('remind', e)">取消关注</button>
      </div>
    </article>
    <button v-if="visible < list.length" class="outline wide" @click="visible += 12">
      查看更多 · 还有 {{ list.length - visible }} 条
    </button>
    <section v-if="!list.length" class="panel empty">
      <CalendarDays />
      <p>
        {{
          sources.events
            ? '暂时无法读取日程，请重试'
            : game || filter
              ? '没有符合筛选条件的日程'
              : '暂无进行中或即将开始的关注日程'
        }}
      </p>
      <button class="link" v-if="game || filter" @click="showAll">查看全部关注</button>
      <button class="link" v-else @click="go('/calendar?scope=all')">浏览全部日程</button>
    </section>
    <p v-if="list.length && !filter" class="hint">
      时间按本地时区显示。关闭提醒会保留关注和日历，完成记录可在「已完成」中查看和撤销。
    </p>
  </section>
</template>
<style scoped>
.controls {
  margin: 0 0 16px;
  justify-content: start;
}
.controls .select-menu {
  min-width: 0;
  width: 180px;
}
.controls .muted {
  margin-left: auto;
  white-space: nowrap;
}
.entry,
.open,
.operations {
  display: flex;
  gap: 16px;
  align-items: center;
}
.entry {
  padding: 16px 22px;
  margin-bottom: 12px;
}
.open {
  flex: 1;
  text-align: left;
  justify-content: start;
  overflow-wrap: anywhere;
  min-width: 0;
}
.open img {
  width: 48px;
  height: 48px;
  border-radius: 14px;
}
.open b {
  display: block;
  font-size: 16px;
  margin: 4px 0;
}
.open small:first-child {
  margin: 0;
}
.open svg {
  width: 14px;
  height: 14px;
  margin-right: 5px;
  vertical-align: -2px;
}
.open b svg {
  margin: 0 0 0 4px;
  color: var(--muted);
}
.scheduled {
  color: var(--accent);
  font-weight: 550;
}
.operations {
  gap: 14px;
}
.operations .quiet {
  font-size: 13px;
  gap: 5px;
  color: var(--muted);
}
.operations .quiet:hover {
  color: var(--accent);
}
.operations svg {
  width: 16px;
  height: 16px;
}
.operations > button {
  min-height: 40px;
}
@media (max-width: 760px) {
  .entry {
    display: block;
    padding: 14px 16px 9px;
  }
  .open {
    width: 100%;
    gap: 12px;
    align-items: start;
  }
  .open img {
    width: 38px;
    height: 38px;
    border-radius: 11px;
  }
  .open b {
    font-size: 15px;
  }
  .open small {
    font-size: 12px;
  }
  .operations {
    border-top: 1px solid var(--line);
    margin-top: 10px;
    padding-top: 7px;
    justify-content: flex-end;
    gap: 20px;
  }
  .controls {
    gap: 8px;
  }
  .controls .select-menu {
    width: auto;
    flex: 1;
  }
  .controls .muted {
    display: none;
  }
  .controls :deep(.select-trigger) {
    width: 100%;
    font-size: 13px;
    padding: 0 9px;
  }
}
</style>
