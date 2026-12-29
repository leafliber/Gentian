<script setup lang="ts">
import type { Game } from './api'
import { logo, shortName } from './store'
const props = defineProps<{ pool: Game[]; all: boolean }>()
const selected = defineModel<string[]>({ required: true })
function toggleGame(id: string) {
  const current = selected.value
  const next = current.includes(id) ? current.filter((x) => x !== id) : [...current, id]
  selected.value = next.length === props.pool.length ? [] : next
}
</script>
<template>
  <div class="game-picks" role="group" aria-label="按游戏筛选，可多选">
    <button v-if="pool.length > 1" :aria-pressed="!selected.length" @click="selected = []">
      {{ all ? '全部游戏' : '全部订阅' }}
    </button>
    <button
      v-for="g in pool"
      :key="g.id"
      :aria-pressed="pool.length === 1 || selected.includes(g.id)"
      :aria-label="g.name"
      @click="toggleGame(g.id)"
    >
      <img :src="logo(g.id)" alt="" />{{ shortName(g.id) }}
    </button>
  </div>
</template>
<style scoped>
.game-picks {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex-wrap: wrap;
}
.game-picks button {
  gap: 6px;
  height: 37px;
  padding: 0 10px;
  font-size: 13px;
  font-weight: 540;
  color: var(--text);
  white-space: nowrap;
  border: 1px solid var(--line);
  background: var(--paper);
  border-radius: 10px;
  flex: none;
}
.game-picks img {
  object-fit: cover;
  width: 23px;
  height: 23px;
  border-radius: 6px;
}
.game-picks button[aria-pressed='true'] {
  border-color: color-mix(in srgb, var(--accent) 45%, var(--line));
  background: var(--tint);
  color: var(--accent);
}
@media (max-width: 900px) {
  .game-picks {
    gap: 5px;
  }
  .game-picks button {
    padding: 0 8px;
    font-size: 12px;
    gap: 5px;
  }
}
@media (max-width: 755px) {
  .game-picks button {
    height: 34px;
  }
}
@media (max-width: 560px) {
  .game-picks img {
    width: 20px;
    height: 20px;
  }
  .game-picks button {
    padding: 0 6px;
    gap: 4px;
  }
}
@media (max-width: 380px) {
  .game-picks img {
    display: none;
  }
}
</style>
