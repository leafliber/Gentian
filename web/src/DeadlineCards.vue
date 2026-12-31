<script setup lang="ts">
import { computed } from 'vue'
import { ArrowRight, Hourglass } from '@lucide/vue'
import type { Moment } from './agenda'
import { eventStage, eventTitle, format, type Item } from './api'
import { useSecondClock } from './clock'
import { completed, name, match, items } from './store'
import GameTile from './GameTile.vue'
import DeadlineTime from './DeadlineTime.vue'
import EventAction from './EventAction.vue'
import { actionable } from './personal'

const props = defineProps<{ deadlines: Moment[] }>()
const emit = defineEmits<{ detail: [id: string]; all: [entries: Item[]] }>()
const tick = useSecondClock()
const live = computed(() =>
  props.deadlines.filter((n) => !completed(n.item) && n.at !== null && n.at > tick.value),
)
</script>

<template>
  <section v-if="live.length" class="deadlines" aria-label="即将截止">
    <div class="bar section-heading">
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
    <div class="tile-row">
      <GameTile
        v-for="{ item, at } in live.slice(0, 3)"
        :key="item.id"
        :game="item.game"
        :image="item.cover"
        class="deadline-tile"
      >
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
          <DeadlineTime :at="at" :end="item.end" :now="tick" />
          <EventAction
            v-if="match(item) && actionable(item, items, tick)"
            :item="item"
            :now="tick"
            :expired="false"
          />
        </div>
      </GameTile>
    </div>
  </section>
</template>

<style scoped>
.deadlines {
  margin-bottom: 24px;
}
.deadlines h2 svg {
  color: light-dark(#cd681f, #ffbd76);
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
.tile-bottom :deep(.event-action.finish) {
  background: #121d3bc9;
  border-color: #ffffff80;
  color: white;
}
.tile-bottom :deep(.event-action.finish:hover) {
  background: #233157;
  border-color: white;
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
@media (max-width: 1060px) {
  .deadline-tile strong {
    font-size: 15px;
  }
}
@media (max-width: 850px) {
  .deadlines {
    margin-bottom: 18px;
  }
}
</style>
