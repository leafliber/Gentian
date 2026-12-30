<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowLeft, ArrowRight, CalendarPlus, RefreshCw, Unlink } from '@lucide/vue'
import { api } from './api'
import { busy, go, me, run, toast } from './store'
import { hasCalendarItems, newSubscription } from './setup'
import CalendarOptions from './CalendarOptions.vue'
import CalendarConnect from './CalendarConnect.vue'

defineProps<{ embedded?: boolean }>()

type Action = 'PUT' | 'POST' | 'DELETE'
const pending = ref<Action>()
const confirm = ref<Action>()
const eligible = computed(() => !!me.value && hasCalendarItems(me.value.prefs))
function change(action: Action) {
  if (!me.value?.id || busy.value) return
  if (action !== 'PUT' && confirm.value !== action) {
    confirm.value = action
    return
  }
  pending.value = action
  run(async () => {
    const { calendar } = await api<{ calendar: string }>('me/calendars', action)
    me.value!.calendar = calendar
    confirm.value = undefined
    toast(
      action === 'PUT'
        ? '私人地址已就绪'
        : action === 'POST'
          ? '已重置，请在日历应用中重新订阅'
          : '私人地址已撤销',
    )
  }).finally(() => (pending.value = undefined))
}
</script>
<template>
  <div class="calendar-page" v-if="me?.id">
    <button v-if="!embedded" class="quiet" @click="go('/subscriptions')"><ArrowLeft />我的订阅</button>
    <h1 v-if="!embedded">私人日历</h1>
    <div class="calendar-grid">
      <section class="panel">
        <template v-if="!eligible">
          <h2>先选择要同步的日程</h2>
          <p>订阅游戏、单条日程，或开启兑换码的「订阅日历显示兑换截止」，即可同步到常用日历。</p>
          <button class="primary" @click="go(newSubscription + '?calendar=1')">
            选择游戏<ArrowRight />
          </button>
        </template>
        <template v-else-if="!me.calendar">
          <h2>把日程同步到常用日历</h2>
          <p>
            一个私人地址包含已订阅的所有游戏和单条日程。生成后，可直接打开系统日历，也可以复制地址手动订阅。
          </p>
          <button class="primary" :disabled="busy" @click="change('PUT')">
            <span v-if="pending" class="spinner" /><CalendarPlus v-else />{{
              pending ? '正在生成…' : '生成私人订阅地址'
            }}
          </button>
        </template>
        <CalendarConnect v-if="me.calendar" :class="{ separate: !eligible }" />
      </section>
      <aside>
        <section class="panel">
          <h2>日历设置</h2>
          <CalendarOptions />
          <small v-if="busy && !pending" class="inline" role="status"
            ><span class="spinner" />正在保存日历设置…</small
          >
        </section>
        <section v-if="me.calendar" class="panel manage-link">
          <h2>管理私人地址</h2>
          <p>怀疑链接泄露时可重置地址。撤销后日历停止同步，游戏订阅和通知仍然保留。</p>
          <template v-if="confirm">
            <p>
              {{
                confirm === 'POST'
                  ? '原地址会立即失效，需要重新添加订阅。'
                  : '撤销后所有使用此地址的设备都将停止同步。'
              }}
            </p>
            <div class="bar">
              <button class="quiet" :disabled="busy" @click="confirm = undefined">取消</button>
              <button class="outline" :disabled="busy" @click="change(confirm)">
                <span class="spinner" v-if="pending" />{{ confirm === 'POST' ? '确认重置' : '确认撤销' }}
              </button>
            </div>
          </template>
          <div v-else class="bar">
            <button class="outline" :disabled="busy" @click="change('POST')">
              <RefreshCw />重置地址
            </button>
            <button class="quiet" :disabled="busy" @click="change('DELETE')"><Unlink />撤销地址</button>
          </div>
        </section>
      </aside>
    </div>
  </div>
</template>
<style scoped>
.calendar-page {
  container-type: inline-size;
  max-width: 1040px;
  margin: auto;
}
h1 {
  margin: 8px 0 22px;
}
.calendar-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(340px, 38%);
  gap: var(--gap);
  align-items: start;
}
.panel {
  padding: clamp(18px, 2.5vw, 30px);
  min-width: 0;
  overflow-wrap: anywhere;
}
aside .panel {
  padding: 20px;
}
.separate {
  margin-top: 24px;
}
.calendar-options {
  padding: 0;
  background: none;
  margin-bottom: 0;
}
.manage-link p {
  font-size: 13px;
  margin-bottom: 16px;
}
.primary {
  margin-top: 10px;
  min-height: 44px;
}
@container (max-width: 820px) {
  .calendar-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
