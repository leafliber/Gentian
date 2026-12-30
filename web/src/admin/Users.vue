<script setup lang="ts">
import SelectMenu from '../SelectMenu.vue'
import { computed, ref } from 'vue'
import {
  Search,
  ChevronDown,
  ChevronUp,
  BellOff,
  Bell,
  Users,
  RotateCcw,
  ChartNoAxesColumn,
  Info,
} from '@lucide/vue'
import { choicesFor } from '../store'
import { labels } from '../api'
import { gameCodeSummary } from '../codes'
import {
  useResource,
  status,
  busy,
  change,
  stamp,
  gameName,
  activityLabels,
  type Activity,
  type UserPage,
  type UserRow,
} from './manage'
import Pager from './Pager.vue'
const channels: Record<string, string> = {
  email: '邮件提醒',
  push: '浏览器推送',
  calendar: '私人日历',
  paused: '通知已暂停',
}
const channelChoices = choicesFor(channels, '全部渠道')
const activityChoices = [
  ...choicesFor(activityLabels, '全部活跃状态'),
  { value: 180, label: '未活跃 ≥ 180 天' },
  { value: 365, label: '未活跃 ≥ 365 天' },
]
const explain = ref(false)
const search = ref(''),
  q = ref(''),
  channel = ref(''),
  activity = ref<Activity | number | ''>(''),
  page = ref(1),
  selected = ref('')
const { data, failure } = useResource<UserPage>(
  () =>
    'users?' +
    new URLSearchParams({
      channel: channel.value,
      ...(typeof activity.value === 'number'
        ? { minIdleDays: String(activity.value) }
        : { activity: activity.value }),
      q: q.value,
      page: String(page.value),
    }),
)
const count = computed(
  () => data.value && Object.values(data.value.activityCounts).reduce((n, v) => n + v, 0),
)
function activityNote(u: UserRow) {
  switch (u.activity) {
    case 'observing':
      return u.idleDays ? '已观察 ' + u.idleDays + ' 天' : '暂无记录'
    case 'quiet':
    case 'inactive':
      return '连续 ' + u.idleDays + ' 天'
    case 'service':
      return stamp(Math.max(u.lastCalendar, u.lastAssistant))
    default:
      return stamp(u.lastActive)
  }
}
function reset() {
  search.value = ''
  apply('', '')
}
function changePage(n: number) {
  page.value = n
  selected.value = ''
  window.scrollTo({ top: 0 })
}
function apply(filter: string, band = activity.value) {
  channel.value = filter
  activity.value = band
  page.value = 1
  selected.value = ''
  q.value = search.value.trim()
}
async function toggle(u: UserRow) {
  if (!u.paused && !confirm('暂停此账号的邮件和浏览器通知？账号仍可登录，已有订阅和私人日历会保留。'))
    return
  await change(
    'users/' + encodeURIComponent(u.id) + '/notifications',
    u.paused ? '已恢复通知' : '已暂停邮件和浏览器通知',
    { paused: !u.paused },
    'PUT',
  )
  if (u.paused && channel.value === 'paused') apply('')
}
const minutes = (m: number) =>
  m === 0
    ? '关闭'
    : m === 1440
      ? '提前 1 天'
      : m >= 60
        ? '提前 ' + m / 60 + ' 小时'
        : '提前 ' + m + ' 分钟'
</script>
<template>
  <div v-if="status">
    <div class="admin-tiles channel-tiles">
      <button
        class="panel"
        v-for="(name, id) in channels"
        :key="id"
        :aria-pressed="channel === id"
        @click="apply(channel === id ? '' : String(id))"
      >
        <span>{{ name }}</span><b>{{ status.channels[id] }}</b>
      </button>
    </div>
    <section class="panel">
      <div class="admin-tools user-filters">
        <form class="admin-query" role="search" @submit.prevent="apply(channel)">
          <input
            type="search"
            placeholder="输入用户 ID 或完整邮箱"
            maxlength="128"
            aria-label="搜索用户"
            v-model="search"
            @search="apply(channel)"
          />
          <button aria-label="搜索用户"><Search /></button>
        </form>
        <SelectMenu
          label="按通知渠道筛选"
          :model-value="channel"
          :options="channelChoices"
          @update:model-value="apply($event)"
        />
        <SelectMenu
          label="按活跃状态筛选"
          :model-value="activity"
          :options="activityChoices"
          @update:model-value="apply(channel, $event)"
        />
        <button class="quiet" aria-label="重置" @click="reset"><RotateCcw /><span>重置</span></button>
      </div>
      <section class="activity-overview" aria-label="活跃分布">
        <div class="bar">
          <h2>
            <ChartNoAxesColumn />活跃分布<span v-if="count !== undefined">{{ count }} 个账号</span>
          </h2>
          <button class="admin-link" :aria-expanded="explain" @click="explain = !explain">
            <Info />统计说明
          </button>
        </div>
        <p v-if="explain" class="hint">
          人数随搜索和渠道变化，点击分组可筛选或取消。登录、前台访问和账号操作计为主动活跃。近 30
          天仅同步私人日历或调用 AI 助手的账号单独统计。网页自动刷新和通知投递不计入活跃。
          已有账号从监控上线时开始观察。没有记录的账号先显示为「观察中」，连续满 30
          天无记录才计为未活跃。
        </p>
        <div class="activity-bar" aria-hidden="true">
          <i
            v-for="(_, id) in activityLabels"
            :key="id"
            :data-band="id"
            :style="{ flexGrow: data?.activityCounts[id] || 0 }"
          />
        </div>
        <div class="activity-groups">
          <button
            v-for="(label, id) in activityLabels"
            :key="id"
            :data-band="id"
            :aria-pressed="activity === id"
            @click="apply(channel, activity === id ? '' : id)"
          >
            <span><i class="admin-lamp" />{{ label }}</span
            ><b>{{ data?.activityCounts[id] ?? '—' }}</b>
          </button>
        </div>
      </section>
      <div v-if="failure" class="board error" role="alert">{{ failure }}</div>
      <template v-if="data">
        <div v-if="!data.items.length" class="admin-empty">
          <Users />{{ status.users ? '未找到符合条件的账号' : '还没有订阅账号'
          }}<small v-if="!status.users">用户通过邮箱或通行密钥注册后，账号会出现在这里。</small>
        </div>
        <div v-for="u in data.items" :key="u.id" class="account-item">
          <button
            class="account-summary"
            :aria-expanded="selected === u.id"
            @click="selected = selected === u.id ? '' : u.id"
          >
            <span
              ><b>{{ u.email || '通行密钥账号' }}</b
              ><small>ID · {{ u.id.slice(0, 12) }}</small></span
            >
            <span class="user-games"
              >{{ Object.keys(u.prefs.games || {}).length }} 款游戏<small
                >单项设置 {{ Object.keys(u.prefs.overrides || {}).length }} 条</small
              ></span
            >
            <span class="user-channels">{{
              [u.prefs.email ? '邮件' : '', u.devices ? '推送' : '', u.calendar ? '日历' : '']
                .filter(Boolean)
                .join(' · ') || '未开通渠道'
            }}</span>
            <span class="user-activity" :data-band="u.activity">
              <i class="admin-lamp" />{{ activityLabels[u.activity]
              }}<small>{{ activityNote(u) }}</small>
            </span>
            <span class="admin-tag notification-state" :class="u.paused ? 'retry' : 'muted'">{{
              u.paused ? '通知已暂停' : '未暂停'
            }}</span>
            <ChevronUp v-if="selected === u.id" /><ChevronDown v-else />
          </button>
          <div v-if="selected === u.id" class="account-detail">
            <dl class="admin-info">
              <dt>用户 ID</dt>
              <dd>{{ u.id }}</dd>
              <dt>注册时间</dt>
              <dd>{{ stamp(u.created, true) }}</dd>
              <dt>开始观察</dt>
              <dd>{{ stamp(u.observedSince, true) }}</dd>
              <dt>最近主动活跃</dt>
              <dd>{{ stamp(u.lastActive, true) }}</dd>
              <dt>最近登录</dt>
              <dd>{{ stamp(u.lastLogin, true) }}</dd>
              <dt>最近日历同步</dt>
              <dd>{{ stamp(u.lastCalendar, true) }}</dd>
              <dt>最近助手调用</dt>
              <dd>{{ stamp(u.lastAssistant, true) }}</dd>
              <dt>最近有效会话</dt>
              <dd>{{ stamp(u.lastSession, true) }}</dd>
              <dt>通行密钥</dt>
              <dd>{{ u.keys }} 个</dd>
              <dt>推送设备</dt>
              <dd>{{ u.devices }} 台</dd>
            </dl>
            <div>
              <h3>游戏订阅</h3>
              <p v-if="!Object.keys(u.prefs.games || {}).length" class="hint">没有按游戏订阅</p>
              <p v-for="(rule, id) in u.prefs.games" :key="id">
                <b>{{ gameName(String(id)) }}</b><template v-if="rule.types.length">
                  · {{ rule.types.map((k) => labels[k]).join('、') }}</template
                >
                <small v-if="gameCodeSummary(rule)">{{ gameCodeSummary(rule) }}</small>
                <small v-if="rule.types.length"
                  >开始提醒{{ minutes(rule.before) }} · 截止提醒{{ minutes(rule.last) }}</small
                >
              </p>
              <small v-if="Object.keys(u.prefs.dropRules || {}).length"
                >单场兑换码设置 {{ Object.keys(u.prefs.dropRules || {}).length }} 场</small
              ><small
                >单独开启
                {{ Object.values(u.prefs.overrides || {}).filter(Boolean).length }} 项，单独关闭
                {{ Object.values(u.prefs.overrides || {}).filter((v) => !v).length }} 项</small
              >
              <button class="outline" :disabled="busy" @click="toggle(u)">
                <Bell v-if="u.paused" /><BellOff v-else />{{ u.paused ? '恢复通知' : '暂停通知' }}
              </button>
            </div>
          </div>
        </div>
        <Pager :data="data" @page="changePage" />
      </template>
      <div class="admin-empty" v-else-if="!failure">正在加载账号…</div>
    </section>
    <p class="hint">
      活跃状态仅用于统计。暂停通知只影响邮件和浏览器推送，保留登录、订阅设置和私人日历。
    </p>
  </div>
</template>
