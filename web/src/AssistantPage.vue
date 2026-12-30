<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  ArrowRight,
  Copy,
  Link2,
  LockKeyhole,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Unplug,
} from '@lucide/vue'
import { api, errMessage, dateLabel } from './api'
import { me, go, toast, run, busy, shortName, routeSearch } from './store'
import { installPrompt, granted, weeklyExample, weeklyAssistantPath, type Connection } from './assistant'
import BriefingPanel from './BriefingPanel.vue'
const props = defineProps<{ publicPage?: boolean }>()
const params = computed(() => new URLSearchParams(routeSearch.value))
const tab = computed({
  get: () => (params.value.get('tab') === 'briefing' ? 'briefing' : 'connect'),
  set: (value: string) => {
    const search = new URLSearchParams(params.value)
    if (value === 'briefing') search.set('tab', value)
    else search.delete('tab')
    go('/subscriptions/ai' + (search.size ? '?' + search : ''))
  },
})
const info = ref({ version: '', origin: location.origin })
const endpoint = computed(() => info.value.origin + '/mcp')
const skill = computed(() => info.value.origin + '/skills/gentian/SKILL.md')
const source = computed(() => {
  const tag = /^(v\d+\.\d+\.\d+)(?:-[a-f0-9]{12})?$/.exec(info.value.version)?.[1]
  return tag ? 'https://github.com/leafliber/Gentian/tree/' + tag + '/web/public/skills/gentian' : ''
})
const instruction = computed(() => installPrompt(info.value.origin))
const instructions = ref<HTMLDetailsElement>()
const list = ref<Connection[]>([]),
  failure = ref(''),
  working = ref(false),
  remove = ref('')
const authorized = computed(() =>
  list.value.filter((c) => !c.otherSite && c.expires > Date.now() / 1000),
)
const active = computed(() => authorized.value.some((c) => c.connected))
watch(list, () => {
  if (!props.publicPage && me.value?.id) me.value.assistantConnected = active.value
})
const actions: Record<string, string> = {
  get_briefing: '查询简报',
  list_schedule: '查看日程',
  list_subscriptions: '查看订阅',
  set_completion: '更新周期任务',
  list_codes: '查询兑换码',
  preview_briefing: '预览简报偏好',
  set_event_completion: '更新活动进度',
  set_code_marks: '更新兑换标记',
  set_changes_seen: '标记变动已读',
  preview_subscription: '生成预览',
}
const prompts = [
  {
    title: '今日清单',
    text: '今天还剩哪些任务？列出 24 小时内到期的活动和没兑换的口令。',
    hint: '读取最新进度、变更和口令。不会修改完成或已读状态。',
  },
  {
    title: '标记完成',
    text: '原神每日委托做完了，帮我勾掉这一期。',
    hint: '需单独允许更新进度。完成后会停止本期提醒，可以随时撤销。',
  },
  weeklyExample,
  {
    title: '发码提醒',
    text: '以后星铁每批发码都提醒我，截止前一小时再提醒一次。绝区零只订阅下一场前瞻的首批兑换码。',
    hint: '先核对具体场次和当前规则，再为每项调整生成单独的确认链接。',
  },
  {
    title: '兑换标记',
    text: '帮我把原神这场前瞻的三个口令标记为已兑换。',
    hint: '需开启兑换标记权限。只更新 Gentian 的兑换状态，不会代为兑换。',
  },
  {
    title: '活动进度',
    text: '明日方舟今天有哪些活动截止？我已经完成了哪些？',
    hint: '按简报时区查询，区分已完成和未完成。同一时刻截止的活动会合并展示。',
  },
  {
    title: '每日简报',
    text: '帮我设置每天北京时间 20:00 的简报，只看未完成的日常、本周要截止的活动、未兑换口令和公告变动。只提醒新增和变化，没事就不用打扰我。',
    hint: '先在站内确认偏好，再到支持计划任务的助手中启用定时查询。',
  },
]
const example = ref(params.value.get('example') === 'weekly' ? prompts.indexOf(weeklyExample) : 0)
const connectPath = computed(() =>
  prompts[example.value] === weeklyExample ? weeklyAssistantPath : '/subscriptions/ai',
)
async function copy(value: string, key: string) {
  try {
    await navigator.clipboard.writeText(value)
    toast('已复制' + key)
  } catch {
    if (value === instruction.value && instructions.value) instructions.value.open = true
    toast('自动复制失败，请手动选择要复制的内容')
  }
}
async function refresh() {
  if (working.value) return
  working.value = true
  try {
    if (!info.value.version) info.value = await api('assistant')
    if (!props.publicPage && me.value?.id) {
      const previous = list.value
      const connections = await api<Connection[]>('me/assistants')
      // A disconnect can finish while this refresh is in flight.
      if (list.value === previous) list.value = connections
    }
    failure.value = ''
  } catch (e) {
    failure.value = errMessage(e)
  } finally {
    working.value = false
  }
}
function revoke(c: Connection, scope: string) {
  const key = c.id + '/' + scope
  if (remove.value !== key) {
    remove.value = key
    return
  }
  run(async () => {
    await api('me/assistants/' + c.id + '/scopes/' + encodeURIComponent(scope), 'DELETE')
    if (scope === 'completion:write') c.writable = false
    else c.writes = c.writes.filter((v) => v !== scope)
    remove.value = ''
    await refresh()
    toast('该项写入权限已撤销')
  })
}
function disconnect(c: Connection) {
  if (remove.value !== c.id) {
    remove.value = c.id
    return
  }
  run(async () => {
    await api('me/assistants/' + c.id, 'DELETE')
    list.value = list.value.filter((x) => x.id !== c.id)
    remove.value = ''
    toast('已断开，相关预览已失效')
  })
}
let timer: number
function focus() {
  if (!document.hidden) void refresh()
}
onMounted(() => {
  void refresh()
  if (!props.publicPage) {
    timer = window.setInterval(focus, 15000)
    document.addEventListener('visibilitychange', focus)
  }
})
onUnmounted(() => {
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', focus)
})
</script>
<template>
  <div class="assistant">
    <div class="bar title">
      <div v-if="publicPage">
        <h1>安装 Gentian Skill</h1>
        <p>查询游戏日程、兑换码和任务进度，按你的习惯生成简报。</p>
      </div>
      <button class="link" v-if="publicPage" @click="go(connectPath)">
        {{ me?.id ? '管理授权' : '登录并连接' }}<ArrowRight />
      </button>
      <template v-else>
        <div class="heading">
          <h1>AI 助手与简报</h1>
          <small v-if="!failure" :class="{ connected: me?.assistantConnected }">
            {{ me?.assistantConnected ? '已连接' : '未连接' }}
          </small>
        </div>
        <nav aria-label="助手设置" class="assistant-tabs">
          <button :aria-pressed="tab === 'briefing'" @click="tab = 'briefing'">
            <Sparkles />我的简报
          </button>
          <button :aria-pressed="tab === 'connect'" @click="tab = 'connect'"><Link2 />连接与权限</button>
        </nav>
      </template>
    </div>
    <p v-if="failure" role="alert">{{ failure }} <button class="link" @click="refresh">重试</button></p>
    <BriefingPanel
      v-if="!publicPage"
      v-show="tab === 'briefing'"
      :connections="authorized"
      :visible="tab === 'briefing'"
      @connect="tab = 'connect'"
    />
    <div
      class="assistant-grid"
      :class="{ managed: list.length }"
      v-show="publicPage || tab === 'connect'"
    >
      <section class="panel connections" v-if="!publicPage">
        <div class="bar">
          <h2><Link2 />我的连接 · {{ list.length }}</h2>
          <button class="quiet" @click="refresh" :disabled="working">
            <span v-if="working" class="spinner" /><RefreshCw v-else />刷新
          </button>
        </div>
        <p v-if="!list.length && !failure" class="hint">
          授权后会在这里显示连接状态、访问范围和最近操作。
        </p>
        <div class="connection" v-for="c in list" :key="c.id">
          <div class="bar">
            <b>{{ c.name }}</b><span class="badge">{{
              c.otherSite
                ? '其他站点授权'
                : c.expires <= Date.now() / 1000
                  ? '已过期'
                  : c.connected
                    ? '已连接'
                    : '等待首次查询'
            }}</span>
          </div>
          <p>
            {{ c.games.map(shortName).join('、') }} ·
            {{ granted(c).length ? '可写入 ' + granted(c).length + ' 项' : '只读与预览' }}
          </p>
          <div v-for="p in granted(c)" :key="p.scope" class="bar permission">
            <span>{{ p.name }}</span>
            <button class="quiet" v-if="remove === c.id + '/' + p.scope" @click="remove = ''">
              取消
            </button>
            <button
              class="link"
              :disabled="busy"
              @click="revoke(c, p.scope)"
              :aria-label="'撤销' + p.name"
            >
              {{ remove === c.id + '/' + p.scope ? '确认撤销' : '撤销' }}
            </button>
          </div>
          <small v-if="c.accessed">{{ dateLabel(c.accessed) }} · {{ actions[c.action] }}</small>
          <small>{{ dateLabel(c.expires) }} 到期 · 新增写入权限需重新授权</small>
          <p v-if="remove === c.id">断开后，该连接的待确认调整将失效，已有订阅会保留。</p>
          <button class="link" :disabled="busy" @click="disconnect(c)">
            <Unplug />{{ remove === c.id ? '确认断开' : '断开连接' }}
          </button>
          <button class="quiet" v-if="remove === c.id" @click="remove = ''">取消</button>
        </div>
      </section>
      <section class="panel installation">
        <div class="steps">
          <template v-for="(step, i) in ['安装', '授权', '已连接']" :key="step">
            <i v-if="i" /><span :class="{ ready: i === 0 || (i === 1 && authorized.length) || active }"
              ><b>{{ i + 1 }}</b> {{ step }}</span
            >
          </template>
        </div>
        <h2>{{ publicPage ? '把安装指令发给助手' : '安装 Gentian Skill' }}</h2>
        <p class="install-hint">
          复制下方指令，粘贴到助手的对话中。助手会根据当前环境安装 Skill，并引导你连接本站。
        </p>
        <div class="install">
          <button class="primary wide" @click="copy(instruction, '安装指令')">
            <Copy />复制安装指令
          </button>
          <details ref="instructions">
            <summary>查看完整指令</summary>
            <pre>{{ instruction }}</pre>
          </details>
          <details>
            <summary>助手无法自动安装？</summary>
            <p>
              可将 <a :href="skill" target="_blank" rel="noreferrer" class="link">SKILL.md</a> 导入支持
              Skill 的助手。需要手动连接时，添加以下远程 MCP 服务并在浏览器授权。
            </p>
            <button class="address" @click="copy(endpoint, '服务地址')" aria-label="复制 MCP 服务地址">
              <code>{{ endpoint }}</code><Copy />
            </button>
            <p>如果助手不支持远程 MCP 和 OAuth，请在网页查看私人日程。</p>
          </details>
        </div>
        <div class="setting">
          <LockKeyhole /><span
            >在浏览器选择游戏，按需授权<small>{{
              authorized.length && !active
                ? '已授权，等待客户端首次查询。'
                : '复制或安装不会自动获得任何账号权限。'
            }}</small></span
          >
        </div>
        <small class="links"
          ><a :href="skill" class="link" target="_blank" rel="noreferrer">Skill 文件</a> ·
          <template v-if="source"
            ><a :href="source" class="link" target="_blank" rel="noreferrer">GitHub 源码</a> ·</template
          >
          {{ info.version === 'dev' ? '本地开发版' : info.version }}</small
        >
      </section>
      <section class="panel examples">
        <div class="bar">
          <h2><Sparkles />连接后可以这样问</h2>
          <small>示例</small>
        </div>
        <div class="choices">
          <button
            v-for="(p, i) in prompts"
            :key="p.title"
            :aria-pressed="example === i"
            @click="example = i"
          >
            {{ p.title }}
          </button>
        </div>
        <p class="bubble">{{ prompts[example].text }}</p>
        <b class="reply"><img src="/mark.svg" alt="" /> Gentian</b>
        <div class="panel hint-box">
          <p>{{ prompts[example].hint }}</p>
          <button class="link" @click="copy(prompts[example].text, '提问')"><Copy />复制提问</button>
        </div>
      </section>
    </div>
    <p class="security">
      <ShieldCheck />
      只共享已授权游戏和简报偏好。不会共享邮箱、登录凭据或私人日历地址。订阅和简报调整需回站确认。
    </p>
  </div>
</template>
<style scoped>
.assistant {
  container-type: inline-size;
}
.heading,
.heading small {
  display: flex;
  align-items: center;
  gap: 12px;
}
.heading small {
  gap: 6px;
  margin: 0;
  font-size: 12px;
}
.heading small::before {
  content: '';
  height: 7px;
  width: 7px;
  background: currentColor;
  border-radius: 50%;
}
.connected {
  color: var(--good);
}
.assistant-tabs {
  display: flex;
  gap: 5px;
  padding: 4px;
  background: var(--soft);
  border: 1px solid var(--line);
  border-radius: 14px;
  width: fit-content;
  margin: 0;
}
.assistant-tabs button {
  font-size: 14px;
  font-weight: 600;
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 9px clamp(9px, 2vw, 18px);
  color: var(--text);
  border-radius: 10px;
}
.assistant-tabs button[aria-pressed='true'] {
  color: var(--accent);
  background: var(--paper);
  box-shadow: 0 1px 4px #091b4420;
}
.permission {
  font-size: 13px;
  background: var(--soft);
  border-radius: 10px;
  margin: 6px 0;
  padding: 6px 12px;
}
.permission span {
  flex: 1;
}
.connection .permission .link {
  margin: 0;
  padding: 5px;
}

.assistant-grid {
  display: grid;
  grid-template-columns: 1.08fr 1fr;
  gap: 22px;
  align-items: start;
}
.assistant-grid > * {
  min-width: 0;
}
.assistant-grid:not(.managed) .connections {
  order: 1;
}
@container (min-width: 801px) {
  .managed .connections,
  .assistant-grid:not(.managed):has(.connections) .installation {
    grid-row: span 2;
  }
  .managed .installation {
    order: 1;
  }
}
.title {
  margin-bottom: 16px;
  flex-wrap: wrap;
}
.title p,
.install-hint,
.install p,
.hint-box p,
.connection p {
  font-size: 13px;
  color: var(--text);
}
.assistant-grid section {
  padding: 24px;
}
.steps,
.choices,
.steps span,
.reply {
  display: flex;
  align-items: center;
  gap: 9px;
}
.steps {
  border-bottom: 1px solid var(--line);
  padding-bottom: 20px;
  margin-bottom: 20px;
}
.steps span {
  color: var(--muted);
  font-weight: 600;
}
.steps b {
  background: var(--soft);
  border-radius: 50%;
  width: 26px;
  height: 26px;
  display: grid;
  place-items: center;
  font-size: 13px;
}
.steps .ready {
  color: var(--accent);
}
.steps .ready b {
  background: var(--fill);
  color: white;
}
.steps i {
  height: 1px;
  flex: 1;
  background: var(--line);
}
.choices button {
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--text);
  min-height: 42px;
  flex: 1;
  border-radius: 11px;
}
.choices button[aria-pressed='true'] {
  background: var(--tint);
  color: var(--accent);
  border-color: var(--accent);
}
.choices {
  margin: 16px 0;
  flex-wrap: wrap;
}
.choices button {
  font-size: 12px;
  min-height: 32px;
  border-radius: 25px;
  padding: 0 10px;
  flex: none;
}
.install {
  padding: 16px;
  margin-top: 17px;
  background: var(--soft);
  border-radius: 14px;
}
.security svg,
.badge {
  color: var(--good);
}
.address,
pre {
  justify-content: space-between;
  min-width: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  font-size: 13px;
  background: var(--paper);
  width: 100%;
  text-align: left;
  border-radius: 10px;
  padding: 12px;
  color: var(--text);
  margin-top: 10px;
  border: 1px solid var(--line);
  user-select: text;
}
.address code {
  min-width: 0;
}
.address svg {
  color: var(--accent);
}
details,
.links,
aside section + section {
  margin-top: 16px;
}
summary {
  font-size: 13px;
  color: var(--accent);
  cursor: pointer;
}
.examples {
  background: radial-gradient(ellipse at 12% 12%, var(--tint), transparent 80%), var(--paper);
}
.bubble {
  max-width: 89%;
  background: var(--fill);
  color: #fff;
  padding: 12px 15px;
  border-radius: 15px 15px 3px 15px;
  margin: 25px 0 18px auto;
}
.reply img {
  width: 26px;
}
.hint-box {
  margin-top: 10px;
  padding: 16px;
}
.hint-box p {
  margin-top: 0;
}
.security {
  text-align: center;
  font-size: 13px;
  margin-top: 20px;
}
.connection {
  border-top: 1px solid var(--line);
  margin-top: 12px;
  padding-top: 14px;
  overflow-wrap: anywhere;
}
.badge {
  background: var(--good-soft);
  border-radius: 20px;
  font-size: 12px;
  padding: 3px 10px;
  flex: none;
}
.connection .link {
  margin-top: 12px;
}
@container (max-width: 800px) {
  .assistant-grid {
    grid-template-columns: 1fr;
    gap: 16px;
  }
  .assistant-grid section {
    padding: 16px;
  }
  .steps,
  .steps span,
  .choices {
    gap: 6px;
  }
  .steps span {
    font-size: 12px;
  }
  .install {
    padding: 12px;
  }
}
@container (max-width: 600px) {
  .title {
    margin-bottom: 12px;
  }
  .connections button {
    min-height: 44px;
  }
  .connection .permission .link {
    min-height: 36px;
  }
  .assistant-tabs {
    width: 100%;
  }
  .assistant-tabs button {
    flex: 1;
    padding-inline: 4px;
    min-height: 42px;
    font-size: 13px;
  }
}
</style>
