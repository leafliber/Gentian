<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  BellRing,
  Bot,
  CalendarSync,
  ChevronDown,
  ChevronRight,
  LogOut,
  Settings2,
  UserRound,
} from '@lucide/vue'
import type { User } from './api'
import { accountPages, settingsPath } from './panels'
import { activeChannels, busy, logout, go, page, panel, routeSearch, run } from './store'

const props = defineProps<{ user: User }>()
const root = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()
const expanded = ref(false)
const nickname = computed(() => props.user.email?.split('@')[0] || '我的账号')
const initial = computed(() => props.user.email && Array.from(nickname.value)[0]?.toUpperCase())
const entries = computed(() => [
  {
    ...accountPages.channels,
    icon: BellRing,
    status: props.user.notificationsPaused
      ? '已暂停'
      : activeChannels.value
        ? activeChannels.value.split('、').length + ' 种方式'
        : '未开启',
  },
  { ...accountPages.calendar, icon: CalendarSync, status: props.user.calendar ? '已生成' : '未生成' },
  {
    ...accountPages.ai,
    path: settingsPath('ai', props.user.assistantConnected),
    icon: Bot,
    status: props.user.assistantConnected ? '已连接' : '未连接',
  },
])
function dismiss() {
  expanded.value = false
  trigger.value?.focus({ preventScroll: true })
}
function outside(event: Event) {
  if (expanded.value && !root.value?.contains(event.target as Node)) expanded.value = false
}
function choose(path: string) {
  dismiss()
  go(path)
}
function signOut() {
  dismiss()
  if (confirm('退出当前账号？此设备将不再接收提醒。')) run(logout)
}
watch([page, routeSearch, panel], () => (expanded.value = false))
onMounted(() => {
  document.addEventListener('pointerdown', outside)
  document.addEventListener('focusin', outside)
})
onUnmounted(() => {
  document.removeEventListener('pointerdown', outside)
  document.removeEventListener('focusin', outside)
})
</script>

<template>
  <div class="profile" ref="root" @keydown.esc="dismiss">
    <button
      class="profile-trigger"
      ref="trigger"
      aria-label="个人菜单"
      title="个人菜单"
      aria-controls="profile-menu"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
    >
      <span class="portrait" aria-hidden="true"
        ><template v-if="initial">{{ initial }}</template
        ><UserRound v-else
      /></span>
      <span class="nickname">{{ nickname }}</span><ChevronDown />
    </button>
    <div v-if="expanded" id="profile-menu" class="panel">
      <div class="identity">
        <span class="portrait" aria-hidden="true"
          ><template v-if="initial">{{ initial }}</template
          ><UserRound v-else
        /></span>
        <span
          ><b>{{ nickname }}</b
          ><small>{{ user.email || '订阅账号 ' + user.id.slice(0, 7) }}</small></span
        >
      </div>
      <button :disabled="busy" @click="choose(settingsPath('games'))">
        <Settings2 />设置中心<ChevronRight class="tail" />
      </button>
      <div role="group" aria-label="接收与服务" class="services">
        <small>接收与服务</small>
        <button v-for="item in entries" :key="item.path" :disabled="busy" @click="choose(item.path)">
          <component :is="item.icon" />{{ item.title }}<small>{{ item.status }}</small>
        </button>
      </div>
      <button :disabled="busy" @click="choose(accountPages.keys.path)">
        <UserRound />{{ accountPages.keys.title }}<ChevronRight class="tail" />
      </button>
      <button :disabled="busy" @click="signOut"><LogOut />退出登录</button>
    </div>
  </div>
</template>

<style scoped>
.profile {
  position: relative;
  margin-left: 5px;
}
.profile-trigger {
  min-height: 44px;
  font-weight: 570;
}
.portrait {
  width: 35px;
  height: 35px;
  border-radius: 50%;
  background: linear-gradient(135deg, #7f89fd, #424bc6);
  font-size: 16px;
  font-weight: 650;
  color: white;
  display: grid;
  place-items: center;
  flex: none;
}
.nickname {
  max-width: 88px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.profile-trigger > svg,
.tail {
  width: 15px;
  color: var(--muted);
}
.profile-trigger[aria-expanded='true'] {
  color: var(--accent);
}
.profile-trigger[aria-expanded='true'] .portrait {
  box-shadow:
    0 0 0 2px var(--paper),
    0 0 0 4px var(--accent);
}
.profile-trigger[aria-expanded='true'] > svg {
  transform: rotate(180deg);
}
#profile-menu {
  position: absolute;
  z-index: 8;
  right: 0;
  top: calc(100% + 9px);
  width: min(272px, 92vw);
  max-height: calc(100dvh - 86px);
  overflow: auto;
  overscroll-behavior: contain;
  padding: 7px;
  border-radius: 16px;
  box-shadow:
    0 14px 44px #1d25451c,
    0 3px 12px #10173914;
}
.identity {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 12px 12px 15px;
  overflow-wrap: anywhere;
}
.identity .portrait {
  width: 41px;
  height: 41px;
}
.identity b {
  font-size: 16px;
}
.identity small {
  margin-top: 1px;
}
.services {
  border-block: 1px solid var(--line);
  padding: 11px 0 5px;
  margin-bottom: 5px;
}
.services > small {
  margin: 0 12px 4px;
}
.panel button {
  width: 100%;
  justify-content: flex-start;
  gap: 11px;
  padding: 0 12px;
  min-height: 44px;
  border-radius: 9px;
  font-weight: 540;
}
.panel button:hover:not(:disabled),
.panel button:focus-visible {
  background: var(--soft);
}
.panel button small,
.tail {
  margin: 0 0 0 auto;
}
@media (max-width: 1150px) {
  .nickname {
    display: none;
  }
}
@media (max-width: 755px) {
  .profile {
    margin-left: 0;
  }
  .portrait {
    width: 32px;
    height: 32px;
  }
  .profile-trigger {
    gap: 5px;
  }
}
</style>
