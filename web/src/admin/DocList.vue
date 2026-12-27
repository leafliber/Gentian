<script setup lang="ts">
import { logo } from '../store'
import { ChevronRight, Inbox } from '@lucide/vue'
import { states, stamp, priorities, gameName, navigate, route, type Summary } from './manage'
defineProps<{ items: Summary[]; simple?: boolean }>()
function show(id: string) {
  const query = route.value.split('?')[1]
  navigate('/admin/announcements/' + id + (query ? '?' + query : ''))
}
</script>
<template>
  <div class="doc-table" :class="{ simple }">
    <div v-if="!items.length" class="admin-empty"><Inbox />暂无符合条件的公告</div>
    <template v-else>
      <div class="doc-row doc-labels" v-if="!simple">
        <span>公告标题</span><span>解析状态</span><span>日程</span><span>最后处理</span><span />
      </div>
      <button v-for="d in items" :key="d.id" class="doc-row" @click="show(d.id)">
        <span class="doc-name"
          ><img :src="logo(d.game)" alt="" /><span
            ><strong :title="d.title">{{ d.title }}</strong>
            <small
              >{{ gameName(d.game) }} ·
              {{ simple ? stamp(d.at) : priorities[d.priority] + ' · ' + d.id }}
              <b v-if="d.revision > 1" class="rev-count"> · 第 {{ d.revision }} 版</b></small
            ></span
          ></span
        >
        <span class="admin-tag" :class="d.state">{{ states[d.state] }}</span>
        <span v-if="!simple" class="doc-total">{{ d.events }} 项</span>
        <time v-if="!simple">{{ stamp(d.at) }}</time>
        <ChevronRight />
      </button>
    </template>
  </div>
</template>
