<script setup lang="ts">
import { cycleReset } from '../tasks'
import { logo } from '../store'
import { computed, ref, onUnmounted, watch } from 'vue'
import { ArrowLeft, RefreshCw, FileText, ScanText, History, ExternalLink } from '@lucide/vue'
import { labels, period } from '../api'
import {
  activeAI,
  busy,
  change,
  status,
  states,
  stamp,
  gameName,
  navigate,
  route,
  useResource,
  priorities,
  type DocumentData,
} from './manage'
import Trace from './Trace.vue'
import CodeRecords from './CodeRecords.vue'
import RevisionHistory from './RevisionHistory.vue'
import Pager from './Pager.vue'
const props = defineProps<{ id: string }>()
const page = ref(1)
const tab = ref<'published' | 'ai'>('published')
const confirm = ref(false)
const { data, failure, load } = useResource<DocumentData>(
  () => 'docs/' + props.id + '?page=' + page.value,
)
const images = computed(() => [
  ...new Set([data.value?.cover, ...(data.value?.images || [])].filter(Boolean) as string[]),
])
const recent = computed(() => data.value?.logs.find((l) => l.trace))
const working = computed(
  () =>
    data.value?.info.state === 'processing' ||
    (data.value?.info.state === 'queued' && data.value.info.seen > Date.now() / 1000 - 604800),
)
const history = ref<HTMLElement>()
const pending = ref(false)
let timer: number
watch(data, (d) => {
  window.clearTimeout(timer)
  if (!d) return
  if (d.info.state !== 'queued' && d.info.state !== 'processing') pending.value = false
  if (working.value || pending.value) timer = window.setTimeout(() => load(), 2000)
})
onUnmounted(() => clearTimeout(timer))
async function parse() {
  confirm.value = false
  pending.value = true
  const ok = await change('docs/' + props.id + '/reparse', '已提交重新解析，结果将自动刷新')
  if (ok) {
    page.value = 1
    tab.value = 'published'
  }
  if (!ok) {
    pending.value = false
    await load()
  }
}
function back() {
  const query = route.value.split('?')[1]
  navigate('/admin/announcements' + (query ? '?' + query : ''))
}
function historyPage(p: number) {
  history.value?.scrollIntoView({ block: 'start' })
  page.value = p
}
</script>
<style scoped>
.review-result {
  margin: 12px 0;
  padding: 12px 14px;
  border-left: 3px solid #4b73d8;
  background: rgba(75, 115, 216, 0.06);
  border-radius: 6px;
}
.review-result summary {
  cursor: pointer;
  line-height: 1.6;
  margin: 6px 0;
}
.review-result strong {
  font-size: 14px;
}
</style>
<template>
  <div class="doc-detail">
    <div class="bar doc-back">
      <button class="admin-link" @click="back"><ArrowLeft />返回公告列表</button>
      <button
        v-if="data"
        class="primary"
        :disabled="busy || working || pending"
        @click="confirm = !confirm"
      >
        <RefreshCw :class="{ rotate: working || pending }" />{{
          working || pending ? '等待解析完成' : '重新解析'
        }}
      </button>
    </div>
    <div v-if="failure" class="board panel error" role="alert">
      {{ failure }} <button class="link" @click="load()">重试</button>
    </div>
    <template v-if="data">
      <section v-if="confirm && !working" class="panel board confirm-parse">
        <h3>重新解析这条公告？</h3>
        <p>
          {{
            activeAI
              ? '按当前配置优先使用 ' + status?.config.model + '，可能产生 API 费用。'
              : '当前使用规则解析，不会发起 AI 请求。'
          }}现有日程在处理完成前保持可用。
        </p>
        <div class="actions">
          <button class="outline" @click="confirm = false">取消</button
          ><button class="primary" @click="parse" :disabled="busy">确认重新解析</button>
        </div>
      </section>
      <div class="doc-identity">
        <img :src="logo(data.info.game)" alt="" />
        <div>
          <h2>{{ data.info.title }}</h2>
          <small
            >{{ gameName(data.info.game) }} · {{ id }} · {{ priorities[data.info.priority] }} · 最近采集
            {{ stamp(data.info.seen, true) }}</small
          >
        </div>
      </div>
      <div class="inspect-grid">
        <section class="panel">
          <div class="bar panel-title">
            <h2><FileText />公告原文</h2>
            <small v-if="images.length">{{ images.length }} 张图片</small>
          </div>
          <div class="board doc-source">
            <div class="poster-list" v-if="images.length">
              <a
                v-for="(img, n) in images"
                :key="img"
                :href="img"
                target="_blank"
                rel="noopener noreferrer"
              >
                <img :src="img" :alt="'公告图片 ' + (n + 1)" loading="lazy" />
                <small><ExternalLink />查看原图 {{ n + 1 }}</small>
              </a>
            </div>
            <p class="notice-text" v-if="data.text">
              {{ data.text.replace(/\s*〓([^〓]{1,45})〓\s*/g, '\n\n〓$1〓\n').trim() }}
            </p>
            <p class="hint" v-else>这条公告只包含图片。</p>
            <details v-if="data.original || data.originalTitle">
              <summary>查看原始标题和正文源码</summary>
              <pre>{{ data.originalTitle + '\n' + data.original }}</pre>
            </details>
          </div>
        </section>
        <section class="panel">
          <div class="bar panel-title">
            <h2><ScanText />解析结果</h2>
            <span class="admin-tag" :class="data.info.state">{{ states[data.info.state] }}</span>
          </div>
          <div class="board results">
            <div class="result-note">
              {{ data.info.note || '等待首次处理'
              }}<small v-if="data.info.retry">下次重试 {{ stamp(data.info.retry, true) }}</small>
            </div>
            <details v-if="data.cycles" class="result-note">
              <summary>周期任务 · {{ data.cycles.rules.length }} 条规则</summary>
              <small>{{ data.cycles.method }} · {{ stamp(data.cycles.checked, true) }}</small>
              <p v-for="c of data.cycles.rules" :key="c.id + c.from">
                {{ c.title }} · {{ cycleReset(c) }}<small>{{ c.evidence }}</small>
              </p>
            </details>
            <div class="result-tabs" role="group" aria-label="查看解析结果">
              <button @click="tab = 'published'" :aria-pressed="tab === 'published'">
                收录日程 · {{ data.events.length }}
              </button>
              <button @click="tab = 'ai'" :aria-pressed="tab === 'ai'">AI 解析结果</button>
            </div>
            <template v-if="tab === 'published'">
              <div v-if="!data.events.length" class="admin-empty">暂无收录日程</div>
              <article v-for="ev in data.events" :key="ev.id" class="parsed-item">
                <div class="bar">
                  <span class="admin-tag" :class="ev.method"
                    >{{ ev.method === 'ai' ? 'AI' : '规则' }} · {{ labels[ev.kind] }}</span
                  >
                  <a class="admin-link" :href="'/?event=' + ev.id" target="_blank" rel="noopener"
                    >前台查看 <ExternalLink
                  /></a>
                </div>
                <h3>{{ ev.title }}</h3>
                <template v-if="data.effective?.[ev.id]">
                  <section class="review-result">
                    <strong
                      >{{
                        data.effective[ev.id].tentative
                          ? '待确认'
                          : data.effective[ev.id].id !== ev.id
                            ? '已合并到同一日程'
                            : '已核实'
                      }}
                      · {{ data.effective[ev.id].title }}</strong
                    >
                    <p>
                      {{ period(data.effective[ev.id]) }} ·
                      {{
                        data.effective[ev.id].start.length > 10 || data.effective[ev.id].end.length > 10
                          ? '本地时间'
                          : '公告日期'
                      }}
                    </p>
                    <p v-if="data.effective[ev.id].reviewNote">{{ data.effective[ev.id].reviewNote }}</p>
                    <details v-for="(check, i) in data.effective[ev.id].checks" :key="i">
                      <summary>{{ check.method }}</summary>
                      <a
                        v-if="check.doc !== data.info.id"
                        class="admin-link"
                        :href="'/admin/announcements/' + check.doc"
                        @click.prevent="navigate('/admin/announcements/' + check.doc)"
                        >{{ check.title }} <ExternalLink
                      /></a>
                      <p v-else>{{ check.title }}</p>
                      <blockquote>{{ check.evidence }}</blockquote>
                    </details>
                    <a
                      v-if="data.effective[ev.id].doc !== ev.doc"
                      class="admin-link"
                      :href="'/admin/announcements/' + data.effective[ev.id].doc"
                      >查看合并后的主公告 <ExternalLink
                    /></a>
                  </section>
                  <small>本篇原始提取结果</small>
                </template>
                <small v-else-if="ev.cancelled || ev.tentative || ev.imageVerified">{{
                  ev.cancelled ? '已取消' : ev.tentative ? '时间待确认，不发送提醒' : '已复核海报时间'
                }}</small>
                <p v-if="ev.summary">{{ ev.summary }}</p>
                <div v-if="ev.start">开始　{{ ev.start }}</div>
                <div v-if="ev.end">截止　{{ ev.end }}</div>
                <blockquote v-if="ev.evidence">{{ ev.evidence }}</blockquote>
              </article>
            </template>
            <template v-else>
              <div v-if="page > 1"><button class="link" @click="page = 1">回到最新解析记录</button></div>
              <template v-else-if="recent?.trace">
                <small>最近一次处理 · {{ stamp(recent.at, true) }}</small>
                <Trace :trace="recent.trace" />
                <p v-if="!recent.trace.reads?.length" class="hint">{{ recent.note }}</p>
              </template>
              <p v-else class="hint">公告处理完成后，这里会显示解析结果。</p>
            </template>
          </div>
        </section>
      </div>
      <section class="panel board process-history" v-if="data.codeDrops?.length">
        <h2>前瞻兑换码</h2>
        <CodeRecords :items="data.codeDrops" />
      </section>
      <RevisionHistory v-if="data.info.revision > 1" :id="id" :key="id" />
      <section class="panel process-history" ref="history">
        <div class="bar panel-title">
          <h2><History />处理日志</h2>
          <small>最新记录在前</small>
        </div>
        <div v-for="l in data.logs" :key="l.id" class="log-row">
          <time>{{ stamp(l.at, true) }}</time><span class="admin-tag" :class="l.state">{{
            states[l.state]
          }}</span>
          <div>
            <div>
              <b v-if="l.trace?.revision" class="rev-count">第 {{ l.trace.revision }} 版 · </b
              >{{ l.note }}
            </div>
            <article class="change-note" v-for="c in l.trace?.changes" :key="c.event">
              <b>{{ c.reason }} · {{ c.title }}</b>
              <div>
                <span v-if="c.before">{{ c.before }} → </span>{{ c.after }}（北京时间）
              </div>
              <small>{{
                c.channels
                  ? '已安排通知 ' + c.recipients + ' 人，涉及 ' + c.channels + ' 个接收渠道'
                  : '没有需要通知的接收渠道'
              }}</small>
            </article>
            <small v-if="l.retry">计划重试 {{ stamp(l.retry, true) }}</small>
            <details v-if="l.trace">
              <summary>查看处理明细</summary>
              <Trace :trace="l.trace" />
            </details>
          </div>
        </div>
        <Pager :data="data" @page="historyPage" />
      </section>
    </template>
    <div class="admin-empty" v-else-if="!failure">正在加载原文和处理记录…</div>
  </div>
</template>
