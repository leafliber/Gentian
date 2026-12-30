<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Bell, BellPlus, BellRing, CheckCheck, ChevronRight, Gift, History } from '@lucide/vue'
import { type CodeDrop, format } from './api'
import { busy, drops, games, go, logo, marks, me, personalDrops, routeSearch, shortName } from './store'
import {
  categories,
  codeBoard,
  codeNames,
  codePath,
  codeState,
  codeSummary,
  gameCodeRule,
  hasCodes,
  sourceLabel,
} from './codes'
import { gameCodesSetup } from './setup'
import CodeBroadcast from './CodeBroadcast.vue'
import RewardList from './RewardList.vue'
import CodeCard from './CodeCard.vue'
import SelectMenu from './SelectMenu.vue'

const props = defineProps<{ now: number; issue: boolean }>()
const emit = defineEmits<{ detail: [id: string]; retry: [] }>()
const all = ref(false)
const mine = computed(() => me.value?.id && !all.value)
const category = computed(
  () => categories.find((k) => k === new URLSearchParams(routeSearch.value).get('category')) ?? 'live',
)
const live = computed(() => category.value === 'live')
const scoped = computed(() => (mine.value ? personalDrops.value : drops.value))
const tabs = computed(() =>
  categories.map((kind) => {
    const list = scoped.value.filter((d) => (d.category ?? 'live') === kind)
    return { kind, board: codeBoard(list, marks.value, props.now), list }
  }),
)
const selected = computed(() => tabs.value.find((t) => t.kind === category.value)!)
const visible = computed(() => selected.value.list)
const board = computed(() => selected.value.board)
const alerts = computed(() =>
  games.value
    .filter(
      (g) =>
        (!live.value || hasCodes(g.id)) &&
        (!mine.value || me.value?.prefs.games[g.id] || visible.value.some((d) => d.game === g.id)),
    )
    .map((g) => {
      const r = gameCodeRule(me.value?.prefs.games[g.id], category.value)
      const label =
        r?.mode === 'each'
          ? live.value
            ? '每批提醒'
            : '新码提醒'
          : r?.mode === 'first'
            ? '首批提醒'
            : r?.deadline
              ? '截止提醒'
              : r?.calendar
                ? '日历同步'
                : '设置'
      return { id: g.id, summary: codeSummary(r, category.value), label }
    }),
)
const sidePreview = computed(
  () =>
    !!board.value.waiting.length &&
    alerts.value.length > 0 &&
    (board.value.active.length > 1 || board.value.active[0]?.codes.length >= 2),
)
const filter = ref('')
const options = computed(() => [
  { value: '', label: live.value ? '全部场次' : '全部游戏' },
  ...Array.from(new Set(board.value.history.map((d) => d.game)), (game) => ({
    value: game,
    label: shortName(game),
    image: logo(game),
  })),
])
watch([all, category], () => (filter.value = ''))
watch(options, (list) => {
  if (!list.some((o) => o.value === filter.value)) filter.value = ''
})
const history = computed(() =>
  board.value.history.filter((d) => !filter.value || d.game === filter.value),
)
function quantity(drop: CodeDrop) {
  if (!drop.codes.length) return '未收录'
  const done = drop.codes.filter((c) => marks.value[c.id]).length
  return done ? '已标记 ' + done + ' / ' + drop.codes.length : drop.codes.length + ' 个码'
}
</script>

<template>
  <div class="bar codes-header">
    <h1>兑换码</h1>
    <div v-if="me?.id" class="segments" role="group" aria-label="兑换码范围">
      <button :aria-pressed="!all" @click="all = false">已订阅</button>
      <button :aria-pressed="all" @click="all = true">全部游戏</button>
    </div>
    <div v-if="!issue" class="overview" role="status">
      国服 ·
      <strong v-if="board.pending.length">{{ board.pending.length }} 个待兑换</strong>
      <span v-else-if="board.finished.length" class="done">已全部标记为已兑</span>
      <span v-else>暂无待兑换码</span>
    </div>
  </div>
  <div class="code-tabs" role="group" aria-label="兑换码类型">
    <button
      v-for="tab in tabs"
      :key="tab.kind"
      :aria-pressed="tab.kind === category"
      @click="go(codePath(tab.kind))"
    >
      {{ codeNames[tab.kind]
      }}<span v-if="tab.board.pending.length">{{ tab.board.pending.length }}</span>
    </button>
  </div>
  <div class="panel sync-issue" v-if="issue" role="alert">
    兑换码暂时无法更新{{ drops.length ? '，以下为上次同步的结果' : '' }}。
    <button class="link" :disabled="busy" @click="emit('retry')">重新加载</button>
  </div>
  <section
    v-if="!issue || visible.length"
    class="code-board"
    :class="{ single: !alerts.length, paired: sidePreview }"
  >
    <div class="offers">
      <RewardList v-if="!live" :items="board.active" :now="now" @open="emit('detail', $event)" />
      <template v-else>
        <CodeCard
          v-for="d in board.active"
          :key="d.id"
          :drop="d"
          :now="now"
          featured
          @open="emit('detail', $event)"
        />
      </template>
      <p class="local-note" v-if="!me?.id && board.active.length">
        兑换标记仅保存在此浏览器。复制后，请在游戏内兑换。
      </p>
      <CodeBroadcast
        v-if="!board.active.length && board.waiting.length"
        :drop="board.waiting[0]"
        :now="now"
        @open="emit('detail', $event)"
      />
      <div v-if="board.finished.length" class="panel collected">
        <h2><CheckCheck />已标记兑换</h2>
        <button v-for="d in board.finished" :key="d.id" @click="emit('detail', d.id)">
          <img :src="logo(d.game)" alt="" />
          <span
            >{{ shortName(d.game) }} · {{ d.category ? d.codes[0]?.value : d.version + ' 前瞻'
            }}<small>{{ d.category ? sourceLabel(d) : quantity(d) }}</small></span
          >
          <span>查看或撤销</span><ChevronRight />
        </button>
      </div>
      <section
        v-if="!issue && !board.active.length && !board.finished.length && !board.waiting.length"
        class="empty-offers panel"
      >
        <Gift />
        <h2>{{ (mine ? '已订阅的游戏' : '') + '暂无' + codeNames[category] }}</h2>
        <p>收录新码后会自动显示在这里。</p>
        <button class="link" v-if="mine" @click="all = true">查看全部游戏<ChevronRight /></button>
      </section>
    </div>
    <section class="panel code-alerts" v-if="alerts.length">
      <h2><Bell />{{ live ? '前瞻码' : category === 'permanent' ? '常驻码' : '活动福利码' }}提醒</h2>
      <small v-if="!live">同类新码合并提醒，每条注明来源。</small>
      <div class="alert-games">
        <button
          v-for="{ id, summary, label } in alerts"
          :key="id"
          :title="summary || '设置发码提醒'"
          @click="go(gameCodesSetup(id, category))"
        >
          <img :src="logo(id)" alt="" />
          <span class="game-label">{{ shortName(id) }}</span>
          <span class="action" :class="{ set: summary }">
            <BellRing v-if="summary" /><BellPlus v-else />{{ label }}
          </span>
        </button>
      </div>
    </section>
    <CodeBroadcast
      v-for="(d, i) in board.waiting.slice(board.active.length ? 0 : 1)"
      :key="d.id"
      :drop="d"
      :now="now"
      :small="!(sidePreview && i === 0)"
      :class="{ side: sidePreview && i === 0 }"
      @open="emit('detail', $event)"
    />
  </section>
  <section v-if="board.history.length" class="code-history">
    <div class="bar">
      <h2><History />{{ live ? '历史场次' : '历史兑换码' }}<small v-if="live">最近 60 天</small></h2>
      <SelectMenu v-if="options.length > 2" v-model="filter" label="按游戏筛选" :options="options" />
    </div>
    <div class="panel archives">
      <button v-for="d in history" :key="d.id" class="archive" @click="emit('detail', d.id)">
        <img :src="logo(d.game)" alt="" />
        <b
          >{{ shortName(d.game)
          }}<span>{{ d.category ? d.codes[0]?.value : d.version + ' 版本前瞻' }}</span></b
        >
        <span class="when">
          <template v-if="d.end && !d.conflict && codeState(d, now) !== '已撤回'"
            >{{ format(d.end) }} 截止{{ d.end.length === 10 ? ' · 仅日期' : '' }}</template
          >
          <template v-else-if="d.start">{{ format(d.start) }} 开播</template>
          <template v-else>时间待确认</template>
        </span>
        <span class="amount">{{ d.category ? sourceLabel(d) : quantity(d) }}</span>
        <span class="past-state">{{ codeState(d, now) }}</span>
        <ChevronRight />
      </button>
    </div>
  </section>
</template>
<style scoped>
.code-tabs {
  display: flex;
  gap: clamp(12px, 3vw, 34px);
  border-bottom: 1px solid var(--line);
  margin: -6px 0 var(--gap);
}
.code-tabs button {
  font-size: clamp(13px, 3.4vw, 15px);
  font-weight: 600;
  padding: 10px 0;
  color: var(--muted);
  border-bottom: 2px solid transparent;
  gap: 5px;
}
.code-tabs [aria-pressed='true'] {
  color: var(--accent);
  border-color: currentColor;
}
.code-tabs span {
  background: var(--soft);
  padding: 1px 6px;
  border-radius: 8px;
  font-size: 12px;
}
.code-tabs [aria-pressed='true'] span {
  background: var(--tint);
}
.archive b,
.collected button > span:first-of-type {
  min-width: 0;
  overflow-wrap: anywhere;
  white-space: normal;
}
@media (max-width: 410px) {
  .code-tabs {
    justify-content: space-between;
    gap: 4px;
  }
  .code-tabs button {
    gap: 3px;
    font-size: 12px;
  }
  .code-tabs span {
    padding: 1px 4px;
    font-size: 11px;
  }
}

.codes-header {
  justify-content: flex-start;
  gap: 18px;
  margin-bottom: 20px;
}
.codes-header h1 {
  white-space: nowrap;
}
.codes-header .segments {
  margin-left: auto;
  order: 1;
}
.overview {
  color: var(--muted);
  font-size: 14px;
}
.overview strong {
  color: var(--accent);
}
.done,
.collected h2 svg {
  color: var(--good);
}
.sync-issue {
  padding: 10px 20px;
  margin-bottom: var(--gap);
  color: var(--warn);
}
.code-board {
  display: grid;
  grid-template-columns: minmax(0, 1fr) max(308px, 30%);
  gap: var(--gap);
}
.code-board.single {
  grid-template-columns: minmax(0, 1fr);
}
@media (min-width: 756px) {
  .paired {
    grid-template-rows: auto 1fr;
  }
  .paired .offers {
    grid-column: 1;
    grid-row: 1/3;
  }
  .paired .side {
    grid-column: 2;
    grid-row: 1;
    padding: 18px;
    gap: 9px;
    min-height: 185px;
  }
  .paired .code-alerts {
    grid-column: 2;
    grid-row: 2;
  }
}
.offers {
  display: flex;
  gap: var(--gap);
  flex-direction: column;
  min-width: 0;
}
.offers > .broadcast:only-child,
.offers > .empty-offers:only-child {
  flex: 1;
}
.code-alerts,
.collected,
.archives {
  padding: 18px 21px 10px;
}
.code-alerts {
  align-self: start;
  width: 100%;
}
.code-alerts h2,
.collected h2 {
  margin-bottom: 10px;
}
.code-alerts button,
.collected button {
  justify-content: flex-start;
  text-align: left;
  width: 100%;
  gap: 11px;
  padding: 9px 0;
  min-height: 55px;
}
.code-alerts button + button,
.collected button + button,
.archive + .archive {
  border-top: 1px solid var(--line);
}
.code-alerts img,
.collected img,
.archive img {
  width: 36px;
  height: 36px;
  object-fit: cover;
  border-radius: 10px;
}
.code-alerts .game-label {
  font-weight: 590;
  white-space: nowrap;
}
.action,
.collected button span:last-of-type {
  display: inline-flex;
  align-items: center;
  margin-left: auto;
  color: var(--accent);
  font-size: 13px;
  gap: 5px;
}
.action {
  padding: 6px 10px;
  background: var(--tint);
  border-radius: 9px;
}
.action svg {
  height: 15px;
  width: 15px;
}
.action.set {
  font-size: 12px;
  line-height: 1.5;
  background: var(--good-soft);
  color: var(--good);
}
.local-note {
  color: var(--muted);
  font-size: 12px;
  margin: -9px 0 0;
}
.empty-offers {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-direction: column;
  padding: 32px 16px;
  min-height: 212px;
  text-align: center;
  background: linear-gradient(115deg, var(--paper), var(--tint));
}
.empty-offers > svg {
  width: 38px;
  height: 38px;
  margin-bottom: 14px;
  color: var(--accent);
}
.empty-offers p {
  font-size: 13px;
}
.code-history {
  margin-top: 26px;
}
.code-history .bar {
  margin-bottom: 13px;
}
.code-history small {
  display: inline;
  margin: 0 0 0 11px;
}
.archives {
  padding-block: 3px;
}
.archive {
  display: grid;
  grid-template-columns: 38px minmax(190px, 1.2fr) minmax(138px, 0.9fr) minmax(93px, 0.46fr) 80px 20px;
  width: 100%;
  min-height: 66px;
  gap: 13px;
  justify-items: start;
  text-align: left;
  font-variant-numeric: tabular-nums;
}
.archive b {
  font-size: 15px;
}
.archive b span {
  font-size: 13px;
  color: var(--text);
  font-weight: 480;
  margin-left: 10px;
}
.archive .when,
.archive .amount,
.archive > svg {
  color: var(--muted);
  font-size: 13px;
}
.past-state {
  font-size: 12px;
  background: var(--soft);
  color: var(--muted);
  padding: 4px 9px;
  border-radius: 7px;
  justify-self: end;
}
@media (max-width: 920px) {
  .code-board {
    grid-template-columns: minmax(0, 1fr) 264px;
  }
  .code-alerts,
  .collected,
  .archives {
    padding-inline: 15px;
  }
  .code-alerts button {
    gap: 8px;
  }
}
@media (max-width: 755px) {
  .code-board {
    grid-template-columns: minmax(0, 1fr);
  }
  .codes-header {
    gap: 12px;
    margin-bottom: 15px;
    flex-wrap: wrap;
  }
  .overview {
    font-size: 13px;
  }
  .code-alerts {
    padding: 14px 16px 10px;
    order: 1;
  }
  .code-alerts h2 {
    margin-bottom: 6px;
  }
  .alert-games {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 20px;
  }
  .code-alerts button:nth-child(2) {
    border-top: 0;
  }
  .archive {
    grid-template-columns: 36px minmax(0, 1fr) auto 16px;
    column-gap: 10px;
    row-gap: 2px;
    min-height: 70px;
    padding: 12px 0;
  }
  .archive img,
  .archive > svg {
    grid-row: 1/3;
  }
  .archive > svg {
    grid-column: 4;
  }
  .archive b {
    font-size: 14px;
  }
  .archive b span {
    font-size: 12px;
    margin-left: 6px;
  }
  .archive .when,
  .archive .amount {
    font-size: 12px;
  }
  .archive .when {
    grid-column: 2;
    grid-row: 2;
  }
  .amount {
    grid-row: 2;
    grid-column: 3;
    justify-self: end;
  }
  .past-state {
    grid-row: 1;
    grid-column: 3;
    padding: 2px 6px;
  }
}
@media (max-width: 560px) {
  .codes-header:has(.segments) {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 2px 6px;
  }
  .segments {
    grid-row: 1 / 3;
    grid-column: 2;
  }
  .codes-header .segments + .overview {
    font-size: 12px;
  }
  .segments button {
    padding-inline: 9px;
    font-size: 12px;
  }
  .code-alerts button {
    display: grid;
    align-content: center;
    grid-template-columns: 32px minmax(0, 1fr);
    gap: 1px 8px;
    padding: 10px 0;
  }
  .code-alerts img {
    grid-row: span 2;
    width: 32px;
    height: 32px;
  }
  .action,
  .action.set {
    justify-self: start;
    margin: 0;
    padding: 0;
    background: none;
    font-size: 12px;
  }
  .action svg {
    width: 13px;
    height: 13px;
  }
  .code-history h2 small {
    display: none;
  }
  .code-history {
    margin-top: 18px;
  }
  .code-history .bar {
    margin-bottom: 9px;
  }
  .code-history .select-menu {
    max-width: 46%;
  }
  .code-history .archives {
    padding-inline: 13px;
  }
  .archive {
    column-gap: 8px;
  }
}
@media (max-width: 380px) {
  .archive {
    grid-template-columns: 29px minmax(0, 1fr) auto;
    column-gap: 7px;
  }
  .archive img {
    height: 29px;
    width: 29px;
  }
  .archive > svg {
    display: none;
  }
  .archive b {
    font-size: 13px;
  }
  .archive b span {
    font-size: 11px;
  }
  .archive .when,
  .archive .amount,
  .past-state {
    font-size: 11px;
  }
  .alert-games {
    column-gap: 10px;
  }
  .code-alerts,
  .collected {
    padding-inline: 11px;
  }
  .code-alerts button {
    column-gap: 6px;
  }
  .segments button {
    padding-inline: 7px;
  }
}
</style>
