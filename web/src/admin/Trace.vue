<script setup lang="ts">
import { computed } from 'vue'
import { labels } from '../api'
import type { HistoryItem } from './manage'
import { retainedEvents } from './trace'

const props = defineProps<{ trace: NonNullable<HistoryItem['trace']> }>()
const retained = computed(() => retainedEvents(props.trace))
</script>
<template>
  <div class="trace">
    <div class="trace-summary">
      <b>{{ trace.model || '规则解析' }}</b> · {{ trace.reads?.length || 0 }} 次请求 ·
      {{ (trace.duration / 1000).toFixed(2) }} 秒
    </div>
    <p class="hint" v-if="trace.cachedPages?.length">
      已复用第 {{ trace.cachedPages.join('、') }} {{ trace.sections ? '段日历' : '张海报' }}的解析结果
    </p>
    <p class="hint" v-if="!trace.reads?.length">本次没有向模型发送请求。</p>
    <div class="model-read" v-for="(read, n) in trace.reads" :key="n">
      <h3>
        <span v-if="read.page">第 {{ read.page }} {{ trace.sections ? '段' : '张' }} · </span
        >{{ read.verification ? '海报复核' : 'AI 提取' }}
        <small>{{ read.images }} 张图片 · 输入 {{ read.inputs }} / 输出 {{ read.outputs }} tokens</small>
      </h3>
      <p v-if="!read.candidates" class="hint">没有可读取的结构化结果。</p>
      <p v-else-if="!read.candidates.length" class="hint">这次请求返回了 0 条候选日程。</p>
      <article v-for="(event, i) in read.candidates" :key="i" class="parsed-item">
        <div class="bar">
          <b>{{ event.title || '未命名' }}</b><span
            class="admin-tag"
            :class="event.valid ? 'ai' : 'retry'"
            >{{
              event.valid ? (event.source === '图片候选' ? '海报候选' : '通过校验') : '校验未通过'
            }}</span
          >
        </div>
        <div v-if="event.reason" class="evidence-reason">{{ event.reason }}</div>
        <div>{{ labels[event.kind] || event.kind }}</div>
        <div v-if="event.start">开始　{{ event.start }}</div>
        <div v-if="event.end">截止　{{ event.end }}</div>
        <p v-if="event.summary">{{ event.summary }}</p>
        <blockquote v-if="event.evidence">{{ event.evidence }}</blockquote>
      </article>
    </div>
    <div v-if="retained.length" class="model-read">
      <h3>沿用此前的日程 · {{ retained.length }} 项</h3>
      <p class="hint">本轮未重新确认以下日程，系统保留了之前的记录。</p>
      <article class="parsed-item" v-for="event in retained" :key="event.id">
        <div class="bar">
          <b>{{ event.title }}</b>
          <span class="admin-tag" :class="event.tentative ? 'retry' : 'ai'">{{
            event.tentative ? '当时待确认' : '此前已确认'
          }}</span>
        </div>
        <div v-if="event.start">开始　{{ event.start }}</div>
        <div v-if="event.end">截止　{{ event.end }}</div>
      </article>
    </div>
    <details v-if="trace.results?.length">
      <summary>处理后日程快照 · {{ trace.results.length }} 项</summary>
      <p class="hint">这里记录本轮处理结束时该公告的全部日程。最新状态见「收录日程」。</p>
      <pre>{{ JSON.stringify(trace.results, null, 2) }}</pre>
    </details>
  </div>
</template>
