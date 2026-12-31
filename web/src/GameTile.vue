<script setup lang="ts">
import { cover, fallback, logo, name } from './store'

defineProps<{ game: string; image?: string }>()
</script>

<template>
  <article class="game-tile" :data-game="game">
    <img class="art" :src="image || cover(game)" alt="" @error="fallback($event, game)" />
    <div class="byline">
      <img :src="logo(game)" alt="" />
      <slot name="byline">{{ name(game) }}</slot>
    </div>
    <slot />
  </article>
</template>

<style scoped>
.game-tile {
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
.game-tile[data-game='sr'] {
  --shade: #48376d;
}
.game-tile[data-game='zzz'] {
  --shade: #5b3928;
}
.art,
.game-tile::after {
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
  .game-tile:hover .art {
    transform: scale(1.05);
  }
}
.game-tile::after {
  content: '';
  background:
    linear-gradient(90deg, transparent 24%, #1119328a 59%, transparent),
    linear-gradient(0deg, #070c20ed, transparent 67%);
  box-shadow: inset 0 0 0 1px #d1e2ff24;
  border-radius: inherit;
}
.byline {
  display: flex;
  align-items: center;
  gap: 7px;
  width: 100%;
  font-size: 12px;
  font-weight: 550;
}
.byline img {
  object-fit: cover;
  width: 23px;
  height: 23px;
  border-radius: 6px;
}
@media (max-width: 1060px) {
  .game-tile {
    padding: 13px;
    min-height: 130px;
  }
}
@media (max-width: 850px) {
  .game-tile {
    scroll-snap-align: start;
    flex: 1 0 min(82%, 295px);
    min-height: 129px;
  }
  .game-tile:focus-visible {
    outline-offset: -3px;
  }
}
</style>
