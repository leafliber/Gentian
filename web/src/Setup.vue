<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  ArrowLeft,
  ArrowRight,
  CalendarPlus,
  CalendarDays,
  Check,
  CheckCircle2,
  ChevronDown,
  Clock3,
  Gift,
  ListChecks,
  Radio,
  Sparkles,
  Swords,
  UserRound,
} from '@lucide/vue'
import { eventOverride, mergeGame, ruleTime, emptyGameRule } from './subscriptions'
import { taskCount, cycleReset, taskName } from './tasks'
import { api, type Cycle, labels, errMessage, type Rule, type Kind, dateOnly } from './api'
import {
  categories,
  codeNames,
  codeField,
  codePath,
  gameCodeRule,
  gameCodeSummary,
  hasGameCodes,
  hasCodeRule,
  hasCodes,
  emptyCodes,
} from './codes'
import {
  allowPush,
  activeChannels,
  useDraft,
  sources,
  availableGames,
  busy,
  cover,
  closePanel,
  defaultRule,
  drops,
  error,
  games,
  go,
  items,
  logo,
  me,
  name,
  prefs,
  pushToggle,
  routeSearch,
  run,
  savePrefs,
  shortName,
  toast,
} from './store'
import {
  calendarPage,
  loginPage,
  applyGameCodes,
  addGames,
  newGameIds,
  hasCalendarItems,
  validSelection,
  setEventReminder,
} from './setup'
import SelectMenu from './SelectMenu.vue'
import SubscriptionChannels from './SubscriptionChannels.vue'
import SubscriptionPreview from './SubscriptionPreview.vue'
import Login from './Login.vue'
import CodeOptions from './CodeOptions.vue'
import CalendarConnect from './CalendarConnect.vue'

const props = defineProps<{ now: number; embeddedSearch?: string }>()
const embedded = props.embeddedSearch !== undefined
const off = { value: 0, label: '不提醒' }
const hour = { value: 60, label: '1 小时' }
const starts = [off, { value: 15, label: '15 分钟' }, hour]
const ends = [off, hour, { value: 1440, label: '1 天' }]
const topics = [
  { id: 'event', icon: CalendarDays, hint: '活动开启与截止' },
  { id: 'banner', icon: Sparkles, hint: '角色与武器卡池' },
  { id: 'version', icon: Swords, hint: '版本更新与维护' },
  { id: 'live', icon: Radio, hint: '前瞻节目开播' },
] as const
const allTypes = topics.map((t) => t.id) as Kind[]

const params = new URLSearchParams(props.embeddedSearch ?? routeSearch.value)
const single = games.value.find((g) => g.id === params.get('game'))
const requested = params.get('codes')
const kind = requested === 'permanent' || requested === 'welfare' ? requested : 'live'
const codeGame =
  single && (kind !== 'live' || (requested === '1' && hasCodes(single.id))) ? single.id : ''
const reminder = items.value.find(
  (e) => e.id === params.get('remind') && e.kind !== 'code' && !e.cancelled && !e.tentative,
)
const drop = drops.value.find((d) => !d.category && d.id === params.get('drop'))
const missing =
  (params.has('codes') && !codeGame) ||
  ['drop', 'remind', 'game'].filter((k) => params.has(k)).length > 1 ||
  (params.has('drop') && !drop) ||
  (params.has('remind') && !reminder) ||
  (params.has('game') && !single)
const preselect = reminder?.game || drop?.game || single?.id
const picks = ref<string[]>(preselect ? [preselect] : [])
const edit = !!single && !!me.value?.prefs.games[single.id]
const direct = edit && !codeGame
const adding = !edit && !drop && !codeGame && !reminder
const skipped = ref<string[]>([])
const override = computed(() => drop && me.value?.prefs.dropRules?.[drop.id])
const eligible = computed(() => picks.value.filter(hasCodes))
const codeTab = ref<(typeof categories)[number]>('live')
const codeTabs = computed(() => categories.filter((k) => k !== 'live' || eligible.value.length))
const selectedCode = computed(() =>
  codeTabs.value.includes(codeTab.value) ? codeTab.value : codeTabs.value[0],
)
const rule = ref<Rule>(defaultRule())
const taskCalendar = ref(!!me.value?.prefs.routine?.calendar)
const catalog = ref<Cycle[]>([])
const expandedTasks = ref(false)
onMounted(async () => {
  if (drop || reminder || codeGame) return
  try {
    catalog.value = await api<Cycle[]>('tasks')
  } catch {
    /* Base templates remain selectable. */
  }
})
const cycles = computed(() =>
  picks.value.length === 1
    ? catalog.value
        .filter((c) => c.game === picks.value[0])
        .sort(
          (a, b) =>
            Number(a.id.startsWith('extra')) - Number(b.id.startsWith('extra')) || a.days - b.days,
        )
    : [],
)
const options = computed(() =>
  cycles.value.length
    ? cycles.value.map((c) => ({ id: c.id, title: c.title, hint: cycleReset(c) + ' · 北京时间' }))
    : ['daily', 'weekly'].map((id) => ({ id, title: taskName(id), hint: '按各游戏的周期刷新' })),
)
function toggleTask(key: string) {
  const tasks = (rule.value.tasks ??= {})
  if (key in tasks) delete tasks[key]
  else tasks[key] = ''
  expandedTasks.value = true
}
let initialRule = ''
function seedRule() {
  const id = picks.value[0]
  const base = edit && me.value?.prefs.games[id]
  rule.value = base ? JSON.parse(JSON.stringify(base)) : defaultRule()
  if (drop || codeGame)
    rule.value = {
      types: [],
      before: 0,
      last: 0,
      [codeField(kind)]: {
        ...emptyCodes(),
        ...(override.value ??
          gameCodeRule(me.value?.prefs.games[id], kind) ?? { mode: kind === 'live' ? 'first' : 'each' }),
      },
    }
  rule.value.codes ??= emptyCodes()
  if (!drop && !codeGame) {
    rule.value.permanent ??= emptyCodes()
    rule.value.welfare ??= emptyCodes()
    if (embedded && direct) {
      codeTab.value = codeTabs.value.find((k) => hasCodeRule(gameCodeRule(rule.value, k))) ?? 'live'
    }
  }
  initialRule = JSON.stringify(rule.value)
}
seedRule()
expandedTasks.value = embedded || taskCount(rule.value) > 0
const expandedCodes = ref(embedded || !!drop || hasGameCodes(rule.value))
const wantsCalendar = params.get('calendar') === '1'
const mail = ref(!!me.value?.prefs.email)
const push = ref(!!me.value?.push)
const calendar = ref(wantsCalendar || !!me.value?.calendar)
const alarms = ref(!!me.value?.prefs.calendarAlarms)
const codeAlerts = computed(
  () =>
    !reminder &&
    categories.some((k) => {
      const r = gameCodeRule(rule.value, k)
      return (k !== 'live' || eligible.value.length) && !!r && (r.mode !== 'off' || r.deadline)
    }),
)
const codeCalendar = computed(
  () => (eligible.value.length > 0 && !!rule.value.codes?.calendar) || !!rule.value.welfare?.calendar,
)
const savedCodeRule = computed(() => gameCodeRule(me.value?.prefs.games[codeGame], kind))
const canSave = computed(
  () =>
    !!reminder ||
    (drop
      ? hasCodeRule(rule.value.codes) ||
        !!override.value ||
        hasCodeRule(me.value?.prefs.games[drop.game]?.codes)
      : codeGame
        ? hasCodeRule(gameCodeRule(rule.value, kind)) || hasCodeRule(savedCodeRule.value)
        : validSelection(picks.value, rule.value)),
)
const step = ref(reminder ? 3 : preselect ? 2 : 1)
const auth = ref<'login' | 'bind'>()
const saved = ref(false)
const verifiedMessage = ref('')
const stage = ref('')
const deviceFailure = ref('')
const title = ref<HTMLElement>()
const flowMain = ref<HTMLElement>()
const loginRequired = computed(() => !me.value?.id || (mail.value && !me.value?.email))
const loading = computed(() => !!stage.value)
const steps =
  reminder || direct
    ? []
    : [
        ...(!drop && !edit && !codeGame ? [{ id: 1, label: '选择游戏' }] : []),
        { id: 2, label: drop ? '本场设置' : '订阅内容' },
        { id: 3, label: '接收方式' },
      ]
const canSync = computed(
  () =>
    !!reminder ||
    (!drop && (rule.value.types.length > 0 || (!!taskCount(rule.value) && taskCalendar.value))) ||
    codeCalendar.value,
)
const nextLabel = computed(() => {
  if (step.value === 1) return '选择订阅内容'
  if (embedded && adding) return '确认添加'
  if (embedded && direct && !stale.value) return '保存修改'
  if (direct) return stale.value ? '合并并保存' : '保存这款游戏'
  if (step.value === 2) return '设置接收方式'
  if (!me.value?.id) return '登录并继续'
  if (loginRequired.value) return '绑定邮箱'
  if (edit) return '保存修改'
  if (drop) return '保存本场设置'
  return reminder ? '保存提醒' : '保存订阅'
})
const info = computed(() => {
  if (step.value !== 1) return drop ? '仅本场生效' : ''
  return picks.value.length ? '已选 ' + picks.value.length + ' 款' : '至少选择一款游戏'
})
const showBack = computed(() => step.value > (steps[0]?.id ?? 3))
const heading = reminder
  ? '设置单项提醒'
  : drop || codeGame
    ? codeNames[kind] + '提醒'
    : edit
      ? '编辑订阅'
      : '添加订阅'
const pickLabel = computed(() => picks.value.map(shortName).join('、'))

const uid = ref(me.value?.id)
const revision = ref(me.value?.revision)
const originalPush = ref(!!me.value?.push)
const originalCalendar = ref(me.value?.calendar || '')
const base = ref<Rule>(JSON.parse(initialRule))
const delivery = () =>
  JSON.stringify([mail.value, push.value, calendar.value, alarms.value, taskCalendar.value])
const initialDelivery = ref(delivery())
const initialPicks = JSON.stringify(picks.value)
const removing = ref(false)
const removeButton = ref<HTMLButtonElement>()
const keepButton = ref<HTMLButtonElement>()
watch(
  removing,
  (show) => {
    const action = show ? keepButton.value : removeButton.value
    action?.focus({ preventScroll: true })
    action?.scrollIntoView({ block: 'nearest' })
  },
  { flush: 'post' },
)
const stale = computed(
  () =>
    !saved.value &&
    !loading.value &&
    (revision.value !== me.value?.revision ||
      uid.value !== me.value?.id ||
      (!direct &&
        (originalPush.value !== !!me.value?.push ||
          originalCalendar.value !== (me.value?.calendar || '')))),
)
const latest = computed(() => single && me.value?.prefs.games[single.id])
const merged = computed(() =>
  direct && latest.value ? mergeGame(base.value, rule.value, latest.value) : undefined,
)
const changedFields = computed(() => merged.value?.conflicts.join('、') || '')
const blocked = computed(
  () => stale.value && (!direct || !merged.value || !validSelection(picks.value, merged.value.rule)),
)
const individual = computed(() =>
  items.value.filter(
    (e) =>
      picks.value.includes(e.game) && e.kind !== 'code' && me.value && eventOverride(e, me.value.prefs),
  ),
)
const retainedShows = computed(
  () =>
    Object.keys(me.value?.prefs.dropRules ?? {}).filter(
      (id) => (drops.value.find((d) => d.id === id)?.game ?? id.split('-')[1]) === single?.id,
    ).length,
)
const dirty = () =>
  !saved.value &&
  (JSON.stringify(rule.value) !== initialRule ||
    delivery() !== initialDelivery.value ||
    JSON.stringify(picks.value) !== initialPicks)
useDraft(dirty, '订阅设置')
function finishEdit() {
  saved.value = true
  if (embedded) closePanel()
  else go('/subscriptions', true)
}
function reloadDraft() {
  if (dirty() && !confirm('放弃当前修改，载入最新订阅设置？')) return
  if (direct && !latest.value) {
    finishEdit()
    return
  }
  if (embedded && adding && me.value) {
    const fresh = newGameIds(picks.value, me.value.prefs)
    skipped.value = picks.value.filter((id) => !fresh.includes(id))
    picks.value = fresh
    if (!fresh.length) step.value = 1
  }
  revision.value = me.value?.revision
  originalPush.value = !!me.value?.push
  originalCalendar.value = me.value?.calendar || ''
  push.value = !!me.value?.push
  mail.value = !!me.value?.prefs.email
  calendar.value = wantsCalendar || !!me.value?.calendar
  alarms.value = !!me.value?.prefs.calendarAlarms
  taskCalendar.value = !!me.value?.prefs.routine?.calendar
  initialDelivery.value = delivery()
  seedRule()
  base.value = JSON.parse(initialRule)
  expandedTasks.value = embedded || taskCount(rule.value) > 0
  expandedCodes.value = embedded || !!drop || hasGameCodes(rule.value)
  removing.value = false
  error.value = ''
  focusTitle()
}
function removeGame() {
  if (!single || !direct || stale.value || !latest.value) return
  run(async () => {
    const p = prefs()
    delete p.games[single.id]
    await savePrefs(p)
    finishEdit()
    toast('已取消订阅' + single.name)
  })
}

// History stores only the step. Draft choices and credentials never enter the URL.
const flow = Date.now()
let start = step.value
function focusTitle() {
  nextTick(() => {
    if (embedded) {
      flowMain.value?.focus({ preventScroll: true })
      flowMain.value?.scrollTo({ top: 0 })
      return
    }
    title.value?.focus({ preventScroll: true })
    window.scrollTo({ top: 0 })
  })
}
function toStep(target: number) {
  if (busy.value || target === step.value) return
  auth.value = undefined
  if (embedded) {
    step.value = target
    return
  }
  if (target > step.value) {
    history.pushState({ flow, step: target }, '')
  } else if (target >= start && history.state?.flow === flow) {
    history.go(target - step.value)
    return
  } else {
    start = target
    history.replaceState({ flow, step: target }, '')
  }
  step.value = target
}
function restore(event: PopStateEvent) {
  if (event.state?.flow !== flow) return
  if (saved.value) {
    go('/subscriptions', true)
    return
  }
  auth.value = undefined
  const target = event.state.step
  if ((target > 1 && !picks.value.length) || (target > 2 && !canSave.value)) return
  step.value = target
}
onMounted(() => {
  if (embedded) return
  history.replaceState({ flow, step: start }, '')
  window.addEventListener('popstate', restore)
  focusTitle()
})
onUnmounted(() => window.removeEventListener('popstate', restore))
watch([step, auth, saved], () => {
  error.value = ''
  focusTitle()
})
watch(step, () => {
  verifiedMessage.value = ''
})
watch(picks, () => {
  // Changing the selection after going back must preserve custom timing and types.
  if (picks.value.length && JSON.stringify(rule.value) !== initialRule) {
    // Named tasks and per-game times cannot be copied to an unrelated title.
    const tasks = { ...(picks.value.length === 1 ? me.value?.prefs.games[picks.value[0]]?.tasks : {}) }
    for (const key of ['daily', 'weekly']) {
      if (rule.value.tasks?.[key] !== undefined) tasks[key] ??= ''
    }
    rule.value.tasks = tasks
    return
  }
  seedRule()
  expandedTasks.value = embedded || taskCount(rule.value) > 0
  expandedCodes.value = embedded || hasGameCodes(rule.value)
})
watch(codeCalendar, (on) => {
  if (on) calendar.value = true
})
// Login and a 409 both replace the loaded account. Reconcile the draft
// before allowing another submit, including a preselected game URL.
watch([me, () => me.value?.revision], ([account], [previous]) => {
  if (!account?.id || saved.value || (loading.value && previous === account)) return
  if (!uid.value) {
    uid.value = account.id
    revision.value = account.revision
    originalPush.value = !!account.push
    originalCalendar.value = account.calendar || ''
    // A guest draft may be resumed after signing in in another tab.
    mail.value ||= !!account.prefs.email
    push.value ||= !!account.push
    calendar.value ||= !!account.calendar
    alarms.value ||= !!account.prefs.calendarAlarms
    taskCalendar.value ||= !!account.prefs.routine?.calendar
  }
  if (!adding || embedded) return
  const fresh = newGameIds(picks.value, account.prefs)
  if (fresh.length === picks.value.length) return
  skipped.value = picks.value.filter((id) => !fresh.includes(id))
  picks.value = fresh
  start = step.value = 1
  history.replaceState({ flow, step: 1 }, '')
})
function verified() {
  if (auth.value === 'login') {
    if (step.value === 1 && JSON.stringify(rule.value) === initialRule) {
      seedRule()
      expandedTasks.value = embedded || taskCount(rule.value) > 0
    }
  }
  auth.value = undefined
  verifiedMessage.value = skipped.value.length ? '' : '验证成功，已保留当前选择。'
}
function openLogin() {
  if (!picks.value.length) go(loginPage)
  else auth.value = 'login'
}
function showMine() {
  go(drop || codeGame ? codePath(kind) : '/calendar')
}
function requestPush() {
  stage.value = '等待通知授权…'
  run(async () => {
    await allowPush()
    push.value = true
  }).finally(() => {
    stage.value = ''
  })
}
async function syncPush() {
  if (push.value === !!me.value?.push) return
  stage.value = push.value ? '正在开启推送…' : '正在关闭推送…'
  try {
    await pushToggle(push.value)
    deviceFailure.value = ''
  } catch (e) {
    deviceFailure.value = errMessage(e)
  } finally {
    stage.value = ''
  }
}
function submit(reset = false) {
  if (busy.value || (!reset && !canSave.value) || blocked.value) return
  if (
    direct &&
    changedFields.value &&
    !confirm(
      '「' +
        changedFields.value +
        '」在另一端也有修改。使用本页对这些设置的修改？其余设置将保留另一端的更新。',
    )
  )
    return
  if (!embedded && !direct && loginRequired.value && !reset) {
    auth.value = me.value?.id ? 'bind' : 'login'
    return
  }
  stage.value = '正在保存…'
  run(async () => {
    const p = prefs()
    if (direct && single) {
      if (!merged.value || !validSelection(picks.value, merged.value.rule))
        throw new Error('订阅已变化，请载入最新设置')
      p.games[single.id] = merged.value.rule
      await savePrefs(p)
      finishEdit()
      toast(single.name + '订阅已更新')
      return
    }
    if (embedded && adding) {
      // Quick edits leave account-wide delivery settings unchanged.
      addGames(p, picks.value, rule.value)
      await savePrefs(p)
      finishEdit()
      toast('已添加 ' + picks.value.length + ' 款游戏')
      return
    }
    if (reset && drop) {
      delete p.dropRules?.[drop.id]
      await savePrefs(p)
      saved.value = true
      go('/subscriptions')
      toast('已恢复游戏设置')
      return
    }
    if (drop) {
      p.dropRules ??= {}
      p.dropRules[drop.id] = { ...rule.value.codes! }
    } else if (codeGame) applyGameCodes(p, codeGame, gameCodeRule(rule.value, kind)!, kind)
    else if (reminder) setEventReminder(p, reminder, true)
    else {
      addGames(p, picks.value, rule.value)
      if (taskCount(rule.value)) p.routine = { ...p.routine, calendar: taskCalendar.value }
    }
    if (canSync.value && calendar.value) p.calendarAlarms = alarms.value
    p.email = mail.value
    await savePrefs(p, !!canSync.value && calendar.value && !me.value?.calendar)
    await syncPush()
    saved.value = true
  }).finally(() => {
    stage.value = ''
  })
}
function next() {
  if (step.value === 1 || (!embedded && !direct && step.value < 3)) toStep(step.value + 1)
  else submit()
}
</script>
<template>
  <section v-if="missing || !games.length" class="panel empty">
    <h1>暂时找不到要订阅的内容</h1>
    <p>这个日程可能已取消，或游戏列表尚未更新。</p>
    <button class="outline" @click="go('/games')">查看游戏库</button>
  </section>
  <section v-else-if="saved && !embedded" class="finish panel">
    <div class="finish-head">
      <CheckCircle2 />
      <div>
        <h1 ref="title" tabindex="-1">
          {{ reminder ? '提醒已保存' : edit ? '订阅已更新' : '订阅已保存' }}
        </h1>
        <p>
          {{
            reminder?.title || (drop ? name(drop.game) + ' · ' + drop.version + ' 版本前瞻' : pickLabel)
          }}
        </p>
      </div>
    </div>
    <p v-if="!deviceFailure && me?.notificationsPaused">
      账号的主动通知已暂停。仍可在站内或私人日历查看日程。
    </p>
    <p v-else-if="!deviceFailure && activeChannels">
      已开启{{ activeChannels }}。可点头像，在「接收设置」中更改接收方式。
    </p>
    <p v-else-if="!deviceFailure">
      你可以在「日历」里查看订阅。需要主动提醒时，可点头像，在「接收设置」中开启通知。
    </p>
    <div v-if="deviceFailure" class="error" role="alert">
      浏览器通知{{ push ? '开启' : '关闭' }}失败。{{ deviceFailure }}
      <button class="link" :disabled="busy" @click="run(syncPush)">
        <span v-if="busy" class="spinner" />{{ stage || '重新尝试' }}
      </button>
    </div>
    <div v-if="me?.calendar && canSync" class="finish-calendar">
      <CalendarConnect />
      <button class="link adjust" @click="go(calendarPage)">日历显示与提醒设置<ArrowRight /></button>
    </div>
    <button v-else-if="me && hasCalendarItems(me.prefs)" class="outline" @click="go(calendarPage)">
      <CalendarPlus />订阅到日历
    </button>
    <p v-if="taskCount(rule)">
      <button class="link" @click="go('/subscriptions/tasks')">
        设置周期提醒与查看进度 <ArrowRight />
      </button>
    </p>
    <div class="bar finish-actions">
      <button class="quiet" @click="go('/subscriptions')">管理订阅</button>
      <button :class="me?.calendar && canSync ? 'outline' : 'primary'" @click="showMine">
        {{ drop || codeGame ? '返回兑换码' : '查看我的日程' }}<ArrowRight />
      </button>
    </div>
  </section>
  <section v-else-if="adding && !loading && !availableGames.length" class="panel empty">
    <h1>已订阅全部 {{ games.length }} 款游戏</h1>
    <p>可以在「我的订阅」中调整每款游戏的内容和提醒时间。</p>
    <button class="primary" @click="go('/subscriptions')">管理已有订阅</button>
  </section>
  <div v-else class="wizard" :class="{ embedded }">
    <header v-if="!embedded" class="wizard-header">
      <div class="bar">
        <h1 tabindex="-1" ref="title">
          {{ heading
          }}<span class="sr-only">{{
            auth ? '账号验证' : steps.find((item) => item.id === step)?.label
          }}</span>
        </h1>
        <button v-if="!me?.id && !auth" class="link" :disabled="busy" @click="openLogin">
          <UserRound />{{ picks.length ? '登录' : '登录查看已有订阅' }}
        </button>
        <button v-else-if="me?.id" class="quiet" @click="go('/subscriptions')" :disabled="busy">
          返回我的订阅
        </button>
      </div>
      <ol v-if="steps.length" class="progress-steps" aria-label="订阅步骤">
        <li
          v-for="s in steps"
          :key="s.id"
          :class="{ current: s.id === step, complete: s.id < step }"
          :aria-current="s.id === step ? 'step' : undefined"
        >
          <button @click="toStep(s.id)" :disabled="s.id >= step || busy">
            <span
              ><Check v-if="s.id < step" /><template v-else>{{
                s.id - (steps[0].id - 1)
              }}</template></span
            >
            {{ s.label }}
          </button>
        </li>
      </ol>
    </header>

    <div class="wizard-grid">
      <div
        ref="flowMain"
        class="flow-main"
        :class="{ 'rule-grid': embedded && step === 2 }"
        :tabindex="embedded ? -1 : undefined"
        :key="auth || step"
      >
        <section v-if="auth" class="panel flow-login">
          <Login
            :mode="auth"
            :title="auth === 'bind' ? '绑定接收邮件的邮箱' : '登录以保存订阅'"
            hint="当前选择会保留。验证后回到这里，确认后才会保存。"
            @verified="verified"
          />
          <div class="error" role="alert" v-if="error">{{ error }}</div>
          <button class="quiet" :disabled="busy" @click="auth = undefined">
            <ArrowLeft />返回订阅设置
          </button>
        </section>
        <template v-else-if="step === 1">
          <div class="flow-intro" v-if="!embedded">
            <h2>想关注哪些游戏？</h2>
            <p>
              {{
                wantsCalendar
                  ? '选中的游戏会合并到一个私人日历。'
                  : availableGames.length < games.length
                    ? '还可添加 ' + availableGames.length + ' 款游戏。已有订阅可在「我的订阅」中编辑。'
                    : '可以多选，也可以在订阅后单独调整每款游戏。'
              }}{{ !me?.id ? '保存时再登录。' : '' }}
            </p>
          </div>
          <p v-if="skipped.length" role="status" class="notice">
            {{ skipped.map(name).join('、') }} 已订阅，已从本次选择中移除。原有设置保持不变。
          </p>
          <div v-if="embedded" class="bar selection">
            <h3>选择游戏</h3>
            <small v-if="availableGames.length" role="status">{{
              picks.length ? info : '可多选，共用同一套规则'
            }}</small>
          </div>
          <p v-if="embedded && !availableGames.length" class="notice">
            已订阅全部游戏，可以在「我的游戏」中编辑。
          </p>
          <div class="tiles">
            <button
              v-for="g in availableGames"
              :key="g.id"
              class="tile"
              :aria-pressed="picks.includes(g.id)"
              @click="
                picks = picks.includes(g.id) ? picks.filter((id) => id !== g.id) : [...picks, g.id]
              "
            >
              <img class="art" :src="cover(g.id)" alt="" />
              <span class="tick"><Check /></span>
              <span class="tile-body">
                <img :src="logo(g.id)" class="icon" alt="" />
                <span
                  ><b>{{ g.name }}</b
                  ><small>{{ g.studio }} · {{ g.region }}</small></span
                >
              </span>
            </button>
          </div>
        </template>
        <template v-if="!auth && step === 2 && (!embedded || picks.length)">
          <div class="flow-intro" v-if="!embedded">
            <h2>
              {{
                drop
                  ? name(drop.game) + ' · ' + drop.version + ' 版本前瞻'
                  : codeGame
                    ? name(codeGame)
                    : direct
                      ? pickLabel
                      : '想关注哪些内容？'
              }}
            </h2>
            <p>
              {{
                drop
                  ? '只调整这场直播的兑换码提醒，其他场次沿用游戏订阅。'
                  : codeGame
                    ? '仅调整' + codeNames[kind] + '提醒，其他订阅设置保持不变。'
                    : direct
                      ? '只修改这款游戏，其他游戏和接收设置保持不变。'
                      : pickLabel + (picks.length > 1 ? ' 将使用相同规则。' : '')
              }}
            </p>
          </div>
          <div v-else class="current-game">
            <img v-if="picks.length === 1" :src="logo(picks[0])" alt="" />
            <div>
              <h3>{{ picks.length === 1 ? name(picks[0]) : pickLabel }}</h3>
              <small v-if="direct && single">{{ single.studio }} · {{ single.region }}</small>
              <small v-else-if="picks.length > 1">这 {{ picks.length }} 款游戏将使用相同规则</small>
            </div>
            <button v-if="adding" class="link" @click="toStep(1)">重选游戏</button>
          </div>
          <div class="rule-column">
            <section v-if="!drop && !codeGame" class="panel preferences">
              <div class="bar">
                <h3>日程类型</h3>
                <button
                  class="link"
                  @click="rule.types = rule.types.length === allTypes.length ? [] : [...allTypes]"
                >
                  {{ rule.types.length === allTypes.length ? '清空选择' : '全选' }}
                </button>
              </div>
              <div class="topics">
                <button
                  v-for="t in topics"
                  :key="t.id"
                  class="topic"
                  :title="embedded ? t.hint : undefined"
                  :aria-pressed="rule.types.includes(t.id)"
                  @click="
                    rule.types = rule.types.includes(t.id)
                      ? rule.types.filter((k) => k !== t.id)
                      : [...rule.types, t.id]
                  "
                >
                  <component :is="t.icon" />
                  <span
                    >{{ labels[t.id] }}<small>{{ t.hint }}</small></span
                  >
                  <span class="tick"><Check /></span>
                </button>
              </div>
              <template v-if="rule.types.length || (direct && individual.length)">
                <div class="bar timing">
                  <h3><Clock3 />提前多久提醒？</h3>
                  <button
                    class="link"
                    v-if="rule.before || rule.last"
                    @click="rule.before = rule.last = 0"
                  >
                    关闭定时提醒
                  </button>
                </div>
                <div class="fields two">
                  <div class="reminder-field">
                    开始前<SelectMenu label="开始前" v-model="rule.before" :options="starts" />
                  </div>
                  <div class="reminder-field">
                    结束前<SelectMenu label="结束前" v-model="rule.last" :options="ends" />
                  </div>
                </div>
                <p class="hint">仅在官方明确时间后提醒。只有日期的日程会在日历中显示为全天。</p>
                <small v-if="individual.length"
                  >也适用于单独关注的日程。已关闭的单项提醒不会重新开启。</small
                >
                <small v-if="!rule.before && !rule.last"
                  >保留日程，变更通知、周期任务和兑换码仍按各自设置生效。</small
                >
              </template>
            </section>
            <section v-if="!drop && !codeGame" class="panel code-panel">
              <button
                class="code-toggle"
                :aria-expanded="expandedTasks"
                @click="expandedTasks = !expandedTasks"
              >
                <ListChecks /><span
                  >周期任务<small>{{
                    taskCount(rule)
                      ? '已选择 ' + taskCount(rule) + ' 项'
                      : '可只选日常和周常，按期记录完成进度'
                  }}</small></span
                ><ChevronDown />
              </button>
              <template v-if="expandedTasks">
                <label class="setting" v-for="c of options" :key="c.id"
                  ><span
                    >{{ c.title }}<small>{{ c.hint }}</small></span
                  ><input
                    type="checkbox"
                    class="switch"
                    :checked="rule.tasks?.[c.id] !== undefined"
                    @change="toggleTask(c.id)"
                /></label>
                <label v-if="taskCount(rule) && !direct && !embedded" class="setting"
                  ><span
                    >周期任务同步到私人日历<small
                      >对所有已选周期任务生效。保存后可设置提醒时间。</small
                    ></span
                  ><input
                    type="checkbox"
                    class="switch"
                    v-model="taskCalendar"
                    @change="taskCalendar && (calendar = true)"
                /></label>
                <small v-if="picks.length > 1"
                  >每款游戏的专属任务和提醒时间可在「我的订阅」中单独调整。</small
                >
              </template>
            </section>
          </div>
          <div class="rule-column">
            <section v-if="picks.length && rule.codes" class="panel code-panel">
              <button
                v-if="!drop && !codeGame"
                class="code-toggle"
                :aria-expanded="expandedCodes || (!rule.types.length && !taskCount(rule))"
                @click="expandedCodes = !expandedCodes"
                :disabled="!rule.types.length && !taskCount(rule)"
              >
                <Gift /><span
                  >兑换码<small>{{
                    gameCodeSummary(rule, !!eligible.length) || '可单独订阅新码和截止提醒'
                  }}</small></span
                >
                <ChevronDown v-if="rule.types.length || taskCount(rule)" />
              </button>
              <template v-if="expandedCodes || (!rule.types.length && !taskCount(rule)) || drop">
                <div v-if="embedded" class="code-tabs" role="group" aria-label="兑换码分类">
                  <button
                    v-for="k in codeTabs"
                    :key="k"
                    :aria-pressed="selectedCode === k"
                    @click="codeTab = k"
                  >
                    {{ codeNames[k] }}
                  </button>
                </div>
                <CodeOptions
                  v-if="eligible.length && kind === 'live' && (!embedded || selectedCode === 'live')"
                  v-model="rule.codes"
                  :compact="embedded"
                />
                <CodeOptions
                  v-if="rule.permanent && (!embedded || selectedCode === 'permanent')"
                  v-model="rule.permanent"
                  category="permanent"
                  :compact="embedded"
                />
                <CodeOptions
                  v-if="rule.welfare && (!embedded || selectedCode === 'welfare')"
                  v-model="rule.welfare"
                  category="welfare"
                  :compact="embedded"
                />
                <small v-if="!drop && !codeGame">
                  <template v-if="eligible.length && eligible.length !== picks.length"
                    >前瞻码适用于{{ eligible.map(name).join('、') }}。</template
                  >
                  只想订阅兑换码时，可以清空日程类型。
                </small>
                <button v-else-if="override" class="link" @click="submit(true)" :disabled="busy">
                  恢复游戏设置
                </button>
              </template>
            </section>
            <small v-if="embedded" class="delivery-note">
              {{
                me?.notificationsPaused
                  ? '管理员已暂停主动通知，仍可使用私人日历。'
                  : activeChannels
                    ? '沿用' + activeChannels + '，接收方式保持不变。'
                    : '未开启主动通知。保存后可在「接收设置」中开启。'
              }}
              <template v-if="!me?.calendar && codeCalendar">保存后可在「私人日历」生成地址。</template>
            </small>
          </div>
          <section v-if="direct && single && latest" class="manage-game">
            <div class="bar">
              <button
                ref="removeButton"
                class="quiet"
                v-if="!removing"
                :disabled="busy || stale"
                @click="removing = true"
              >
                取消游戏订阅
              </button>
            </div>
            <div class="panel padded" v-if="removing">
              <h3>取消订阅{{ single.name }}？</h3>
              <p>
                将移除 {{ latest.types.length }} 类日程、{{ taskCount(latest) }} 项周期任务{{
                  hasGameCodes(latest) ? '和游戏级兑换码设置' : ''
                }}。
              </p>
              <p>
                保留
                {{ sources.events ? '单独关注的日程' : individual.length + ' 条单独关注的日程' }}、{{
                  retainedShows
                }}
                条单场设置，以及完成和静音记录。
              </p>
              <p
                v-if="individual.length && ruleTime(latest) !== ruleTime(emptyGameRule())"
                class="warning"
              >
                单独关注的日程将使用默认时间 · {{ ruleTime(emptyGameRule()) }}
              </p>
              <div class="bar">
                <button ref="keepButton" class="outline" :disabled="busy" @click="removing = false">
                  保留订阅
                </button>
                <button class="outline danger" :disabled="busy || stale" @click="removeGame">
                  确认取消订阅
                </button>
              </div>
            </div>
          </section>
          <p class="hint" v-if="!canSave">
            {{
              eligible.length && eligible.length !== picks.length
                ? '部分游戏尚不支持前瞻码，请为全部游戏选择至少一项订阅内容。'
                : '请至少选择一种订阅内容。'
            }}
          </p>
        </template>
        <template v-else-if="!auth && step === 3">
          <div class="flow-intro">
            <h2>希望怎样接收日程？</h2>
            <p v-if="reminder">{{ name(reminder.game) }} · {{ reminder.title }}</p>
            <p>默认在站内查看。可多选，接收方式对账号下所有订阅生效。</p>
          </div>
          <SubscriptionChannels
            v-model:calendar="calendar"
            v-model:alarms="alarms"
            v-model:push="push"
            v-model:mail="mail"
            :can-sync="canSync"
            :day-only="!!reminder && dateOnly(reminder)"
            :code-alerts="codeAlerts"
            @request-push="requestPush"
          />
          <p
            v-if="!reminder && me?.prefs.calendarMode === 'start' && codeCalendar && calendar"
            class="notice"
          >
            日历当前仅显示开始日期。如需同步兑换截止，请在保存后更改日历显示方式。
          </p>
          <p v-if="!me?.id" class="hint">登录后将保留这些选择，确认后才会保存。</p>
        </template>
      </div>
      <aside class="flow-rail">
        <SubscriptionPreview
          v-if="!embedded"
          :picks="picks"
          :step="step"
          :rule="rule"
          :now="now"
          :reminder="reminder"
          :drop="drop"
          :code-game="codeGame"
          :category="kind"
        />
        <div v-if="!auth" class="flow-bottom">
          <div v-if="stale" class="error" role="alert">
            {{
              blocked
                ? '订阅已变化，请载入最新设置后核对。'
                : changedFields
                  ? changedFields + '也在另一端被修改，请确认保留哪一版。'
                  : '另一端更新了订阅，将只合并你修改的内容。'
            }}
            <button class="link" :disabled="busy" @click="reloadDraft">载入最新设置</button>
          </div>
          <div v-else-if="error" class="error" role="alert">{{ error }}</div>
          <p v-else-if="verifiedMessage" class="success" role="status">{{ verifiedMessage }}</p>
          <div class="flow-actions">
            <button v-if="embedded" class="outline" :disabled="busy" @click="closePanel">取消</button>
            <button v-else-if="showBack" class="outline" :disabled="busy" @click="toStep(step - 1)">
              <ArrowLeft />上一步
            </button>
            <span v-else-if="info" role="status" class="muted">{{ info }}</span>
            <button
              class="primary"
              @click="next"
              :aria-busy="loading"
              :disabled="busy || removing || blocked || !picks.length || (step > 1 && !canSave)"
            >
              <template v-if="loading"
                ><span class="spinner" /><span role="status">{{ stage }}</span></template
              >
              <template v-else
                >{{ nextLabel
                }}<ArrowRight
                  v-if="step === 1 || (!embedded && !direct && (step < 3 || loginRequired))" /><Check
                  v-else
              /></template>
            </button>
          </div>
        </div>
      </aside>
    </div>
  </div>
</template>
<style scoped src="./setup.css"></style>
