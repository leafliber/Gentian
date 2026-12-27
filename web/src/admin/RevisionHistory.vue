<script setup lang="ts">
import { ref } from 'vue'
import { GitCompareArrows } from '@lucide/vue'
import { stamp, useResource, type Page } from './manage'
import Pager from './Pager.vue'
interface Revision {
  revision: number
  at: number
  title: string
  text: string
  originalTitle: string
  original: string
  images: string[] | null
  changes: { field: string; before: string; after: string }[] | null
}
const props = defineProps<{ id: string }>()
const page = ref(1)
const { data, failure, load } = useResource<Page<Revision>>(
  () => 'docs/' + props.id + '/revisions?page=' + page.value,
)
</script>

<template>
  <section class="panel process-history">
    <div class="bar panel-title">
      <h2><GitCompareArrows />公告修订</h2>
      <small>对比上一版 · 按采集时间排序</small>
    </div>
    <p v-if="failure" class="board error">
      {{ failure }} <button class="link" @click="load()">重试</button>
    </p>
    <template v-if="data">
      <article class="revision-line" v-for="rev in data.items" :key="rev.revision">
        <div class="revision-meta">
          <b>第 {{ rev.revision }} 版</b><small>{{ stamp(rev.at, true) }}</small>
        </div>
        <div>
          <small v-if="rev.revision === 1">最早保存的版本</small>
          <div class="source-diff" v-for="diff in rev.changes" :key="diff.field">
            <b>{{ diff.field }}</b>
            <div><span>原</span>{{ diff.before || '无' }}</div>
            <div><span>现</span>{{ diff.after || '无' }}</div>
          </div>
          <details>
            <summary>查看此版原文</summary>
            <p class="notice-text">{{ rev.title }}</p>
            <p class="notice-text">{{ rev.text }}</p>
            <a
              v-for="(pic, i) in rev.images"
              :key="pic"
              class="admin-link"
              :href="pic"
              target="_blank"
              rel="noopener"
              >公告图片 {{ i + 1 }}</a
            >
            <pre v-if="rev.originalTitle || rev.original">{{
              rev.originalTitle + '\n' + rev.original
            }}</pre>
          </details>
        </div>
      </article>
      <Pager :data="data" @page="page = $event" />
    </template>
  </section>
</template>
