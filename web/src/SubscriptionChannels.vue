<script setup lang="ts">
import { computed } from 'vue'
import { BellRing, Bot, ArrowUpRight, CalendarPlus, Mail, Monitor } from '@lucide/vue'
import { busy, me, pushSupported } from './store'

const props = defineProps<{ canSync: boolean; codeAlerts: boolean; dayOnly: boolean }>()
const calendar = defineModel<boolean>('calendar', { required: true })
const alarms = defineModel<boolean>('alarms', { required: true })
const mail = defineModel<boolean>('mail', { required: true })
const push = defineModel<boolean>('push', { required: true })
const emit = defineEmits<{ requestPush: [] }>()
const supportsPush = pushSupported()
const calendarHint = computed(() => {
  if (!props.canSync) return '请先选择日程，或在上一步开启兑换码、周期任务的日历同步。'
  if (me.value?.calendar) return '沿用原有私人地址，已经添加的日历无需重复订阅。'
  return '保存后可一键打开系统日历，或复制地址持续订阅。'
})

function selectPush(event: Event) {
  const checkbox = event.target as HTMLInputElement
  if (!checkbox.checked) {
    push.value = false
    return
  }
  // Only show the device as selected once the user has granted permission.
  checkbox.checked = false
  emit('requestPush')
}
</script>
<template>
  <p v-if="me?.notificationsPaused" class="notice">
    管理员已暂停此账号的浏览器和邮件通知。仍可使用私人日历。
  </p>
  <p v-if="dayOnly" class="notice">此项目前只有日期，日历将按全天显示，暂时没有定时提醒。</p>
  <fieldset :disabled="busy" class="panel channels" aria-label="接收方式">
    <label class="setting channel">
      <span class="channel-icon"><CalendarPlus /></span>
      <span
        >私人日历<small>{{ calendarHint }}</small></span
      >
      <input
        type="checkbox"
        class="switch"
        :checked="canSync && calendar"
        @change="calendar = ($event.target as HTMLInputElement).checked"
        :disabled="!!me?.calendar || !canSync"
      />
    </label>
    <label v-if="canSync && calendar && !dayOnly" class="alarms">
      <input type="checkbox" v-model="alarms" />
      <span>日历内提醒<small>按设置的提前时间写入所有订阅，能否提醒由日历应用决定。</small></span>
    </label>
    <label class="setting channel">
      <span class="channel-icon"><Monitor /></span>
      <span
        >浏览器通知<small>{{
          supportsPush
            ? '仅此设备。首次开启时请允许浏览器发送通知。'
            : '当前环境不支持推送，请改用邮件或日历。'
        }}</small></span
      >
      <input
        type="checkbox"
        class="switch"
        :checked="push"
        @change="selectPush"
        :disabled="!push && !supportsPush"
      />
    </label>
    <label class="setting channel">
      <span class="channel-icon"><Mail /></span>
      <span
        >邮件通知<small>{{
          !me?.smtp ? '站点尚未开启邮件服务。' : me.email || '通过验证的邮箱接收提醒。'
        }}</small></span
      >
      <input type="checkbox" class="switch" v-model="mail" :disabled="!me?.smtp" />
    </label>
    <a class="setting channel" href="/subscriptions/ai" target="_blank" rel="noopener noreferrer">
      <span class="channel-icon"><Bot /></span
      ><span>AI 助手<small>在新标签页连接并定制简报。写入权限逐项授权，不影响当前选择。</small></span
      ><ArrowUpRight />
    </a>
  </fieldset>
  <p class="notice" v-if="!push && !mail && codeAlerts">
    新码和兑换截止提醒需要开启浏览器或邮件通知。日历只同步已公布的截止时间。
  </p>
  <p class="notice" v-else-if="!push && !mail">
    {{
      calendar && canSync
        ? '在日历应用中确认订阅后，日程会随应用刷新。'
        : '未开启主动通知。保存后可在「日历」和「我的订阅」查看日程。'
    }}
  </p>
  <p v-else class="notice">
    <BellRing />{{
      me?.prefs.muteChanges
        ? '日程变更通知已关闭，可在「我的订阅」开启。'
        : '改期和取消也会通过已开启的渠道通知，可在「我的订阅」关闭。'
    }}
  </p>
</template>
<style scoped>
fieldset.channels {
  margin: 0;
  min-width: 0;
  padding: 4px 24px;
}
.channels .channel {
  gap: 16px;
  min-height: 92px;
  padding: 18px 0;
  font-size: 15px;
  cursor: pointer;
}
.channel-icon {
  width: 42px;
  height: 42px;
  display: grid;
  place-items: center;
  background: var(--soft);
  border-radius: 13px;
  color: var(--text);
}
.channel .channel-icon:first-of-type {
  flex: none;
}
.channel-icon svg {
  width: 21px;
  height: 21px;
}
.channel > span:nth-child(2) {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.channel:has(input:checked) .channel-icon {
  background: var(--tint);
  color: var(--accent);
}
.channel small {
  font-size: 13px;
}

.alarms {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px;
  border-radius: 12px;
  background: var(--soft);
  font-size: 13px;
  margin: 0 0 4px;
}
.alarms input {
  margin-top: 2px;
}
@media (max-width: 1050px) {
  fieldset.channels {
    padding-inline: 16px;
  }
}
@media (max-width: 560px) {
  .channels .channel {
    gap: 10px;
    font-size: 14px;
  }
  .channel small {
    font-size: 12px;
  }
  .channel-icon {
    width: 34px;
    height: 34px;
    border-radius: 10px;
  }
}
</style>
