<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  Check,
  CircleCheck,
  Eye,
  KeyRound,
  MailCheck,
  Mail,
  RotateCcw,
  Send,
  Server,
  ShieldCheck,
} from '@lucide/vue'
import SelectMenu from '../SelectMenu.vue'
import MailPreview from './MailPreview.vue'
import { adminRequest, busy, run, status, useResource } from './manage'

interface MailConfig {
  enabled: boolean
  host: string
  port: number
  security: 'auto' | 'tls' | 'starttls'
  user: string
  from: string
  hasPassword: boolean
  revision: number
}
const { data, failure, load, replace } = useResource<MailConfig>(() => 'smtp')
const preview = ref(false)
const form = ref<HTMLFormElement>()
const draft = ref<MailConfig>()
const password = ref('')
const clear = ref(false)
const recipient = ref('')
const testing = ref(false)
const sent = ref(false)
const securityOptions = [
  { value: 'auto', label: '自动选择' },
  { value: 'starttls', label: 'STARTTLS' },
  { value: 'tls', label: '隐式 TLS' },
] as const
const isNew = computed(() => !data.value?.revision && !data.value?.host)
const stale = computed(() => data.value?.revision !== draft.value?.revision)
const source = computed(() =>
  data.value?.revision ? '管理后台' : isNew.value ? '尚未配置' : '部署环境',
)
const tls = (c: MailConfig) => c.security === 'tls' || (c.security === 'auto' && c.port === 465)
const changedLogin = computed(() => {
  const a = data.value,
    b = draft.value
  return (
    a &&
    b &&
    a.hasPassword &&
    (a.host !== b.host.toLowerCase() || a.port !== b.port || a.user !== b.user || tls(a) !== tls(b))
  )
})

function reset() {
  if (!data.value) return
  draft.value = { ...data.value, enabled: isNew.value || data.value.enabled }
  password.value = ''
  clear.value = false
}
watch(data, () => {
  if (!draft.value) reset()
})
watch(
  [draft, password, clear, recipient],
  () => {
    sent.value = false
  },
  { deep: true },
)

function payload() {
  const { host, port, security, enabled, user, from, revision } = draft.value!
  return {
    host,
    port,
    security,
    enabled,
    user,
    from,
    revision,
    password: clear.value ? '' : password.value,
    clearPassword: clear.value,
  }
}
async function save() {
  if (stale.value || busy.value || !draft.value) return
  if (
    data.value?.enabled &&
    !draft.value.enabled &&
    !confirm(
      '停用后，用户将无法获取邮箱验证码或收到邮件提醒。请确认仅用邮箱登录的用户已添加通行密钥。确定停用？',
    )
  )
    return
  await run(async () => {
    const saved = await adminRequest<MailConfig>('smtp', 'PUT', payload())
    replace(saved)
    if (status.value) status.value = { ...status.value, smtp: saved.enabled }
    reset()
  }, '邮件配置已保存并生效')
}
async function test() {
  if (stale.value || busy.value || !form.value?.reportValidity()) return
  testing.value = true
  sent.value = false
  try {
    sent.value = await run(async () => {
      await adminRequest('smtp/test', 'POST', { ...payload(), to: recipient.value })
    })
  } finally {
    testing.value = false
  }
}
</script>

<template>
  <div class="segments mail-tabs" role="group" aria-label="邮件服务">
    <button :aria-pressed="!preview" @click="preview = false"><Server />服务配置</button>
    <button :aria-pressed="preview" @click="preview = true"><Eye />邮件预览</button>
  </div>
  <KeepAlive>
    <MailPreview v-if="preview" />
  </KeepAlive>
  <div v-if="!preview && failure" class="admin-warning" role="alert">
    {{ failure }} <button class="link" @click="load()">重试</button>
  </div>
  <p v-if="!preview && !data && !failure" role="status">正在读取邮件配置…</p>
  <div v-if="data && draft" v-show="!preview">
    <div v-if="stale" class="admin-warning" role="alert">
      邮件配置已在其他页面更改。<button class="link" @click="reset"><RotateCcw />重新加载</button>
    </div>
    <div class="mail-layout">
      <form ref="form" class="panel board" @submit.prevent="save">
        <div class="bar">
          <h2><Server />SMTP 配置</h2>
          <label class="mail-switch"
            >{{ isNew ? '保存时启用' : '启用邮件服务'
            }}<input v-model="draft.enabled" type="checkbox" class="switch" :disabled="busy"
          /></label>
        </div>
        <p class="hint">用于发送验证码、日程、任务和兑换码提醒。保存后立即生效。</p>
        <fieldset :disabled="busy">
          <div class="mail-row">
            <label
              >SMTP 服务器<input
                v-model.trim="draft.host"
                :required="draft.enabled"
                maxlength="253"
                placeholder="smtp.example.com"
                autocomplete="off"
                spellcheck="false"
            /></label>
            <label
              >端口<input
                v-model.number="draft.port"
                type="number"
                min="1"
                max="65535"
                required
                placeholder="587"
            /></label>
          </div>
          <div class="mail-security">
            <div class="reminder-field">
              连接加密
              <SelectMenu v-model="draft.security" label="连接加密" :options="securityOptions"
                ><ShieldCheck
              /></SelectMenu>
            </div>
            <small v-if="draft.security === 'auto'"
              >端口 465 使用隐式 TLS，其他端口使用 STARTTLS。</small
            >
            <small v-else>{{
              tls(draft) ? '连接时立即加密，常用端口 465。' : '连接后升级为加密连接，常用端口 587。'
            }}</small>
          </div>
          <div class="mail-login">
            <label
              >SMTP 用户名<input
                v-model.trim="draft.user"
                maxlength="512"
                placeholder="邮箱地址或服务商提供的用户名"
                autocomplete="off"
                spellcheck="false"
            /></label>
            <label
              ><span class="bar"
                >密码或授权码
                <small v-if="draft.hasPassword && !clear"
                  ><KeyRound />{{ data.revision ? '已加密保存' : '来自部署环境' }}</small
                ></span
              >
              <input
                type="password"
                v-model="password"
                :disabled="clear"
                maxlength="4096"
                autocomplete="new-password"
                :placeholder="
                  draft.hasPassword && !changedLogin ? '留空保留原密码' : '输入 SMTP 密码或授权码'
                "
              />
            </label>
            <small v-if="changedLogin && !clear && !password" class="mail-warning"
              >连接或用户名已更改，请重新输入密码或明确清除原密码。</small
            >
            <small v-else>若服务器允许免认证发信，用户名和密码都留空。</small>
            <label class="inline" v-if="draft.hasPassword"
              ><input v-model="clear" @change="password = ''" type="checkbox" />{{
                data.revision ? '清除已保存的密码' : '不再使用部署环境中的密码'
              }}</label
            >
          </div>
          <label
            >发件邮箱<input
              v-model.trim="draft.from"
              type="email"
              maxlength="254"
              :required="draft.enabled && !draft.user.includes('@')"
              autocomplete="off"
              placeholder="留空使用邮箱格式的用户名"
          /></label>
          <div class="actions">
            <button class="outline" type="button" @click="reset"><RotateCcw />重置</button>
            <button class="primary" :disabled="stale">
              <Check />{{ draft.enabled && !data.enabled ? '保存并启用' : '保存配置' }}
            </button>
          </div>
        </fieldset>
      </form>
      <aside>
        <form class="panel board" @submit.prevent="test">
          <h2><MailCheck />测试邮件</h2>
          <p class="hint">使用当前表单发送一封测试邮件，不会保存配置或影响用户。</p>
          <label
            >收件邮箱<input
              type="email"
              required
              maxlength="254"
              v-model.trim="recipient"
              :disabled="busy"
              placeholder="you@example.com"
              autocomplete="off"
          /></label>
          <button class="outline wide send-test" :disabled="busy || stale">
            <Send />{{ testing ? '正在发送…' : '发送测试邮件' }}
          </button>
          <p class="mail-sent" role="status" v-if="sent">
            <CircleCheck />SMTP 服务器已接收，请检查收件箱和垃圾邮件。
          </p>
        </form>
        <section class="panel board mail-current">
          <div class="bar">
            <h2><Mail />当前服务</h2>
            <span class="admin-tag" :class="data.enabled ? 'ai' : 'skipped'">{{
              data.enabled ? '已启用' : isNew ? '未配置' : '已停用'
            }}</span>
          </div>
          <dl>
            <dt>配置来源</dt>
            <dd>{{ source }}</dd>
            <dt>发件邮箱</dt>
            <dd>{{ data.from || (data.user.includes('@') ? data.user : '—') }}</dd>
            <dt>连接加密</dt>
            <dd>{{ data.host ? (tls(data) ? '隐式 TLS' : 'STARTTLS') : '—' }}</dd>
            <dt>订阅邮件提醒</dt>
            <dd>{{ status?.channels.email || 0 }} 人</dd>
          </dl>
          <small v-if="!data.enabled">邮件服务未启用，用户仍可使用通行密钥登录。</small>
        </section>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.mail-tabs {
  width: fit-content;
  margin-bottom: var(--g);
}
.mail-tabs svg {
  width: 16px;
}
.mail-layout,
aside,
.mail-row,
.mail-security,
dl {
  display: grid;
  gap: var(--g);
  align-items: start;
}
.mail-layout {
  grid-template-columns: minmax(0, 1.8fr) minmax(290px, 1fr);
}
.mail-switch {
  display: flex;
  align-items: center;
  gap: 9px;
  margin: 0;
  color: var(--text);
  font-size: 13px;
}
fieldset {
  padding: 0;
  margin: 0;
  min-width: 0;
  border: none;
}
label,
.reminder-field {
  font-size: 13px;
}
.mail-row,
.mail-security {
  gap: 12px;
  grid-template-columns: minmax(0, 1fr) 112px;
}
.mail-row label,
.reminder-field {
  margin: 8px 0;
}
.mail-security {
  grid-template-columns: minmax(154px, 42%) 1fr;
  align-items: end;
}
.mail-security small {
  margin: 0 0 10px;
}
.mail-login {
  border-block: 1px solid var(--line);
  padding-bottom: 16px;
  margin-top: 12px;
}
.mail-login small svg {
  width: 14px;
  height: 14px;
  margin-right: 4px;
}
.mail-login .inline {
  margin-top: 10px;
}
.mail-warning {
  color: var(--stat-retry);
}
.send-test {
  margin-top: 8px;
}
.mail-sent {
  display: flex;
  gap: 6px;
  color: var(--stat-ai);
  margin-bottom: 0;
  font-size: 13px;
}
.mail-sent svg {
  margin-top: 2px;
}
dl {
  grid-template-columns: auto minmax(0, 1fr);
  gap: 14px;
  font-size: 13px;
  margin: 18px 0 0;
}
dt {
  color: var(--muted);
}
dd {
  text-align: right;
  margin: 0;
  overflow-wrap: anywhere;
}
.mail-current > small {
  border-top: 1px solid var(--line);
  padding-top: 14px;
  margin-top: 16px;
}
@media (max-width: 760px) {
  .mail-layout {
    grid-template-columns: minmax(0, 1fr);
  }
  .mail-row {
    grid-template-columns: minmax(0, 1fr) 88px;
  }
}
@media (max-width: 490px) {
  .mail-security {
    display: block;
  }
  .mail-switch {
    font-size: 12px;
    gap: 6px;
  }
}
</style>
