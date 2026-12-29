<script setup lang="ts">
import { computed } from 'vue'
import { weekdays, reminderText } from './tasks'
import type { Routine } from './api'
import SelectMenu from './SelectMenu.vue'
const value = defineModel<string>({ required: true })
const props = defineProps<{ weekly: boolean; settings: Routine; label: string }>()
const times = computed(() => [
  { value: 'default', label: '跟随设置 · ' + reminderText('', props.weekly, props.settings) },
  { value: 'custom', label: '指定时间' },
  { value: 'off', label: '不提醒' },
])
const mode = computed({
  get: () => (value.value === '-' ? 'off' : value.value ? 'custom' : 'default'),
  set: (v: string) =>
    (value.value =
      v === 'off'
        ? '-'
        : v === 'custom'
          ? props.weekly
            ? (props.settings.weekday ?? 0) + '@' + (props.settings.weekly || '18:00')
            : props.settings.daily || '20:00'
          : ''),
})
const parts = computed(() => value.value.split('@'))
const day = computed({
  get: () => (parts.value.length === 2 ? Number(parts.value[0]) : (props.settings.weekday ?? 0)),
  set: (v: number) => (value.value = v + '@' + parts.value.at(-1)),
})
const time = computed({
  get: () => parts.value.at(-1) ?? '',
  set: (v: string) => {
    if (v) value.value = (props.weekly ? day.value + '@' : '') + v
  },
})
</script>
<template>
  <div class="override">
    <SelectMenu :label="label + '提醒方式'" v-model="mode" :options="times" />
    <template v-if="mode === 'custom'"
      ><SelectMenu
        :label="label + '提醒日'"
        v-if="weekly"
        v-model="day"
        :options="weekdays.map((label, value) => ({ label, value }))" /><input
        :aria-label="label + '提醒时间'"
        type="time"
        v-model="time"
    /></template>
  </div>
</template>
<style scoped>
.override {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.override input {
  width: auto;
  min-width: 0;
  border: 1px solid var(--line);
  background: var(--paper);
  border-radius: 9px;
  padding: 6px 9px;
}
</style>
