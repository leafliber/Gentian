<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted, watch } from 'vue'
import {
  LayoutDashboard,
  Gamepad2,
  Newspaper,
  Users,
  SlidersHorizontal,
  LogOut,
  ArrowUpRight,
  RefreshCw,
  ShieldCheck,
  KeyRound,
  ArrowRight,
  CheckCircle2,
  X,
  ArrowLeft,
  CloudDownload,
} from '@lucide/vue'
import {
  status,
  error,
  busy,
  notice,
  updated,
  path,
  navigate,
  onHistory,
  login,
  logout,
  refresh,
  change,
  run,
  activeAI,
} from './admin/manage'
import Dashboard from './admin/Dashboard.vue'
import Games from './admin/Games.vue'
import Documents from './admin/Documents.vue'
import DocumentDetail from './admin/DocumentDetail.vue'
import UsersPage from './admin/Users.vue'
import Settings from './admin/Settings.vue'
import './admin/admin.css'

const nav = [
  { url: '/admin', label: '运行看板', icon: LayoutDashboard, component: Dashboard },
  { url: '/admin/games', label: '游戏管理', icon: Gamepad2, component: Games },
  { url: '/admin/announcements', label: '公告数据', icon: Newspaper, component: Documents },
  { url: '/admin/users', label: '用户管理', icon: Users, component: UsersPage },
  { url: '/admin/settings', label: '解析设置', icon: SlidersHorizontal, component: Settings },
]
const documentId = computed(() => path.value.match(/^\/admin\/announcements\/([\w-]+)$/)?.[1] || '')
const current = computed(() =>
  documentId.value ? nav[2] : (nav.find((n) => n.url === path.value) ?? nav[0]),
)
watch(
  current,
  (item) => {
    document.title = item.label + ' · Gentian 站点管理'
  },
  { immediate: true },
)
const auth = ref('')
async function enter() {
  if (!auth.value.trim() || busy.value) return
  if (await login(auth.value)) auth.value = ''
}
let timer: number
onMounted(() => {
  window.addEventListener('popstate', onHistory)
  timer = window.setInterval(() => {
    if (status.value && !busy.value && !document.hidden)
      refresh().catch(() => {
        error.value = '自动刷新失败，请检查连接或重新登录'
      })
  }, 10000)
})
onUnmounted(() => {
  window.removeEventListener('popstate', onHistory)
  clearInterval(timer)
})
</script>

<template>
  <template v-if="!status">
    <header class="top">
      <div class="wrap head">
        <a href="/" class="logo"><img src="/mark.svg" alt="" />Gentian</a
        ><span class="admin-label">站点管理</span>
        <div class="spacer"></div>
        <a href="/" class="quiet"><ArrowLeft />返回日程</a>
      </div>
    </header>
    <main class="wrap admin">
      <form class="panel gate" @submit.prevent="enter">
        <div class="gate-art">
          <ShieldCheck />
          <h1>站点管理</h1>
        </div>
        <p>使用部署时生成的管理令牌，查看运行看板、管理公告和订阅账号。</p>
        <label
          >管理令牌<input
            type="password"
            autocomplete="off"
            placeholder="输入管理令牌"
            required
            v-model.trim="auth"
        /></label>
        <p class="error" role="alert" v-if="error">{{ error }}</p>
        <button class="primary wide" :disabled="busy"><KeyRound />进入管理页<ArrowRight /></button>
        <details class="access-help">
          <summary>如何获取本机 Docker 管理令牌？</summary>
          <p>在项目目录中运行以下命令，复制输出的令牌。若部署时设置了 ADMIN_TOKEN，请使用该值。</p>
          <code>docker compose exec gentian /app/gentian admin-token</code>
        </details>
      </form>
    </main>
  </template>
  <div v-else class="console">
    <aside class="console-nav">
      <div class="console-brand">
        <a class="logo" href="/admin" @click.prevent="navigate('/admin')"
          ><img src="/mark.svg" alt="" />Gentian</a
        ><span>管理</span>
      </div>
      <div class="console-menu">
        <nav aria-label="管理导航">
          <a
            v-for="item in nav"
            :key="item.url"
            :href="item.url"
            :aria-current="current === item ? 'page' : undefined"
            @click.prevent="navigate(item.url)"
            ><component :is="item.icon" />{{ item.label }}</a
          >
        </nav>
        <div class="console-links">
          <div class="engine">
            <span class="admin-lamp" :class="activeAI ? 'ai' : 'rules'"></span
            >{{ activeAI ? 'AI 优先' : '规则运行中'
            }}<small>{{ status.smtp ? '邮件服务已配置' : '邮件服务未配置' }}</small>
          </div>
          <a href="/"><ArrowUpRight />返回站点</a>
          <button @click="logout" :disabled="busy"><LogOut />退出管理</button>
        </div>
      </div>
    </aside>
    <main class="console-main">
      <div class="console-heading">
        <h1>{{ documentId ? '公告详情' : current.label }}</h1>
        <span class="console-time">更新于 {{ new Date(updated).toTimeString().slice(0, 8) }}</span>
        <button
          class="outline console-reload"
          :disabled="busy"
          title="刷新数据"
          aria-label="刷新数据"
          @click="run(refresh, '已刷新')"
        >
          <RefreshCw :class="{ rotate: busy }" />
        </button>
        <button
          class="primary"
          v-if="current === nav[0] || current === nav[1]"
          :disabled="busy"
          @click="change('sync', '已安排同步，暂停采集的游戏会跳过')"
        >
          <CloudDownload />立即同步
        </button>
      </div>
      <div
        class="console-flash"
        v-if="error || notice"
        :class="{ failed: error }"
        :role="error ? 'alert' : 'status'"
      >
        <CheckCircle2 v-if="!error" /><span>{{ error || notice }}</span
        ><button @click="error = notice = ''" aria-label="关闭提示"><X /></button>
      </div>
      <DocumentDetail v-if="documentId" :key="documentId" :id="documentId" />
      <component v-else :is="current.component" />
    </main>
  </div>
</template>
