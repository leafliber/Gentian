<script setup lang="ts">
import { Gift } from '@lucide/vue'
import type { CodeRule } from './api'
defineProps<{ compact?: boolean }>()
const rule = defineModel<CodeRule>({ required: true })
const modes = [
  { id: 'off', label: '关闭' },
  { id: 'first', label: '仅首批' },
  { id: 'each', label: '每批' },
] as const
</script>
<template>
  <section class="code-options">
    <h3 v-if="!compact"><Gift />前瞻兑换码</h3>
    <div class="code-modes" role="group" aria-label="新码提醒">
      <button
        v-for="option in modes"
        :key="option.id"
        :aria-pressed="rule.mode === option.id"
        @click="rule.mode = option.id"
      >
        {{ option.label }}
      </button>
    </div>
    <p class="hint">
      {{
        rule.mode === 'off'
          ? '不发送新码提醒，仍可单独开启截止提醒。'
          : rule.mode === 'first'
            ? '每场首批公布时提醒一次，后续新码在原页面追加。'
            : '每批新码都会提醒，短时间内的更新合并发送。'
      }}
    </p>
    <label class="setting"
      ><span>截止前 1 小时提醒<small>仅提醒有明确时刻且未标记的兑换码</small></span
      ><input class="switch" type="checkbox" v-model="rule.deadline"
    /></label>
    <label class="setting"
      ><span>订阅日历显示兑换截止</span><input class="switch" type="checkbox" v-model="rule.calendar"
    /></label>
  </section>
</template>
<style scoped>
.code-options {
  padding: 14px 16px;
  margin: 16px 0;
  background: var(--soft);
  border-radius: 13px;
}
.code-options h3 {
  margin: 0 0 12px;
  font-size: 15px;
}
.code-modes {
  display: flex;
  background: var(--paper);
  padding: 4px;
  border-radius: 10px;
}
.code-modes button {
  flex: 1;
  border-radius: 7px;
  font-size: 13px;
  padding: 7px;
}
.code-modes [aria-pressed='true'] {
  color: var(--accent);
  background: var(--tint);
  font-weight: 650;
}
.code-options .setting {
  font-size: 13px;
  padding: 11px 0;
}
.code-options .setting:last-child {
  padding-bottom: 0;
}
.code-options p {
  margin: 12px 0 0;
}
</style>
