<script setup lang="ts">
import SelectMenu from './SelectMenu.vue'
import { computed, onUnmounted, ref, watch } from 'vue'
import {
  Bell,
  BellPlus,
  CalendarDays,
  ChartNoAxesGantt,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Gamepad2,
  X,
} from '@lucide/vue'
import {
  dayOf,
  format,
  labels,
  localDay,
  period,
  type Item,
  type Kind,
  eventTitle as title,
  eventStage as stage,
} from './api'
import { gameChoices, items, kinds, match, name, cover, fallback, completed, inScope } from './store'
import { firstMonday, shift, tracks } from './timeline'

const props = defineProps<{ now: number; ready: boolean; expired: (item: Item) => boolean }>()
const selected = defineModel<string>('selected', { required: true })
const emit = defineEmits<{
  detail: [id: string]
  remind: [item: Item]
  refresh: []
}>()

const compact = window.matchMedia('(max-width: 980px)')
const narrow = ref(compact.matches)
function resize() {
  narrow.value = compact.matches
}
compact.addEventListener('change', resize)
onUnmounted(() => compact.removeEventListener('change', resize))

const today = computed(() => localDay(new Date(props.now)))
const anchor = ref(selected.value || today.value)
const zoom = ref(4)
const weeks = computed(() => (narrow.value ? Math.min(zoom.value, 2) : zoom.value))
const length = computed(() => weeks.value * 7)
const first = computed(() => firstMonday(anchor.value, weeks.value))
const days = computed(() =>
  Array.from({ length: length.value }, (_, i) => {
    const id = shift(first.value, i)
    return {
      id,
      date: Number(id.slice(-2)),
      weekday: '一二三四五六日'[i % 7],
      month: Number(id.slice(5, 7)),
      weekend: i % 7 >= 5,
    }
  }),
)
const last = computed(() => days.value[days.value.length - 1].id)
const rangeLabel = computed(() => {
  const end = first.value.slice(0, 4) === last.value.slice(0, 4) ? last.value.slice(5) : last.value
  return (first.value + ' – ' + end).replaceAll('-', '.')
})
const kind = ref<Kind | ''>('')
const game = ref('')
const ongoing = ref(true)
const typeNames = { ...labels, banner: '卡池' }
const rows = computed(() =>
  tracks(
    items.value.filter(
      (e) =>
        inScope(e) && (!kind.value || e.kind === kind.value) && (!game.value || e.game === game.value),
    ),
    first.value,
    length.value,
    selected.value,
    ongoing.value,
  ),
)
const timeline = ref<HTMLElement>()

function move(n: number) {
  anchor.value = n ? shift(anchor.value, n * length.value) : today.value
  selected.value = ''
}
watch(weeks, () => {
  if (selected.value) anchor.value = selected.value
})
watch(selected, (day) => {
  if (day && (day < first.value || day > last.value)) anchor.value = day
})
function chooseDay(date: string) {
  selected.value = selected.value === date ? '' : date
  if (timeline.value && timeline.value.getBoundingClientRect().top < 0) {
    timeline.value.scrollIntoView({ block: 'start' })
  }
}
function jump(event: Event) {
  const input = event.target as HTMLInputElement
  if (!input.validity.valid || !input.value) return
  anchor.value = input.value
  selected.value = input.value
}
function reset() {
  game.value = kind.value = selected.value = ''
  ongoing.value = true
}
function shortRange(e: Item) {
  const sameDay = dayOf(e.start) === dayOf(e.end)
  if (sameDay && e.start.length === 10 && e.end.length === 10) return format(e.start)
  const shorten = (v: string) => (sameDay ? format(v).slice(-5) : format(v).slice(0, 5))
  return shorten(e.start) + ' – ' + shorten(e.end)
}
function pointLabel(e: Item) {
  if (!e.start) return '截止'
  if (e.kind === 'version') return '更新'
  if (e.kind === 'live') return '直播'
  return '开始'
}
</script>

<template>
  <section class="timeline" ref="timeline" aria-label="日历时间轴">
    <div class="time-tools">
      <div class="time-nav">
        <div class="time-arrows">
          <button :aria-label="'前 ' + weeks + ' 周'" @click="move(-1)"><ChevronLeft /></button>
          <button @click="move(0)">今天</button>
          <button :aria-label="'后 ' + weeks + ' 周'" @click="move(1)"><ChevronRight /></button>
        </div>
        <label class="time-date" title="跳转到指定日期">
          <span aria-live="polite">{{ rangeLabel }}</span>
          <ChevronDown />
          <input
            type="date"
            aria-label="跳转到日期"
            min="1900-01-01"
            max="2100-12-31"
            :value="selected || anchor"
            @change="jump"
          />
        </label>
      </div>
      <div class="time-zoom" aria-label="时间轴跨度" role="group">
        <button
          v-for="n in narrow ? [1, 2] : [1, 2, 4]"
          :key="n"
          :aria-pressed="weeks === n"
          @click="zoom = n"
        >
          {{ n }} 周
        </button>
      </div>
    </div>

    <div class="time-filters">
      <div class="time-types" role="group" aria-label="按类型筛选">
        <button :aria-pressed="!kind" @click="kind = ''">全部</button>
        <button v-for="k in kinds" :key="k" :data-type="k" :aria-pressed="kind === k" @click="kind = k">
          <i></i>{{ typeNames[k] }}
        </button>
      </div>
      <label class="inline"><input type="checkbox" v-model="ongoing" />包括持续中</label>
      <SelectMenu class="time-game" label="按游戏筛选" v-model="game" :options="gameChoices"
        ><Gamepad2
      /></SelectMenu>
    </div>

    <div class="time-panel panel" :style="{ '--days': length }">
      <div class="time-head">
        <div class="time-info">
          <h2><ChartNoAxesGantt />时间轴</h2>
          <span aria-live="polite">{{ rows.length }} 项</span>
          <button
            v-if="selected"
            class="day-clear"
            @click="chooseDay(selected)"
            aria-label="清除日期筛选"
          >
            {{ selected.slice(5).replace('-', '/') }}<X />
          </button>
          <small v-else :title="Intl.DateTimeFormat().resolvedOptions().timeZone">本地时间</small>
        </div>
        <div class="time-days">
          <button
            v-for="d in days"
            :key="d.id"
            :class="{ weekend: d.weekend, today: d.id === today }"
            :aria-label="d.id + ' 周' + d.weekday"
            :aria-current="d.id === today ? 'date' : undefined"
            :aria-pressed="d.id === selected"
            @click="chooseDay(d.id)"
            :title="
              d.id + ' 周' + d.weekday + (d.id === selected ? ' · 查看整段时间' : ' · 查看当天日程')
            "
          >
            <span>{{ d.id === today ? '今' : d.date === 1 ? d.month + '月' : d.weekday }}</span>
            <b>{{ d.date }}</b>
          </button>
        </div>
      </div>
      <div v-if="rows.length" class="time-rows">
        <div class="time-grid" aria-hidden="true">
          <i
            v-for="d in days"
            :key="d.id"
            :class="{ weekend: d.weekend, today: d.id === today, selected: d.id === selected }"
          >
          </i>
        </div>
        <article
          class="time-row"
          v-for="row in rows"
          :key="row.item.id"
          :data-type="row.item.kind"
          :class="{ cancelled: row.item.cancelled, tentative: row.item.tentative }"
        >
          <button
            class="time-entry"
            @click="emit('detail', row.item.id)"
            :aria-label="
              [
                name(row.item.game),
                labels[row.item.kind],
                row.item.title,
                period(row.item),
                row.item.cancelled ? '已取消' : row.item.tentative ? '待确认' : '',
              ].join(' ')
            "
            :title="row.item.title + ' · ' + period(row.item) + '（本地时间）'"
          >
            <span class="time-summary">
              <img
                :src="row.item.cover || cover(row.item.game)"
                alt=""
                loading="lazy"
                @error="fallback($event, row.item.game)"
              />
              <span class="time-copy">
                <strong
                  ><span>{{ title(row.item) }}</span
                  ><span v-if="stage(row.item)" class="phase"> · {{ stage(row.item) }}</span></strong
                >
                <small
                  >{{ name(row.item.game) }}<span>{{ typeNames[row.item.kind] }}</span>
                  <em v-if="completed(row.item) && !row.item.cancelled">已完成</em
                  ><em v-else-if="row.item.cancelled || row.item.tentative">{{
                    row.item.cancelled ? '已取消' : '待确认'
                  }}</em>
                </small>
              </span>
            </span>
            <span class="track" aria-hidden="true">
              <span
                v-if="row.point"
                class="milestone"
                :style="{ left: 'clamp(9px, ' + row.left + '%, 100% - 9px)' }"
                :class="{ reverse: row.left > 50 }"
              >
                <i></i
                ><span>{{ format(row.item.start || row.item.end) }} {{ pointLabel(row.item) }}</span>
              </span>
              <span
                v-else
                class="time-range"
                :style="{ left: 'min(' + row.left + '%, 100% - 6px)', right: 100 - row.right + '%' }"
                :class="{ earlier: row.earlier, later: row.later, reverse: row.left + row.right > 100 }"
              >
                <span class="time-ends">
                  <span>
                    <ChevronLeft v-if="row.earlier" />
                    {{ format(row.item.start).slice(0, 5) }}
                    <span v-if="row.item.start.length > 10">{{ format(row.item.start).slice(-5) }}</span>
                  </span>
                  <span>
                    {{ format(row.item.end).slice(0, 5) }}
                    <span v-if="row.item.end.length > 10">{{ format(row.item.end).slice(-5) }}</span>
                    <ChevronRight v-if="row.later" />
                  </span>
                </span>
                <span class="short-time">{{ shortRange(row.item) }}</span>
              </span>
            </span>
          </button>
          <button
            v-if="!expired(row.item) && !row.item.tentative && !completed(row.item)"
            class="time-alert"
            :class="{ chosen: match(row.item) }"
            :aria-label="(match(row.item) ? '取消提醒 ' : '提醒我 ') + row.item.title"
            :title="match(row.item) ? '取消提醒' : '提醒我'"
            @click="emit('remind', row.item)"
          >
            <Bell v-if="match(row.item)" /><BellPlus v-else />
          </button>
        </article>
      </div>
      <div class="empty" v-else>
        <CalendarDays />
        <p>
          {{
            !ready || !items.length
              ? '正在同步官方公告，请稍后刷新'
              : selected
                ? '这一天没有符合条件的日程'
                : '这段时间没有符合条件的日程'
          }}
        </p>
        <button class="link" v-if="!items.length" @click="emit('refresh')">刷新日程</button>
        <button class="link" v-else-if="kind || game || selected || !ongoing" @click="reset">
          清除筛选
        </button>
        <button class="link" v-else @click="move(0)">回到今天</button>
      </div>
    </div>
  </section>
</template>

<style scoped src="./timeline.css"></style>
