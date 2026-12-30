<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { X } from '@lucide/vue'
import { alertText, busy, closePanel, error, undoAction, undoToast } from './store'
import type { panelFor } from './panels'
import AccountSettings from './AccountSettings.vue'
import AssistantPage from './AssistantPage.vue'
import SubscriptionCalendar from './SubscriptionCalendar.vue'
import Setup from './Setup.vue'
import TaskPage from './TaskPage.vue'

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
    class="drawer"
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
      <div class="content" :class="{ editor: panel.kind === 'game' }">
        <AssistantPage v-if="panel.kind === 'ai'" embedded />
        <SubscriptionCalendar v-else-if="panel.kind === 'calendar'" embedded />
        <TaskPage v-else-if="panel.kind === 'tasks'" embedded />
        <Setup v-else-if="panel.kind === 'game'" :now="now" :embedded-search="panel.search" />
        <AccountSettings v-else :section="panel.kind" />
      </div>
      <div v-if="error && panel.kind !== 'game'" class="error bar" role="alert">
        {{ error }}<button class="quiet" aria-label="关闭错误提示" @click="error = ''"><X /></button>
      </div>
      <div v-if="alertText" class="success" role="status">
        {{ alertText }}<button v-if="undoAction" :disabled="busy" @click="undoToast">撤销</button>
      </div>
    </section>
  </dialog>
</template>

<style scoped>
:global(html:has(dialog.drawer[open])) {
  overflow: hidden;
}
.drawer {
  width: min(520px, 100%);
  max-width: 100%;
  height: 100dvh;
  max-height: 100dvh;
  margin: 0 0 0 auto;
  border: 0;
  border-radius: 0;
  overflow: hidden;
  box-shadow: -10px 0 42px #11163322;
}
.drawer::backdrop {
  background: #1017394a;
  backdrop-filter: blur(2px);
}
.drawer > section {
  height: 100%;
  display: flex;
  flex-direction: column;
}
header {
  flex: none;
  padding: 12px 20px 12px 24px;
  border-bottom: 1px solid var(--line);
}
header h2 {
  font-size: 20px;
}
header .quiet {
  width: 40px;
  min-height: 40px;
  border-radius: 50%;
  background: var(--soft);
}
.content {
  --pad: 24px;
  flex: 1;
  overflow: auto;
  overscroll-behavior: contain;
  padding: var(--pad) var(--pad) max(var(--pad), env(safe-area-inset-bottom));
  overflow-wrap: anywhere;
}
.content.editor {
  padding: 0;
}
.content.editor > :deep(.empty) {
  margin: var(--pad);
}
.drawer .success,
.drawer .error {
  margin: 0 16px max(14px, env(safe-area-inset-bottom));
  flex: none;
  overflow-wrap: anywhere;
}
@media (max-width: 560px) {
  header {
    padding: 10px 15px;
  }
  .content {
    --pad: 16px;
  }
}
@media (prefers-reduced-motion: no-preference) {
  .drawer[open] {
    animation: enter 0.18s ease-out;
  }
  @keyframes enter {
    from {
      transform: translateX(30px);
      opacity: 0.7;
    }
  }
}
</style>
