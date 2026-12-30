<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { Mail, Monitor, Smartphone, AlignLeft } from '@lucide/vue'
import { errMessage } from '../api'
import SelectMenu from '../SelectMenu.vue'
import { adminRequest } from './manage'

interface Sample {
  name: string
  subject: string
  preview: string
  text: string
  html: string
}

const modes = [
  { id: 'wide', name: '桌面', icon: Monitor },
  { id: 'phone', name: '手机', icon: Smartphone },
  { id: 'text', name: '纯文本', icon: AlignLeft },
] as const
const mode = ref<(typeof modes)[number]['id']>('wide')
const samples = shallowRef<Sample[]>([])
const selected = ref(0)
const current = computed(() => samples.value[selected.value])
const options = computed(() => samples.value.map((item, value) => ({ label: item.name, value })))
const error = ref('')
// Samples are independent of SMTP credentials and dashboard refreshes.
async function load() {
  error.value = ''
  try {
    samples.value = await adminRequest<Sample[]>('smtp/preview', 'GET')
    if (!samples.value.length) error.value = '暂无邮件示例'
  } catch (e) {
    error.value = errMessage(e)
  }
}
onMounted(load)
</script>

<template>
  <section class="panel mail-preview">
    <div v-if="error" class="admin-warning" role="alert">
      {{ error }} <button class="link" @click="load">重试</button>
    </div>
    <p v-else-if="!current" class="board" role="status">正在加载邮件示例…</p>
    <template v-else>
      <div class="preview-controls">
        <SelectMenu v-model="selected" label="邮件类型" :options="options"><Mail /></SelectMenu>
        <div class="segments" role="group" aria-label="预览方式">
          <button v-for="m in modes" :key="m.id" :aria-pressed="mode === m.id" @click="mode = m.id">
            <component :is="m.icon" />{{ m.name }}
          </button>
        </div>
      </div>
      <div class="envelope" aria-live="polite">
        <h2>{{ current.subject }}</h2>
        <p class="hint">{{ current.preview }}</p>
      </div>
      <div class="mail-canvas">
        <pre v-if="mode === 'text'">{{ current.text }}</pre>
        <iframe
          v-else
          :key="selected"
          :class="{ phone: mode === 'phone' }"
          :title="current.name + '邮件示例'"
          sandbox=""
          referrerpolicy="no-referrer"
          :srcdoc="current.html"
        ></iframe>
      </div>
      <p class="preview-note">内容均为示例。预览不会发送邮件，邮件内的链接已停用。</p>
    </template>
  </section>
</template>

<style scoped>
.mail-preview {
  min-width: 0;
}
.preview-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: var(--pad);
}
.preview-controls .select-menu {
  min-width: 172px;
}
.preview-controls svg {
  width: 16px;
}
.envelope {
  padding: var(--g) var(--pad);
  border-top: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.envelope h2 {
  display: block;
  line-height: 1.5;
}
.envelope .hint {
  margin: 5px 0 0;
}
.mail-canvas {
  background: var(--soft);
  border-block: 1px solid var(--line);
}
iframe {
  display: block;
  width: 100%;
  height: clamp(465px, 72vh, 800px);
  margin: 0 auto;
  border: 0;
}
iframe.phone {
  max-width: 390px;
  box-shadow: 0 0 0 1px var(--line);
}
pre {
  color: var(--text);
  padding: var(--pad);
  margin: 0 auto;
  max-width: 700px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  font:
    14px/1.8 ui-monospace,
    monospace;
}
.preview-note {
  margin: 0;
  padding: 14px var(--pad);
  color: var(--muted);
  font-size: 13px;
}
@media (max-width: 660px) {
  .preview-controls .select-menu,
  .segments {
    width: 100%;
  }
  .segments button {
    flex: 1;
    padding: 0 6px;
  }
}
@media (max-width: 395px) {
  .segments svg {
    display: none;
  }
}
</style>
