<script setup lang="ts">
import SelectMenu from './SelectMenu.vue'
import { computed, onMounted, onUnmounted, ref, watch, nextTick } from 'vue'
import {
  ArrowRight,
  Bell,
  BellPlus,
  CalendarDays,
  Check,
  Clock3,
  Plus,
  Search,
  UserRound,
  X,
  SlidersHorizontal,
} from '@lucide/vue'
import {
  api,
  labels,
  eventTitle,
  period,
  dateOnly,
  type Game,
  type CodeDrop,
  type Item,
  type Article,
  type User,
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
  availableGames,
  go,
  tab,
  modal,
  busy,
  run,
  match,
  completed,
  toggleCompleted,
  reminders,
  personalDrops,
  marks,
  undoAction,
  undoToast,
  prefs,
  savePrefs,
  routeSearch,
  closeModal,
  name,
  logo,
  cover,
  fallback,
  error,
  alertText,
  toast,
  page,
} from './store'
import { newSubscription, loginPage, calendarPage, gameSetup, setEventReminder } from './setup'
import CodeCard from './CodeCard.vue'
import { hasCodes } from './codes'
import Mine from './Mine.vue'
import CalendarPage from './CalendarPage.vue'
import HomePage from './HomePage.vue'
import CodesPage from './CodesPage.vue'
import { pendingCodes, actionable, phase, closing } from './personal'
import AccountAccess from './AccountAccess.vue'
import Setup from './Setup.vue'
import AssistantPage from './AssistantPage.vue'
import AssistantReview from './AssistantReview.vue'
import Login from './Login.vue'
import SubscriptionCalendar from './SubscriptionCalendar.vue'

const subscriptions = computed(() => page.value.startsWith('/subscriptions'))
const access = computed(() => page.value === loginPage || (page.value === calendarPage && !me.value?.id))
const managing = computed(() => page.value === '/subscriptions' && !!me.value?.id)
const isSetup = computed(() => page.value === newSubscription)
watch([me, page], () => {
  if (page.value === '/subscriptions' && me.value && !me.value.id) go(newSubscription, true)
})

const routes = {
  '/': '总览',
  '/calendar': '日历',
  '/codes': '兑换码',
  '/games': '游戏库',
  '/subscriptions': '我的订阅',
}
const filters = ['全部', '进行中', '即将开始', '即将结束']
const game = ref(''),
  type = ref(''),
  filter = ref(0),
  query = ref(''),
  visible = ref(8)
const time = ref(Date.now())
const codeIssue = ref(false)
const pending = computed(() =>
  me.value ? pendingCodes(personalDrops.value, marks.value, time.value) : [],
)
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
const relative = (e: Item) => phase(e, items.value, time.value)
const expired = (e: Item) => ['已结束', '已更新', '已开始', '已取消'].includes(relative(e))
const ending = (e: Item) => closing(e, items.value, time.value)
const count = (id: string) => items.value.filter((e) => e.game === id && relative(e) === '进行中').length
const detailDrop = computed(
  () => drops.value.find((d) => d.id === article.value?.event.drop) ?? article.value?.drop,
)
const alerts = computed(() =>
  items.value.filter((e) => match(e) && !e.tentative && !expired(e) && !completed(e)),
)
const schedule = computed(() => {
  const list =
    page.value === '/subscriptions'
      ? [...alerts.value]
      : items.value.filter((e) => {
          if ((game.value && e.game !== game.value) || (type.value && e.kind !== type.value))
            return false
          if (
            query.value &&
            !(name(e.game) + e.title + (e.sourceTitle || '') + e.summary + labels[e.kind])
              .toLowerCase()
              .includes(query.value.toLowerCase())
          )
            return false
          return (
            !filter.value || relative(e) === filters[filter.value] || (filter.value === 3 && ending(e))
          )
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
  go(path)
}
function chooseGame(id: string) {
  navigate(
    '/calendar?game=' +
      encodeURIComponent(id) +
      (me.value?.id && !me.value.prefs.games[id] ? '&scope=all' : ''),
  )
}
async function reload() {
  try {
    const [g, e, d] = await Promise.all([
      api<Game[]>('games'),
      api<Item[]>('events'),
      api<CodeDrop[]>('code-drops').catch(() => null),
    ])
    codeIssue.value = d === null
    if (d) drops.value = d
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
function retryLoading() {
  run(async () => {
    await Promise.all([loadMe(), reload()])
  })
}
function detail(id: string) {
  run(async () => {
    article.value = await api<Article>('events/' + id)
    modal.value = 'detail'
  })
}
function addSubscription() {
  go(me.value?.id ? newSubscription : loginPage + '?next=new')
}
function remind(e: Item) {
  if (e.kind === 'code') {
    detail(e.id)
    return
  }
  if (!me.value?.id) {
    go(newSubscription + '?remind=' + encodeURIComponent(e.id))
    return
  }
  if (busy.value) return
  const uid = me.value.id
  reminders.value = e.id
  run(async () => {
    const p = prefs()
    const enabled = !match(e)
    setEventReminder(p, e, enabled)
    await savePrefs(p)
    if (me.value?.id !== uid) return
    modal.value = ''
    toast(
      !enabled
        ? '已取消此项提醒'
        : dateOnly(e)
          ? '已加入日历订阅，暂无可提醒的具体时刻'
          : me.value?.push || me.value?.prefs.email
            ? '已添加提醒'
            : '已添加到我的提醒，可在订阅管理开启通知',
      !enabled
        ? () => {
            if (me.value?.id === uid && !match(e)) remind(e)
          }
        : undefined,
    )
  }).finally(() => (reminders.value = ''))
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
  routeSearch.value = location.search
  error.value = ''
  tab.value = 'manage'
  finding.value = false
  modal.value = ''
  reset()
}
// Reflect changes made by other clients (including MCP) when this tab resumes.
// Never replace a local edit or apply an out-of-order response.
let accountChecked = 0,
  accountRead = 0
watch(me, () => {
  accountChecked = Date.now()
})
function refreshAccount(event?: Event) {
  const current = me.value
  if (document.hidden || !current || (!event && Date.now() - accountChecked < 30000)) return
  accountChecked = Date.now()
  const read = ++accountRead
  const previous = current.revision
  const localMarks = JSON.stringify(current.codeMarks)
  if (event && page.value === '/') time.value = Date.now()
  void api<User>('me')
    .then((fresh) => {
      if (me.value !== current || read !== accountRead) return
      current.smtp = fresh.smtp
      if (!current.id || fresh.id !== current.id || busy.value || current.revision !== previous) return
      if (JSON.stringify(current.codeMarks) === localMarks) current.codeMarks = fresh.codeMarks
      if (
        fresh.revision > previous &&
        fresh.prefs &&
        ['/', '/calendar', '/codes', '/games', '/subscriptions', '/subscriptions/ai'].includes(
          page.value,
        )
      ) {
        fresh.prefs.games ??= {}
        fresh.prefs.overrides ??= {}
        current.prefs = fresh.prefs
        current.revision = fresh.revision
      }
    })
    .catch(() => {}) // Keep the last known status on a transient outage.
}
watch(tab, () => refreshAccount())
watch(page, () => {
  if (page.value !== '/') finding.value = false
  if (subscriptions.value) {
    refreshAccount()
  }
})
watch(modal, async (v) => {
  await nextTick()
  if (v && !dialog.value?.open) dialog.value?.showModal()
  if (!v) dialog.value?.close()
  if (dialog.value) dialog.value.scrollTop = 0
})
watch([filter, type, game, query], () => (visible.value = 8))
let timer: number
// Deadline cards manage their own clock. Only the redemption view needs
// a page-wide second hand. Keep fetches on the minute interval.
watch(
  () => page.value === '/codes',
  (show, _, cleanup) => {
    if (!show) return
    time.value = Date.now()
    const tick = window.setInterval(() => (time.value = Date.now()), 1000)
    cleanup(() => window.clearInterval(tick))
  },
  { immediate: true },
)
onMounted(async () => {
  document.addEventListener('keydown', shortcut)
  document.addEventListener('visibilitychange', refreshAccount)
  window.addEventListener('popstate', back)
  await Promise.all([reload(), loadMe().catch((e) => (error.value = errMessage(e)))])
  const id = new URLSearchParams(location.search).get('event')
  if (page.value === '/' && id && /^[a-zA-Z0-9-]+$/.test(id)) detail(id)
  timer = window.setInterval(() => {
    time.value = Date.now()
    if (me.value?.id) refreshAccount()
    void reload()
  }, 60000)
})
onUnmounted(() => {
  clearInterval(timer)
  document.removeEventListener('keydown', shortcut)
  document.removeEventListener('visibilitychange', refreshAccount)
  window.removeEventListener('popstate', back)
})
function accountTab(next: string) {
  navigate('/subscriptions')
  tab.value = next
}
function closeSearch() {
  finding.value = false
  reset()
}
</script>

<template>
  <div v-if="busy" class="task-progress" aria-hidden="true"></div>
  <header class="top">
    <div class="wrap head">
      <a class="logo" href="/" @click.prevent="navigate('/')"><img src="/mark.svg" alt="" />Gentian</a>
      <nav>
        <a
          v-for="(v, k) in routes"
          :href="k"
          :class="{ active: page === k || (k === '/subscriptions' && subscriptions) }"
          @click.prevent="navigate(k)"
          >{{ v
          }}<b
            v-if="k === '/codes' && pending.length"
            class="nav-count"
            :aria-label="pending.length + ' 个待兑换'"
            >{{ pending.length }}</b
          ></a
        >
      </nav>
      <div class="spacer"></div>
      <button class="search" aria-label="搜索游戏或活动" @click="focusSearch">
        <Search /><span>搜索游戏、活动</span><kbd>⌘ K</kbd>
      </button>
      <button v-if="me?.id" class="quiet bell" aria-label="我的提醒" @click="accountTab('alerts')">
        <Bell />
      </button>
      <button
        v-if="!isSetup && !access && (!me?.id || availableGames.length)"
        class="primary create"
        :disabled="busy"
        aria-label="添加订阅"
        @click="addSubscription"
      >
        <Plus /><span>添加订阅</span>
      </button>
      <button v-if="me?.id" class="avatar" aria-label="登录方式" @click="accountTab('keys')">
        <UserRound />
      </button>
      <button
        v-else-if="!isSetup && !access"
        class="quiet signin"
        :disabled="busy"
        @click="go(loginPage)"
      >
        <UserRound />登录
      </button>
    </div>
  </header>
  <main class="wrap">
    <div v-if="error && !modal && (!isSetup || !me || !started)" class="error bar" role="alert">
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
    <template v-if="['/', '/calendar', '/codes'].includes(page) && !finding">
      <div v-if="!started || !me || (!games.length && error)" class="panel empty" role="status">
        <button v-if="error" class="outline" @click="retryLoading">重新加载</button>
        <span v-else class="inline"><span class="spinner" /> 正在加载日程…</span>
      </div>
      <HomePage
        v-else-if="page === '/'"
        :key="me.id"
        :now="time"
        :pending="pending"
        @detail="detail"
        @choose="chooseGame"
        @remind="remind"
      />
      <CodesPage
        v-else-if="page === '/codes'"
        :key="me.id"
        :now="time"
        :issue="codeIssue"
        @retry="run(reload)"
        @detail="detail"
      />
      <CalendarPage
        v-else
        :key="me.id"
        :now="time"
        :expired="expired"
        @detail="detail"
        @remind="remind"
        @refresh="reload"
      />
    </template>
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
                  <button class="outline" @click="go(gameSetup(g.id))">
                    {{ me?.prefs?.games[g.id] ? '编辑订阅' : '订阅' }}
                  </button>
                </div>
              </div>
            </article>
          </div>
        </section>
      </div>
    </template>
    <template v-if="subscriptions || page === '/oauth/authorize' || page === '/skills/gentian'">
      <div v-if="!me || (!started && page !== loginPage)" class="panel empty" role="status">
        <button v-if="error" class="outline" @click="retryLoading">重新加载</button>
        <span v-else class="inline"><span class="spinner" /> 正在加载订阅…</span>
      </div>
      <AssistantPage v-else-if="page === '/skills/gentian'" public-page />
      <section
        class="panel padded gate"
        v-else-if="
          !me.id &&
          [
            '/oauth/authorize',
            '/subscriptions/confirm',
            '/subscriptions/tasks',
            '/subscriptions/ai',
          ].includes(page)
        "
      >
        <Login
          mode="login"
          title="登录后继续"
          hint="请使用你的 Gentian 订阅账号，登录后会返回当前步骤。"
          @verified="() => {}"
        />
      </section>
      <AssistantReview
        v-else-if="page === '/oauth/authorize' || page === '/subscriptions/confirm'"
        :key="page + routeSearch"
      />
      <Setup v-else-if="isSetup" :key="page + routeSearch" :now="time" />
      <AccountAccess v-else-if="access" :key="page + routeSearch" />
      <SubscriptionCalendar v-else-if="page === calendarPage" />
      <Mine v-else :alert-count="alerts.length" />
    </template>
    <div v-if="(page === '/' && finding) || (managing && tab === 'alerts')" class="layout feed full">
      <section>
        <div class="bar feedbar" v-if="page === '/'">
          <h2>搜索结果</h2>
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
              <h3>{{ e.kind === 'version' ? eventTitle(e) : e.title }}</h3>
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
            :disabled="busy"
            :aria-busy="reminders === e.id"
            :class="{ chosen: match(e) }"
            :aria-label="(match(e) ? '取消提醒 ' : '提醒我 ') + e.title"
            @click="remind(e)"
          >
            <span v-if="reminders === e.id" class="spinner" /><Bell v-else-if="match(e)" /><BellPlus
              v-else
            />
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
          <button class="link" @click="!items.length ? reload() : navigate('/calendar?scope=all')">
            {{ items.length ? '浏览全部日程' : '刷新日程' }}
          </button>
        </div>
      </section>
    </div>
  </main>
  <footer class="wrap bar">
    <span>Gentian　·　游戏日程</span
    ><span>{{ Intl.DateTimeFormat().resolvedOptions().timeZone }}　 <a href="/admin">站点管理</a></span>
  </footer>

  <dialog ref="dialog" @cancel.prevent="closeModal" @click.self="closeModal">
    <section class="dialog-body">
      <button class="x" :disabled="busy" aria-label="关闭" @click="closeModal"><X /></button>
      <template v-if="modal === 'detail' && article">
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
        <h2 class="detail-title">
          {{ article.event.kind === 'version' ? eventTitle(article.event) : article.event.title }}
        </h2>
        <p v-if="article.event.start || article.event.end">
          <Clock3 /> {{ article.event.cancelled || article.event.tentative ? '原记录 · ' : ''
          }}{{ period(article.event) }} · {{ dateOnly(article.event) ? '公告日期' : '本地时间' }}
        </p>
        <p class="warning" v-if="article.event.cancelled">此日程已取消，已停止提醒。</p>
        <p class="warning" v-else-if="article.event.tentative">
          {{ article.event.reviewNote || '时间待确认' }}。暂不安排提醒和日历。
        </p>
        <p v-else-if="dateOnly(article.event) && (article.event.start || article.event.end)">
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
              (match(article.event) && actionable(article.event, items, time)))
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
          @click="go(gameSetup(article.event.game))"
        >
          设置前瞻兑换码提醒
        </button>
        <p v-if="article.event.summary && article.event.kind !== 'code'">{{ article.event.summary }}</p>
        <blockquote v-if="article.event.brief">{{ article.event.brief }}</blockquote>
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
          <button class="outline" @click="go(gameSetup(article.event.game))">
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
            :disabled="busy"
            @click="remind(article.event)"
          >
            <span v-if="reminders" class="spinner" /><Bell v-else />{{
              reminders
                ? '正在保存…'
                : dateOnly(article.event)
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
      <div v-if="error" class="error" role="alert">{{ error }}</div>
      <div v-if="alertText && modal" class="success" role="status">
        {{ alertText }}<button v-if="undoAction" :disabled="busy" @click="undoToast">撤销</button>
      </div>
    </section>
  </dialog>
  <div class="toast" role="status" v-if="alertText && !modal">
    {{ alertText }}<button v-if="undoAction" :disabled="busy" @click="undoToast">撤销</button>
  </div>
</template>

<style scoped>
.gate {
  max-width: 480px;
  margin: 7vh auto;
}
</style>
