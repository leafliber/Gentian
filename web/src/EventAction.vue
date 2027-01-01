<script setup lang="ts">
import { computed } from 'vue'
import { BellOff, BellPlus, Check, Gift, Undo2 } from '@lucide/vue'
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
        ? '撤销完成，恢复原提醒设置'
        : '标记完成'
      : followed.value
        ? '取消关注'
        : '提醒我',
)
</script>
<template>
  <button
    v-if="finish || (!expired && !item.cancelled && !item.tentative)"
    class="event-action"
    :class="{
      compact: compact && !finish,
      finish,
      finished: done,
      chosen: item.kind === 'code' && followed,
      unfollow: item.kind !== 'code' && followed && !finish,
    }"
    :title="label"
    :aria-label="label + ' ' + item.title"
    :aria-pressed="item.kind === 'code' ? undefined : finish ? done : followed"
    :aria-busy="saving"
    :disabled="busy"
    @click="finish ? toggleCompleted(item) : emit('remind', item)"
  >
    <span class="spinner" v-if="saving" />
    <Gift v-else-if="item.kind === 'code'" />
    <Undo2 v-else-if="done" />
    <Check v-else-if="finish" />
    <BellPlus v-else-if="!followed" />
    <BellOff v-else-if="compact" />
    <span v-if="finish" class="action-copy">
      <strong>{{ done ? '已完成' : label }}</strong>
      <small v-if="done">点击撤销</small>
    </span>
    <span v-else-if="!compact">{{ label }}</span>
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
  white-space: nowrap;
}
.event-action:not(.unfollow) {
  font-weight: 540;
  font-size: 13px;
  color: var(--text);
  border: 1px solid var(--line);
  background: var(--paper);
}
.event-action svg {
  width: 16px;
  height: 16px;
}
.event-action.chosen,
.event-action:hover:not(:disabled, .unfollow) {
  color: var(--accent);
  background: var(--tint);
  border-color: transparent;
}
.event-action.finish {
  color: var(--accent);
  background: var(--tint);
  border-color: color-mix(in srgb, var(--accent) 24%, transparent);
}
.event-action.finish.finished {
  height: 46px;
}
.event-action.finish:hover:not(:disabled) {
  border-color: currentColor;
}
.action-copy {
  display: grid;
  text-align: left;
  line-height: 1.35;
  gap: 1px;
}
.action-copy small {
  margin: 0;
  font-size: 11px;
  color: inherit;
  font-weight: 450;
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
.event-action.finish:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
@media (max-width: 600px) {
  .event-action:not(.unfollow) {
    font-size: 12px;
  }
  .event-action {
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
