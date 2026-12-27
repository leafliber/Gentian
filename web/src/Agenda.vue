<script setup lang="ts">
import SelectMenu from './SelectMenu.vue'
import { computed, ref, watch } from 'vue'
import {
  Bell,
  BellPlus,
  CalendarDays,
  ChevronDown,
  ChevronRight,
  Clock3,
  History,
  Hourglass,
  ListFilter,
  X,
} from '@lucide/vue'
import { agendaWindow, moments, type Moment } from './agenda'
import {
  dayOf,
  awaitingMaintenance,
  eventStage,
  eventTitle,
  format,
  labels,
  localDay,
  period,
  type Item,
  type Kind,
} from './api'
import { games, items, choicesFor, logo, shortName, match, name, completed, inScope } from './store'
import { shift } from './timeline'
import Calendar from './Calendar.vue'
import DeadlineCards from './DeadlineCards.vue'

const props = defineProps<{ now: number; ready: boolean; expired: (item: Item) => boolean }>()
const selected = defineModel<string>('selected', { required: true })
const emit = defineEmits<{ detail: [id: string]; remind: [item: Item]; refresh: [] }>()

const today = computed(() => localDay(new Date(props.now)))
const clock = computed(() => new Date(props.now).toTimeString().slice(0, 5))
const selectedGames = ref<string[]>([])
const category = ref<Kind | ''>('')
const types = choicesFor({ ...labels, banner: '卡池' }, '全部类型')
const onlyEnds = ref(false)
const range = ref(7)
const earlier = ref(false)
const ranges = [1, 3, 7, 30, 0]
const rangeChoices = ranges.map((value) => ({ value, label: rangeLabel(value) }))
const nextRange = computed(() => ranges[ranges.indexOf(range.value) + 1])

const selectedItems = computed(() =>
  items.value.filter(
    (e) =>
      inScope(e) &&
      (!selectedGames.value.length || selectedGames.value.includes(e.game)) &&
      (!category.value || e.kind === category.value),
  ),
)
const nodes = computed(() => moments(selectedItems.value, onlyEnds.value))
const markers = computed(() =>
  nodes.value.filter((n) => !n.item.cancelled).map((n) => ({ day: n.day, game: n.item.game })),
)
const view = computed(() =>
  agendaWindow(nodes.value, props.now, range.value, selected.value, earlier.value),
)
const ongoing = computed(() => {
  if (onlyEnds.value || (!selected.value && !selectedGames.value.length)) return []
  const day = selected.value || today.value
  return selectedItems.value.filter((i) => {
    if (i.cancelled || !i.start || dayOf(i.start) >= day) return false
    if (i.end) return !!selected.value && dayOf(i.end) > day
    return (
      day <= today.value &&
      awaitingMaintenance(
        i,
        items.value,
        day === today.value ? props.now : Date.parse(day + 'T23:59:59'),
      )
    )
  })
})
const releases = computed(() =>
  games.value
    .filter((g) => !selectedGames.value.length || selectedGames.value.includes(g.id))
    .flatMap((g) => {
      const version = items.value
        .filter((e) => e.kind === 'version' && g.id === e.game && !e.cancelled && !e.tentative)
        .at(-1)
      return version ? [version] : []
    }),
)
function toggleGame(id: string) {
  const current = selectedGames.value
  const next = current.includes(id) ? current.filter((x) => x !== id) : [...current, id]
  selectedGames.value = next.length === games.value.length ? [] : next
}
function rangeLabel(days: number) {
  return days === 0 ? '不限天数' : days === 1 ? '今天' : '未来 ' + days + ' 天'
}
function dayText(day: string) {
  const prefix =
    day === today.value
      ? '今天'
      : day === shift(today.value, 1)
        ? '明天'
        : day === shift(today.value, -1)
          ? '昨天'
          : ''
  const dayOfWeek = '日一二三四五六'[new Date(day).getUTCDay()]
  const year = day.slice(0, 4) !== today.value.slice(0, 4) ? day.slice(0, 4) + ' 年' : ''
  return [prefix, year, '周' + dayOfWeek].filter(Boolean).join(' · ')
}
function relative(n: Moment) {
  if (n.item.cancelled) return '已取消'
  if (completed(n.item)) return '已完成'
  if (n.item.tentative) return '待确认'
  if (n.at === null) return ''
  const minutes = Math.ceil((n.at - props.now) / 60000)
  if (minutes <= 0) return '已' + n.text
  if (minutes < 60) return minutes + ' 分钟后'
  if (minutes <= 1440) return Math.ceil(minutes / 60) + ' 小时后'
  return ''
}
watch(category, (kind) => {
  // Version notices and streams usually only announce a start time.
  if (kind === 'version' || kind === 'live') onlyEnds.value = false
  earlier.value = kind === 'version' && !view.value.count && view.value.past > 0
})
function chooseDay(day: string) {
  selected.value = selected.value === day ? '' : day
  earlier.value = false
  window.scrollTo({ top: 0 })
}
function deadlinesOnly() {
  if (category.value === 'version' || category.value === 'live') category.value = ''
  onlyEnds.value = true
  earlier.value = false
  window.scrollTo({ top: 0 })
}
function toggleEnds() {
  if (onlyEnds.value) onlyEnds.value = false
  else deadlinesOnly()
}
function clearFilters() {
  selectedGames.value = []
  selected.value = category.value = ''
  onlyEnds.value = earlier.value = false
  range.value = 7
}
</script>

<template>
  <section class="agenda" aria-label="按日查看日程">
    <div class="agenda-filters">
      <div class="game-picks" role="group" aria-label="按游戏筛选，可多选">
        <button :aria-pressed="!selectedGames.length" @click="selectedGames = []">全部游戏</button>
        <button
          v-for="g in games"
          :key="g.id"
          :aria-pressed="selectedGames.includes(g.id)"
          :aria-label="g.name"
          @click="toggleGame(g.id)"
        >
          <img :src="logo(g.id)" alt="" />{{ shortName(g.id) }}
        </button>
      </div>
      <div class="node-filters">
        <button class="end-choice" :aria-pressed="onlyEnds" @click="toggleEnds">
          <Hourglass />只看截止
        </button>
        <SelectMenu class="agenda-type" label="按类型筛选" v-model="category" :options="types"
          ><ListFilter
        /></SelectMenu>
        <label class="jump-day" title="跳转日期"
          ><CalendarDays />选日期
          <input
            aria-label="选择日期"
            type="date"
            min="1900-01-01"
            max="2100-12-31"
            :value="selected"
            @change="chooseDay(($event.target as HTMLInputElement).value)"
          />
        </label>
      </div>
    </div>
    <DeadlineCards
      v-if="!selected && !onlyEnds && view.deadlines.length"
      :deadlines="view.deadlines"
      @detail="emit('detail', $event)"
      @all="deadlinesOnly"
    />

    <div class="layout agenda-body">
      <section class="panel agenda-list" aria-label="日程安排">
        <div class="agenda-title bar">
          <h2>日程安排</h2>
          <span class="local"><Clock3 />本地时间</span>
          <button v-if="selected" class="day-off" @click="chooseDay(selected)" aria-label="清除日期筛选">
            {{ selected.replaceAll('-', '.') }}<X />
          </button>
          <template v-else>
            <button
              class="history"
              v-if="view.past"
              :aria-expanded="earlier"
              @click="earlier = !earlier"
            >
              <History />{{ earlier ? '收起过往' : '查看过往' }}
            </button>
            <SelectMenu class="agenda-range" label="日程范围" v-model="range" :options="rangeChoices" />
          </template>
        </div>
        <template v-if="ready && items.length">
          <div class="rail" v-if="view.groups.length">
            <section
              v-for="group in view.groups"
              :key="group.day"
              class="agenda-day"
              :class="{ current: group.day === today }"
            >
              <div class="day-heading">
                <time :datetime="group.day">{{ format(group.day) }}</time>
                <i></i>
                <h3>{{ dayText(group.day) }}</h3>
                <span v-if="group.entries.length">{{ group.entries.length }} 项</span>
              </div>
              <template
                v-for="(node, index) in [...group.entries, null]"
                :key="node ? node.item.id + node.edge : 'tail'"
              >
                <div class="now-row" v-if="index === group.nowIndex">
                  <span>{{ clock }}</span><i></i><b>现在</b>
                </div>
                <article
                  v-if="node"
                  class="entry"
                  :class="{ past: node.at !== null && node.at <= now, cancelled: node.item.cancelled }"
                  :data-edge="node.edge === 'end' ? 'end' : node.item.kind"
                >
                  <button
                    class="entry-content"
                    :title="node.item.title + ' · ' + period(node.item)"
                    :aria-label="
                      [
                        format(node.item[node.edge]),
                        node.text,
                        name(node.item.game),
                        node.item.title,
                        relative(node),
                      ].join(' ')
                    "
                    @click="emit('detail', node.item.id)"
                  >
                    <time :class="{ unspecified: node.at === null }" :datetime="node.item[node.edge]">
                      {{ node.at === null ? '时刻待定' : format(node.item[node.edge]).slice(-5) }}
                    </time>
                    <i></i>
                    <img :src="logo(node.item.game)" alt="" />
                    <span class="entry-label">
                      <strong
                        >{{ eventTitle(node.item)
                        }}<template v-if="eventStage(node.item)">
                          · {{ eventStage(node.item) }}</template
                        ></strong
                      >
                      <small>{{ name(node.item.game) }}<span>·</span>{{ labels[node.item.kind] }}</small>
                    </span>
                    <span class="node-state">
                      <b>{{ node.text }}</b><small v-if="relative(node)">{{ relative(node) }}</small>
                    </span>
                  </button>
                  <button
                    v-if="!expired(node.item) && !node.item.tentative && !completed(node.item)"
                    class="agenda-remind"
                    :aria-label="(match(node.item) ? '取消提醒 ' : '提醒我 ') + node.item.title"
                    :class="{ chosen: match(node.item) }"
                    @click="emit('remind', node.item)"
                  >
                    <Bell v-if="match(node.item)" /><BellPlus v-else />
                  </button>
                  <span v-else class="reminder-space"></span>
                </article>
              </template>
              <p class="quiet-day" v-if="!group.entries.length && view.count">今天暂无安排</p>
            </section>
          </div>
          <div class="empty" v-if="!view.count && !ongoing.length && !(earlier && view.past)">
            <p>{{ selected ? '这一天没有符合条件的日程' : '这段时间没有符合条件的日程' }}</p>
            <button v-if="view.past && !view.more" class="link" @click="earlier = true">
              查看过去的 {{ view.past }} 项
            </button>
            <button v-else-if="!view.more" class="link" @click="clearFilters">清除筛选</button>
          </div>
          <section class="still-running" v-if="ongoing.length">
            <h3>
              {{ selected ? '当天持续中' : '持续至版本维护前' }} <small>{{ ongoing.length }} 项</small>
            </h3>
            <button v-for="e in ongoing" :key="e.id" @click="emit('detail', e.id)">
              <img :src="logo(e.game)" alt="" /><span
                >{{ eventTitle(e) }} {{ eventStage(e)
                }}<small>{{ e.tentative ? '待确认 · ' : '' }}{{ period(e) }}</small></span
              >
              <ChevronRight />
            </button>
          </section>
          <button v-if="view.more" class="extend" @click="range = nextRange">
            {{ nextRange ? '查看' + rangeLabel(nextRange) + '的日程' : '查看全部后续日程'
            }}<ChevronDown />
          </button>
        </template>
        <div class="empty" v-else>
          <CalendarDays />
          <p>正在同步官方公告，请稍后刷新</p>
          <button class="link" @click="emit('refresh')">刷新日程</button>
        </div>
      </section>
      <aside>
        <Calendar :selected="selected || today" :markers="markers" @change="chooseDay" />
        <section class="panel padded release-list" v-if="releases.length">
          <h2>版本速览</h2>
          <button class="setting" v-for="e in releases" :key="e.id" @click="emit('detail', e.id)">
            <img class="icon" :src="logo(e.game)" alt="" />
            <span
              >{{ name(e.game) }}<small>{{ eventTitle(e) }}</small></span
            >
            <ChevronRight />
          </button>
        </section>
      </aside>
    </div>
  </section>
</template>
<style scoped src="./agenda.css"></style>
