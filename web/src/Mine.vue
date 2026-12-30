<script setup lang="ts">
import { computed, provide, ref, watch, onMounted, onUnmounted } from 'vue'
import {
  ArrowLeft,
  ArrowRight,
  BellOff,
  BellRing,
  Bot,
  CalendarPlus,
  ChevronRight,
  Ellipsis,
  Gamepad2,
  ListChecks,
  Plus,
  Settings2,
  UserRound,
} from '@lucide/vue'
import { eventTitle, labels, period, type Item } from './api'
import {
  activeChannels,
  availableGames,
  busy,
  completed,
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
  tab,
  toast,
} from './store'
import { calendarPage, dropSetup, gameCodesSetup, gameSetup, newSubscription } from './setup'
import { codeSummary } from './codes'
import { taskCount, taskName } from './tasks'
import { eventOverride, localReminder, reminderPlan, ruleTime } from './subscriptions'
import { taskFeed, useTaskFeed } from './taskFeed'
import AssistantPage from './AssistantPage.vue'
import TaskPage from './TaskPage.vue'
import AccountSettings from './AccountSettings.vue'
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
const more = ref<HTMLDetailsElement>()
watch(tab, () => {
  if (more.value) more.value.open = false
})
function closeMore(e: Event) {
  if (more.value?.open && !more.value.contains(e.target as Node)) more.value.open = false
}
onMounted(() => {
  document.addEventListener('pointerdown', closeMore)
  document.addEventListener('focusin', closeMore)
})
onUnmounted(() => {
  document.removeEventListener('pointerdown', closeMore)
  document.removeEventListener('focusin', closeMore)
})
const tasks = useTaskFeed(true, () => ['manage', 'alerts', 'tasks'].includes(tab.value))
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
  if (u.notificationsPaused) return '邮件和浏览器通知已暂停'
  if (next.value) return '预计' + localReminder(next.value.at, props.now) + ' 提醒'
  if (u.prefs.email && !u.smtp && !activeChannels.value) return '邮件服务暂不可用'
  if (u.push && !pushAllowed.value && !activeChannels.value) return '本机未允许浏览器通知'
  if (!activeChannels.value) return '邮件和本机推送未开启'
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
const subline = computed(() => {
  const u = account.value
  if (u.notificationsPaused) return '管理员已暂停通知，仍可使用私人日历'
  if (next.value) return activeChannels.value + ' · ' + next.value.text
  if (activeChannels.value) return '已开启' + activeChannels.value + ' · 提醒时间按本地时区显示'
  if (u.prefs.email && !u.smtp) return '已保留邮件设置，可改用其他接收方式'
  if (u.push && !pushAllowed.value) return '请检查浏览器权限，或改用邮件'
  return '已关注的内容可在站内查看'
})
function showNext() {
  if (!next.value) return
  if (next.value.id) emit('detail', next.value.id)
  else go('/subscriptions/tasks')
}
const tabs = computed(() => [
  { key: 'manage', title: '我的游戏', count: rules.value.length, path: '/subscriptions' },
  {
    key: 'alerts',
    title: '关注日程',
    count: sources.value.events || sources.value.codes ? null : props.alerts.length,
    path: '/subscriptions?tab=alerts',
  },
  { key: 'tasks', title: '周期任务', count: taskTotal.value, path: '/subscriptions/tasks' },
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
  <template v-if="me?.id">
    <AccountSettings v-if="tab === 'keys' || tab === 'channels'" />
    <template v-else-if="tab === 'ai'">
      <button class="quiet return" @click="go('/subscriptions')"><ArrowLeft />返回我的订阅</button>
      <AssistantPage />
    </template>
    <div v-else class="mine">
      <div class="bar center-head">
        <h1>我的订阅</h1>
        <button
          v-if="availableGames.length && !(starter && tab === 'manage')"
          class="primary"
          :disabled="busy"
          @click="go(newSubscription)"
        >
          <Plus />添加游戏
        </button>
        <details class="more-menu" ref="more" @keydown.esc="more && (more.open = false)">
          <summary aria-label="更多订阅选项" title="更多"><Ellipsis /></summary>
          <div class="panel">
            <button @click="go('/subscriptions/ai')"><Bot />AI 助手与简报</button>
            <button @click="go(calendarPage)"><CalendarPlus />私人日历</button>
            <button @click="go('/subscriptions?tab=keys')"><UserRound />账号与登录</button>
          </div>
        </details>
      </div>
      <section v-if="!starter || tab !== 'manage' || me.notificationsPaused" class="panel overview">
        <span class="signal"><BellRing v-if="activeChannels" /><BellOff v-else /></span>
        <div class="summary">
          <button v-if="next" class="next" :title="subline" @click="showNext">
            <b>{{ headline }}<ChevronRight /></b>
            <small>{{ subline }}</small>
          </button>
          <template v-else>
            <b>{{ headline }}</b>
            <small>{{ subline }}</small>
          </template>
          <small v-if="activeChannels && me.prefs.email && !me.smtp">邮件服务暂不可用，已保留设置</small>
          <button v-if="tasks.issue.value" class="link" @click="tasks.refresh">重试加载任务</button>
        </div>
        <button class="outline receive" @click="go('/subscriptions?tab=channels&from=' + tab)">
          <Settings2 />接收设置
        </button>
      </section>
      <nav class="tabs" aria-label="我的订阅">
        <button
          v-for="t in tabs"
          :key="t.key"
          :class="{ active: tab === t.key }"
          :aria-current="tab === t.key ? 'page' : undefined"
          @click="go(t.path)"
        >
          {{ t.title }}<span v-if="t.count !== null">{{ t.count }}</span>
        </button>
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
        <section v-if="starter" class="panel starter">
          <Gamepad2 />
          <h2>选择你常玩的游戏</h2>
          <p>关注活动、卡池和前瞻，按自己的节奏接收提醒。</p>
          <button v-if="sample" class="sample" @click="emit('detail', sample.id)">
            <img :src="logo(sample.game)" alt="" /><span
              ><b>{{ name(sample.game) }} · {{ eventTitle(sample) }}</b
              ><small>{{ period(sample) }}</small></span
            ><ChevronRight />
          </button>
          <button class="primary" @click="go(newSubscription)"><Plus />选择游戏</button>
          <button class="link" @click="go('/subscriptions/tasks?edit=1')">
            只关注日常和周常<ArrowRight />
          </button>
          <button
            v-if="!me.notificationsPaused"
            class="quiet"
            @click="go('/subscriptions?tab=channels')"
          >
            <Settings2 />接收设置
          </button>
        </section>
        <div v-if="rules.length || singles.length" class="game-grid">
          <article v-for="[id, rule] in rules" :key="id" class="panel game-rule">
            <img :src="logo(id)" alt="" />
            <div class="game-info">
              <h3>{{ name(id) }}</h3>
              <p v-if="rule.types.length">{{ rule.types.map((k) => labels[k]).join('、') }}</p>
              <small v-if="rule.types.length">{{ ruleTime(rule) }}</small>
            </div>
            <button class="outline edit" :aria-label="'编辑 ' + name(id)" @click="go(gameSetup(id))">
              编辑
            </button>
            <div class="extras" v-if="taskCount(rule) || rule.codes">
              <button
                class="link"
                v-if="taskCount(rule)"
                @click="go('/subscriptions/tasks?game=' + encodeURIComponent(id))"
              >
                <ListChecks />{{ !rule.types.length && !rule.codes ? '仅周期任务' : '周期任务' }} ·
                {{
                  Object.keys(rule.tasks!).some((key) => key.startsWith('extra'))
                    ? taskCount(rule) + ' 项'
                    : Object.keys(rule.tasks!).map(taskName).join('、')
                }}<ChevronRight />
              </button>
              <button class="link" v-if="rule.codes" @click="go(gameCodesSetup(id))">
                前瞻兑换码 · {{ codeSummary(rule.codes) || '未开启' }}<ChevronRight />
              </button>
            </div>
          </article>
          <button
            v-if="singles.length"
            class="panel standalone"
            @click="go('/subscriptions?tab=alerts&filter=single')"
          >
            <BellRing /><span
              >单独关注 {{ singles.length }} 条<small
                >{{ name(singles[0].game) }} · {{ eventTitle(singles[0])
                }}{{ singles.length > 1 ? ' 等' : '' }}</small
              ></span
            ><ChevronRight />
          </button>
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
        <button
          v-if="finished.length"
          class="quiet excluded"
          @click="go('/subscriptions?tab=alerts&filter=done')"
        >
          已完成 {{ finished.length }} 条<ChevronRight />
        </button>
        <button
          v-if="excluded.length"
          class="quiet excluded"
          @click="go('/subscriptions?tab=alerts&filter=excluded')"
        >
          已取消关注 {{ excluded.length }} 条<ChevronRight />
        </button>
      </template>
    </div>
  </template>
</template>

<style scoped>
.return {
  margin-bottom: 14px;
}
.center-head {
  margin-bottom: 18px;
}
.center-head h1 {
  margin-right: auto;
}
.more-menu {
  margin: 0;
  position: relative;
}
.more-menu summary {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  list-style: none;
  color: var(--text);
  border-radius: 10px;
  cursor: pointer;
}
.more-menu summary::-webkit-details-marker {
  display: none;
}
.more-menu[open] summary,
.more-menu summary:hover,
.more-menu button:hover {
  background: var(--soft);
  color: var(--accent);
}
.more-menu summary svg {
  width: 22px;
  height: 22px;
}
.more-menu .panel {
  position: absolute;
  right: 0;
  top: calc(100% + 6px);
  z-index: 4;
  width: 184px;
  box-shadow: 0 9px 30px #1017391a;
  padding: 6px;
  border-radius: 14px;
}
.more-menu button {
  width: 100%;
  border-radius: 9px;
  justify-content: start;
  gap: 10px;
  padding: 12px;
}
.overview,
.standalone,
.sample {
  display: flex;
  align-items: center;
  gap: 16px;
  width: 100%;
  padding: 18px 22px;
  text-align: left;
  overflow-wrap: anywhere;
}
.overview {
  background: linear-gradient(110deg, var(--paper) 24%, var(--tint));
  border-color: color-mix(in srgb, var(--line) 80%, var(--accent));
}
.signal {
  background: var(--tint);
  color: var(--accent);
  width: 44px;
  height: 44px;
  border-radius: 14px;
  display: grid;
  place-items: center;
  flex: none;
}
.signal svg {
  width: 22px;
  height: 22px;
}
.summary,
.standalone span,
.sample span {
  flex: 1;
  min-width: 0;
}
.next {
  display: block;
  max-width: 100%;
  text-align: left;
  overflow-wrap: anywhere;
}
.summary b {
  font-size: 16px;
}
.next small {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.next svg {
  margin-left: 4px;
  color: var(--accent);
}
.summary small,
.standalone small {
  font-size: 13px;
  margin-top: 4px;
}
.tabs button {
  gap: 8px;
}
.tabs span {
  font-size: 12px;
  line-height: 1.7;
  min-width: 21px;
  padding-inline: 6px;
  border-radius: 12px;
  background: var(--soft);
  font-variant-numeric: tabular-nums;
}
.tabs .active span {
  background: var(--tint);
}
.game-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}
.game-rule {
  display: grid;
  align-content: space-between;
  grid-template-columns: auto minmax(0, 1fr) auto;
  gap: 0 16px;
  align-items: start;
  padding: 22px;
}
.game-rule:only-child {
  grid-column: 1/-1;
}
.game-rule img {
  width: 54px;
  height: 54px;
  border-radius: 16px;
  object-fit: cover;
}
.game-info {
  align-self: start;
  overflow-wrap: anywhere;
}
.game-info h3 {
  font-size: 17px;
}
.game-info h3:only-child {
  min-height: 44px;
  display: flex;
  align-items: center;
}
.game-info p {
  font-size: 13px;
  margin: 5px 0 0;
}
.extras {
  grid-column: 1/-1;
  display: flex;
  flex-wrap: wrap;
  gap: 4px 18px;
  margin-top: 14px;
  border-top: 1px solid var(--line);
  padding-top: 9px;
}
.extras button {
  font-size: 13px;
  text-align: left;
  justify-content: start;
  gap: 5px;
  overflow-wrap: anywhere;
}
.extras svg {
  width: 16px;
}
.extras svg:last-child {
  width: 14px;
}
.shows,
.excluded {
  margin-top: 16px;
}
.standalone:nth-child(odd) {
  grid-column: 1/-1;
}
.standalone,
.sample {
  justify-content: start;
  font-weight: 600;
}
.standalone > svg {
  color: var(--accent);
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
.excluded {
  margin-right: 16px;
  min-height: 40px;
}
.excluded,
.starter .quiet {
  font-size: 13px;
  color: var(--muted);
}
@media (max-width: 1000px) {
  .game-rule {
    padding: 16px;
    gap: 0 12px;
  }
  .game-rule img {
    width: 45px;
    height: 45px;
    border-radius: 13px;
  }
}
@media (max-width: 800px) {
  .game-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
  }
}
@media (max-width: 600px) {
  .center-head {
    gap: 6px;
    margin-bottom: 14px;
  }
  .overview,
  .standalone {
    gap: 10px;
    padding: 14px;
  }
  .summary b {
    font-size: 14px;
  }
  .summary small,
  .standalone small {
    font-size: 12px;
  }
  .signal {
    display: none;
  }
  .overview .outline,
  .center-head .primary,
  .edit {
    padding: 0 11px;
    gap: 5px;
    font-size: 13px;
    min-height: 40px;
  }
  .tabs button {
    gap: 5px;
  }
  .game-info h3 {
    font-size: 16px;
  }
  .extras {
    margin-top: 10px;
    padding-top: 6px;
  }
  .extras button {
    min-height: 36px;
  }
  .shows,
  .excluded {
    margin-top: 12px;
  }
}
@media (max-width: 375px) {
  .receive svg {
    display: none;
  }
  .tabs {
    gap: 4px;
    font-size: 13px;
  }
  .tabs span {
    font-size: 11px;
    padding-inline: 3px;
    min-width: 16px;
  }
  .game-rule {
    padding: 13px;
    gap: 0 10px;
  }
  .game-rule img {
    width: 38px;
    height: 38px;
    border-radius: 12px;
  }
}
</style>
