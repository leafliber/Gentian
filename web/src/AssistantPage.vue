<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  ArrowRight,
  Copy,
  Link2,
  ListChecks,
  LockKeyhole,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Unplug,
} from '@lucide/vue'
import { api, errMessage, dateLabel } from './api'
import { me, go, toast, run, busy, shortName, routeSearch } from './store'
import SelectMenu from './SelectMenu.vue'
import { allScopes, granted, type Connection } from './assistant'
import BriefingPanel from './BriefingPanel.vue'
const tab = ref(
  new URLSearchParams(routeSearch.value).get('tab') === 'briefing' ? 'briefing' : 'connect',
)
const props = defineProps<{ publicPage?: boolean }>()
const clients = ['Codex', 'Claude Code', '其他助手']
const client = ref('Codex')
const other = ref('Claude')
const others = ['Claude', 'ChatGPT', 'VS Code', '其他 MCP 客户端'].map((value) => ({
  label: value,
  value,
}))
const current = computed(() => (client.value === clients[2] ? other.value : client.value))
const info = ref({ version: '', origin: location.origin })
const endpoint = computed(() => info.value.origin + '/mcp')
const link = computed(() => info.value.origin + '/skills/gentian')
const skill = computed(() => link.value + '/SKILL.md')
const source = computed(() => {
  const tag = /^(v\d+\.\d+\.\d+)(?:-[a-f0-9]{12})?$/.exec(info.value.version)?.[1]
  return tag ? 'https://github.com/leafliber/Gentian/tree/' + tag + '/web/public/skills/gentian' : ''
})
const command = computed(() => {
  const url = endpoint.value
  switch (current.value) {
    case 'Codex':
      return 'codex mcp add gentian --url ' + url + '\ncodex mcp login gentian --scopes ' + allScopes
    case 'Claude Code':
      return 'claude mcp add --transport http gentian ' + url
    case 'VS Code':
      return JSON.stringify({ servers: { gentian: { type: 'http', url } } }, null, 2)
    default:
      return url
  }
})
const instruction = computed(() => {
  const ask = '读取 ' + skill.value + '，按 Agent Skills 规范安装为 gentian。'
  const connect =
    '连接当前实例 ' +
    endpoint.value +
    '，在浏览器让我选择游戏和授权范围。写入权限默认关闭，连接后先用 list_subscriptions 核对权限，再用 get_briefing 查看本期任务。不要索取凭据。'
  if (client.value === 'Codex')
    return (
      (!source.value ? ask : '请用 $skill-installer 从 ' + source.value + ' 安装 gentian。') +
      ' 配置远程 MCP 服务 gentian，登录时通过 --scopes ' +
      allScopes +
      ' 展示各项可选权限。' +
      connect
    )
  if (client.value === 'Claude Code')
    return (
      ask +
      ' 保存到 ~/.claude/skills/gentian/SKILL.md，使用 claude mcp add --transport http gentian ' +
      endpoint.value +
      ' 添加服务，在 /mcp 中发起登录。' +
      connect
    )
  return command.value
})
const hints = computed(
  () =>
    (
      ({
        Codex: '将安装指令发给 Codex，按提示完成安装。重新打开会话后使用 $gentian。',
        'Claude Code': '把指令交给 Claude Code，安装后通过 /mcp 选择 gentian 并登录。',
        Claude: '在连接器中添加远程 MCP，选择自动注册（DCR），随后点击连接。',
        ChatGPT: '在支持自定义 MCP 的开发者模式中添加该地址，使用 OAuth 和动态注册。',
        'VS Code': '在工作区 .vscode/mcp.json 中合并以下配置，启动服务并完成授权。',
        '其他 MCP 客户端': '需要支持远程 HTTP、OAuth 动态注册和本地回调。普通聊天可通过网页查看日程。',
      }) as Record<string, string>
    )[current.value],
)
const list = ref<Connection[]>([]),
  failure = ref(''),
  working = ref(false),
  remove = ref('')
const active = computed(() => list.value.some((x) => x.connected && x.expires > Date.now() / 1000))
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
const example = ref(0)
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
  {
    title: '订阅周常',
    text: '订阅绝区零周常，周日 18 点提醒我。',
    hint: '助手会生成预览链接，在本站核对并确认后才会生效。',
  },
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
async function copy(value: string, key: string) {
  try {
    await navigator.clipboard.writeText(value)
    toast('已复制' + key)
  } catch {
    toast('浏览器未授权复制，请手动选择下方内容')
  }
}
async function refresh() {
  if (working.value) return
  working.value = true
  try {
    info.value = await api('assistant')
    if (!props.publicPage && me.value?.id) list.value = await api<Connection[]>('me/assistants')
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
      <div>
        <h1>{{ publicPage ? '安装 Gentian Skill' : 'AI 助手' }}</h1>
        <p>查询游戏日程、兑换码和任务进度，按你的习惯生成简报。</p>
      </div>
      <button class="link" v-if="publicPage" @click="go('/subscriptions/ai')">
        {{ me?.id ? '管理授权' : '登录并连接' }}<ArrowRight />
      </button>
      <button class="link" v-else @click="go('/subscriptions/tasks')">
        <ListChecks />管理周期任务 <ArrowRight />
      </button>
    </div>
    <p v-if="failure" role="alert">{{ failure }} <button class="link" @click="refresh">重试</button></p>
    <nav v-if="!publicPage" aria-label="助手设置" class="assistant-tabs">
      <button :aria-pressed="tab === 'connect'" @click="tab = 'connect'"><Link2 />连接与权限</button>
      <button :aria-pressed="tab === 'briefing'" @click="tab = 'briefing'"><Sparkles />我的简报</button>
    </nav>
    <BriefingPanel
      v-if="!publicPage"
      v-show="tab === 'briefing'"
      :connections="list"
      :visible="tab === 'briefing'"
      @connect="tab = 'connect'"
    />
    <div class="assistant-grid" v-show="publicPage || tab === 'connect'">
      <section class="panel">
        <div class="steps">
          <template v-for="(step, i) in ['安装', '授权', '已连接']" :key="step">
            <i v-if="i" /><span :class="{ ready: i === 0 || (i === 1 && list.length) || active }"
              ><b>{{ i + 1 }}</b> {{ step }}</span
            >
          </template>
        </div>
        <h2>选择你的助手</h2>
        <div class="clients">
          <button
            v-for="item in clients"
            :key="item"
            :aria-pressed="client === item"
            @click="client = item"
          >
            {{ item }}
          </button>
        </div>
        <SelectMenu v-if="client === clients[2]" label="其他客户端" v-model="other" :options="others" />
        <div class="install">
          <div class="bar">
            <b>{{ client === clients[2] ? 'MCP 服务地址' : 'Skill 安装链接' }}</b><small
              ><Link2 /> 公开可分享</small
            >
          </div>
          <button class="address" @click="copy(client === clients[2] ? endpoint : link, '链接')">
            <code>{{ client === clients[2] ? endpoint : link }}</code><Copy />
          </button>
          <p>{{ hints }}</p>
          <button
            class="primary wide"
            @click="copy(instruction, client === clients[2] ? '配置' : '安装指令')"
          >
            <Copy />{{ client === clients[2] ? '复制连接配置' : '复制安装指令' }}
          </button>
          <details>
            <summary>{{ client === clients[2] ? '查看配置' : '查看指令与分步安装' }}</summary>
            <pre>{{ instruction }}</pre>
            <template v-if="client !== clients[2]">
              <p>
                下载 <a :href="skill" target="_blank" rel="noreferrer" class="link">SKILL.md</a>，放入
                {{ client === 'Codex' ? '~/.agents/skills' : '~/.claude/skills' }}/gentian/。在终端添加
                MCP 并完成登录。
              </p>
              <pre>{{ command }}</pre>
              <button class="link" @click="copy(command, '命令')"><Copy />复制命令</button>
            </template>
          </details>
        </div>
        <div class="setting">
          <LockKeyhole /><span
            >首次连接请在浏览器授权<small>{{
              list.length && !active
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
      <aside>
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
        <section class="panel" v-if="!publicPage">
          <div class="bar">
            <h2>我的连接 · {{ list.length }}</h2>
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
                c.expires < Date.now() / 1000 ? '已过期' : c.connected ? '已连接' : '等待首次查询'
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
      </aside>
    </div>
    <p class="security">
      <ShieldCheck />
      只共享已授权游戏和简报偏好。不会共享邮箱、登录凭据或私人日历地址。订阅和简报调整需回站确认。
    </p>
  </div>
</template>
<style scoped>
.assistant-tabs {
  display: flex;
  gap: 5px;
  padding: 4px;
  background: var(--soft);
  border: 1px solid var(--line);
  border-radius: 14px;
  width: fit-content;
  margin: 0 0 20px;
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
.title {
  margin-bottom: 16px;
  flex-wrap: wrap;
}
.title p,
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
.clients,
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
.clients {
  margin: 14px 0;
}
.clients button,
.choices button {
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--text);
  min-height: 42px;
  flex: 1;
  border-radius: 11px;
}
.clients button[aria-pressed='true'],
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
.install small,
.security svg,
.badge {
  color: var(--good);
}
.install small svg {
  width: 15px;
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
@media (max-width: 800px) {
  .assistant-grid {
    grid-template-columns: 1fr;
    gap: 16px;
  }
  .assistant-grid section {
    padding: 16px;
  }
  .clients button {
    font-size: 12px;
    padding: 2px;
  }
  .steps,
  .steps span,
  .clients,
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
</style>
