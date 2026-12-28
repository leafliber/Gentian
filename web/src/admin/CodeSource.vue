<script setup lang="ts">
import { ref } from 'vue'
import { Gift, RefreshCw } from '@lucide/vue'
import { busy, change, stamp, useResource, type Source } from './manage'
import type { CodeDrop } from '../api'
import CodeRecords from './CodeRecords.vue'
const props = defineProps<{ source: Source }>()
const show = ref(false)
const path = 'games/' + props.source.id + '/codes'
type Log = { drop: string; at: number; note: string; body: string; revision: number }
const { data, failure, load } = useResource<{ items: CodeDrop[]; history: Log[] }>(
  () => 'code-drops?game=' + props.source.id,
)
</script>
<template>
  <section v-if="source.codes" class="art-settings code-source">
    <div class="bar">
      <button class="admin-link" :aria-expanded="show" @click="show = !show">
        <Gift />前瞻兑换码 · {{ source.codes.enabled ? '已开启' : '已关闭' }}
      </button>
      <button
        class="admin-link"
        :disabled="busy || source.codes.busy"
        @click="change(path + '/sync', '已安排刷新兑换码')"
      >
        <RefreshCw :class="{ rotating: source.codes.busy }" />{{ source.codes.busy ? '同步中' : '刷新' }}
      </button>
    </div>
    <small :class="{ error: source.codes.failures }">{{ source.codes.note || '等待首次检查' }}</small>
    <small v-if="source.paused">游戏已暂停采集</small>
    <small v-else-if="source.codes.enabled && source.codes.next"
      >下次检查 {{ stamp(source.codes.next, true) }}</small
    >
    <template v-if="show">
      <p>{{ source.id === 'ww' ? '库街区官方回顾与发布者评论' : '米游社官方动态与直播间' }} · 国服</p>
      <small
        >最近检查 {{ stamp(source.codes.checked, true) }} · 上次成功
        {{ stamp(source.codes.success, true) }}</small
      >
      <label class="setting"
        ><span>自动获取前瞻兑换码</span>
        <input
          class="switch"
          type="checkbox"
          :checked="source.codes.enabled"
          :disabled="busy || source.codes.busy"
          @click.prevent="
            change(
              path,
              source.codes.enabled ? '已停用自动获取，保留原有记录' : '已启用自动获取',
              { enabled: !source.codes.enabled },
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
            <summary>
              {{ stamp(h.at, true) }} · {{ data.items.find((d) => d.id === h.drop)?.version }} · 第
              {{ h.revision }} 版
            </summary>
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
