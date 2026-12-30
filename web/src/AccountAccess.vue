<script setup lang="ts">
import { onMounted } from 'vue'
import { ArrowLeft, ArrowRight, CalendarDays, BellRing, Gamepad2 } from '@lucide/vue'
import { busy, go, me, toast, page, routeSearch } from './store'
import { calendarPage, newSubscription } from './setup'
import Login from './Login.vue'

const params = new URLSearchParams(routeSearch.value)
const next = page.value === calendarPage ? 'calendar' : params.get('next')
const bind = params.get('mode')
const mode = me.value?.id && (bind === 'bind' || bind === 'add') ? bind : 'login'
const title =
  mode === 'bind'
    ? '绑定邮箱'
    : mode === 'add'
      ? '添加通行密钥'
      : next === 'calendar'
        ? '登录以订阅日历'
        : next === 'new'
          ? '登录后添加订阅'
          : '登录 Gentian'
onMounted(() => {
  if (mode === 'login' && me.value?.id) verified()
})
function verified() {
  if (mode !== 'login') {
    go(
      bind === 'bind' && next === 'mail' ? '/subscriptions?tab=channels' : '/subscriptions?tab=keys',
      true,
    )
    toast(
      mode === 'add'
        ? '已添加通行密钥'
        : next === 'mail'
          ? '邮箱已绑定，可以开启邮件通知'
          : '邮箱已绑定',
    )
  } else {
    go(next === 'new' ? newSubscription : next === 'calendar' ? calendarPage : '/subscriptions', true)
  }
}
</script>
<template>
  <div class="access-page">
    <button class="quiet" :disabled="busy" @click="go(mode === 'login' ? '/' : '/subscriptions')">
      <ArrowLeft />{{ mode === 'login' ? '返回总览' : '我的订阅' }}
    </button>
    <section class="panel access">
      <div class="access-cover">
        <h1>{{ mode === 'login' ? '你的游戏日程' : '管理登录方式' }}</h1>
        <template v-if="mode === 'login'">
          <p>登录后保存选择，在不同设备上查看和修改。</p>
          <ul>
            <li><Gamepad2 />挑选游戏和想关注的内容</li>
            <li><BellRing />设置开服、活动截止和新码提醒</li>
            <li><CalendarDays />把日程同步到常用日历</li>
          </ul>
        </template>
        <p v-else>建议保留两种登录方式，方便更换设备后找回订阅。</p>
      </div>
      <div class="access-form">
        <Login :mode="mode" :title="title" @verified="verified" />
        <button
          v-if="mode === 'login'"
          class="quiet wide skip"
          :disabled="busy"
          @click="go(newSubscription + (next === 'calendar' ? '?calendar=1' : ''))"
        >
          先选游戏，保存时登录 <ArrowRight />
        </button>
      </div>
    </section>
  </div>
</template>
<style scoped>
.access-page {
  max-width: 900px;
  margin: 3vh auto;
}
.access {
  margin-top: 12px;
  display: grid;
  grid-template-columns: 0.95fr 1.05fr;
  overflow: hidden;
}
.access-cover {
  padding: clamp(24px, 4vw, 44px);
  color: white;
  background:
    linear-gradient(#101a4ddd, #101a4d17),
    #192554 url(/horizon.svg) 71% bottom / cover;
}
.access-cover p {
  color: #ffffffdc;
}
ul {
  display: grid;
  gap: 16px;
  list-style: none;
  padding: 0;
  margin: 28px 0;
}
li {
  display: flex;
  align-items: center;
  gap: 12px;
}
.access-form {
  padding: clamp(26px, 4vw, 46px);
  align-self: center;
  min-width: 0;
}
.skip {
  margin-top: 22px;
  border-top: 1px solid var(--line);
  padding-top: 18px;
  font-size: 13px;
}
@media (max-width: 740px) {
  .access-page {
    margin: 0 auto;
    max-width: 480px;
  }
  .access {
    display: block;
  }
  .access-cover {
    background-size: cover;
    background-position: center;
    padding: 22px;
  }
  .access-cover p {
    margin-bottom: 0;
    font-size: 13px;
  }
  ul {
    display: none;
  }
  .access-form {
    padding: 22px;
  }
}
</style>
