<script setup lang="ts">
import { ref, computed } from 'vue'
import CodeSource from './CodeSource.vue'
import ArtworkEditor from './ArtworkEditor.vue'
import { logo, cover } from '../store'
import { ArrowRight, CloudDownload, Play, Pause, Images, RefreshCw } from '@lucide/vue'
import {
  status,
  busy,
  change,
  refreshArtwork,
  navigate,
  profile,
  profileClass,
  stamp,
  type Source,
} from './manage'
const editing = ref('')
const refreshing = ref('')
const current = computed(() => status.value?.sources.find((s) => s.id === editing.value))
async function refresh(s: Source) {
  refreshing.value = s.id
  try {
    await refreshArtwork(s.id)
  } finally {
    refreshing.value = ''
  }
}
function toggle(s: Source) {
  return change(
    'games/' + s.id,
    s.paused ? '已恢复自动采集' : '已暂停自动采集，已收录的日程和提醒仍然保留',
    { paused: !s.paused },
    'PUT',
  )
}
</script>
<template>
  <div v-if="status">
    <div class="admin-hint">
      公告每 {{ status.config.interval }} 分钟采集一次。前瞻兑换码通常每 30
      分钟检查一次，直播临近时约每分钟检查。常驻码和活动福利码每 30 分钟检查官方来源，每 6
      小时检查社区整理。游戏图片随版本更新，平时每 6 小时检查。暂停游戏后仍可手动同步。
    </div>
    <div class="game-admin-grid">
      <section v-for="s in status.sources" :key="s.id" class="panel source-card">
        <div
          class="admin-cover"
          :style="{
            backgroundImage: 'linear-gradient(0deg, #0d122cdd, #0e152411),url(' + cover(s.id) + ')',
          }"
        >
          <img :src="logo(s.id)" alt="" />
          <div>
            <h2>{{ s.name }}</h2>
            <small>{{ s.studio }} · {{ s.region }}</small>
          </div>
        </div>
        <div class="board">
          <p v-if="s.paused && !s.documents" class="hint">
            此来源尚未启动。恢复采集后将按站点解析设置处理首批公告。
          </p>
          <div class="bar">
            <span class="admin-tag" :class="profileClass(s)">{{ profile(s) }}</span><button
              class="admin-link"
              @click="navigate('/admin/announcements?game=' + s.id)"
            >
              查看公告<ArrowRight />
            </button>
          </div>
          <div class="source-totals">
            <span
              ><b>{{ s.documents }}</b
              >公告</span
            ><span
              ><b>{{ s.publicEvents }}</b
              >日程</span
            ><span
              ><b>{{ s.subscribers }}</b
              >订阅用户</span
            >
          </div>
          <dl class="admin-info">
            <dt>最近检查</dt>
            <dd>{{ stamp(s.checked) }}</dd>
            <dt>上次成功</dt>
            <dd>{{ stamp(s.success) }}</dd>
            <dt>上次收取</dt>
            <dd>{{ s.total }} 条</dd>
            <dt>公告源</dt>
            <dd>{{ s.host }}</dd>
          </dl>
          <div class="art-settings">
            <div class="bar">
              <button class="admin-link" @click="editing = s.id" :disabled="busy">
                <Images />管理图片
              </button>
              <button class="admin-link" :disabled="busy || s.art.refreshing" @click="refresh(s)">
                <RefreshCw :class="{ rotating: refreshing === s.id || s.art.refreshing }" />{{
                  refreshing === s.id || s.art.refreshing ? '刷新中…' : '刷新图片'
                }}
              </button>
            </div>
            <small
              >{{ s.art.cover.custom ? '自定义背景 · ' : ''
              }}{{ s.art.icon.custom ? '自定义图标 · ' : '' }}{{ s.art.provider
              }}{{ s.art.release ? ' ' + s.art.release : '' }}</small
            >
            <small>{{ s.art.checked ? '图片检查 ' + stamp(s.art.checked) : '等待图片同步' }}</small>
            <small v-if="s.art.error" class="error">{{ s.art.error }}。已保留可用图片。</small>
          </div>
          <CodeSource v-if="s.codes" :source="s" :key="s.id" />
          <CodeSource v-if="s.rewards" :source="s" :key="s.id + '-rewards'" rewards />
          <small v-if="s.error" class="error">{{ s.error }}</small>
          <div class="game-controls">
            <button class="outline" :disabled="busy" @click="toggle(s)">
              <Play v-if="s.paused" /><Pause v-else />{{ s.paused ? '恢复采集' : '暂停采集' }}
            </button>
            <button
              class="outline"
              :disabled="busy"
              @click="change('games/' + s.id + '/sync', '已安排单独同步' + s.name)"
            >
              <CloudDownload />单独同步
            </button>
          </div>
        </div>
      </section>
    </div>
  </div>
  <ArtworkEditor v-if="current" :game="current" @close="editing = ''" />
</template>
<style scoped>
.art-settings {
  border-top: 1px solid var(--line);
  margin-top: 16px;
  padding-top: 11px;
}
.art-settings small {
  font-size: 12px;
}
.rotating {
  animation: rotate 1s linear infinite;
}
@keyframes rotate {
  to {
    transform: rotate(360deg);
  }
}
</style>
