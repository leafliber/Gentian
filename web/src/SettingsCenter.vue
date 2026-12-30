<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import {
  BellRing,
  CalendarSync,
  ChevronDown,
  Gamepad2,
  List,
  ListChecks,
  Plus,
  Sparkles,
  UserRound,
} from '@lucide/vue'
import { settingsPages, settingsPath, type SettingsSection } from './panels'
import { availableGames, busy, go, me, openPanel, setting } from './store'
import { newSubscription } from './setup'

const groups = [
  { title: '订阅管理', items: ['games', 'tasks', 'ai'] },
  { title: '通知与同步', items: ['channels', 'calendar'] },
  { title: '账号', items: ['keys'] },
] as const
const icons = {
  games: Gamepad2,
  tasks: ListChecks,
  ai: Sparkles,
  channels: BellRing,
  calendar: CalendarSync,
  keys: UserRound,
}
const expanded = ref(false)
const toggle = ref<HTMLButtonElement>()
const content = ref<HTMLElement>()

function collapse() {
  if (!expanded.value) return
  expanded.value = false
  toggle.value?.focus({ preventScroll: true })
}
function choose(key: SettingsSection) {
  if (key === setting.value) return collapse()
  go(settingsPath(key, me.value?.assistantConnected))
}
function addGame() {
  collapse()
  openPanel(newSubscription)
}
watch(setting, async () => {
  expanded.value = false
  await nextTick()
  content.value?.focus({ preventScroll: true })
})
</script>

<template>
  <div class="settings-center">
    <aside @keydown.esc="collapse">
      <button
        ref="toggle"
        class="directory"
        aria-controls="settings-menu"
        :aria-expanded="expanded"
        @click="expanded = !expanded"
      >
        <List />设置目录<ChevronDown />
      </button>
      <nav id="settings-menu" aria-label="设置中心" :class="{ expanded }">
        <div v-for="group in groups" :key="group.title" class="group">
          <small>{{ group.title }}</small>
          <button
            v-for="key in group.items"
            :key="key"
            :aria-current="key === setting ? 'page' : undefined"
            :disabled="busy"
            @click="choose(key)"
          >
            <component :is="icons[key]" />{{ settingsPages[key].title }}
          </button>
        </div>
        <button
          v-if="availableGames.length"
          class="outline add"
          :class="{ 'desktop-only': setting === 'games' }"
          :disabled="busy"
          @click="addGame"
        >
          <Plus />添加游戏
        </button>
      </nav>
    </aside>
    <div ref="content" class="settings-content" tabindex="-1">
      <slot />
    </div>
  </div>
</template>

<style scoped>
.settings-center {
  display: grid;
  grid-template-columns: clamp(176px, 17vw, 202px) minmax(0, 1fr);
  gap: clamp(24px, 3vw, 44px);
  align-items: start;
}
aside {
  display: block;
  position: sticky;
  top: 20px;
}
.directory {
  display: none;
}
.group + .group {
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--line);
}
.group small {
  margin: 0 13px 9px;
  font-weight: 550;
  letter-spacing: 0.05em;
}
nav button {
  width: 100%;
  min-height: 44px;
  border-radius: 11px;
  font-weight: 550;
  color: var(--text);
}
.group button {
  justify-content: flex-start;
  padding: 0 12px;
  gap: 10px;
}
.group button:hover {
  background: var(--paper);
}
.group button[aria-current] {
  background: var(--tint);
  color: var(--accent);
  font-weight: 650;
}
nav .add {
  margin-top: 22px;
  color: var(--accent);
}
.settings-content {
  min-width: 0;
  overflow-wrap: anywhere;
}
.settings-content:focus {
  outline: none;
}
.settings-content :deep(h1) {
  font-size: 25px;
}
@media (max-height: 560px) {
  aside {
    position: static;
  }
}
@media (max-width: 920px) {
  .desktop-only {
    display: none;
  }
  .settings-center {
    display: block;
  }
  aside {
    position: static;
    margin: -8px 0 6px;
  }
  .directory {
    display: flex;
    min-height: 44px;
    font-weight: 570;
    color: var(--accent);
  }
  .directory svg:last-child {
    width: 15px;
  }
  .directory[aria-expanded='true'] svg:last-child {
    transform: rotate(180deg);
  }
  nav {
    display: none;
  }
  nav.expanded {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 4px;
    border-radius: var(--r);
    background: var(--paper);
    border: 1px solid var(--line);
    padding: 8px;
    margin: 4px 0 14px;
  }
  .group {
    display: contents;
  }
  .group small {
    display: none;
  }
  .group button {
    padding: 0 8px;
    gap: 7px;
    font-size: 13px;
  }
  nav .add {
    grid-column: 1 / -1;
    margin-top: 3px;
  }
  .settings-content :deep(h1) {
    font-size: 22px;
  }
}
@media (max-width: 365px) {
  .group button {
    padding-inline: 4px;
    gap: 5px;
    font-size: 12.5px;
  }
  .group svg {
    width: 15px;
  }
}
</style>
