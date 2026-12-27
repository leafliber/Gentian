<script setup lang="ts">
import { logo } from '../store'
import { computed } from 'vue'
import {
  ArrowRight,
  Activity,
  CalendarDays,
  Users,
  Newspaper,
  Gamepad2,
  ChevronRight,
  Cpu,
} from '@lucide/vue'
import { status as data, states, stamp, navigate, activeAI, profile, profileClass } from './manage'
import StorageOverview from './StorageOverview.vue'
import DocList from './DocList.vue'
const stats = computed(() => {
  const s = data.value!
  return [
    {
      label: '接入游戏',
      icon: Gamepad2,
      value: s.sources.length,
      hint: s.sources.filter((i) => !i.paused).length + ' 款自动采集',
      go: '/admin/games',
    },
    {
      label: '公告总数',
      icon: Newspaper,
      value: s.documents,
      hint: (s.counts.queued || 0) + (s.counts.processing || 0) + ' 条待完成',
      go: '/admin/announcements',
    },
    {
      label: '公开日程',
      icon: CalendarDays,
      value: s.publicEvents,
      hint: '已合并 ' + s.merged + ' 条 · ' + s.pending + ' 条待确认',
      go: '/calendar',
    },
    {
      label: '订阅账号',
      icon: Users,
      value: s.users,
      hint: s.channels.calendar + ' 个私人日历',
      go: '/admin/users',
    },
  ]
})
const buckets = computed(() =>
  Object.entries(states).map(([id, label]) => ({ id, label, count: data.value?.counts[id] || 0 })),
)
const total = computed(() => buckets.value.reduce((n, i) => n + i.count, 0))
const ring = computed(() => {
  if (!total.value) return 'var(--soft)'
  let at = 0
  const segments = buckets.value
    .filter((i) => i.count)
    .map((i) => {
      const start = at
      at += (i.count / total.value) * 100
      return 'var(--stat-' + i.id + ') ' + start + '% ' + at + '%'
    })
  return 'conic-gradient(' + segments.join(',') + ')'
})
const maximum = computed(() => Math.max(1, ...(data.value?.week || []).map((i) => i.calls)))
</script>
<template>
  <div v-if="data" class="dash">
    <div class="admin-tiles">
      <a
        v-for="card in stats"
        :key="card.label"
        class="panel number-card"
        :href="card.go"
        :target="card.go === '/calendar' ? '_blank' : undefined"
        rel="noopener"
        @click="card.go.startsWith('/admin') && ($event.preventDefault(), navigate(card.go))"
      >
        <div>
          <span>{{ card.label }}</span><b>{{ card.value.toLocaleString() }}</b
          ><small>{{ card.hint }}</small>
        </div>
        <i><component :is="card.icon" /></i>
      </a>
    </div>
    <div class="dash-panels">
      <section class="panel board">
        <div class="bar">
          <h2>公告处理分布</h2>
          <small>近 7 天采集</small>
        </div>
        <div class="breakdown">
          <div class="status-ring" :style="{ background: ring }">
            <div>
              <b>{{ total }}</b><small>条公告</small>
            </div>
          </div>
          <div class="chart-labels">
            <button
              v-for="i in buckets"
              :key="i.id"
              @click="navigate('/admin/announcements?state=' + i.id + '&recent=1')"
            >
              <i class="admin-lamp" :class="i.id" />{{ i.label }}<b>{{ i.count }}</b>
            </button>
          </div>
        </div>
      </section>
      <section class="panel board">
        <div class="bar">
          <h2>AI 请求量</h2>
          <button class="admin-link" @click="navigate('/admin/settings')">
            {{ activeAI ? data.config.model : '配置解析引擎' }} <ChevronRight />
          </button>
        </div>
        <div class="week-meta">
          <b>{{ data.calls }}</b> / {{ data.config.daily }} 次 · 今日
          <span>{{ (data.inputs + data.outputs).toLocaleString() }} tokens</span>
        </div>
        <div class="usage-week" aria-label="近七天 AI 请求量，按北京时间统计">
          <div v-for="day in data.week" :key="day.day" :title="day.day + ' · ' + day.calls + ' 次请求'">
            <strong>{{ day.calls }}</strong><i
              :style="{ height: Math.max(3, (day.calls / maximum) * 59) + 'px' }"
            /><small>{{ day.day.slice(5).replace('-', '/') }}</small>
          </div>
        </div>
      </section>
    </div>
    <StorageOverview :report="data.storage" />
    <div class="dash-panels lower">
      <section class="panel">
        <div class="bar panel-title">
          <h2>最近处理</h2>
          <button class="admin-link" @click="navigate('/admin/announcements')">
            全部公告<ArrowRight />
          </button>
        </div>
        <DocList :items="data.logs.slice(0, 6)" simple />
      </section>
      <div class="right-stack">
        <section class="panel board">
          <div class="bar">
            <h2>游戏采集</h2>
            <button class="admin-link" @click="navigate('/admin/games')">管理<ArrowRight /></button>
          </div>
          <button
            v-for="s in data.sources"
            :key="s.id"
            class="source-row"
            @click="navigate('/admin/announcements?game=' + s.id)"
          >
            <img :src="logo(s.id)" alt="" />
            <span
              >{{ s.name
              }}<small>{{
                s.success ? stamp(s.success) + ' · ' + s.total + ' 条' : s.error || '尚未采集'
              }}</small></span
            >
            <span class="admin-tag" :class="profileClass(s)">{{ profile(s) }}</span>
          </button>
        </section>
        <section class="panel board runtime">
          <h2>服务状态</h2>
          <div>
            <Cpu />解析引擎<b>{{
              !activeAI
                ? '规则运行中'
                : data.calls >= data.config.daily
                  ? '额度已用尽'
                  : data.counts.retry
                    ? '部分退回规则'
                    : 'AI 优先'
            }}</b>
          </div>
          <div>
            <Activity />采集周期<b>每 {{ data.config.interval }} 分钟</b>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>
