<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { localDay, dayOf } from './api'
import { games, items, shortName } from './store'
const props = defineProps<{ selected: string; markers?: { day: string; game: string }[] }>()
const emit = defineEmits<{ change: [day: string] }>()
const today = localDay(new Date())
const date = ref(new Date(props.selected + 'T12:00'))
watch(
  () => props.selected,
  (day) => {
    date.value = new Date(day + 'T12:00')
  },
)
const dots = computed(() => {
  const result = new Map<string, Set<string>>()
  const markers =
    props.markers ??
    items.value
      .filter((e) => !e.cancelled)
      .flatMap((e) => [dayOf(e.start), dayOf(e.end)].map((day) => ({ day, game: e.game })))
  for (const { day, game } of markers) {
    if (!day) continue
    if (!result.has(day)) result.set(day, new Set())
    result.get(day)!.add(game)
  }
  return result
})
const days = computed(() => {
  const y = date.value.getFullYear(),
    m = date.value.getMonth()
  const prev = (new Date(y, m, 1).getDay() + 6) % 7
  const count = new Date(y, m + 1, 0).getDate()
  return Array.from({ length: Math.ceil((prev + count) / 7) * 7 }, (_, i) => {
    const d = new Date(y, m, 1 + i - prev)
    const id = localDay(d)
    return { id, d: d.getDate(), other: m !== d.getMonth(), games: dots.value.get(id) }
  })
})
function move(n: number) {
  date.value = new Date(date.value.getFullYear(), date.value.getMonth() + n, 1)
}
function select(day: string) {
  date.value = new Date(day + 'T12:00')
  emit('change', day)
}
</script>
<template>
  <section class="panel month">
    <div class="bar">
      <h2>{{ date.getFullYear() }} 年 {{ date.getMonth() + 1 }} 月</h2>
      <div class="arrows">
        <button aria-label="上个月" @click="move(-1)"><ChevronLeft /></button
        ><button @click="select(today)">今天</button
        ><button aria-label="下个月" @click="move(1)"><ChevronRight /></button>
      </div>
    </div>
    <div class="month-grid">
      <small v-for="n in '一二三四五六日'">{{ n }}</small>
      <button
        v-for="v in days"
        :key="v.id"
        :aria-label="v.id"
        :class="{ other: v.other, today: v.id === today, chosen: v.id === selected }"
        @click="select(v.id)"
      >
        <b>{{ v.d }}</b>
        <span><i v-for="id in v.games" class="dot" :class="id"></i></span>
      </button>
    </div>
    <div class="legend">
      <span v-for="g in games" :key="g.id" :title="g.name"
        ><i class="dot" :class="g.id"></i>{{ shortName(g.id) }}</span
      >
    </div>
  </section>
</template>
