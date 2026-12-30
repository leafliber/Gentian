<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ArrowDown, ArrowRight, ShieldCheck, Check, LockKeyhole } from '@lucide/vue'
import {
  api,
  dateLabel,
  errMessage,
  labels,
  type Kind,
  type Cycle,
  type Rule,
  type Routine,
  type CodeCategory,
  type CodeRule,
} from './api'
import {
  activeChannels,
  me,
  go,
  busy,
  run,
  loadMe,
  toast,
  routeSearch,
  page,
  games,
  logo,
  name,
} from './store'
import { cycleReset, reminderText } from './tasks'
import TaskClock from './TaskClock.vue'
import { permissions, describeBriefing, type BriefingSettings } from './assistant'
import CodeOptions from './CodeOptions.vue'
import { codeNames, codeSummary, gameCodeRule, hasCodeRule } from './codes'
interface Consent {
  writes: string[]
  request: string
  name: string
  redirect: string
  mayWrite: boolean
}
interface BriefReview {
  client: string
  expires: number
  briefing: { before: BriefingSettings; after: BriefingSettings }
}
interface Draft {
  drop?: { version: string; start: string; end: string }
  client: string
  expires: number
  granted: boolean
  scopes: string[]
  cycle?: Cycle
  routine: Routine
  before: Rule
  after: Rule
  edit: { game: string; task?: string; kind?: Kind; category?: CodeCategory; enable: boolean }
}
const approval = page.value === '/oauth/authorize'
const draftPath =
  'me/drafts/' + encodeURIComponent(new URLSearchParams(routeSearch.value).get('id') || 'missing')
const consent = ref<Consent>(),
  draft = ref<Draft>(),
  failure = ref('')
const selected = ref(games.value.filter((g) => !!me.value?.prefs.games[g.id]).map((g) => g.id))
const brief = ref<BriefReview>()
const writes = ref<string[]>([])
const codes = ref<CodeRule>()
const extending = computed(() =>
  permissions
    .filter((p) => draft.value?.scopes?.includes(p.scope))
    .map((p) => p.name)
    .join('、'),
)
const invalidCodes = computed(() => codes.value && !hasCodeRule(codes.value))
const optional = computed(() =>
  permissions.filter((p) =>
    p.scope === 'completion:write' ? consent.value?.mayWrite : consent.value?.writes?.includes(p.scope),
  ),
)
const grant = ref(false),
  reminder = ref('')
const changed = computed(
  () =>
    draft.value?.cycle &&
    draft.value.edit.enable &&
    reminder.value !== draft.value.after.tasks?.[draft.value.cycle.id],
)
const account = computed(() => me.value?.email || '账号 ' + me.value?.id.slice(0, 7))
function describe(d: Draft, r: Rule, after = false) {
  const c = d.cycle
  if (c)
    return reminderText(
      after && d.edit.enable ? reminder.value : r.tasks?.[c.id],
      c.days === 7,
      d.routine,
    ) === '未订阅'
      ? '未订阅'
      : '已订阅 · ' +
          reminderText(
            after && d.edit.enable ? reminder.value : r.tasks?.[c.id],
            c.days === 7,
            d.routine,
          )
  if (d.edit.kind === 'code')
    return (
      codeSummary(
        after && codes.value ? codes.value : gameCodeRule(r, d.edit.category),
        d.edit.category,
      ) || '未订阅'
    )
  return r.types?.includes(d.edit.kind!)
    ? '已订阅 · ' +
        [r.before ? '开始前 ' + r.before + ' 分钟' : '', r.last ? '结束前 ' + r.last + ' 分钟' : '']
          .filter(Boolean)
          .join('、')
          .replace(/^$/, '不提醒')
    : '未订阅'
}
onMounted(async () => {
  try {
    if (approval)
      consent.value = await api<Consent>('me/assistants/review', 'POST', {
        query: routeSearch.value.slice(1),
      })
    else {
      const d = await api<Draft | BriefReview>(draftPath)
      if ('briefing' in d) {
        brief.value = d
        return
      }
      draft.value = d
      const rule = gameCodeRule(d.after, d.edit.category)
      if (d.edit.kind === 'code' && d.edit.enable && rule) codes.value = { ...rule }
      reminder.value = d.after.tasks?.[d.cycle?.id ?? ''] || ''
    }
  } catch (e) {
    failure.value = errMessage(e)
  }
})
function decide(approve: boolean) {
  run(async () => {
    if (consent.value) {
      const result = await api<{ location: string }>('me/assistants/consent', 'POST', {
        request: consent.value.request,
        games: selected.value,
        writable: writes.value.includes('completion:write'),
        writes: writes.value.filter((k) => k !== 'completion:write'),
        approve,
      })
      location.replace(result.location)
    } else {
      await api(draftPath, 'POST', {
        approve,
        allowGame: grant.value,
        codes: approve ? codes.value : undefined,
        reminder: changed.value ? reminder.value : undefined,
      })
      if (brief.value) {
        go('/subscriptions/ai?tab=briefing', true)
        toast(approve ? '简报偏好已保存，请在助手中同步计划' : '已取消简报调整')
        return
      }
      if (approve) await loadMe()
      go(approve && draft.value?.cycle ? '/subscriptions/tasks' : '/subscriptions/ai', true)
      toast(approve ? '订阅已更新' : '已取消，原订阅保持不变')
    }
  })
}
</script>
<template>
  <section class="panel review">
    <div class="inline">
      <img src="/mark.svg" alt="" /> Gentian <ArrowRight />
      {{ consent?.name || brief?.client || draft?.client || 'AI 助手' }}
    </div>
    <h1>{{ approval ? '确认助手访问范围' : brief ? '确认简报偏好' : '确认订阅调整' }}</h1>
    <p>{{ account }}</p>
    <p v-if="failure" role="alert">
      {{ failure }} <button class="link" @click="go('/subscriptions/ai')">返回助手管理</button>
    </p>
    <template v-else-if="consent">
      <div class="info">
        <LockKeyhole />
        请核对发起连接的客户端和回调地址。名称由客户端提供，仅确认你刚才发起的请求。<small>{{
          consent.redirect
        }}</small>
      </div>
      <h2>允许访问哪些游戏？</h2>
      <div class="choices">
        <label v-for="g of games" :key="g.id"
          ><img :src="logo(g.id)" alt="" /><span>{{ g.name }}</span
          ><input type="checkbox" :value="g.id" v-model="selected"
        /></label>
      </div>
      <div class="setting">
        <ShieldCheck /><span
          >查看订阅和预览调整<small
            >可读取所选游戏的日程、任务、兑换状态、变动和简报偏好。调整订阅和简报需在站内另行确认。</small
          ></span
        ><Check />
      </div>
      <template v-if="optional.length">
        <h2 class="bar">
          可选写入权限 <small>已选 {{ writes.length }} / {{ optional.length }}</small>
        </h2>
        <p class="hint">默认全部关闭。只读连接也能查询简报、预览订阅调整。</p>
        <label v-for="p in optional" :key="p.scope" class="setting">
          <span
            >{{ p.name }}<small>{{ p.hint }}</small></span
          >
          <input type="checkbox" class="switch" v-model="writes" :value="p.scope" :aria-label="p.name" />
        </label>
      </template>
      <p class="hint">
        授权有效期 90 天，可在「AI 助手」逐项撤权或断开。不会共享登录凭据和私人日历地址。
      </p>
    </template>
    <template v-else-if="brief">
      <p class="info">
        偏好适用于当前账号的所有助手，每个连接仍只可查看已授权的游戏。保存后，请在助手里创建或更新定时计划。
      </p>
      <div class="diff">
        <small>当前设置</small>
        <div>
          <div v-for="line in describeBriefing(brief.briefing.before)" :key="line">{{ line }}</div>
        </div>
        <ArrowDown /><small>确认后</small
        ><b
          ><span v-for="line in describeBriefing(brief.briefing.after)" :key="line">{{ line }}</span></b
        >
      </div>
      <p class="hint">{{ dateLabel(brief.expires) }} 前有效。不会更改邮件、浏览器或日历提醒。</p>
    </template>
    <template v-else-if="draft">
      <h2>
        {{ name(draft.edit.game) }} ·
        {{
          draft.edit.kind === 'code'
            ? codeNames[draft.edit.category ?? 'live']
            : draft.cycle?.title || labels[draft.edit.kind!]
        }}
      </h2>
      <p v-if="draft.drop" class="info">
        仅限 {{ draft.drop.version }} 版本前瞻{{
          draft.drop.start ? ' · ' + draft.drop.start.replace('T', ' ') : ''
        }}。本场设置优先于整款游戏，不影响其他场次。
      </p>
      <p v-else-if="draft.edit.kind === 'code'" class="info">
        {{
          draft.edit.category && draft.edit.category !== 'live'
            ? '只修改这一类兑换码的订阅，官方和社区新码合并提醒。'
            : '适用于本游戏各场前瞻，已单独设置的场次保留原选择。'
        }}
      </p>
      <CodeOptions v-if="codes" v-model="codes" :category="draft.edit.category" compact />
      <p v-if="invalidCodes" role="alert">请至少保留一种发码订阅方式。</p>
      <p v-if="draft.cycle">{{ cycleReset(draft.cycle) }} · 北京时间</p>
      <div class="diff">
        <small>当前设置</small><b>{{ describe(draft, draft.before) }}</b> <ArrowDown /><small
          >确认后</small
        ><b>{{ describe(draft, draft.after, true) }}</b>
        <TaskClock
          v-if="draft.cycle && draft.edit.enable"
          :weekly="draft.cycle.days === 7"
          :settings="draft.routine"
          :label="draft.cycle.title"
          v-model="reminder"
        />
      </div>
      <p v-if="draft.cycle">
        提醒时区 {{ draft.routine.zone || 'Asia/Shanghai' }} ·
        {{ draft.routine.calendar && me?.calendar ? '同步到私人日历' : '未同步到私人日历' }}
      </p>
      <p v-else-if="draft.edit.kind !== 'code'">
        提前提醒设置适用于本游戏的所有已订阅日程。{{
          me?.calendar ? '已连接私人日历。' : '未连接私人日历。'
        }}
      </p>
      <p class="info">
        {{
          me?.notificationsPaused
            ? '账号已暂停主动通知'
            : activeChannels
              ? '接收渠道 · ' + activeChannels
              : '尚未启用通知。确认后可点头像，在「接收设置」中开启。'
        }}
      </p>
      <label v-if="!draft.granted" class="setting"
        ><span
          >同时授权此助手访问这款游戏<small
            >{{
              extending ? '此游戏也将允许该连接写入' + extending + '。' : ''
            }}不勾选时仅修改订阅，当前授权范围不变。</small
          ></span
        ><input type="checkbox" class="switch" v-model="grant"
      /></label>
      <p class="hint">{{ dateLabel(draft.expires) }} 前有效，确认前不会更改订阅。</p>
    </template>
    <div v-else role="status"><span class="spinner" />正在核对请求…</div>
    <div class="bar" v-if="draft || consent || brief">
      <button class="outline" :disabled="busy" @click="decide(false)">
        {{ approval ? '拒绝' : '取消调整' }}
      </button>
      <button
        class="primary"
        :disabled="busy || invalidCodes || (approval && !selected.length)"
        @click="decide(true)"
      >
        <span v-if="busy" class="spinner" />{{
          approval ? (writes.length ? '允许连接' : '只读连接') : brief ? '保存简报偏好' : '确认订阅调整'
        }}
      </button>
    </div>
  </section>
</template>
<style scoped>
.review {
  max-width: 670px;
  padding: clamp(16px, 4vw, 36px);
  margin: auto;
  overflow-wrap: anywhere;
}
.review h1 {
  font-size: 24px;
  margin-top: 14px;
}
.review h2 {
  font-size: 16px;
  margin: 18px 0 12px;
}
.inline {
  color: var(--accent);
  font-weight: 600;
}
.inline img,
.choices img {
  width: 29px;
  border-radius: 8px;
}
.choices {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.choices label,
.info,
.diff {
  padding: 12px;
  background: var(--soft);
  border-radius: 12px;
}
.choices label {
  margin: 0;
  display: flex;
  align-items: center;
  font-size: 13px;
  gap: 8px;
  cursor: pointer;
}
.choices label:has(input:checked) {
  background: var(--tint);
  outline: 1px solid var(--accent);
}
.choices span {
  flex: 1;
}
.info {
  color: var(--text);
  font-size: 13px;
}
.diff {
  display: grid;
  justify-items: start;
  gap: 10px;
}
.diff b span {
  display: block;
}
.diff b:last-of-type,
.diff svg {
  color: var(--accent);
}
.review .bar {
  margin-top: 20px;
}
@media (max-width: 470px) {
  .choices {
    grid-template-columns: 1fr;
  }
  .choices label {
    padding: 8px 12px;
  }
}
</style>
