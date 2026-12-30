<script setup lang="ts">
import { computed } from 'vue'
import {
  ArrowUpRight,
  Bell,
  Check,
  Circle,
  CircleCheck,
  Copy,
  CopyPlus,
  Gift,
  ChevronRight,
  Clock3,
  BadgeCheck,
} from '@lucide/vue'
import { dateLabel, type CodeDrop } from './api'
import { busy, me, shortName, logo, cover, marks, go } from './store'
import {
  codeState,
  codeDeadline,
  codeExpiry,
  codeSummary,
  hasCodeRule,
  gameCodeRule,
  codeNames,
  sourceLabel,
} from './codes'
import { countdown } from './agenda'
import { useRedemption } from './redemption'
import { dropSetup, gameCodesSetup } from './setup'
const props = defineProps<{ drop: CodeDrop; now: number; featured?: boolean }>()
const emit = defineEmits<{ open: [id: string] }>()
const state = computed(() => codeState(props.drop, props.now))
const available = computed(() => state.value === '已公布')
const codes = computed(() => props.drop.codes.filter((c) => !c.revoked))
const remaining = computed(() => codes.value.filter((c) => !marks.value[c.id]))
const until = computed(() => {
  const end = props.drop.end
  return available.value && !props.drop.conflict && end && end.length > 10 ? Date.parse(end) : 0
})
function copyRemaining() {
  const values = remaining.value.map((c) => c.value)
  if (values.length) copy(props.drop.id, values.join('\n'), values.length)
}
const { copy, mark, copied } = useRedemption()
const current = computed(
  () =>
    (props.drop.category ? undefined : me.value?.prefs?.dropRules?.[props.drop.id]) ??
    gameCodeRule(me.value?.prefs.games[props.drop.game], props.drop.category),
)
const override = computed(() => !props.drop.category && !!me.value?.prefs?.dropRules?.[props.drop.id])
</script>
<template>
  <section class="code-card" :class="{ panel: featured }">
    <template v-if="featured">
      <header class="feature-head">
        <img :src="cover(drop.game)" class="art" alt="" />
        <div class="identity">
          <img class="icon" :src="logo(drop.game)" alt="" />
          <div>
            <h2>{{ shortName(drop.game) }} · {{ drop.version }} 版本前瞻</h2>
            <div class="tracking">
              已标记 {{ codes.length - remaining.length }} / {{ codes.length }} 个
            </div>
          </div>
        </div>
        <div class="expiry">
          <strong v-if="until"><Clock3 />距截止 {{ countdown(until, now) }}</strong>
          <span>{{ codeDeadline(drop, now) }}</span>
        </div>
      </header>
      <div class="bar batch">
        <b>待兑换 {{ remaining.length }} 个</b>
        <button v-if="remaining.length > 1" class="link" @click="copyRemaining">
          <Check v-if="copied === drop.id" /><CopyPlus v-else />
          {{ copied === drop.id ? '已复制' : '复制全部待兑换码' }}
        </button>
      </div>
    </template>
    <template v-else>
      <header class="bar">
        <h3><Gift />{{ codeNames[drop.category ?? 'live'] }}</h3>
        <span class="tag" :class="available ? 'green' : 'grey'">{{ state }}</span>
      </header>
      <p class="hint">{{ codeExpiry(drop, now) }}</p>
    </template>
    <div class="code-entries">
      <div
        class="code-entry"
        v-for="gift in featured ? codes : drop.codes"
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
          ><small v-if="!featured"
            >{{ dateLabel(gift.released || gift.found) }} {{ gift.released ? '公布' : '首次收录' }} ·
            本地时间</small
          >
        </div>
        <span class="tag grey" v-if="gift.revoked">已撤回</span>
        <div class="tools" v-else-if="available">
          <button
            :class="marks[gift.id] ? 'outline' : 'primary'"
            :aria-label="'复制 ' + gift.value"
            @click="copy(gift.id, gift.value)"
          >
            <Check v-if="copied === gift.id" /><Copy v-else />{{
              copied === gift.id ? '已复制' : '复制'
            }}
          </button>
          <button
            class="mark"
            :disabled="busy"
            :aria-pressed="!!marks[gift.id]"
            :aria-label="(marks[gift.id] ? '撤销兑换标记 ' : '标记已兑换 ') + gift.value"
            @click="mark(gift.id)"
          >
            <CircleCheck v-if="marks[gift.id]" /><Circle v-else />{{
              marks[gift.id] ? '已兑 · 撤销' : '标记已兑'
            }}
          </button>
        </div>
        <small v-else-if="marks[gift.id]">已标记兑换</small>
      </div>
    </div>
    <div v-if="featured" class="code-foot">
      <button class="source" @click="emit('open', drop.id)">
        <BadgeCheck />官方来源<template v-if="drop.checked">
          · {{ dateLabel(drop.checked) }} 核对</template
        ><ChevronRight />
      </button>
      <button class="link" @click="go(dropSetup(drop.id))">
        <Bell />{{ hasCodeRule(current) || override ? '编辑本场提醒' : '本场提醒' }}
      </button>
    </div>
    <template v-else>
      <small v-if="!me?.id && available">兑换标记保存在当前设备。登录后可使用账号标记并设置提醒。</small>
      <details class="proof">
        <summary>{{ sourceLabel(drop) }} · {{ drop.sources.length }} 份</summary>
        <small v-if="drop.checked">最近核对 {{ dateLabel(drop.checked) }} · 本地时间</small>
        <div v-for="s in drop.sources" :key="s.key">
          <a v-if="s.url" :href="s.url" rel="noopener noreferrer" target="_blank"
            >{{ s.label }} <ArrowUpRight /></a
          ><b v-else>{{ s.label }}</b>
          <small
            >{{ s.origin ? s.origin + ' · ' : '' }}{{ s.method || '官方公告' }} ·
            {{ s.community ? '首次收录于 ' : s.key.startsWith('comment-') ? '回顾帖发布于 ' : ''
            }}{{ dateLabel(s.at) }}</small
          >
          <blockquote v-if="s.evidence">{{ s.evidence }}</blockquote>
        </div>
      </details>
      <div v-if="available || state === '即将开播' || state === '等待发码' || override">
        <button
          v-if="drop.category"
          class="outline wide"
          @click="go(gameCodesSetup(drop.game, drop.category))"
        >
          <Bell />{{ hasCodeRule(current) ? '编辑' : '设置' }}{{ codeNames[drop.category] }}提醒
        </button>
        <button v-else class="outline wide" @click="go(dropSetup(drop.id))">
          <Bell />{{ hasCodeRule(current) || override ? '编辑本场提醒' : '本场兑换码提醒' }}
        </button>
        <small v-if="current">
          {{ override ? '本场单独设置' : '跟随游戏订阅' }} ·
          {{ codeSummary(current, drop.category) || '已关闭' }}
        </small>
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
  padding: 0 22px;
  margin: 0;
  min-width: 0;
}
.feature-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  position: relative;
  isolation: isolate;
  overflow: hidden;
  border-radius: var(--r) var(--r) 0 0;
  margin: -1px -23px 0;
  padding: 22px 23px;
  color: white;
  background: #192446;
}
.art {
  position: absolute;
  inset: 0;
  z-index: -1;
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: center 35%;
  opacity: 0.82;
  mask-image: linear-gradient(100deg, #0001 8%, #0004 30%, #000d 54%, #0002 83%);
}
.identity,
.expiry strong {
  display: flex;
  gap: 12px;
  align-items: center;
}
.tracking,
.expiry span {
  font-size: 13px;
  color: #ebeeff;
  margin-top: 4px;
}
.tracking {
  font-variant-numeric: tabular-nums;
}
.expiry {
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.expiry strong {
  font-size: 19px;
  justify-content: flex-end;
  gap: 7px;
  color: #ffdaaa;
}
.expiry span {
  display: block;
}
.batch {
  min-height: 47px;
}
.batch b {
  font-weight: 560;
  color: var(--text);
}
.batch button {
  font-size: 13px;
}
.batch svg {
  width: 16px;
}
.code-foot {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  border-top: 1px solid var(--line);
  padding-block: 10px;
  font-size: 13px;
}
.source {
  color: var(--muted);
  gap: 4px;
  min-height: 34px;
}
.source svg,
.code-foot .link svg {
  height: 16px;
  width: 16px;
}
.source svg:first-child {
  color: var(--good);
}
.fresh {
  margin-right: 6px;
  vertical-align: 2px;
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
  overflow-wrap: anywhere;
}
.panel .gift b {
  font-size: 19px;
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
  font-weight: 500;
}
.tools {
  flex: 0 1 auto;
  justify-content: flex-end;
}
.tools button {
  font-size: 13px;
  min-height: 36px;
  white-space: nowrap;
}
.tools .primary,
.tools .outline {
  min-width: 85px;
  padding: 0 10px;
}
.tools svg {
  width: 15px;
  height: 15px;
}
.tools .mark {
  min-width: 95px;
  color: var(--text);
  gap: 4px;
}
.mark[aria-pressed='true'] {
  color: var(--good);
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
@media (max-width: 940px) {
  .panel .gift b {
    font-size: 16px;
  }
  .feature-head {
    flex-wrap: wrap;
  }
}
@media (max-width: 600px) {
  .code-card.panel {
    padding: 0 15px;
  }
  .feature-head {
    margin: -1px -16px 0;
    padding: 17px 16px;
    display: block;
  }
  .art {
    mask-image: linear-gradient(90deg, #0001 15%, #0004 54%, #0009);
  }
  .identity {
    gap: 9px;
  }
  .identity h2 {
    font-size: 16px;
  }
  .identity .icon {
    height: 36px;
    width: 36px;
  }
  .expiry {
    text-align: left;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    margin-top: 12px;
    gap: 4px 10px;
  }
  .expiry strong {
    font-size: 15px;
  }
  .expiry span,
  .tracking {
    font-size: 12px;
    margin: 0;
  }
  .code-entry {
    gap: 8px;
  }
  .tools {
    width: 100%;
    justify-content: space-between;
  }
  .tools .primary,
  .tools .outline {
    min-width: 112px;
  }
  .batch,
  .code-foot,
  .batch button,
  .source {
    font-size: 12px;
  }
}
</style>
