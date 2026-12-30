<script setup lang="ts">
import { computed, provide } from 'vue'
import {
  ArrowRight,
  BellOff,
  BellRing,
  CalendarDays,
  Clock3,
  ChevronRight,
  Pencil,
  Gamepad2,
  ListChecks,
  Plus,
  Settings2,
} from '@lucide/vue'
import { eventTitle, labels, period, type Item } from './api'
import {
  activeChannels,
  availableGames,
  busy,
  completed,
  cover,
  openPanel,
  match,
  drops,
  go,
  items,
  logo,
  marks,
  me,
  name,
  prefs,
  pushAllowed,
  run,
  savePrefs,
  sources,
  setting,
  tab,
  toast,
} from './store'
import { dropSetup, gameSetup, newSubscription } from './setup'
import { settingsPath } from './panels'
import { codeSummary, gameCodeSummary } from './codes'
import { taskCount, taskName } from './tasks'
import { eventOverride, localReminder, reminderPlan, ruleTime } from './subscriptions'
import { taskFeed, useTaskFeed } from './taskFeed'
import AssistantPage from './AssistantPage.vue'
import TaskPage from './TaskPage.vue'
import AccountSettings from './AccountSettings.vue'
import SubscriptionCalendar from './SubscriptionCalendar.vue'
import SettingsCenter from './SettingsCenter.vue'
import FollowedSchedule from './FollowedSchedule.vue'

const props = defineProps<{ now: number; alerts: Item[] }>()
const emit = defineEmits<{ detail: [id: string]; remind: [item: Item] }>()
const account = computed(() => me.value!)
const rules = computed(() => Object.entries(account.value.prefs.games))
const shows = computed(() => Object.entries(account.value.prefs.dropRules ?? {}))
const taskTotal = computed(() => rules.value.reduce((n, [, r]) => n + taskCount(r), 0))
const singles = computed(() =>
  props.alerts.filter((e) => e.kind !== 'code' && eventOverride(e, account.value.prefs)),
)
const finished = computed(() =>
  items.value.filter((e) => !e.tentative && !e.cancelled && match(e) && completed(e)),
)
const excluded = computed(() =>
  items.value.filter(
    (e) => !e.cancelled && e.kind !== 'code' && eventOverride(e, account.value.prefs) === false,
  ),
)
const starter = computed(() => !rules.value.length && !shows.value.length && !singles.value.length)
const tasks = useTaskFeed(true, () => !setting.value)
provide(taskFeed, tasks)
const byDrop = computed(() => new Map(drops.value.map((d) => [d.id, d])))
const plans = computed(
  () =>
    new Map(
      props.alerts.map((e) => [
        e.id,
        reminderPlan(e, account.value.prefs, props.now, byDrop.value.get(e.drop || e.id), marks.value),
      ]),
    ),
)
const next = computed(() => {
  if (
    !activeChannels.value ||
    sources.value.events ||
    tasks.issue.value ||
    (tasks.loading.value && !tasks.at.value)
  )
    return
  const choices = props.alerts.map((e) => ({
    at: sources.value.codes && e.kind === 'code' ? 0 : plans.value.get(e.id)!.at,
    text: name(e.game) + ' · ' + (e.kind === 'version' ? eventTitle(e) : e.title),
    id: e.id,
  }))
  for (const t of tasks.items.value) {
    if (!t.done && t.remind && t.remind < t.end)
      choices.push({ at: t.remind * 1000, text: name(t.game) + ' · ' + t.title, id: '' })
  }
  return choices.filter((c) => c.at > props.now).sort((a, b) => a.at - b.at)[0]
})
const headline = computed(() => {
  const u = account.value
  if (u.notificationsPaused) return '管理员已暂停邮件和浏览器通知，仍可使用私人日历'
  if (u.prefs.email && !u.smtp && !activeChannels.value) return '邮件服务暂不可用'
  if (u.push && !pushAllowed.value && !activeChannels.value) return '本机未允许浏览器通知'
  if (!activeChannels.value) return '邮件和本机推送未开启，可点头像进入「接收设置」'
  if (sources.value.events || tasks.issue.value) return '暂时无法更新下次提醒'
  if (tasks.loading.value && !tasks.at.value) return '正在更新提醒时间…'
  if (
    props.alerts.length &&
    [...plans.value.values()].every((p) => p.reason === '仅公布日期') &&
    !taskTotal.value
  )
    return '仅公布日期，暂时无法定时提醒'
  return '暂无即将触发的定时提醒'
})
function showNext() {
  if (!next.value) return
  if (next.value.id) emit('detail', next.value.id)
  else go('/subscriptions/tasks')
}
const tabs = computed(() => [
  {
    key: 'manage',
    title: '我的游戏',
    icon: Gamepad2,
    count: rules.value.length,
    path: '/subscriptions',
  },
  {
    key: 'alerts',
    title: '关注日程',
    icon: CalendarDays,
    count: sources.value.events || sources.value.codes ? null : props.alerts.length,
    path: '/subscriptions?tab=alerts',
  },
  {
    key: 'tasks',
    title: '周期任务',
    icon: ListChecks,
    count: taskTotal.value,
    path: '/subscriptions/tasks',
  },
])
const sample = computed(() =>
  items.value.find(
    (e) => !e.tentative && !e.cancelled && e.kind !== 'code' && Date.parse(e.start) > props.now,
  ),
)
function restoreShow(id: string) {
  const game = byDrop.value.get(id)?.game ?? id.split('-')[1]
  const after = codeSummary(account.value.prefs.games[game]?.codes) || '本场不再单独提醒或同步'
  if (!confirm('移除本场的单独设置？恢复后为「' + after + '」。')) return
  run(async () => {
    const p = prefs()
    delete p.dropRules?.[id]
    await savePrefs(p)
    toast('已恢复游戏设置')
  })
}
</script>

<template>
  <component v-if="me?.id" :is="setting ? SettingsCenter : 'div'">
    <AccountSettings v-if="setting === 'keys' || setting === 'channels'" />
    <SubscriptionCalendar v-else-if="setting === 'calendar'" />
    <AssistantPage v-else-if="setting === 'ai'" />
    <TaskPage v-else-if="setting === 'tasks'" />
    <div v-else class="mine">
      <div v-if="setting === 'games'" class="bar games-title">
        <h1>我的游戏</h1>
        <button
          v-if="availableGames.length && !starter"
          class="primary add-mobile"
          :disabled="busy"
          @click="openPanel(newSubscription)"
        >
          <Plus />添加游戏
        </button>
      </div>
      <div v-else class="bar center-head">
        <h1>我的订阅</h1>
        <div class="head-actions">
          <button class="outline" :disabled="busy" @click="go(settingsPath('games'))">
            <Settings2 />设置中心
          </button>
          <button
            v-if="availableGames.length && !(starter && tab === 'manage')"
            class="primary"
            :disabled="busy"
            @click="openPanel(newSubscription)"
          >
            <Plus />添加游戏
          </button>
        </div>
        <div class="reminders" v-if="!starter || tab !== 'manage' || me.notificationsPaused">
          <button v-if="next" class="next" :title="next.text" @click="showNext">
            <BellRing /><span
              >下次提醒 <b>{{ localReminder(next.at, now) }}</b>　·　{{ next.text }}</span
            ><ChevronRight />
          </button>
          <span class="inline" v-else>
            <BellRing v-if="activeChannels" /><BellOff v-else />{{ headline }}
          </span>
          <button v-if="tasks.issue.value" class="link" @click="tasks.refresh">重试加载任务</button>
          <small v-if="activeChannels && me.prefs.email && !me.smtp">邮件服务暂不可用，已保留设置</small>
        </div>
      </div>
      <nav v-if="!setting" class="tabs" aria-label="我的订阅">
        <button
          v-for="t in tabs"
          :key="t.key"
          :class="{ active: tab === t.key }"
          :aria-current="tab === t.key ? 'page' : undefined"
          @click="go(t.path)"
        >
          <component :is="t.icon" />{{ t.title }}<span v-if="t.count !== null">{{ t.count }}</span>
        </button>
        <small v-if="activeChannels" class="receiving">{{ activeChannels }}已开启</small>
      </nav>
      <TaskPage v-if="tab === 'tasks'" />
      <FollowedSchedule
        v-else-if="tab === 'alerts'"
        :alerts="alerts"
        :now="now"
        :plans="plans"
        :excluded="excluded"
        :finished="finished"
        @detail="emit('detail', $event)"
        @remind="emit('remind', $event)"
      />
      <template v-else>
        <section v-if="!rules.length && !shows.length" class="panel starter">
          <Gamepad2 />
          <h2>选择你常玩的游戏</h2>
          <p v-if="singles.length">已单独关注 {{ singles.length }} 条日程，可在「关注日程」中查看。</p>
          <p v-else>关注活动、卡池和前瞻，按自己的节奏接收提醒。</p>
          <button v-if="sample" class="sample" @click="emit('detail', sample.id)">
            <img :src="logo(sample.game)" alt="" /><span
              ><b>{{ name(sample.game) }} · {{ eventTitle(sample) }}</b
              ><small>{{ period(sample) }}</small></span
            ><ChevronRight />
          </button>
          <button v-if="starter" class="primary" :disabled="busy" @click="openPanel(newSubscription)">
            <Plus />选择游戏
          </button>
          <button class="link" :disabled="busy" @click="go(settingsPath('tasks'))">
            只关注日常和周常<ArrowRight />
          </button>
        </section>
        <div v-if="rules.length" class="game-grid">
          <article v-for="[id, rule] in rules" :key="id" class="panel game-rule">
            <div class="artwork">
              <img :src="cover(id)" alt="" />
              <h3>{{ name(id) }}</h3>
            </div>
            <div class="game-info">
              <div v-if="rule.types.length">
                <p>{{ rule.types.map((k) => labels[k]).join('、') }}</p>
                <small><Clock3 />{{ ruleTime(rule) }}</small>
                <small v-if="gameCodeSummary(rule)">{{ gameCodeSummary(rule) }}</small>
              </div>
              <div v-else>
                <p>{{ taskCount(rule) ? '周期任务' : '兑换码' }}</p>
                <small v-if="taskCount(rule)">{{
                  Object.keys(rule.tasks!).map(taskName).join('、')
                }}</small>
                <small v-if="gameCodeSummary(rule)">{{ gameCodeSummary(rule) }}</small>
              </div>
              <button
                class="outline edit"
                :aria-label="'编辑 ' + name(id)"
                :disabled="busy"
                @click="openPanel(gameSetup(id))"
              >
                <Pencil /><span>编辑</span>
              </button>
            </div>
          </article>
        </div>
        <section v-if="shows.length" class="panel padded shows">
          <h2>单场兑换码设置</h2>
          <div v-for="[id, r] in shows" :key="id" class="setting">
            <span>
              <button
                v-if="byDrop.has(id)"
                class="link"
                :disabled="sources.codes"
                @click="go(dropSetup(id))"
              >
                {{ name(byDrop.get(id)!.game) }} · {{ byDrop.get(id)!.version }} 前瞻
              </button>
              <template v-else
                >{{ name(id.split('-')[1]) }} ·
                {{ sources.codes ? '场次暂不可用' : '历史场次' }}</template
              >
              <small>{{ codeSummary(r) || '本场关闭' }}</small>
            </span>
            <button class="quiet" :disabled="busy" @click="restoreShow(id)">恢复游戏设置</button>
          </div>
        </section>
      </template>
    </div>
  </component>
</template>

<style scoped>
.head-actions {
  display: flex;
  gap: 10px;
}
.games-title {
  margin-bottom: 20px;
}
.add-mobile {
  display: none;
}
@media (max-width: 920px) {
  .add-mobile {
    display: inline-flex;
  }
}
@media (max-width: 520px) {
  .head-actions {
    gap: 6px;
  }
  .head-actions button.outline,
  .head-actions button.primary,
  .add-mobile {
    min-height: 44px;
    font-size: 13px;
    padding: 0 10px;
    gap: 5px;
  }
}
@media (max-width: 375px) {
  .head-actions svg {
    display: none;
  }
  .center-head h1 {
    font-size: 21px;
  }
}
.center-head {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 6px 12px;
}
.reminders {
  grid-column: 1/-1;
  min-width: 0;
  color: var(--muted);
  overflow-wrap: anywhere;
}
.reminders .inline,
.next {
  justify-content: flex-start;
  max-width: 100%;
}
.reminders svg:first-child {
  color: var(--accent);
  width: 16px;
}
.reminders .link {
  margin-left: 10px;
}
.next span {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.next b {
  font-variant-numeric: tabular-nums;
  color: var(--text);
}
.next svg:last-child {
  width: 14px;
}
.tabs button {
  gap: 8px;
  white-space: nowrap;
}
.tabs span {
  font-size: 12px;
  line-height: 1.7;
  min-width: 21px;
  padding-inline: 6px;
  border-radius: 8px;
  background: var(--soft);
  text-align: center;
  font-variant-numeric: tabular-nums;
}
.tabs .active span {
  background: var(--tint);
}
.receiving {
  margin: 0 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
}
.receiving:before {
  content: '';
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--good);
  box-shadow: 0 0 0 3px var(--good-soft);
}
.game-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 20px;
}
.game-rule {
  overflow: hidden;
}
.artwork {
  position: relative;
  height: clamp(130px, 13vw, 166px);
  background: #23356a;
}
.artwork img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: center 24%;
}
.artwork h3 {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: flex-end;
  padding: 14px 21px;
  background: linear-gradient(0deg, #070d24c7, #0d152e58 28%, transparent 63%);
  color: white;
  font-size: 21px;
  text-shadow: 0 2px 5px #0003;
}
.game-info {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 16px 20px 18px;
  gap: 10px;
}
.game-info p {
  margin: 0;
}
.game-info small {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
}
.game-info svg {
  width: 15px;
}
.edit {
  font-size: 13.5px;
  flex: none;
  min-height: 37px;
  padding: 0 12px;
}
.shows {
  margin-top: 16px;
}
.sample {
  display: flex;
  align-items: center;
  width: 100%;
  text-align: left;
  overflow-wrap: anywhere;
}
.sample span {
  flex: 1;
  min-width: 0;
}
.starter {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  padding: clamp(24px, 5vw, 56px) 16px;
}
.starter > svg {
  width: 38px;
  height: 38px;
  color: var(--accent);
  margin-bottom: 14px;
}
.starter p {
  margin: 6px 0 18px;
}
.starter .primary {
  min-width: 150px;
  margin: 4px 0 10px;
}
.sample {
  max-width: 390px;
  border-radius: 12px;
  background: var(--soft);
  padding: 12px;
  margin: 0 auto 15px;
  gap: 12px;
}
.sample img {
  width: 40px;
  height: 40px;
  border-radius: 12px;
}
@media (max-width: 960px) {
  .game-grid {
    gap: 14px;
  }
  .game-info {
    padding: 13px 15px;
  }
  .game-info p {
    font-size: 13px;
  }
  .game-info small {
    font-size: 12px;
  }
  .artwork h3 {
    font-size: 19px;
    padding: 12px 16px;
  }
}
@media (max-width: 755px) {
  .receiving {
    display: none;
  }
  .game-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .artwork {
    height: clamp(108px, 31vw, 160px);
  }
  .reminders {
    font-size: 13px;
  }
  .center-head .primary {
    padding: 0 12px;
    font-size: 13px;
  }
}
@media (max-width: 520px), (min-width: 756px) and (max-width: 870px) {
  .tabs button {
    gap: 5px;
  }
  .tabs button svg,
  .edit span {
    display: none;
  }
  .edit {
    width: 44px;
    min-height: 44px;
    padding: 0;
  }
  .game-info {
    gap: 7px;
  }
  .game-info p {
    font-size: 12.5px;
  }
}
@media (max-width: 375px) {
  .tabs {
    gap: 4px;
    font-size: 13px;
  }
  .tabs span {
    font-size: 11px;
    min-width: 16px;
    padding-inline: 3px;
  }
  .game-info {
    padding: 12px;
  }
}
</style>
