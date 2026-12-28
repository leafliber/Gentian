<script setup lang="ts">
import SelectMenu from '../SelectMenu.vue'
import { ref } from 'vue'
import { Search, ChevronDown, ChevronUp, BellOff, Bell, Users, RotateCcw } from '@lucide/vue'
import { choicesFor } from '../store'
import { labels } from '../api'
import { codeSummary } from '../codes'
import { useResource, status, busy, change, stamp, gameName, type Page, type UserRow } from './manage'
import Pager from './Pager.vue'
const channels: Record<string, string> = {
  email: '邮件提醒',
  push: '浏览器推送',
  calendar: '私人日历',
  paused: '通知已暂停',
}
const channelChoices = choicesFor(channels, '全部账号')
const search = ref(''),
  q = ref(''),
  channel = ref(''),
  page = ref(1),
  selected = ref('')
const { data, failure } = useResource<Page<UserRow>>(
  () => 'users?' + new URLSearchParams({ channel: channel.value, q: q.value, page: String(page.value) }),
)
function reset() {
  search.value = ''
  apply('')
}
function changePage(n: number) {
  page.value = n
  selected.value = ''
  window.scrollTo({ top: 0 })
}
function apply(filter: string) {
  channel.value = filter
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
      <div class="admin-tools">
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
        <button class="quiet" @click="reset"><RotateCcw />重置</button>
      </div>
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
            <span
              >{{ Object.keys(u.prefs.games || {}).length }} 款游戏<small
                >单项设置 {{ Object.keys(u.prefs.overrides || {}).length }} 条</small
              ></span
            >
            <span class="user-channels">{{
              [u.prefs.email ? '邮件' : '', u.devices ? '推送' : '', u.calendar ? '日历' : '']
                .filter(Boolean)
                .join(' · ') || '未开通渠道'
            }}</span>
            <span class="admin-tag" :class="u.paused ? 'retry' : 'ai'">{{
              u.paused ? '通知已暂停' : '正常'
            }}</span>
            <ChevronUp v-if="selected === u.id" /><ChevronDown v-else />
          </button>
          <div v-if="selected === u.id" class="account-detail">
            <dl class="admin-info">
              <dt>用户 ID</dt>
              <dd>{{ u.id }}</dd>
              <dt>注册时间</dt>
              <dd>{{ stamp(u.created, true) }}</dd>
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
                <small v-if="rule.codes">前瞻兑换码 · {{ codeSummary(rule.codes) }}</small>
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
    <p class="hint">邮箱已脱敏。暂停通知只影响邮件和浏览器推送，保留登录、订阅设置和私人日历。</p>
  </div>
</template>
