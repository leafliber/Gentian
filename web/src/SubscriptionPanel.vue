<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { X } from '@lucide/vue'
import { busy, closePanel } from './store'
import type { panelFor } from './panels'
import Setup from './Setup.vue'

defineProps<{ panel: NonNullable<ReturnType<typeof panelFor>>; now: number }>()
const dialog = ref<HTMLDialogElement>()
onMounted(() => dialog.value?.showModal())
onBeforeUnmount(() => dialog.value?.close())
function dismiss() {
  if (!busy.value) closePanel()
}
</script>

<template>
  <dialog
    class="game-dialog"
    ref="dialog"
    aria-labelledby="panel-title"
    @cancel.prevent="dismiss"
    @click.self="dismiss"
  >
    <section>
      <header class="bar">
        <h2 id="panel-title">{{ panel.title }}</h2>
        <button class="quiet" :disabled="busy" aria-label="关闭" @click="dismiss"><X /></button>
      </header>
      <div class="content">
        <Setup :key="panel.route" :now="now" :embedded-search="panel.search" />
      </div>
    </section>
  </dialog>
</template>

<style scoped>
:global(html:has(dialog.game-dialog[open])) {
  overflow: hidden;
}
.game-dialog {
  --pad: 22px;
  --limit: calc(100dvh - 48px);
  width: min(980px, calc(100% - 48px));
  max-width: 100%;
  max-height: var(--limit);
  margin: auto;
  border: 0;
  border-radius: 22px;
  overflow: hidden;
  box-shadow:
    0 24px 80px #080e2940,
    0 3px 12px #080e291f;
}
.game-dialog::backdrop {
  background: #10173966;
  backdrop-filter: blur(3px);
}
.game-dialog > section {
  max-height: var(--limit);
  display: flex;
  flex-direction: column;
}
header {
  flex: none;
  padding: 12px var(--pad);
  border-bottom: 1px solid var(--line);
}
header h2 {
  font-size: 20px;
}
header .quiet {
  width: 42px;
  min-height: 42px;
  border-radius: 50%;
  background: var(--soft);
}
.content {
  display: flex;
  flex-direction: column;
  flex: 1 1 auto;
  min-height: 0;
  background: var(--bg);
  overflow-wrap: anywhere;
}
.content > :deep(.empty) {
  margin: var(--pad);
  overflow: auto;
}
@media (max-width: 755px), (max-height: 500px) {
  .game-dialog {
    --limit: 100dvh;
    --pad: 15px;
    width: 100%;
    height: var(--limit);
    border-radius: 0;
  }
  .game-dialog > section {
    height: 100%;
  }
  header {
    padding-block: max(8px, env(safe-area-inset-top)) 8px;
  }
  header .quiet {
    width: 44px;
    min-height: 44px;
  }
}
@media (prefers-reduced-motion: no-preference) {
  .game-dialog[open] {
    animation: enter 0.18s ease-out;
  }
  @keyframes enter {
    from {
      transform: scale(0.985);
      opacity: 0.7;
    }
  }
}
</style>
