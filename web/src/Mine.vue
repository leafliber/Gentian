<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  ArrowRight,
  Bot,
  Plus,
  Fingerprint,
  Mail,
  Monitor,
  LogOut,
  CalendarPlus,
  BellRing,
  SlidersHorizontal,
  ArrowUpRight,
  KeyRound,
} from '@lucide/vue'
import TaskPage from './TaskPage.vue'
import AssistantPage from './AssistantPage.vue'
import { taskCount } from './tasks'
import { api, labels, dateLabel } from './api'
import {
  name,
  page,
  logo,
  me,
  drops,
  go,
  tab,
  loadMe,
  savePrefs,
  prefs,
  pushToggle,
  run,
  busy,
  logout,
  toast,
} from './store'
import { calendarLinks, calendarPage, dropSetup, gameSetup, loginPage, newSubscription } from './setup'
import { codeSummary } from './codes'
defineProps<{ alertCount: number }>()
const active = computed(() =>
  page.value === '/subscriptions/tasks'
    ? 'tasks'
    : page.value === '/subscriptions/ai'
      ? 'ai'
      : tab.value,
)
function open(key: string) {
  if (key === 'tasks' || key === 'ai') go('/subscriptions/' + key)
  else {
    if (page.value !== '/subscriptions') go('/subscriptions')
    tab.value = key
  }
}
function resetCode(id: string) {
  run(async () => {
    const p = prefs()
    if (p.dropRules) delete p.dropRules[id]
    await savePrefs(p)
    toast('已恢复游戏设置')
  })
}
const count = computed(() => Object.keys(me.value?.prefs.games || {}).length)
const native = computed(() => calendarLinks(me.value?.calendar || '')?.native)
const removing = ref('')
function remove(id: string) {
  run(async () => {
    const p = prefs()
    delete p.games[id]
    await savePrefs(p)
    removing.value = ''
    toast('已取消订阅')
  })
}
const updating = ref('')
function updateChannel(message: string, task: () => Promise<void>) {
  if (busy.value) return
  updating.value = message
  run(task).finally(() => {
    updating.value = ''
  })
}
function toggleChanges() {
  updateChannel('正在保存变更通知…', async () => {
    const p = prefs()
    p.muteChanges = !p.muteChanges
    await savePrefs(p)
    toast(p.muteChanges ? '已关闭日程变更通知' : '已开启日程变更通知')
  })
}
function toggleMail() {
  if (!me.value?.email) {
    go(loginPage + '?mode=bind&next=mail')
    return
  }
  updateChannel('正在保存邮件设置…', async () => {
    const p = prefs()
    p.email = !p.email
    await savePrefs(p)
  })
}
function detach(path: string) {
  if (!confirm('确认移除此登录方式？解绑邮箱将同时关闭邮件通知。')) return
  run(async () => {
    await api('me/' + path, 'DELETE')
    await loadMe()
  })
}
</script>

<template>
  <template v-if="me?.id">
    <div class="bar account-head">
      <div>
        <h1>我的订阅</h1>
        <p>{{ me.email || '订阅账号 ' + me.id.slice(0, 7) }}</p>
      </div>
      <button class="quiet" :disabled="busy" @click="run(logout)"><LogOut />退出登录</button>
    </div>
    <p class="panel padded" role="status" v-if="me.notificationsPaused">
      管理员已暂停此账号的邮件和浏览器通知。订阅设置仍会保留，私人日历可继续使用。
    </p>
    <nav class="tabs">
      <button
        v-for="(label, k) in {
          manage: '订阅管理',
          tasks: '周期任务',
          ai: 'AI 助手',
          alerts: '我的提醒 ' + alertCount,
          keys: '登录方式',
        }"
        :class="{ active: active === k }"
        @click="open(k)"
      >
        {{ label }}
      </button>
    </nav>
    <TaskPage v-if="active === 'tasks'" /><AssistantPage v-else-if="active === 'ai'" />
    <div v-else-if="tab === 'keys'" class="layout">
      <section class="panel padded">
        <h2>邮箱与通行密钥</h2>
        <div class="setting">
          <Mail /><span
            >{{ me.email || '邮箱未绑定'
            }}<small>{{ me.email ? '已验证，可用于登录' : '绑定后可接收邮件' }}</small></span
          >
          <button
            v-if="!me.email"
            :disabled="busy || !me.smtp"
            class="link"
            @click="go(loginPage + '?mode=bind')"
          >
            绑定邮箱
          </button>
          <button v-else-if="me.keys.length" :disabled="busy" class="link" @click="detach('email')">
            移除
          </button>
        </div>
        <div v-for="(key, i) in me.keys" class="setting">
          <Fingerprint /><span
            >通行密钥 {{ i + 1 }}<small>{{ dateLabel(key.created) }} 创建</small></span
          ><button
            class="link"
            v-if="me.email || me.keys.length > 1"
            :disabled="busy"
            @click="detach('passkeys/' + key.id)"
          >
            移除
          </button>
        </div>
        <button class="link" @click="go(loginPage + '?mode=add')"><Plus />添加通行密钥</button>
      </section>
      <aside>
        <section class="panel padded">
          <h2><KeyRound />登录提示</h2>
          <p>至少保留一种登录方式。建议绑定邮箱或添加备用通行密钥，以免更换设备后无法登录。</p>
          <p v-if="!me.smtp">站点暂未启用邮件服务。</p>
        </section>
      </aside>
    </div>
    <div class="layout" v-else-if="tab === 'manage'">
      <section>
        <div class="bar">
          <h2>
            已订阅游戏 <span class="muted">{{ count }}</span>
          </h2>
          <button class="link quick-calendar" @click="go(calendarPage)"><CalendarPlus />私人日历</button>
        </div>
        <div v-if="!count" class="panel empty starter">
          <h3>选择你常玩的游戏</h3>
          <p>关注版本、活动和前瞻，单条提醒仍会保留。</p>
          <button class="primary" @click="go(newSubscription)"><Plus />添加订阅</button>
        </div>
        <div class="panel padded rule" v-for="(rule, id) in me.prefs.games" :key="id">
          <img class="icon" :src="logo(String(id))" alt="" />
          <div>
            <h3>{{ name(String(id)) }}</h3>
            <p v-if="removing === id">取消后仍会保留单独设置的提醒。</p>
            <p v-else-if="rule.types.length">{{ rule.types.map((k) => labels[k]).join('、') }}</p>
            <p v-if="taskCount(rule)">
              <button class="link" @click="open('tasks')">周期任务 · {{ taskCount(rule) }} 项</button>
            </p>
            <p v-if="rule.codes">前瞻兑换码 · {{ codeSummary(rule.codes) }}</p>
            <small v-if="rule.types.length">{{
              [
                rule.before ? '开始前 ' + (rule.before === 60 ? '1 小时' : rule.before + ' 分钟') : '',
                rule.last ? '结束前 ' + (rule.last === 1440 ? '1 天' : '1 小时') : '',
              ]
                .filter(Boolean)
                .join(' · ') || '不发送定时提醒'
            }}</small>
          </div>
          <div class="buttons">
            <button v-if="removing !== id" class="outline" @click="go(gameSetup(String(id)))">
              <SlidersHorizontal />编辑
            </button>
            <button v-else class="outline" :disabled="busy" @click="remove(String(id))">
              <span v-if="busy" class="spinner" />确认取消
            </button>
            <button class="quiet" @click="removing = removing === id ? '' : String(id)" :disabled="busy">
              {{ removing === id ? '保留订阅' : '取消订阅' }}
            </button>
          </div>
        </div>
        <template v-if="Object.keys(me.prefs.dropRules ?? {}).length">
          <h3>单场兑换码提醒</h3>
          <div v-for="(r, id) in me.prefs.dropRules" :key="id" class="setting">
            <span
              ><button class="link" @click="go(dropSetup(String(id)))">
                {{ name(String(id).split('-')[1]) }} ·
                {{ drops.find((d) => d.id === id)?.version }} 前瞻</button
              ><small>{{ codeSummary(r) || '本场关闭' }}</small></span
            >
            <button class="quiet" :disabled="busy" @click="resetCode(String(id))">恢复游戏设置</button>
          </div>
        </template>
      </section>
      <aside>
        <section class="panel padded calendar-entry">
          <h2><CalendarPlus />私人日历</h2>
          <p>
            {{
              me.calendar
                ? '已生成私人地址。日历应用中添加一次即可持续同步。'
                : '把已订阅的游戏日程同步到手机或电脑。'
            }}
          </p>
          <a v-if="native" class="native" :href="native" rel="noreferrer"
            >打开系统日历<ArrowUpRight
          /></a>
          <button class="link" @click="go(calendarPage)">
            {{ me.calendar ? '其他日历与地址管理' : '订阅到日历' }} <ArrowRight />
          </button>
        </section>
        <section class="panel padded">
          <h2>接收方式</h2>
          <button class="setting" @click="open('ai')">
            <Bot /><span>AI 助手<small>管理授权、安装 Skill 和定制简报</small></span
            ><ArrowRight />
          </button>
          <p v-if="updating" role="status" class="inline"><span class="spinner" />{{ updating }}</p>
          <p class="hint" v-if="!me.push && !me.prefs.email">开启浏览器或邮件通知，即可收到主动提醒。</p>
          <label class="setting"
            ><Monitor /><span>浏览器通知<small>当前设备</small></span
            ><input
              class="switch"
              type="checkbox"
              :checked="me.push"
              :disabled="busy"
              @click.prevent="
                updateChannel(me.push ? '正在关闭推送…' : '请允许通知，正在连接推送服务…', () =>
                  pushToggle(!me?.push),
                )
              "
          /></label>
          <label class="setting"
            ><Mail /><span
              >邮件通知<small>{{ me.smtp ? me.email || '需绑定邮箱' : '未启用邮件服务' }}</small></span
            ><input
              class="switch"
              type="checkbox"
              :checked="me.prefs.email"
              :disabled="busy || !me.smtp"
              @click.prevent="toggleMail"
          /></label>
          <label class="setting"
            ><BellRing /><span
              >日程变更通知<small
                >改期、取消或恢复时，通过已开启的渠道通知。已完成的日程除外。</small
              ></span
            >
            <input
              class="switch"
              type="checkbox"
              :checked="!me.prefs.muteChanges"
              :disabled="busy"
              @click.prevent="toggleChanges"
            />
          </label>
        </section>
      </aside>
    </div>
  </template>
</template>

<style scoped>
.tabs {
  overflow-x: auto;
  white-space: nowrap;
  scrollbar-width: thin;
}
.tabs button {
  flex: none;
}
@media (max-width: 650px) {
  .tabs {
    gap: 15px;
    font-size: 13px;
  }
}
.quick-calendar {
  display: none;
}
@media (max-width: 755px) {
  .quick-calendar {
    display: inline-flex;
    font-size: 13px;
  }
}
.account-head p {
  margin: 4px 0;
  color: var(--muted);
  overflow-wrap: anywhere;
}
.starter {
  margin-top: 12px;
}
.starter h3 {
  color: var(--ink);
}
.starter button {
  margin-top: 10px;
}
.starter svg {
  width: 18px;
  height: 18px;
}
.calendar-entry {
  background: linear-gradient(130deg, var(--paper) 15%, var(--tint));
}
.calendar-entry p {
  font-size: 13px;
}
.native {
  background: var(--fill);
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  min-height: 42px;
  color: white;
  gap: 8px;
  font-weight: 560;
  margin-bottom: 8px;
}
.native:hover {
  color: white;
  filter: brightness(1.08);
}
.rule + h3 {
  margin: 28px 0 10px;
}
</style>
