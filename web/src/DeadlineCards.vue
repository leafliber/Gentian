<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref } from 'vue'
import { ArrowRight, Hourglass, Clock3 } from '@lucide/vue'
import { countdown, type Moment } from './agenda'
import { eventStage, eventTitle, format, type Item } from './api'
import { completed, cover, fallback, logo, name, match, items } from './store'

import EventAction from './EventAction.vue'
import { actionable } from './personal'

const props = defineProps<{ deadlines: Moment[] }>()
const emit = defineEmits<{ detail: [id: string]; all: [entries: Item[]] }>()
const tick = ref(Date.now())
let timer: number
function start() {
  clearInterval(timer)
  tick.value = Date.now()
  timer = window.setInterval(() => {
    tick.value = Date.now()
  }, 1000)
}
onMounted(start)
onActivated(start)
onDeactivated(() => clearInterval(timer))
onUnmounted(() => clearInterval(timer))
const live = computed(() =>
  props.deadlines.filter((n) => !completed(n.item) && n.at !== null && n.at > tick.value),
)
</script>

<template>
  <section v-if="live.length" class="deadlines" aria-label="即将截止">
    <div class="bar">
      <h2><Hourglass />即将截止</h2>
      <button
        v-if="live.length > 3"
        class="quiet"
        @click="
          emit(
            'all',
            live.map((n) => n.item),
          )
        "
      >
        查看全部 {{ live.length }} 项<ArrowRight />
      </button>
    </div>
    <div class="deadline-set">
      <article
        v-for="{ item, at } in live.slice(0, 3)"
        :key="item.id"
        :data-game="item.game"
        :class="['deadline-tile', { urgent: at! - tick < 86400000 }]"
      >
        <img
          class="art"
          :src="item.cover || cover(item.game)"
          alt=""
          @error="fallback($event, item.game)"
        />
        <span class="byline"><img :src="logo(item.game)" alt="" />{{ name(item.game) }}</span>
        <button
          class="deadline-open"
          @click="emit('detail', item.id)"
          :title="item.title + ' · ' + format(item.end) + ' 截止'"
          :aria-label="name(item.game) + ' ' + eventTitle(item) + ' ' + format(item.end) + ' 截止'"
        >
          <strong
            >{{ eventTitle(item)
            }}<template v-if="eventStage(item)"> · {{ eventStage(item) }}</template></strong
          >
        </button>
        <div class="tile-bottom">
          <span class="remaining">
            <b><Clock3 />{{ countdown(at!, tick) }}</b>
            <time :datetime="item.end">{{ format(item.end) }} 截止</time>
          </span>
          <EventAction
            v-if="match(item) && actionable(item, items, tick)"
            :item="item"
            :now="tick"
            :expired="false"
          />
        </div>
      </article>
    </div>
  </section>
</template>

<style scoped>
.deadlines {
  margin-bottom: 24px;
}
.deadlines .bar {
  min-height: 30px;
  margin-bottom: 11px;
}
.deadlines h2 svg {
  color: light-dark(#cd681f, #ffbd76);
  margin-bottom: 3px;
}
.deadlines .quiet {
  font-size: 13px;
  min-height: 30px;
  color: var(--muted);
}
.deadlines .quiet svg {
  width: 15px;
}
.deadline-set {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(0, 1fr));
  gap: 16px;
}
.deadline-tile {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  position: relative;
  isolation: isolate;
  background: linear-gradient(125deg, var(--shade, #283969), #151e37);
  border-radius: 15px;
  padding: 16px 18px;
  min-width: 0;
  min-height: 138px;
  gap: 9px;
  color: white;
  text-align: left;
  overflow: hidden;
}
.deadline-tile[data-game='sr'] {
  --shade: #48376d;
}
.deadline-tile[data-game='zzz'] {
  --shade: #5b3928;
}
.deadline-open,
.deadline-open:hover:not(:disabled) {
  color: white;
  text-align: left;
  justify-content: flex-start;
  width: 100%;
}
.deadline-open::after {
  content: '';
  position: absolute;
  inset: 0;
  border-radius: 15px;
}
.deadline-open:focus-visible::after {
  outline: 2px solid #fff;
  outline-offset: -4px;
}
.tile-bottom {
  display: flex;
  gap: 6px;
  align-items: center;
  justify-content: space-between;
  margin-top: auto;
  width: 100%;
  flex-wrap: wrap;
}
.tile-bottom :deep(.event-action.finish) {
  background: #121d3bc9;
  border-color: #ffffff80;
  color: white;
}
.tile-bottom :deep(.event-action.finish:hover) {
  background: #233157;
  border-color: white;
}
.tile-bottom .remaining:not(:only-child) {
  width: auto;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
}
.art,
.deadline-tile::after {
  position: absolute;
  inset: 0;
  z-index: -1;
  height: 100%;
  width: 100%;
}
.art {
  inset: -12% 0 auto auto;
  width: min(60%, 245px);
  height: 124%;
  object-fit: cover;
  object-position: 4% center;
  mask-image: linear-gradient(90deg, transparent, black 52%);
  transition: transform 0.4s ease;
}
@media (prefers-reduced-motion: no-preference) {
  .deadline-tile:hover .art {
    transform: scale(1.05);
  }
}
.deadline-tile::after {
  content: '';
  background:
    linear-gradient(90deg, transparent 24%, #1119328a 59%, transparent),
    linear-gradient(0deg, #070c20ed, transparent 67%);
  box-shadow: inset 0 0 0 1px #d1e2ff24;
  border-radius: inherit;
}
.byline,
.remaining,
.remaining b {
  display: flex;
  align-items: center;
  gap: 7px;
}
.byline {
  font-size: 12px;
  font-weight: 550;
}
.byline img {
  object-fit: cover;
  width: 23px;
  height: 23px;
  border-radius: 6px;
}
.deadline-tile strong {
  width: 81%;
  font-size: 17px;
  letter-spacing: 0.01em;
  font-weight: 620;
  text-shadow: 0 1px 5px #090b1ce0;
  line-height: 1.4;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
}
.remaining {
  width: 100%;
  flex-wrap: wrap;
  justify-content: space-between;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
  gap: 4px 12px;
}
.remaining b {
  font-size: 16px;
  font-weight: 640;
}
.remaining svg {
  width: 16px;
  height: 16px;
}
.urgent b {
  color: #ffd198;
}
.remaining time {
  font-size: 12px;
  color: #eef1ff;
}
@media (max-width: 1060px) {
  .deadline-set {
    gap: 12px;
  }
  .deadline-tile {
    padding: 13px;
    min-height: 130px;
  }
  .deadline-tile strong {
    font-size: 15px;
  }
  .remaining b {
    font-size: 14px;
    gap: 5px;
  }
  .remaining time {
    font-size: 11px;
  }
}
@media (max-width: 850px) {
  .deadline-set {
    display: flex;
    overflow: auto;
    scroll-snap-type: x mandatory;
    scrollbar-width: none;
    padding: 3px;
    margin: -3px;
  }
  .deadline-tile {
    scroll-snap-align: start;
    flex: 1 0 min(82%, 295px);
    min-height: 129px;
  }
  .deadline-tile:focus-visible {
    outline-offset: -3px;
  }
  .deadlines {
    margin-bottom: 18px;
  }
  .deadlines .bar {
    margin-bottom: 8px;
  }
}
</style>
