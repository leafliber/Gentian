<script setup lang="ts">
import { computed, ref } from 'vue'
import { Gift, RefreshCw } from '@lucide/vue'
import { busy, change, stamp, useResource, type Source } from './manage'
import type { CodeDrop } from '../api'
import CodeRecords from './CodeRecords.vue'
const props = defineProps<{ source: Source; rewards?: boolean }>()
const show = ref(false)
const path = 'games/' + props.source.id + (props.rewards ? '/rewards' : '/codes')
const title = props.rewards ? '常驻码与活动福利码' : '前瞻兑换码'
type Log = { drop: string; at: number; note: string; body: string; revision: number }
const { data, failure, load } = useResource<{ items: CodeDrop[]; history: Log[] }>(() =>
  show.value
    ? 'code-drops?game=' + props.source.id + '&group=' + (props.rewards ? 'rewards' : 'live')
    : '',
)
const status = computed(() => (props.rewards ? props.source.rewards : props.source.codes))
function label(h: Log) {
  const d = data.value?.items.find((d) => d.id === h.drop)
  return d?.category ? d.codes[0]?.value : d?.version
}
</script>
<template>
  <section v-if="status" class="art-settings code-source">
    <div class="bar">
      <button class="admin-link" :aria-expanded="show" @click="show = !show">
        <Gift />{{ title }} · {{ status.enabled ? '已开启' : '已关闭' }}
      </button>
      <button
        class="admin-link"
        :disabled="busy || status.busy"
        @click="change(path + '/sync', '已安排刷新兑换码')"
      >
        <RefreshCw :class="{ rotating: status.busy }" />{{ status.busy ? '同步中' : '刷新' }}
      </button>
    </div>
    <small :class="{ error: status.failures }">{{ status.note || '等待首次检查' }}</small>
    <small v-if="source.paused">游戏已暂停采集</small>
    <small v-else-if="status.enabled && status.next">下次检查 {{ stamp(status.next, true) }}</small>
    <template v-if="show">
      <p v-if="rewards">国服通用码按游戏和码值去重，同类新码合并提醒。首次同步只收录。</p>
      <p v-else>
        {{ source.id === 'ww' ? '库街区官方回顾与发布者评论' : '米游社官方动态与直播间' }} · 国服
      </p>
      <small
        >最近检查 {{ stamp(status.checked, true) }} · 上次成功 {{ stamp(status.success, true) }}</small
      >
      <label class="setting"
        ><span>自动获取{{ title }}</span>
        <input
          class="switch"
          type="checkbox"
          :checked="status.enabled"
          :disabled="busy || status.busy"
          @click.prevent="
            change(
              path,
              status.enabled ? '已停用自动获取，保留原有记录' : '已启用自动获取',
              { enabled: !status.enabled },
              'PUT',
            )
          "
      /></label>
      <div v-if="failure" class="error">
        {{ failure }} <button class="link" @click="load()">重试</button>
      </div>
      <template v-if="data">
        <CodeRecords :items="data.items" />
        <details class="history" v-if="data.history.length">
          <summary>最近变更 · {{ data.history.length }} 次</summary>
          <details v-for="h in data.history" :key="h.drop + h.revision">
            <summary>{{ stamp(h.at, true) }} · {{ label(h) }} · 第 {{ h.revision }} 版</summary>
            <p>{{ h.note }}</p>
            <pre>{{ JSON.stringify(JSON.parse(h.body), null, 2) }}</pre>
          </details>
        </details>
      </template>
    </template>
  </section>
</template>
<style scoped>
.code-source {
  font-size: 13px;
  overflow-wrap: anywhere;
  min-width: 0;
}
.history,
.history details {
  margin-top: 12px;
}
.history pre {
  max-height: 240px;
  white-space: pre-wrap;
  overflow: auto;
}
</style>
