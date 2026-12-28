<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowUpRight, Bell, Check, Copy, Gift, ChevronRight } from '@lucide/vue'
import { api, dateLabel, type CodeDrop } from './api'
import {
  busy,
  me,
  shortName,
  logo,
  guestCodeMarks,
  markGuestCode,
  pendingCodeSettings,
  prefs,
  savePrefs,
  run,
  signIn,
  toast,
  go,
} from './store'
import { codeState, codeExpiry, codeSummary, emptyCodes, hasCodeRule } from './codes'
import CodeOptions from './CodeOptions.vue'
const props = defineProps<{ drop: CodeDrop; now: number; compact?: boolean }>()
const emit = defineEmits<{ open: [id: string] }>()
const state = computed(() => codeState(props.drop, props.now))
const available = computed(() => state.value === '已公布')
const marks = computed(() => (me.value?.id ? (me.value.codeMarks ?? {}) : guestCodeMarks.value))
const codes = computed(() => props.drop.codes.filter((c) => !c.revoked))
const count = computed(() => codes.value.filter((c) => marks.value[c.id]).length)
const copied = ref('')
const expanded = ref(!props.compact && pendingCodeSettings.value === props.drop.id)
if (expanded.value) pendingCodeSettings.value = ''
const current = computed(
  () => me.value?.prefs?.dropRules?.[props.drop.id] ?? me.value?.prefs?.games[props.drop.game]?.codes,
)
const override = computed(() => !!me.value?.prefs?.dropRules?.[props.drop.id])
const edit = ref({ ...emptyCodes(), ...current.value })
watch(
  [current, () => props.drop.id],
  () => {
    if (!expanded.value) edit.value = { ...emptyCodes(), ...current.value }
  },
  { immediate: true },
)
function options() {
  if (!me.value?.id) {
    const id = props.drop.id
    signIn('登录后设置本场兑换码提醒', () => {
      pendingCodeSettings.value = id
    })
    return
  }
  expanded.value = !expanded.value
  edit.value = { ...emptyCodes(), ...current.value }
}
function commit(reset = false) {
  run(async () => {
    const p = prefs()
    p.dropRules ??= {}
    if (reset) delete p.dropRules[props.drop.id]
    else p.dropRules[props.drop.id] = { ...edit.value }
    await savePrefs(p)
    expanded.value = false
    toast(reset ? '已恢复游戏订阅设置' : '本场兑换码设置已保存')
  })
}
async function copy(id: string, value: string) {
  try {
    await navigator.clipboard.writeText(value)
    copied.value = id
    toast('兑换码已复制')
  } catch {
    toast('浏览器无法自动复制，请长按或选中口令手动复制')
  }
}
function mark(id: string) {
  const done = !marks.value[id]
  if (!me.value?.id) {
    markGuestCode(id, done)
    return
  }
  run(async () => {
    const account = me.value!
    await api('me/code-marks/' + id, 'PUT', { done })
    account.codeMarks ??= {}
    account.codeMarks[id] = done
    toast(done ? '已标记为已兑换，停止这条提醒' : '已撤销兑换标记')
  })
}
</script>
<template>
  <section class="code-card" :class="{ panel: compact }">
    <header class="bar">
      <button v-if="compact" class="code-title" @click="emit('open', drop.id)">
        <img class="icon" :src="logo(drop.game)" alt="" /><span
          >{{ shortName(drop.game) }} · {{ drop.version }} <span class="title-lock">前瞻兑换码</span
          ><small>国服 · {{ state }} · 已兑换 {{ count }} / {{ codes.length }}</small></span
        >
        <ChevronRight />
      </button>
      <h3 v-else><Gift />前瞻兑换码</h3>
      <span class="tag" :class="available ? 'green' : 'grey'">{{
        compact ? codes.length + ' 条' : state
      }}</span>
    </header>
    <p class="hint">{{ codeExpiry(drop, now) }}</p>
    <div class="code-entries" :class="{ grouped: compact && codes.length > 1 }">
      <div
        class="code-entry"
        v-for="gift in compact ? codes : drop.codes"
        :key="gift.id"
        :class="{ used: marks[gift.id] || gift.revoked }"
      >
        <div class="gift">
          <span
            class="tag green fresh"
            v-if="
              available &&
              !marks[gift.id] &&
              !gift.revoked &&
              now - (gift.released || gift.found) * 1000 < 3600000
            "
            >新</span
          ><b>{{ gift.value }}</b
          ><small v-if="gift.reward">{{ gift.reward }}</small
          ><small v-if="!compact"
            >{{ dateLabel(gift.released || gift.found) }} {{ gift.released ? '公布' : '首次收录' }} ·
            本地时间</small
          >
        </div>
        <span class="tag grey" v-if="gift.revoked">已撤回</span>
        <div class="tools" v-else-if="available">
          <button class="mark" :disabled="busy" :aria-pressed="!!marks[gift.id]" @click="mark(gift.id)">
            <Check />{{ marks[gift.id] ? '已兑换 · 撤销' : '标记已兑换' }}
          </button>
          <button
            :class="marks[gift.id] ? 'outline' : 'primary'"
            :aria-label="'复制 ' + gift.value"
            @click="copy(gift.id, gift.value)"
          >
            <Copy />{{ copied === gift.id ? '已复制' : '复制' }}
          </button>
        </div>
        <small v-else-if="marks[gift.id]">已标记兑换</small>
      </div>
    </div>
    <button v-if="compact" class="link more-codes" @click="emit('open', drop.id)">
      查看来源及本场提醒<ChevronRight />
    </button>
    <template v-else>
      <small v-if="!me?.id && available">兑换标记保存在当前设备。登录后可使用账号标记并设置提醒。</small>
      <details class="proof">
        <summary>官方来源 · {{ drop.sources.length }} 份</summary>
        <small v-if="drop.checked">最近核对 {{ dateLabel(drop.checked) }} · 本地时间</small>
        <div v-for="s in drop.sources" :key="s.key">
          <a v-if="s.url" :href="s.url" rel="noopener noreferrer" target="_blank"
            >{{ s.label }} <ArrowUpRight /></a
          ><b v-else>{{ s.label }}</b>
          <small
            >{{ s.method || '官方公告' }} · {{ s.key.startsWith('comment-') ? '回顾帖发布于 ' : ''
            }}{{ dateLabel(s.at) }}</small
          >
          <blockquote v-if="s.evidence">{{ s.evidence }}</blockquote>
        </div>
      </details>
      <div v-if="available || state === '即将开播' || state === '等待发码' || override">
        <button class="outline wide" :aria-expanded="expanded" @click="options">
          <Bell />{{ expanded ? '收起设置' : hasCodeRule(current) ? '编辑本场提醒' : '本场兑换码提醒' }}
        </button>
        <small v-if="!expanded && current"
          >{{ override ? '本场单独设置' : '跟随游戏订阅' }} ·
          {{ codeSummary(current) || '已关闭' }}</small
        >
        <template v-if="expanded">
          <CodeOptions v-model="edit" />
          <p v-if="!me?.prefs?.email && !me?.push" class="hint">
            如需接收提醒，请在「我的订阅」开启浏览器或邮件通知。
          </p>
          <p v-if="edit.calendar && !me?.calendar" class="hint">请在「我的订阅」生成私人日历链接。</p>
          <div class="actions">
            <button v-if="override" :disabled="busy" class="link" @click="commit(true)">
              恢复游戏设置</button
            ><button class="primary" :disabled="busy" @click="commit()">保存本场设置</button>
          </div>
        </template>
        <button v-if="me?.id" class="link more-codes" @click="go('/subscriptions')">
          管理通知渠道 <ChevronRight />
        </button>
      </div>
    </template>
  </section>
</template>
<style scoped>
.code-card {
  padding: 18px 0;
  margin: 16px 0;
  border-block: 1px solid var(--line);
}
.code-card.panel {
  padding: 19px 22px;
  margin: 0 0 18px;
}
.code-title {
  justify-content: flex-start;
  text-align: left;
  font-size: 15px;
  font-weight: 650;
  gap: 11px;
  min-width: 0;
}
.fresh {
  margin-right: 7px;
  vertical-align: 2px;
}
.title-lock {
  white-space: nowrap;
}
@media (min-width: 760px) {
  .grouped {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
    gap: 12px;
    margin-top: 16px;
  }
  .grouped .code-entry {
    background: var(--soft);
    border-radius: 13px;
    border: 1px solid var(--line);
    padding: 15px 16px 12px;
    align-content: space-between;
  }
  .grouped .gift {
    flex-basis: 100%;
    overflow-wrap: anywhere;
  }
  .grouped .tools {
    justify-content: space-between;
  }
}
.code-card h3 {
  margin: 0;
}
.code-card .hint {
  margin: 12px 0;
}
.code-entry,
.tools {
  display: flex;
  align-items: center;
  gap: 12px;
}
.code-entry {
  flex-wrap: wrap;
  border-top: 1px solid var(--line);
  padding: 13px 0;
}
.gift {
  flex: 1;
  min-width: 140px;
}
.gift b {
  font:
    650 16px/1.5 ui-monospace,
    monospace;
  letter-spacing: 0.045em;
  overflow-wrap: anywhere;
  user-select: all;
}
.used b {
  color: var(--muted);
  text-decoration: line-through;
}
.tools {
  flex: auto;
  justify-content: flex-end;
}
.tools button {
  font-size: 12.5px;
  min-height: 34px;
}
.tools svg {
  width: 15px;
  height: 15px;
}
.tools .mark {
  color: var(--muted);
  gap: 4px;
}
.mark[aria-pressed='true'] {
  color: var(--accent);
}
.more-codes {
  margin-top: 12px;
  font-size: 13px;
}
.proof {
  font-size: 13px;
  margin: 12px 0;
}
.proof div {
  padding: 12px 0;
}
.proof a {
  color: var(--accent);
}
@media (max-width: 560px) {
  .code-title span {
    flex: 1;
  }
  .panel .bar > .tag {
    display: none;
  }
  .tools {
    width: 100%;
    justify-content: space-between;
  }
  .code-card.panel {
    padding: 16px;
  }
  .code-title {
    flex: 1;
    font-size: 14px;
  }
}
</style>
