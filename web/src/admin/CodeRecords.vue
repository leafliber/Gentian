<script setup lang="ts">
import { ExternalLink } from '@lucide/vue'
import type { CodeDrop } from '../api'
import { codeExpiry, codeState, dropTitle, sourceLabel } from '../codes'
import { stamp } from './manage'
defineProps<{ items: CodeDrop[] }>()
</script>
<template>
  <div class="code-records">
    <details v-for="d in items" :key="d.id">
      <summary>
        {{ dropTitle(d) }} · {{ sourceLabel(d) }} ·
        {{ d.replacedBy ? '已归入前瞻' : codeState(d, Date.now()) }} ·
        {{ d.category ? d.codes[0]?.value : d.codes.filter((c) => !c.revoked).length + ' 条' }}
      </summary>
      <p>{{ codeExpiry(d, Date.now()) }}</p>
      <p v-if="d.start">开播 {{ d.start.slice(0, 16).replace('T', ' ') }}（北京时间）</p>
      <p v-if="d.conflict" class="error">时间待核对，自动暂停截止提醒。</p>
      <div v-for="c in d.codes" :key="c.id">
        <b>{{ c.value }} {{ c.revoked ? '（已撤回）' : '' }}</b> {{ c.reward }}
        <small
          >首次收录 {{ stamp(c.found, true) }}
          <template v-if="c.released"> · 公布 {{ stamp(c.released, true) }}</template></small
        >
      </div>
      <div v-for="s in d.sources" :key="s.key">
        <a class="admin-link" v-if="s.url" :href="s.url" target="_blank" rel="noreferrer"
          >{{ s.label }} <ExternalLink
        /></a>
        <b v-else>{{ s.label }}</b>
        <small
          >{{ s.origin ? s.origin + ' · ' : '' }}{{ s.method || '官方预告' }} ·
          {{ s.community ? '首次收录于 ' : s.key.startsWith('comment-') ? '回顾帖发布于 ' : ''
          }}{{ stamp(s.at, true) }}</small
        >
        <p v-if="s.evidence">{{ s.evidence }}</p>
        <small v-if="s.values?.length">{{ s.values.join('、') }}</small>
      </div>
      <a class="admin-link" :href="'/?event=' + d.id" target="_blank" rel="noopener"
        >查看前台 <ExternalLink
      /></a>
    </details>
    <small v-if="!items.length">暂未收录兑换码。</small>
  </div>
</template>
<style scoped>
.code-records {
  overflow-wrap: anywhere;
  font-size: 13px;
}
.code-records details {
  margin-top: 12px;
}
.code-records summary {
  cursor: pointer;
  color: var(--accent);
}
.code-records p {
  white-space: pre-line;
  margin: 7px 0;
}
.code-records details > div {
  padding: 9px 0;
  border-top: 1px solid var(--line);
}
</style>
