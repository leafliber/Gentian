<script setup lang="ts">
import { Clock3 } from '@lucide/vue'
import { countdown } from './agenda'
import { format } from './api'

defineProps<{ at: number | null; end?: string; now: number }>()
</script>

<template>
  <span v-if="end && at !== null && at > now" class="remaining" :class="{ urgent: at - now < 86400000 }">
    <b><Clock3 />{{ countdown(at, now) }}</b>
    <time :datetime="end" title="本地时间">{{ format(end) }} 截止</time>
  </span>
  <slot v-else />
</template>

<style scoped>
.remaining,
.remaining b {
  display: flex;
  align-items: center;
  gap: 7px;
}
.remaining {
  width: 100%;
  flex-wrap: wrap;
  justify-content: space-between;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
  gap: 4px 12px;
}
.remaining:not(:only-child) {
  width: auto;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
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
  .remaining b {
    font-size: 14px;
    gap: 5px;
  }
  .remaining time {
    font-size: 11px;
  }
}
</style>
