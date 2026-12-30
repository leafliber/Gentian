<script setup lang="ts">
import { computed } from 'vue'
import { BellPlus, BellRing, CalendarDays, ChevronRight, Radio } from '@lucide/vue'
import { type CodeDrop, dateLabel, dayOf, format } from './api'
import { countdown } from './agenda'
import { dayHeading } from './personal'
import { cover, go, logo, me, shortName } from './store'
import { codeState } from './codes'
import { dropSetup } from './setup'

const props = defineProps<{ drop: CodeDrop; now: number; small?: boolean }>()
const emit = defineEmits<{ open: [id: string] }>()
const before = computed(() => codeState(props.drop, props.now) === '即将开播')
const gameRule = computed(() => me.value?.prefs.games[props.drop.game]?.codes)
const rule = computed(() => me.value?.prefs.dropRules?.[props.drop.id] ?? gameRule.value)
const configured = computed(() => !!rule.value && rule.value.mode !== 'off')
const opening = computed(() => {
  const date = props.drop.start
  if (!date) return ''
  const day = dayOf(date)
  const label = dayHeading(day, props.now)
  const relative = label === '今天' || label === '明天' ? label + ' ' : ''
  return relative + format(date) + (date.length > 10 ? ' 开播 · 本地时间' : ' 开播')
})
</script>

<template>
  <article class="broadcast" :class="{ small }">
    <img class="poster" :src="cover(drop.game)" alt="" />
    <div class="game-line">
      <img :src="logo(drop.game)" alt="" />{{ shortName(drop.game)
      }}<span>{{ drop.version }} 版本前瞻</span>
    </div>
    <div class="live-clock" v-if="before && drop.start && drop.start.length > 10">
      <span><Radio />距开播</span>
      <time :datetime="drop.start">{{ countdown(Date.parse(drop.start), now) }}</time>
    </div>
    <div v-else class="waiting"><Radio />{{ before ? '即将开播' : '等待发码' }}</div>
    <div class="airtime" v-if="opening && (before || !small)"><CalendarDays />{{ opening }}</div>
    <div class="airtime" v-if="!before">
      收录后自动更新<span v-if="drop.checked"> · {{ dateLabel(drop.checked) }} 核对</span>
    </div>
    <div class="broadcast-actions">
      <button
        class="notify"
        :title="configured ? '调整本场发码提醒' : undefined"
        @click="go(dropSetup(drop.id))"
      >
        <BellRing v-if="configured" /><BellPlus v-else />{{ configured ? '已订阅' : '发码时提醒我' }}
      </button>
      <button class="view" @click="emit('open', drop.id)">场次详情<ChevronRight /></button>
    </div>
  </article>
</template>

<style scoped>
.broadcast {
  position: relative;
  isolation: isolate;
  overflow: hidden;
  border-radius: var(--r);
  color: #fff;
  background: #182045;
  padding: clamp(24px, 3.1vw, 40px);
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: flex-start;
  min-height: 265px;
  gap: 12px;
  container-type: inline-size;
}
.poster,
.broadcast::before {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  z-index: -1;
}
.poster {
  z-index: -2;
  object-fit: cover;
  object-position: 62% 33%;
}
.broadcast::before {
  content: '';
  background:
    linear-gradient(100deg, #0b1533f5 0%, #111937c9 31%, #10163314 79%),
    linear-gradient(0deg, #0c13316e, transparent 65%);
  box-shadow: inset 0 0 0 1px #dce4ff22;
  border-radius: inherit;
}
.game-line,
.airtime,
.broadcast-actions,
.live-clock,
.live-clock span,
.waiting {
  display: flex;
  align-items: center;
}
.game-line {
  font-weight: 650;
  gap: 10px;
  font-size: 18px;
}
.game-line img {
  height: 36px;
  width: 36px;
  border-radius: 10px;
}
.game-line span {
  font-size: 15px;
  font-weight: 500;
  padding-left: 10px;
  border-left: 1px solid #ffffff55;
}
.live-clock {
  gap: 14px;
  flex-wrap: wrap;
  margin-top: 8px;
  font-weight: 560;
}
.live-clock span,
.waiting {
  gap: 7px;
}
.live-clock time,
.waiting {
  font-size: clamp(29px, 6cqi, 46px);
  font-variant-numeric: tabular-nums;
  font-weight: 650;
  letter-spacing: 0.02em;
  line-height: 1.2;
}
.waiting {
  font-size: 28px;
  margin-top: 12px;
}
.waiting svg {
  height: 26px;
  width: 26px;
}
.airtime {
  font-size: 14px;
  gap: 8px;
  flex-wrap: wrap;
  text-shadow: 0 1px 4px #0a1129;
}
.broadcast-actions {
  gap: 22px;
  margin-top: 13px;
}
.notify {
  color: #172040;
  background: white;
  min-height: 40px;
  border-radius: 10px;
  padding: 0 16px;
  font-weight: 620;
}
.view {
  color: white;
  gap: 2px;
  min-height: 36px;
}
.view:hover:not(:disabled) {
  color: white;
  text-decoration: underline;
}
.broadcast.small {
  grid-column: 1/-1;
  gap: 9px;
  padding: 18px 20px;
  min-height: 205px;
}
@container (max-width: 480px) {
  .poster {
    object-position: 68% 35%;
  }
  .game-line {
    font-size: 16px;
    gap: 8px;
  }
  .game-line img {
    width: 31px;
    height: 31px;
  }
  .game-line span {
    font-size: 13px;
    padding-left: 8px;
  }
  .live-clock {
    gap: 9px;
    margin-top: 4px;
    font-size: 13px;
  }
  .live-clock time {
    font-size: clamp(23px, 9cqi, 32px);
  }
  .airtime {
    font-size: 12px;
    gap: 5px;
  }
  .broadcast-actions {
    gap: 14px;
    font-size: 13px;
    margin-top: 6px;
  }
  .notify {
    min-height: 36px;
    padding: 0 12px;
  }
  .view svg {
    width: 14px;
  }
}
@media (min-width: 756px) {
  .broadcast.small {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
    grid-template-rows: auto auto;
    align-content: center;
    align-items: center;
    gap: 6px 24px;
    padding: 21px 25px;
    min-height: 106px;
  }
  .small::before {
    background: linear-gradient(105deg, #101637ec, #141b484d 37%, #101735db 64%, #101635d9);
  }
  .small .game-line {
    font-size: 16px;
    gap: 8px;
  }
  .small .game-line img {
    height: 30px;
    width: 30px;
  }
  .small .game-line span {
    font-size: 14px;
  }
  .small .airtime {
    grid-column: 1;
    font-size: 13px;
  }
  .small .broadcast-actions,
  .small .live-clock,
  .small .waiting {
    margin: 0;
    grid-row: 1/3;
  }
  .small .broadcast-actions {
    grid-column: 3;
    gap: 15px;
  }
  .small .live-clock,
  .small .waiting {
    grid-column: 2;
    font-size: 16px;
    gap: 8px;
  }
  .small .live-clock span {
    font-size: 13px;
  }
  .small .live-clock time {
    font-size: 21px;
  }
}
@media (min-width: 756px) and (max-width: 940px) {
  .small .live-clock {
    flex-direction: column;
    gap: 3px;
  }
  .broadcast.small {
    gap: 5px 14px;
    padding: 20px;
  }
  .small .broadcast-actions {
    gap: 8px;
  }
  .small .notify {
    padding-inline: 10px;
  }
}
@media (max-width: 560px) {
  .broadcast {
    min-height: 218px;
    padding: 20px;
  }
  .broadcast::before {
    background: linear-gradient(100deg, #09132de8, #151d4199 55%, #10163324);
  }
}
</style>
