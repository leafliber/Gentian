<script setup lang="ts">
import { Database, KeyRound, Images, CloudDownload } from '@lucide/vue'
import type { StorageReport } from './manage'
defineProps<{ report: StorageReport }>()
function bytes(value: number) {
  if (value < 1024) return value + ' B'
  const unit = Math.min(3, Math.floor(Math.log2(value) / 10))
  return (value / 1024 ** unit).toFixed(1) + ' ' + ['B', 'KiB', 'MiB', 'GiB'][unit]
}
</script>

<template>
  <section class="panel board storage">
    <div class="bar">
      <h2>数据存储</h2>
      <code :title="report.root">{{ report.root }}</code>
    </div>
    <dl>
      <div>
        <dt><Database />业务数据库</dt>
        <dd>{{ bytes(report.database + report.sidecars) }}</dd>
        <small>db/ · 含 SQLite 日志</small>
      </div>
      <div>
        <dt><KeyRound />站点密钥</dt>
        <dd>随库备份</dd>
        <small>secrets/ · 限制访问</small>
      </div>
      <div>
        <dt><Images />自定义图片</dt>
        <dd>
          {{ bytes(report.uploads.bytes) }} <span>· {{ report.uploads.files }} 张</span>
        </dd>
        <small>uploads/ · 需备份</small>
      </div>
      <div>
        <dt><CloudDownload />官方图片缓存</dt>
        <dd>
          {{ bytes(report.cache.bytes) }} <span>· {{ report.cache.files }} 张</span>
        </dd>
        <small>cache/ · 可重新获取</small>
      </div>
    </dl>
    <p>应用 {{ report.build }} · 数据库版本 {{ report.schema }} · 恢复时请使用同一份备份中的密钥和数据。</p>
  </section>
</template>

<style scoped>
.storage {
  min-width: 0;
}
.storage code {
  color: var(--text);
  background: var(--soft);
  padding: 3px 9px;
  font-size: 12px;
  border-radius: 7px;
  max-width: 65%;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.storage dl {
  margin: 22px 0 0;
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  row-gap: 20px;
}
.storage dl > div + div {
  border-left: 1px solid var(--line);
  padding-left: clamp(12px, 2vw, 28px);
}
.storage dt {
  display: flex;
  gap: 7px;
  align-items: center;
  color: var(--text);
  font-size: 13px;
}
.storage svg {
  color: var(--accent);
  width: 16px;
  height: 16px;
}
.storage dd {
  margin: 7px 0 2px;
  font-size: 17px;
  font-weight: 610;
  font-variant-numeric: tabular-nums;
}
.storage dd span,
.storage small,
.storage p {
  color: var(--muted);
  font-size: 12px;
  font-weight: 430;
}
.storage p {
  border-top: 1px solid var(--line);
  padding-top: 12px;
  margin: 17px 0 0;
}
@media (max-width: 970px) {
  .storage dl {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .storage dl > div:nth-child(odd) {
    border: 0;
    padding: 0;
  }
}
@media (max-width: 500px) {
  .storage dd {
    font-size: 15px;
  }
  .storage small {
    font-size: 11px;
  }
  .storage dl > div {
    padding-right: 6px;
  }
}
</style>
