<script setup lang="ts">
import { computed } from 'vue'
import {
  ArrowRight,
  Plus,
  Fingerprint,
  Mail,
  Monitor,
  LogOut,
  CalendarPlus,
  BellRing,
  SlidersHorizontal,
  Check,
  UserRound,
  KeyRound,
} from '@lucide/vue'
import { api, labels, dateLabel } from './api'
import {
  name,
  logo,
  cover,
  signIn,
  me,
  games,
  items,
  selected,
  match,
  completed,
  go,
  tab,
  modal,
  loadMe,
  savePrefs,
  prefs,
  pushToggle,
  run,
  busy,
  logout,
  toast,
} from './store'
import { setup } from './setup'
import { codeSummary } from './codes'
import { drops } from './store'
defineEmits<{ open: [id: string] }>()
function resetCode(id: string) {
  run(async () => {
    const p = prefs()
    if (p.dropRules) delete p.dropRules[id]
    await savePrefs(p)
    toast('已恢复游戏设置')
  })
}
const alertCount = computed(
  () => items.value.filter((e) => !e.cancelled && !e.tentative && !completed(e) && match(e)).length,
)
const count = computed(() => Object.keys(me.value?.prefs.games || {}).length)
function enter() {
  signIn('登录以管理订阅', () => {
    if (selected.value.length) setup(selected.value)
  })
}
function remove(id: string) {
  if (!confirm('取消「' + name(id) + '」的游戏订阅？单独设置的提醒会保留。')) return
  run(async () => {
    const p = prefs()
    delete p.games[id]
    await savePrefs(p)
    toast('已取消订阅')
  })
}
function toggleChanges() {
  run(async () => {
    const p = prefs()
    p.muteChanges = !p.muteChanges
    await savePrefs(p)
    toast(p.muteChanges ? '已关闭日程变更通知' : '已开启日程变更通知')
  })
}
function toggleMail() {
  if (!me.value?.email) {
    signIn('绑定邮箱', () => toast('已绑定，请开启邮件通知'), 'bind')
    return
  }
  run(async () => {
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
  <div class="sky">
    <div>
      <h1>我的订阅</h1>
      <p>
        {{ me?.id ? me.email || '订阅账号 ' + me.id.slice(0, 7) : '先选游戏和提醒方式，保存时再登录。' }}
      </p>
    </div>
    <button v-if="me?.id" class="glass" :disabled="busy" @click="run(logout)"><LogOut />退出登录</button>
    <button v-else class="glass" @click="enter">
      <UserRound />{{ selected.length ? '登录并继续订阅' : '登录查看已有订阅' }}
    </button>
  </div>
  <template v-if="!me?.id">
    <div class="bar titlebar">
      <h2>选择想关注的游戏</h2>
      <span class="muted"
        >{{ new Set(games.map((g) => g.studio)).size }} 家厂商 · {{ games.length }} 款游戏</span
      >
    </div>
    <div class="games">
      <label
        v-for="g in games"
        :key="g.id"
        class="panel game choose"
        :class="{ checked: selected.includes(g.id) }"
      >
        <img :src="cover(g.id)" alt="" /><span class="bar"
          ><img class="icon" :src="logo(g.id)" alt="" /><b>{{ g.name }}</b
          ><input type="checkbox" :value="g.id" v-model="selected"
        /></span>
      </label>
    </div>
    <div class="actions">
      <span class="muted">已选择 {{ selected.length }} 款游戏</span
      ><button class="primary" @click="setup(selected)" :disabled="!selected.length">
        下一步<ArrowRight />
      </button>
    </div>
  </template>
  <template v-else>
    <p class="panel padded" role="status" v-if="me.notificationsPaused">
      管理员已暂停此账号的邮件和浏览器通知。订阅设置仍会保留，私人日历可继续使用。
    </p>
    <nav class="tabs">
      <button
        v-for="(label, k) in { manage: '订阅管理', alerts: '我的提醒 ' + alertCount, keys: '登录方式' }"
        :class="{ active: tab === k }"
        @click="tab = k"
      >
        {{ label }}
      </button>
    </nav>
    <slot v-if="tab === 'alerts'"></slot>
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
            @click="signIn('绑定邮箱', () => toast('验证成功'), 'bind')"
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
        <button class="link" @click="signIn('添加通行密钥', () => toast('已添加通行密钥'), 'add')">
          <Plus />添加通行密钥
        </button>
      </section>
      <aside>
        <section class="panel padded">
          <h2><KeyRound />登录提示</h2>
          <p>至少保留一种登录方式。建议绑定邮箱或添加备用通行密钥，以免更换设备后无法登录。</p>
          <p v-if="!me.smtp">站点暂未启用邮件服务。</p>
        </section>
      </aside>
    </div>
    <div class="layout" v-else>
      <section>
        <h2>
          已订阅游戏 <span class="muted">{{ count }}</span>
        </h2>
        <div v-if="!count" class="panel empty">
          <p>还没有订阅游戏</p>
          <button class="link" @click="setup()"><Plus />添加订阅</button>
        </div>
        <div class="panel padded rule" v-for="(rule, id) in me.prefs.games" :key="id">
          <img class="icon" :src="logo(String(id))" alt="" />
          <div>
            <h3>{{ name(String(id)) }}</h3>
            <p v-if="rule.types.length">{{ rule.types.map((k) => labels[k]).join('、') }}</p>
            <p v-if="rule.codes">前瞻兑换码 · {{ codeSummary(rule.codes) }}</p>
            <small v-if="rule.types.length">{{
              [
                rule.before ? '开始前 ' + rule.before + ' 分钟' : '',
                rule.last ? '结束前 ' + rule.last / 60 + ' 小时' : '',
              ]
                .filter(Boolean)
                .join(' · ') || '不发送定时提醒'
            }}</small>
          </div>
          <div class="buttons">
            <button class="outline" @click="setup([String(id)], true)"><SlidersHorizontal />编辑</button
            ><button class="quiet" @click="remove(String(id))" :disabled="busy">取消订阅</button>
          </div>
        </div>
        <template v-if="Object.keys(me.prefs.dropRules ?? {}).length">
          <h3>单场兑换码提醒</h3>
          <div v-for="(r, id) in me.prefs.dropRules" :key="id" class="setting">
            <span
              ><button class="link" @click="$emit('open', String(id))">
                {{ name(String(id).split('-')[1]) }} ·
                {{ drops.find((d) => d.id === id)?.version }} 前瞻</button
              ><small>{{ codeSummary(r) || '本场关闭' }}</small></span
            >
            <button class="quiet" :disabled="busy" @click="resetCode(String(id))">恢复游戏设置</button>
          </div>
        </template>
      </section>
      <aside>
        <section class="panel padded">
          <h2>通知渠道</h2>
          <label class="setting"
            ><Monitor /><span>浏览器通知<small>当前设备</small></span
            ><input
              class="switch"
              type="checkbox"
              :checked="me.push"
              :disabled="busy"
              @click.prevent="run(() => pushToggle(!me?.push))"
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
          <button class="setting" @click="modal = 'calendar'">
            <CalendarPlus /><span
              >日历订阅<small>{{ me.calendar ? '管理私人链接' : '同步到常用日历' }}</small></span
            ><ArrowRight />
          </button>
        </section>
      </aside>
    </div>
  </template>
</template>
