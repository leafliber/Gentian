<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  ArrowLeft,
  ArrowRight,
  Bot,
  Plus,
  Fingerprint,
  Mail,
  Monitor,
  LogOut,
  CalendarPlus,
  BellRing,
  ArrowUpRight,
  KeyRound,
} from '@lucide/vue'
import { api, dateLabel } from './api'
import {
  me,
  go,
  tab,
  loadMe,
  savePrefs,
  prefs,
  pushToggle,
  pushSupported,
  pushAllowed,
  run,
  busy,
  logout,
  toast,
  routeSearch,
} from './store'
import { calendarLinks, calendarPage, loginPage } from './setup'

const supportsPush = pushSupported()
const native = computed(() => calendarLinks(me.value?.calendar || '')?.native)
const back = computed(() => {
  const from = new URLSearchParams(routeSearch.value).get('from')
  return from === 'tasks'
    ? '/subscriptions/tasks'
    : from === 'alerts'
      ? '/subscriptions?tab=alerts'
      : '/subscriptions'
})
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
    toast(p.email ? '已开启邮件通知' : '已关闭邮件通知')
  })
}
function detach(path: string) {
  if (!confirm(path === 'email' ? '确认解绑邮箱？邮件通知也会关闭。' : '确认移除此通行密钥？')) return
  run(async () => {
    await api('me/' + path, 'DELETE')
    await loadMe()
  })
}
</script>

<template>
  <template v-if="me?.id">
    <button class="quiet" @click="go(back)"><ArrowLeft />返回我的订阅</button>
    <div class="bar account-head">
      <div>
        <h1>{{ tab === 'keys' ? '账号与登录' : '接收设置' }}</h1>
        <p v-if="tab === 'keys'">{{ me.email || '订阅账号 ' + me.id.slice(0, 7) }}</p>
        <p v-else>设置自动保存。邮件和日历对整个账号生效，浏览器推送只影响本机。</p>
      </div>
      <button v-if="tab === 'keys'" class="quiet" :disabled="busy" @click="run(logout)">
        <LogOut />退出登录
      </button>
    </div>
    <p v-if="me.notificationsPaused" class="panel padded" role="status">
      管理员已暂停此账号的邮件和浏览器通知。订阅设置仍会保留，私人日历可继续使用。
    </p>
    <div v-if="tab === 'keys'" class="layout">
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
        <button
          v-if="me.email && me.smtp && !me.prefs.email && !me.notificationsPaused"
          class="link"
          :disabled="busy"
          @click="toggleMail"
        >
          <BellRing />开启邮件通知
        </button>
        <div v-for="(key, i) in me.keys" :key="key.id" class="setting">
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
    <div class="layout" v-else>
      <section class="panel padded">
        <h2>通知方式</h2>
        <p v-if="updating" role="status" class="inline"><span class="spinner" />{{ updating }}</p>
        <div v-if="!me.email && me.smtp" class="setting">
          <Mail /><span>邮件通知<small>绑定邮箱后可开启</small></span>
          <button class="link" :disabled="busy" @click="toggleMail">绑定邮箱</button>
        </div>
        <label class="setting" v-else>
          <Mail /><span
            >邮件通知<small>{{
              !me.smtp
                ? me.prefs.email
                  ? '邮件暂不可用，已保留开启偏好'
                  : '站点暂未启用邮件服务'
                : me.email || '绑定邮箱后可开启'
            }}</small></span
          >
          <input
            aria-label="邮件通知"
            class="switch"
            type="checkbox"
            :checked="me.prefs.email"
            :disabled="busy || (!me.smtp && !me.prefs.email)"
            @click.prevent="toggleMail"
          />
        </label>
        <label class="setting">
          <Monitor /><span
            >本机浏览器推送<small>{{
              !supportsPush
                ? '当前浏览器不支持推送'
                : me.push && !pushAllowed
                  ? '浏览器未允许通知，请检查网站权限'
                  : '仅此设备，首次开启需允许浏览器通知'
            }}</small>
            <small v-if="me.otherPush">其他设备已登记推送，不受本机开关影响。</small></span
          >
          <input
            aria-label="本机浏览器推送"
            class="switch"
            type="checkbox"
            :checked="me.push"
            :disabled="busy || (!supportsPush && !me.push)"
            @click.prevent="
              updateChannel(me.push ? '正在关闭推送…' : '正在连接推送服务…', () => pushToggle(!me?.push))
            "
          />
        </label>
        <label class="setting">
          <BellRing /><span
            >日程变更通知<small
              >日程改期、取消或恢复时，通过已开启的渠道通知。已完成和已关闭提醒的日程除外。</small
            ></span
          >
          <input
            aria-label="日程变更通知"
            class="switch"
            type="checkbox"
            :checked="!me.prefs.muteChanges"
            :disabled="busy"
            @click.prevent="toggleChanges"
          />
        </label>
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
        <button class="panel padded assistant" @click="go('/subscriptions/ai')">
          <Bot />AI 助手与简报<ArrowRight />
        </button>
      </aside>
    </div>
  </template>
</template>
<style scoped>
.account-head {
  margin: 10px 0 20px;
  align-items: flex-start;
}
.account-head > div {
  min-width: 0;
}
.account-head .quiet {
  flex: none;
}
.assistant {
  color: var(--accent);
  font-weight: 550;
  justify-content: flex-start;
}
.assistant svg:last-child {
  margin-left: auto;
}
.setting .link {
  flex: none;
}
.account-head p {
  margin: 4px 0;
  color: var(--muted);
  overflow-wrap: anywhere;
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
</style>
