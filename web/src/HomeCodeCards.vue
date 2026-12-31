<script setup lang="ts">
import { computed } from 'vue'
import { ArrowRight, Check, CircleCheck, Copy, Gift } from '@lucide/vue'
import { useSecondClock } from './clock'
import { codeCountdownAt, codeDeadline, codePath, codeState, dropTitle, sourceLabel } from './codes'
import type { pendingCodes } from './personal'
import { useRedemption } from './redemption'
import { busy, go, shortName } from './store'
import DeadlineTime from './DeadlineTime.vue'
import GameTile from './GameTile.vue'

const props = defineProps<{ tickets: ReturnType<typeof pendingCodes> }>()
const { copy, mark, copied } = useRedemption()
const tick = useSecondClock()
const live = computed(() => props.tickets.filter(({ drop }) => codeState(drop, tick.value) === '已公布'))
const codesPath = computed(() => codePath(live.value[0]?.drop.category))
</script>

<template>
  <section v-if="live.length" aria-label="兑换码">
    <div class="bar section-heading">
      <h2><Gift />兑换码</h2>
      <a v-if="live.length > 3" class="quiet" :href="codesPath" @click.prevent="go(codesPath)">
        查看全部 {{ live.length }} 个<ArrowRight />
      </a>
    </div>
    <div class="tile-row">
      <GameTile
        v-for="{ drop, code } in live.slice(0, 3)"
        :key="code.id"
        :game="drop.game"
        class="ticket"
      >
        <template #byline>
          <span>{{ shortName(drop.game) }} · {{ dropTitle(drop) }}</span>
          <span class="ticket-source">{{ sourceLabel(drop) }}</span>
        </template>
        <code>{{ code.value }}</code>
        <div class="tile-bottom">
          <DeadlineTime :at="codeCountdownAt(drop)" :end="drop.end" :now="tick">
            <small>{{ codeDeadline(drop, tick) }}</small>
          </DeadlineTime>
          <div class="ticket-tools">
            <button
              class="ticket-copy"
              :aria-label="'复制 ' + code.value"
              @click="copy(code.id, code.value)"
            >
              <Check v-if="copied === code.id" /><Copy v-else />{{
                copied === code.id ? '已复制' : '复制'
              }}
            </button>
            <button :disabled="busy" :aria-label="'标记已兑换 ' + code.value" @click="mark(code.id)">
              <CircleCheck />标记已兑
            </button>
          </div>
        </div>
      </GameTile>
    </div>
  </section>
</template>

<style scoped>
.ticket-source {
  margin-left: auto;
  flex: none;
  padding: 2px 7px;
  border-radius: 6px;
  background: #111932a6;
  font-size: 11px;
}
.ticket code {
  display: block;
  font:
    650 18px/1.35 ui-monospace,
    monospace;
  letter-spacing: 0.04em;
  text-shadow: 0 1px 5px #090b1ce0;
  user-select: all;
  overflow-wrap: anywhere;
}
.ticket small {
  flex: 1 1 125px;
  margin: 0;
  font-size: 12px;
  color: #eef1ff;
  font-variant-numeric: tabular-nums;
  text-shadow: 0 1px 4px #090b1c;
}
.ticket-tools {
  display: flex;
  flex-wrap: wrap;
  gap: 9px;
}
.ticket-tools button {
  gap: 5px;
  min-height: 34px;
  padding: 0 12px;
  border-radius: 9px;
  border: 1px solid #ffffff80;
  background: #121d3bc9;
  font-size: 13px;
  font-weight: 550;
}
.ticket-tools button:hover:not(:disabled) {
  background: #233157;
  color: white;
}
.ticket-tools .ticket-copy {
  min-width: 86px;
  background: white;
  color: #283969;
}
.ticket-tools .ticket-copy:hover:not(:disabled) {
  background: #e1e7ff;
  color: #283969;
}
.ticket-tools svg {
  width: 15px;
  height: 15px;
}
</style>
