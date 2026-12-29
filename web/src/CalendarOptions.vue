<script setup lang="ts">
import type { CalendarMode, Prefs } from './api'
import { me, prefs, run, busy, savePrefs, toast } from './store'

const modes: { id: CalendarMode; label: string }[] = [
  { id: 'full', label: '完整时段' },
  { id: 'both', label: '开始和截止' },
  { id: 'start', label: '仅开始' },
  { id: 'end', label: '仅截止' },
]
function update(part: Partial<Prefs>) {
  run(async () => {
    await savePrefs({ ...prefs(), ...part })
    toast(me.value?.calendar ? '已保存设置，原地址继续有效' : '已保存日历设置')
  })
}
</script>
<template>
  <section class="calendar-options" v-if="me">
    <h3>日历显示方式</h3>
    <div role="group" aria-label="日历显示方式">
      <button
        v-for="v in modes"
        :key="v.id"
        type="button"
        :aria-pressed="(me.prefs.calendarMode || 'full') === v.id"
        :disabled="busy"
        @click="update({ calendarMode: v.id })"
      >
        {{ v.label }}
      </button>
    </div>
    <small>{{
      {
        full: '活动显示为完整时段，只有结束时间时显示截止节点。',
        both: '长活动分成两个节点，不占满整个月历。只收录时间明确的节点。',
        start: '没有开始日期的日程将被跳过。',
        end: '没有截止日期的版本更新、直播等日程将被跳过。',
      }[me.prefs.calendarMode || 'full']
    }}</small>
    <label class="setting"
      ><span>周期任务<small>加入未来 14 天的日常和周常</small></span
      ><input
        type="checkbox"
        class="switch"
        :disabled="busy"
        :checked="!!me.prefs.routine?.calendar"
        @click.prevent="
          update({ routine: { ...me?.prefs.routine, calendar: !me?.prefs.routine?.calendar } })
        "
    /></label>
    <label class="setting">
      <span>日历内提醒<small>沿用各游戏的提前时间，实际提醒由日历应用决定。</small></span>
      <input
        class="switch"
        type="checkbox"
        :disabled="busy"
        :checked="!!me.prefs.calendarAlarms"
        @click.prevent="update({ calendarAlarms: !me?.prefs.calendarAlarms })"
      />
    </label>
  </section>
</template>
<style scoped>
.calendar-options {
  padding: 14px;
  background: var(--soft);
  border-radius: 14px;
  margin: 16px 0;
}
.calendar-options > div {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 4px;
  margin: 10px 0;
}
.calendar-options button {
  font-size: 13px;
  background: var(--paper);
  border-radius: 8px;
  min-height: 36px;
  padding: 0 4px;
  border: 1px solid var(--line);
}
.calendar-options button[aria-pressed='true'] {
  background: var(--tint);
  color: var(--accent);
  border-color: var(--accent);
}
.calendar-options .setting {
  background: transparent;
  padding: 12px 0 0;
  margin-top: 8px;
}
@media (max-width: 500px) {
  .calendar-options > div {
    grid-template-columns: repeat(2, 1fr);
  }
}
</style>
