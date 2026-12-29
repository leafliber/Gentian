<script setup lang="ts">
import { computed, ref, nextTick, watch } from 'vue'
import { ArrowUpRight, CalendarPlus, Check, Copy, ChevronDown, ShieldCheck } from '@lucide/vue'
import { calendarLinks } from './setup'
import { me } from './store'

const address = computed(() => me.value?.calendar || '')
const links = computed(() => calendarLinks(address.value))
const opened = ref('')
const input = ref<HTMLInputElement>()
const manual = ref(false)
const copied = ref(false)
watch(address, () => {
  opened.value = ''
  copied.value = manual.value = false
})
async function copy() {
  try {
    await navigator.clipboard.writeText(address.value)
    copied.value = true
    opened.value = '地址已复制。在日历应用中选择「订阅日历」，粘贴地址即可。'
  } catch {
    manual.value = true
    await nextTick()
    input.value?.focus()
    input.value?.select()
    opened.value = '浏览器无法自动复制，请手动复制下方地址。'
  }
}
function launch(provider: 'google' | 'outlook') {
  const url = links.value?.[provider]
  if (!url) return
  window.open(url, '_blank', 'noopener,noreferrer')
  opened.value =
    provider === 'google'
      ? '请在电脑版 Google 日历中确认。未出现提示时，复制地址后从「其他日历」选择「通过网址添加」。'
      : '请在 Outlook 中确认。未出现提示时，复制地址后从「添加日历」选择「从 Web 订阅」。'
}
</script>

<template>
  <section v-if="address" class="connect">
    <h2>订阅到日历</h2>
    <p>只需添加一次。以后更改订阅或官方调整时间，日历应用会按自己的频率刷新。</p>
    <div class="connect-actions">
      <a
        v-if="links"
        class="launch"
        :href="links.native"
        rel="noreferrer"
        @click="opened = '请在日历应用中确认订阅。没有弹出窗口？复制地址，在应用中手动添加订阅。'"
        ><CalendarPlus />打开系统日历<ArrowUpRight
      /></a>
      <button class="outline" @click="copy">
        <Check v-if="copied" /><Copy v-else />{{ copied ? '已复制地址' : '复制订阅地址' }}
      </button>
    </div>
    <div v-if="links?.google" class="providers">
      <button class="link" @click="launch('google')">Google 日历<ArrowUpRight /></button>
      <button class="link" @click="launch('outlook')">Outlook.com<ArrowUpRight /></button>
    </div>
    <small v-else class="local"
      >本地地址只能在可访问此站点的设备上使用。在线日历需要公开可访问的 HTTPS 地址。</small
    >
    <p class="connect-hint" role="status" v-if="opened">{{ opened }}</p>
    <p class="private">
      <ShieldCheck />持有地址的人可读取日程。打开第三方日历时，该服务会收到私人地址。
    </p>
    <details :open="manual" @toggle="manual = ($event.target as HTMLDetailsElement).open">
      <summary>查看地址和手动订阅方法<ChevronDown /></summary>
      <input ref="input" aria-label="私人日历地址" readonly :value="address" @focus="input?.select()" />
      <p><b>苹果日历</b>　选择「添加日历」中的「添加订阅日历」，粘贴地址并确认。</p>
      <p><b>Google 日历</b>　在电脑网页版中，点「其他日历」旁的加号，选择「通过网址添加」。</p>
      <p><b>Outlook</b>　在网页版中依次选择「添加日历」「从 Web 订阅」。</p>
      <p>选择订阅才能持续同步。直接导入 .ics 文件只会添加当前这份日程。</p>
    </details>
  </section>
</template>

<style scoped>
.connect {
  min-width: 0;
}
.connect > p {
  font-size: 14px;
  margin: 7px 0 18px;
}
.connect-actions,
.providers {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}
.connect-actions > * {
  min-height: 46px;
  flex: 1 1 auto;
}
.launch {
  background: var(--fill);
  color: white;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 9px;
  padding: 0 15px;
  border-radius: 11px;
  font-weight: 600;
}
.launch:hover {
  color: white;
  filter: brightness(1.08);
}
.launch svg:last-child,
.providers svg {
  width: 15px;
}
.providers {
  gap: 18px;
  margin-top: 9px;
  font-size: 13px;
}
.providers button {
  gap: 4px;
}
.local {
  margin-top: 12px;
}
.connect .private {
  color: var(--muted);
  font-size: 12px;
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 13px 0;
}
.private svg {
  width: 16px;
  height: 16px;
  margin-top: 2px;
}
.connect .connect-hint {
  background: var(--tint);
  color: var(--text);
  border-radius: 10px;
  padding: 10px 14px;
  margin: 12px 0;
  font-size: 13px;
}
details {
  border-top: 1px solid var(--line);
  padding-top: 14px;
  margin: 16px 0 0;
}
summary {
  list-style: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
}
summary::-webkit-details-marker {
  display: none;
}
details[open] svg {
  transform: rotate(180deg);
}
input {
  margin-top: 12px;
  font-size: 16px;
}
@media (max-width: 480px) {
  .connect-actions {
    display: grid;
  }
  .connect > p {
    font-size: 13px;
  }
}
</style>
