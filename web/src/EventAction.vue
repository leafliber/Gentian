<script setup lang="ts">
import { computed } from 'vue'
import { Bell, BellPlus, Circle, CircleCheck, Gift } from '@lucide/vue'
import type { Item } from './api'
import { actionable } from './personal'
import { busy, completed, completing, reminders, items, match, me, toggleCompleted } from './store'
const props = defineProps<{ item: Item; now: number; compact?: boolean; expired: boolean }>()
const emit = defineEmits<{ remind: [item: Item] }>()
const saving = computed(() => completing.value === props.item.id || reminders.value === props.item.id)
const done = computed(() => completed(props.item))
const followed = computed(() => match(props.item))
const finish = computed(
  () =>
    me.value?.id &&
    props.item.kind !== 'code' &&
    (done.value || (followed.value && actionable(props.item, items.value, props.now))),
)
const label = computed(() =>
  props.item.kind === 'code'
    ? done.value
      ? '已兑换'
      : '查看兑换码'
    : finish.value
      ? done.value
        ? '撤销完成'
        : '标记完成'
      : followed.value
        ? '取消提醒'
        : '提醒我',
)
</script>
<template>
  <button
    v-if="finish || (!expired && !item.cancelled && !item.tentative)"
    class="event-action"
    :class="{ compact, finished: done, chosen: followed && !finish }"
    :title="label"
    :aria-label="label + ' ' + item.title"
    :aria-pressed="item.kind === 'code' ? undefined : finish ? done : followed"
    :aria-busy="saving"
    :disabled="busy"
    @click="finish ? toggleCompleted(item) : emit('remind', item)"
  >
    <span class="spinner" v-if="saving" />
    <Gift v-else-if="item.kind === 'code'" />
    <CircleCheck v-else-if="done" /><Circle v-else-if="finish" /> <Bell v-else-if="followed" /><BellPlus
      v-else
    />
    <span v-if="!compact">{{
      item.kind === 'code'
        ? done
          ? '已兑换'
          : '查看口令'
        : done
          ? '已完成'
          : finish
            ? '完成'
            : followed
              ? '已设提醒'
              : '提醒我'
    }}</span>
  </button>
</template>
<style scoped>
.event-action {
  height: 35px;
  min-width: 70px;
  flex: none;
  position: relative;
  border-radius: 10px;
  padding: 0 9px;
  gap: 5px;
  font-weight: 540;
  font-size: 13px;
  color: var(--text);
  border: 1px solid var(--line);
  background: var(--paper);
  white-space: nowrap;
}
.event-action svg {
  width: 16px;
  height: 16px;
}
.event-action.chosen,
.event-action:hover:not(:disabled) {
  color: var(--accent);
  background: var(--tint);
  border-color: transparent;
}
.event-action.finished {
  color: var(--good);
  background: var(--good-soft);
  border-color: transparent;
}
.event-action.compact {
  width: 34px;
  height: 34px;
  border-radius: 50%;
  min-width: 0;
  padding: 0;
}
@media (max-width: 600px) {
  .event-action {
    font-size: 12px;
    gap: 4px;
    min-width: 61px;
    padding: 0 6px;
  }
}
@media (max-width: 370px) {
  .event-action:not(.compact) svg {
    display: none;
  }
}
</style>
