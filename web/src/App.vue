<script setup lang="ts">
import SelectMenu from './SelectMenu.vue'
import { computed, onMounted, onUnmounted, ref, watch, nextTick } from 'vue'
import {
  ArrowRight,
  ArrowUpRight,
  Bell,
  BellPlus,
  CalendarDays,
  Check,
  ChevronLeft,
  ChevronRight,
  Clock3,
  Copy,
  Plus,
  Search,
  UserRound,
  X,
  RefreshCw,
  CalendarPlus,
  ChartNoAxesGantt,
  ListClock,
  SlidersHorizontal,
} from '@lucide/vue'
import {
  api,
  awaitingMaintenance,
  beforeSeason,
  labels,
  localDay,
  period,
  dateOnly,
  type Game,
  type CodeDrop,
  type Item,
  type Article,
  errMessage,
  dateLabel,
} from './api'
import {
  games,
  drops,
  gameChoices,
  kindChoices,
  me,
  items,
  loadMe,
  go,
  tab,
  modal,
  busy,
  run,
  match,
  completed,
  toggleCompleted,
  scope,
  prefs,
  savePrefs,
  signIn,
  closeModal,
  name,
  logo,
  cover,
  fallback,
  error,
  alertText,
  toast,
  page,
  selected,
  kinds,
} from './store'
import { setup } from './setup'
import CodeCard from './CodeCard.vue'
import { codeState, hasCodes } from './codes'
import Mine from './Mine.vue'
import Calendar from './Calendar.vue'
import Agenda from './Agenda.vue'
import Timeline from './Timeline.vue'
import Login from './Login.vue'
import Setup from './Setup.vue'
import CalendarOptions from './CalendarOptions.vue'

const routes = { '/': '总览', '/calendar': '日历', '/games': '游戏库', '/subscriptions': '我的订阅' }
const filters = ['全部', '进行中', '即将开始', '即将结束']
const game = ref(''),
  type = ref(''),
  filter = ref(0),
  query = ref(''),
  slide = ref(0),
  visible = ref(8)
const time = ref(Date.now())
const date = ref('')
const isTimeline = () => new URLSearchParams(location.search).get('view') === 'timeline'
const horizontal = ref(isTimeline())
const article = ref<Article>(),
  dialog = ref<HTMLDialogElement>(),
  search = ref<HTMLInputElement>()
const started = ref(false),
  filterOpen = ref(false),
  finding = ref(false)
const library = computed(() =>
  Array.from(new Set(games.value.map((g) => g.studio)), (studio) => ({
    studio,
    titles: games.value.filter((g) => g.studio === studio),
  })),
)
const current = computed(() => games.value[slide.value])
const latest = (id: string) =>
  items.value.filter((e) => e.game === id && e.kind === 'version' && !e.cancelled && !e.tentative).at(-1)
const versions = computed(() => current.value && latest(current.value.id))
const versionName = computed(
  () => versions.value?.title.match(/「(.*?)」/)?.[1] || versions.value?.title || current.value?.name,
)
const versionNumber = computed(() => versions.value?.title.match(/\d+\.\d+/)?.[0])
function relative(e: Item) {
  if (e.cancelled) return '已取消'
  if (e.tentative) return '待确认'
  const pendingSeason = beforeSeason(e, items.value, time.value)
  if (pendingSeason) return pendingSeason
  const today = localDay(new Date(time.value))
  if (e.start && (e.start.length > 10 ? Date.parse(e.start) > time.value : e.start > today))
    return '即将开始'
  if (awaitingMaintenance(e, items.value, time.value)) return '进行中'
  const end = e.end || e.start
  if (end.length > 10 ? Date.parse(end) < time.value : end < today)
    return e.end ? '已结束' : e.kind === 'version' ? '已更新' : '已开始'
  if (!e.end) return '今天'
  return '进行中'
}
const expired = (e: Item) => ['已结束', '已更新', '已开始', '已取消'].includes(relative(e))
const ending = (e: Item) =>
  relative(e) === '进行中' && e.end.length > 10 && Date.parse(e.end) < time.value + 48 * 3600000
const count = (id: string) => items.value.filter((e) => e.game === id && relative(e) === '进行中').length
const activeDrops = computed(() =>
  drops.value.filter(
    (d) => (!game.value || d.game === game.value) && codeState(d, time.value) === '已公布',
  ),
)
const detailDrop = computed(
  () => drops.value.find((d) => d.id === article.value?.event.drop) ?? article.value?.drop,
)
const schedule = computed(() => {
  const list = items.value.filter((e) => {
    if (e.kind === 'code' && page.value === '/' && type.value !== 'code' && !finding.value) return false
    if (page.value === '/subscriptions') return match(e) && !e.tentative && !e.cancelled && !completed(e)
    if ((game.value && e.game !== game.value) || (type.value && e.kind !== type.value)) return false
    if (
      query.value &&
      !(name(e.game) + e.title + e.summary + labels[e.kind])
        .toLowerCase()
        .includes(query.value.toLowerCase())
    )
      return false
    return !filter.value || relative(e) === filters[filter.value] || (filter.value === 3 && ending(e))
  })
  const rank = (e: Item) => (expired(e) ? 2 : e.tentative ? 1 : 0)
  const edge = (e: Item) =>
    relative(e) === '即将开始' ? e.start : e.end || (relative(e) === '进行中' ? '9999' : e.start)
  return list.sort((a, b) => rank(a) - rank(b) || (expired(a) ? -1 : 1) * edge(a).localeCompare(edge(b)))
})
function reset() {
  game.value = type.value = query.value = ''
  filter.value = 0
  visible.value = 8
  filterOpen.value = false
}
function navigate(path: string) {
  reset()
  finding.value = false
  if (path === '/calendar') {
    date.value = ''
    horizontal.value = false
  }
  go(path)
}
function calendarMode(timeline: boolean) {
  if (horizontal.value === timeline) return
  horizontal.value = timeline
  history.pushState(null, '', timeline ? '/calendar?view=timeline' : '/calendar')
}
function openDay(day: string) {
  navigate('/calendar')
  date.value = day
}
function chooseGame(id: string) {
  navigate('/')
  game.value = id
  slide.value = games.value.findIndex((g) => g.id === id)
}
async function reload() {
  try {
    const [g, e, d] = await Promise.all([
      api<Game[]>('games'),
      api<Item[]>('events'),
      api<CodeDrop[]>('code-drops').catch(() => drops.value),
    ])
    drops.value = d
    games.value = g
    items.value = e
    if (modal.value === 'detail' && article.value) {
      const id = article.value.event.id
      const fresh = await api<Article>('events/' + id)
      if (modal.value === 'detail' && article.value?.event.id === id) article.value = fresh
    }
  } catch (e) {
    error.value = errMessage(e)
  }
  started.value = true
}
function detail(id: string) {
  run(async () => {
    article.value = await api<Article>('events/' + id)
    modal.value = 'detail'
  })
}
function addSubscription() {
  if (me.value?.id) {
    setup()
    return
  }
  const chosen = page.value === '/subscriptions' ? [...selected.value] : []
  signIn(
    '登录后添加订阅',
    () => setup(chosen),
    'login',
    chosen.length
      ? '已保留你选择的游戏。登录后可以继续设置提醒。'
      : '登录后可以选择游戏、设置提醒，并同步到私人日历。',
  )
}
function showLogin() {
  signIn('登录 Gentian', () => {
    if (page.value === '/subscriptions' && selected.value.length) setup(selected.value)
    else toast('已登录')
  })
}
function remind(e: Item) {
  if (e.kind === 'code') {
    detail(e.id)
    return
  }
  if (!me.value?.id) {
    signIn('登录以设置提醒', () => {
      modal.value = ''
      void api<Article>('events/' + e.id)
        .then((a) => {
          article.value = a
          modal.value = 'detail'
        })
        .catch((x) => (error.value = errMessage(x)))
    })
    return
  }
  run(async () => {
    const p = prefs()
    const enabled = !match(e)
    for (const id of e.aliases ?? []) delete p.overrides[id]
    if (enabled === !!p.games[e.game]?.types.includes(e.kind)) delete p.overrides[e.id]
    else p.overrides[e.id] = enabled
    await savePrefs(p)
    modal.value = ''
    toast(
      !enabled
        ? '已取消此项提醒'
        : dateOnly(e)
          ? '已加入日历订阅，暂无可提醒的具体时刻'
          : me.value?.push || me.value?.prefs.email
            ? '已添加提醒'
            : '已添加到我的提醒，可在订阅管理开启通知',
    )
  })
}
function openCalendar() {
  if (me.value?.id) modal.value = 'calendar'
  else
    signIn('登录以订阅日历', () => {
      modal.value = 'calendar'
    })
}
function copyCalendar() {
  run(async () => {
    await navigator.clipboard.writeText(me.value!.calendar)
    toast('链接已复制')
  })
}
function link(action: 'POST' | 'DELETE') {
  if (me.value?.calendar && !confirm('原有的私人日历链接将立即失效，确认继续？')) return
  run(async () => {
    await api('me/calendars', action)
    await loadMe()
    toast(action === 'POST' ? '订阅链接已生成' : '已撤销链接')
  })
}
function focusSearch() {
  if (page.value !== '/') navigate('/')
  finding.value = true
  nextTick(() => search.value?.focus())
}
function shortcut(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k' && !modal.value) {
    e.preventDefault()
    focusSearch()
  }
}
function back() {
  page.value = location.pathname
  horizontal.value = isTimeline()
  modal.value = ''
  reset()
}
// Recheck availability when returning from the admin tab or opening a mail
// control, without replacing any subscription edits in progress.
function refreshMailAvailability() {
  const current = me.value
  if (document.hidden || !current) return
  void api<{ smtp: boolean }>('me')
    .then(({ smtp }) => {
      if (me.value === current) current.smtp = smtp
    })
    .catch(() => {}) // Keep the last known status on a transient outage.
}
watch(tab, refreshMailAvailability)
watch(modal, async (v) => {
  if (v === 'login' || v === 'setup') refreshMailAvailability()
  await nextTick()
  if (v && !dialog.value?.open) dialog.value?.showModal()
  if (!v) dialog.value?.close()
  if (dialog.value) dialog.value.scrollTop = 0
})
watch([filter, type, game, query], () => (visible.value = 8))
let timer: number
onMounted(async () => {
  document.addEventListener('keydown', shortcut)
  document.addEventListener('visibilitychange', refreshMailAvailability)
  window.addEventListener('popstate', back)
  await Promise.all([reload(), loadMe().catch((e) => (error.value = errMessage(e)))])
  const id = new URLSearchParams(location.search).get('event')
  if (id && /^[a-zA-Z0-9-]+$/.test(id)) detail(id)
  timer = window.setInterval(() => {
    time.value = Date.now()
    void reload()
  }, 60000)
})
onUnmounted(() => {
  clearInterval(timer)
  document.removeEventListener('keydown', shortcut)
  document.removeEventListener('visibilitychange', refreshMailAvailability)
  window.removeEventListener('popstate', back)
})
function accountTab(next: string) {
  navigate('/subscriptions')
  tab.value = next
}
function closeSearch() {
  finding.value = false
  query.value = ''
}
</script>

<template>
  <header class="top">
    <div class="wrap head">
      <a class="logo" href="/" @click.prevent="navigate('/')"><img src="/mark.svg" alt="" />Gentian</a>
      <nav>
        <a
          v-for="(v, k) in routes"
          :href="k"
          :class="{ active: page === k }"
          @click.prevent="navigate(k)"
          >{{ v }}</a
        >
      </nav>
      <div class="spacer"></div>
      <button class="search" aria-label="搜索游戏或活动" @click="focusSearch">
        <Search /><span>搜索游戏、活动</span><kbd>⌘ K</kbd>
      </button>
      <button v-if="me?.id" class="quiet bell" aria-label="我的提醒" @click="accountTab('alerts')">
        <Bell />
      </button>
      <button class="primary create" aria-label="添加订阅" @click="addSubscription">
        <Plus /><span>添加订阅</span>
      </button>
      <button v-if="me?.id" class="avatar" aria-label="登录方式" @click="accountTab('keys')">
        <UserRound />
      </button>
      <button v-else class="quiet signin" @click="showLogin"><UserRound />登录</button>
    </div>
  </header>
  <main class="wrap">
    <div v-if="error && !modal" class="error bar" role="alert">
      {{ error }} <button class="quiet" @click="error = ''"><X /></button>
    </div>
    <div class="bar finding panel" v-if="finding">
      <Search /><input
        ref="search"
        type="search"
        v-model.trim="query"
        placeholder="搜索游戏、活动或版本"
        @keydown.esc="closeSearch()"
      />
      <button class="quiet" @click="closeSearch()">
        <X />
      </button>
    </div>
    <div v-if="page === '/' && current && !finding" class="feature">
      <article class="hero" :style="{ backgroundImage: 'url(' + cover(current.id) + ')' }">
        <div class="hero-copy">
          <div>
            <img :src="logo(current.id)" alt="" />{{ current.name
            }}<span v-if="versionNumber">{{ versionNumber }} 版本</span>
          </div>
          <h1>{{ versionName }}</h1>
          <p v-if="versions"><CalendarDays />{{ period(versions) }} 更新维护 · 本地时间</p>
          <p v-else>{{ current.studio }} · {{ current.region }}</p>
          <button @click="versions ? detail(versions.id) : chooseGame(current.id)">
            {{ versions ? '查看详情' : '查看日程' }}<ArrowRight />
          </button>
        </div>
        <div class="dots">
          <button
            v-for="(g, i) in games"
            :aria-label="g.name + '版本'"
            :class="{ on: i === slide }"
            @click="slide = i"
          ></button>
        </div>
        <div class="slides">
          <button aria-label="上一个版本" @click="slide = (slide + games.length - 1) % games.length">
            <ChevronLeft /></button
          ><button aria-label="下一个版本" @click="slide = (slide + 1) % games.length">
            <ChevronRight />
          </button>
        </div>
      </article>
      <Calendar :selected="date || localDay(new Date(time))" @change="openDay" />
    </div>
    <template v-if="page === '/games'">
      <div class="bar">
        <h1>游戏库</h1>
        <span class="muted">{{ games.length }} 款游戏</span>
      </div>
      <div class="library">
        <section
          v-for="{ studio, titles } in library"
          :key="studio"
          :style="{ '--titles': titles.length }"
        >
          <div class="titlebar">
            <h2>{{ studio }}</h2>
          </div>
          <div class="games">
            <article class="panel game" v-for="g in titles" :key="g.id">
              <img :src="cover(g.id)" alt="" />
              <div>
                <img class="icon" :src="logo(g.id)" alt="" />
                <h2>{{ g.name }}</h2>
                <p>{{ g.region }}　·　{{ count(g.id) }} 项进行中</p>
                <div class="bar">
                  <button class="link" @click="chooseGame(g.id)">查看日程 <ArrowRight /></button>
                  <button class="outline" @click="setup([g.id], true)">
                    {{ me?.prefs?.games[g.id] ? '编辑订阅' : '订阅' }}
                  </button>
                </div>
              </div>
            </article>
          </div>
        </section>
      </div>
    </template>
    <Mine v-if="page === '/subscriptions'" @open="detail" />
    <template v-if="page === '/' && !finding && !type && !filter"
      ><CodeCard v-for="d in activeDrops" :key="d.id" :drop="d" :now="time" compact @open="detail"
    /></template>
    <template v-if="page === '/calendar'">
      <div class="bar calendar-head">
        <h1>日历</h1>
        <div class="calendar-mode" role="group" aria-label="日历视图">
          <button :aria-pressed="!horizontal" @click="calendarMode(false)"><ListClock />日程</button>
          <button :aria-pressed="horizontal" @click="calendarMode(true)">
            <ChartNoAxesGantt />时间轴
          </button>
        </div>
        <button class="outline" @click="openCalendar"><CalendarPlus />订阅日历</button>
      </div>
      <div v-if="me?.id" class="personal-scope" role="group" aria-label="按订阅和完成状态筛选">
        <button
          v-for="(label, k) in { all: '全部日程', mine: '我的订阅', todo: '订阅未完成', done: '已完成' }"
          :key="k"
          :aria-pressed="scope === k"
          @click="scope = k"
        >
          {{ label }}
        </button>
      </div>
      <KeepAlive>
        <component
          :is="horizontal ? Timeline : Agenda"
          v-model:selected="date"
          :now="time"
          :ready="started"
          :expired="expired"
          @detail="detail"
          @remind="remind"
          @refresh="reload"
        />
      </KeepAlive>
    </template>
    <div
      v-if="page === '/' || (page === '/subscriptions' && me?.id && tab === 'alerts')"
      class="layout feed"
      :class="{ full: page === '/subscriptions' }"
    >
      <section>
        <div class="bar feedbar" v-if="page === '/'">
          <h2>{{ finding ? '搜索结果' : '近期活动' }}</h2>
          <button class="link code-link" @click="modal = 'codes'">兑换码<ChevronRight /></button>
          <div class="filters">
            <button v-for="(label, i) in filters" :class="{ chosen: filter === i }" @click="filter = i">
              {{ label }}
            </button>
          </div>
          <button
            class="outline filter"
            :class="{ chosen: type || game }"
            @click="filterOpen = !filterOpen"
          >
            <SlidersHorizontal />筛选
          </button>
        </div>
        <div class="bar inline-filter" v-if="page === '/' && (filterOpen || type || game)">
          <SelectMenu label="按游戏筛选" v-model="game" :options="gameChoices" />
          <SelectMenu label="按类型筛选" v-model="type" :options="kindChoices" />
          <button class="link" @click="reset">重置</button>
        </div>
        <article class="panel event" v-for="e in schedule.slice(0, visible)" :key="e.id">
          <button class="event-main" @click="detail(e.id)">
            <img
              :src="e.cover || cover(e.game)"
              loading="lazy"
              alt=""
              @error="fallback($event, e.game)"
            />
            <div>
              <span class="meta"
                ><i class="dot" :class="e.game"></i>{{ name(e.game) }}<em></em>{{ labels[e.kind] }}</span
              >
              <h3>{{ e.title }}</h3>
              <small><Clock3 />{{ period(e) }}</small>
            </div>
            <span
              class="tag"
              :class="
                e.tentative || ending(e)
                  ? 'amber'
                  : expired(e)
                    ? 'grey'
                    : relative(e) === '进行中'
                      ? 'green'
                      : ''
              "
              >{{
                completed(e) && !e.cancelled
                  ? '已完成'
                  : ending(e)
                    ? '剩 ' + Math.ceil((Date.parse(e.end) - time) / 3600000) + ' 小时'
                    : relative(e)
              }}</span
            >
          </button>
          <button
            class="ring"
            v-if="!expired(e) && !e.tentative && !completed(e)"
            :class="{ chosen: match(e) }"
            :aria-label="(match(e) ? '取消提醒 ' : '提醒我 ') + e.title"
            @click="remind(e)"
          >
            <Bell v-if="match(e)" /><BellPlus v-else />
          </button>
        </article>
        <button v-if="visible < schedule.length" class="wide outline more" @click="visible += 12">
          查看更多 · 还有 {{ schedule.length - visible }} 项
        </button>
        <div class="empty panel" v-if="!schedule.length">
          <CalendarDays />
          <p>
            {{
              !started || !items.length
                ? '正在同步官方公告，请稍后刷新'
                : page === '/subscriptions'
                  ? '当前没有待提醒的日程'
                  : '没有符合条件的日程'
            }}
          </p>
          <button class="link" @click="!items.length ? reload() : navigate('/')">
            {{ items.length ? '浏览全部日程' : '刷新日程' }}
          </button>
        </div>
      </section>
      <aside v-if="page === '/'">
        <section class="panel padded overview">
          <div class="bar">
            <h2>游戏速览</h2>
            <button class="quiet" @click="navigate('/games')">查看全部<ChevronRight /></button>
          </div>
          <button class="setting" v-for="g in games" @click="chooseGame(g.id)">
            <img class="icon" :src="logo(g.id)" alt="" /><span
              >{{ g.name
              }}<small
                >{{ latest(g.id)?.title.match(/\d+\.\d+/)?.[0] || g.region }}
                {{ latest(g.id) ? '版本' : '' }}</small
              ></span
            ><small><i class="dot" :class="g.id"></i>{{ count(g.id) }} 项进行中</small>
          </button>
        </section>
        <button class="cal-card panel" @click="openCalendar">
          <div>
            <h2>日历订阅</h2>
            <p>将游戏日程同步到常用日历</p>
            <span>获取链接 <ArrowUpRight /></span>
          </div>
          <CalendarPlus />
        </button>
      </aside>
    </div>
  </main>
  <footer class="wrap bar">
    <span>Gentian　·　游戏日程</span
    ><span>{{ Intl.DateTimeFormat().resolvedOptions().timeZone }}　 <a href="/admin">站点管理</a></span>
  </footer>

  <dialog
    ref="dialog"
    :class="{ login: modal === 'login' }"
    @cancel.prevent="closeModal"
    @click.self="closeModal"
  >
    <section class="dialog-body">
      <button class="x" :disabled="busy" aria-label="关闭" @click="closeModal"><X /></button>
      <Login v-if="modal === 'login'" />
      <Setup v-else-if="modal === 'setup'" />
      <template v-else-if="modal === 'codes'">
        <h2>前瞻兑换码</h2>
        <p class="hint">国服 · 最近 60 天的前瞻特别节目</p>
        <button v-for="d in drops" :key="d.id" class="setting wide code-list" @click="detail(d.id)">
          <img :src="logo(d.game)" alt="" class="icon" /><span
            >{{ name(d.game) }} · {{ d.version }} 版本前瞻<small
              >{{ codeState(d, time) }} · {{ d.codes.filter((c) => !c.revoked).length }} 条{{
                d.end ? ' · ' + d.end.slice(0, 10) + ' 截止' : ''
              }}</small
            ></span
          ><ChevronRight />
        </button>
        <p v-if="!drops.length">尚无可查看的前瞻场次。</p>
      </template>
      <template v-else-if="modal === 'detail' && article">
        <h2>{{ article.event.id === article.event.drop ? '兑换码详情' : '日程详情' }}</h2>
        <img
          class="detail-cover"
          :src="article.event.cover || cover(article.event.game)"
          alt=""
          @error="fallback($event, article.event.game)"
        />
        <span class="meta"
          ><i class="dot" :class="article.event.game"></i>{{ name(article.event.game) }} ·
          {{ labels[article.event.kind] }}</span
        >
        <h2 class="detail-title">{{ article.event.title }}</h2>
        <p v-if="article.event.start || article.event.end">
          <Clock3 /> {{ article.event.cancelled || article.event.tentative ? '原记录 · ' : ''
          }}{{ period(article.event) }} · {{ dateOnly(article.event) ? '公告日期' : '本地时间' }}
        </p>
        <p class="warning" v-if="article.event.cancelled">此日程已取消，已停止提醒。</p>
        <p class="warning" v-else-if="article.event.tentative">
          {{ article.event.reviewNote || '时间待确认' }}。暂不安排提醒和日历。
        </p>
        <p v-else-if="dateOnly(article.event)">
          已确认日期，官方未公布具体时刻。日历按全天显示，不发送定时提醒。
        </p>
        <p v-else-if="article.event.start.length === 10 || article.event.end.length === 10">
          仅在官方明确具体时刻的一端发送定时提醒。
        </p>
        <button
          class="completion-toggle"
          v-if="
            article.event.kind !== 'code' &&
            article.event.id !== article.event.drop &&
            me?.id &&
            (completed(article.event) ||
              (match(article.event) && !article.event.cancelled && !article.event.tentative))
          "
          :aria-pressed="completed(article.event)"
          :disabled="busy"
          @click="toggleCompleted(article.event)"
        >
          <Check />{{ completed(article.event) ? '已完成 · 撤销' : '标记完成并停止此项提醒' }}
        </button>
        <CodeCard v-if="detailDrop" :key="detailDrop.id" :drop="detailDrop" :now="time" />
        <button
          v-else-if="article.event.kind === 'live' && hasCodes(article.event.game)"
          class="outline wide"
          @click="setup([article.event.game], true)"
        >
          设置前瞻兑换码提醒
        </button>
        <p v-if="article.event.summary && article.event.kind !== 'code'">{{ article.event.summary }}</p>
        <blockquote v-if="article.event.evidence">{{ article.event.evidence }}</blockquote>
        <details v-if="article.event.checks?.length" class="evidence">
          <summary>
            {{
              article.event.checks.some((c) => c.doc !== article?.event.doc)
                ? '查看关联公告与核对依据'
                : '查看海报复核依据'
            }}
          </summary>
          <div v-for="(proof, index) in article.event.checks" :key="index">
            <small>{{ proof.method }}</small>
            <p>{{ proof.title }}</p>
            <blockquote>{{ proof.evidence }}</blockquote>
          </div>
        </details>
        <small
          >国服公告 · 北京时间　{{
            article.event.method === 'official'
              ? '官方来源'
              : article.event.imageVerified
                ? 'AI 海报复核'
                : article.event.method === 'ai'
                  ? 'AI 提取'
                  : '规则提取'
          }}
          · {{ dateLabel(article.event.updated) }}</small
        >
        <details v-if="article.text || article.images?.length">
          <summary>查看公告原文</summary>
          <p>{{ article.title }}</p>
          <p>{{ article.text }}</p>
          <a
            v-for="(pic, index) in article.images"
            :key="pic"
            :href="pic"
            target="_blank"
            rel="noopener noreferrer"
            ><img
              class="detail-cover"
              :src="pic"
              :alt="'公告图片 ' + (index + 1)"
              loading="lazy"
              decoding="async"
          /></a>
        </details>
        <div class="actions">
          <button class="outline" @click="setup([article.event.game], true)">
            {{ me?.prefs?.games[article.event.game] ? '编辑游戏订阅' : '订阅这款游戏' }}
          </button>
          <button
            v-if="
              article.event.kind !== 'code' &&
              article.event.id !== article.event.drop &&
              !article.event.tentative &&
              !expired(article.event) &&
              !completed(article.event)
            "
            class="primary"
            @click="remind(article.event)"
          >
            <Bell />{{
              dateOnly(article.event)
                ? match(article.event)
                  ? '取消订阅'
                  : '订阅日期'
                : match(article.event)
                  ? '取消提醒'
                  : '提醒我'
            }}
          </button>
        </div>
      </template>
      <template v-else-if="modal === 'calendar'">
        <h2>私人日历</h2>
        <p>仅包含已订阅且时间明确的日程。持有链接即可读取，请勿公开分享。</p>
        <CalendarOptions v-if="me?.id" />
        <template v-if="me?.calendar">
          <input
            aria-label="私人日历地址"
            readonly
            :value="me.calendar"
            @focus="($event.target as HTMLInputElement).select()"
          />
          <p>将地址粘贴到日历应用的「订阅日历」中。刷新时间由日历应用决定。</p>
          <div class="actions">
            <button class="link" @click="link('DELETE')">撤销</button>
            <button class="outline" @click="link('POST')"><RefreshCw />重置</button>
            <button class="primary" @click="copyCalendar"><Copy />复制地址</button>
          </div>
        </template>
        <button
          v-else-if="
            me?.id &&
            (Object.keys(me.prefs.games).length || Object.values(me.prefs.overrides).some(Boolean))
          "
          class="primary wide"
          @click="link('POST')"
        >
          生成订阅链接
        </button>
        <button v-else class="primary wide" @click="setup()">先选择游戏</button>
      </template>
      <div v-if="error" class="error" role="alert">{{ error }}</div>
      <div v-if="alertText && modal" class="success" role="status">{{ alertText }}</div>
    </section>
  </dialog>
  <div class="toast" role="status" v-if="alertText && !modal">{{ alertText }}</div>
</template>
