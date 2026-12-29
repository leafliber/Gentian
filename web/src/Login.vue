<script setup lang="ts">
import { ref } from 'vue'
import { startAuthentication, startRegistration } from '@simplewebauthn/browser'
import { Fingerprint, Mail, ArrowRight, ShieldCheck } from '@lucide/vue'
import { api } from './api'
import { busy, error, me, loadMe, run } from './store'

const props = defineProps<{ mode: 'login' | 'bind' | 'add'; title: string; hint?: string }>()
const emit = defineEmits<{ verified: [] }>()
const pending = ref('')
async function authenticated() {
  await loadMe()
  if (!me.value?.id) throw new Error('没有读取到登录状态，请允许本站使用 Cookie 后重试')
  emit('verified')
}

const email = ref(''),
  code = ref(''),
  sent = ref(false)
const creating = ref(props.mode === 'add')
const base = props.mode === 'login' ? 'auth/' : 'me/'
function emailStep() {
  pending.value = sent.value ? '正在验证…' : '正在发送…'
  run(async () => {
    if (sent.value) {
      await api(base + 'email/verify', 'POST', { code: code.value })
      await authenticated()
    } else {
      await api(base + 'email/request', 'POST', { email: email.value })
      sent.value = true
      code.value = ''
    }
  })
}
function key(create: boolean) {
  pending.value = '等待设备验证…'
  run(async () => {
    if (!window.PublicKeyCredential) throw new Error('此设备无法使用通行密钥，请确认站点使用 HTTPS')
    const path = base + 'passkeys/' + (create ? 'register/' : 'login/')
    if (create) {
      const opts = await api<{ publicKey: Parameters<typeof startRegistration>[0]['optionsJSON'] }>(
        path + 'options',
        'POST',
        {},
      )
      const result = await startRegistration({ optionsJSON: opts.publicKey })
      await api(path + 'verify', 'POST', result)
    } else {
      const opts = await api<{ publicKey: Parameters<typeof startAuthentication>[0]['optionsJSON'] }>(
        path + 'options',
        'POST',
        {},
      )
      const result = await startAuthentication({ optionsJSON: opts.publicKey })
      await api(path + 'verify', 'POST', result)
    }
    await authenticated()
  })
}
function switchMode(create = false) {
  creating.value = create
  sent.value = false
  error.value = ''
}
</script>

<template>
  <div class="access-title">
    <h2>{{ creating ? '创建通行密钥' : sent ? '验证邮箱' : title }}</h2>
  </div>
  <div class="login-body" :aria-busy="busy">
    <template v-if="creating">
      <h3><ShieldCheck />{{ me?.id ? '为当前账号添加通行密钥' : '仅用设备创建订阅账号' }}</h3>
      <p>
        {{
          me?.id ? '下次可通过此设备登录。' : '无需提供邮箱。如果已有账号，请先登录后再添加通行密钥。'
        }}建议设置备用登录方式，以免更换设备后丢失订阅。
      </p>
      <button class="primary wide" @click="key(true)" :disabled="busy">
        <span v-if="busy" class="spinner" /><Fingerprint v-else />{{
          busy ? pending : me?.id ? '添加到当前账号' : '创建并登录'
        }}
      </button>
      <button v-if="!me?.id" class="link wide" @click="switchMode(false)" :disabled="busy">
        返回登录
      </button>
    </template>
    <form v-else-if="sent" @submit.prevent="emailStep">
      <p>验证码已发送至 {{ email }}，5 分钟内有效。</p>
      <label
        >邮箱验证码<input
          autocomplete="one-time-code"
          inputmode="numeric"
          required
          maxlength="6"
          pattern="[0-9]{6}"
          placeholder="输入 6 位验证码"
          :disabled="busy"
          v-model="code"
      /></label>
      <button class="wide primary" :disabled="busy">
        <span v-if="busy" class="spinner" />{{ busy ? pending : me?.id ? '验证并绑定' : '验证并登录' }}
      </button>
      <button type="button" class="link wide" :disabled="busy" @click="switchMode(false)">
        更换邮箱或重新发送
      </button>
    </form>
    <template v-else>
      <p v-if="hint" class="login-hint">{{ hint }}</p>
      <form v-if="me?.smtp" @submit.prevent="emailStep">
        <p>
          {{ me?.id ? '验证此邮箱用于登录，邮件提醒需单独开启。' : '首次验证邮箱后自动创建订阅账号。' }}
        </p>
        <label
          >邮箱地址<input
            type="email"
            :disabled="busy"
            v-model.trim="email"
            autocomplete="email"
            placeholder="name@example.com"
            required
        /></label>
        <button class="primary wide" :disabled="busy">
          <template v-if="busy && pending === '正在发送…'"
            ><span class="spinner" />{{ pending }}</template
          ><template v-else><Mail />获取验证码<ArrowRight /></template>
        </button>
      </form>
      <p v-else>
        邮箱服务暂未开启。{{ mode === 'login' ? '可使用设备上的通行密钥登录。' : '请稍后再试。' }}
      </p>
      <template v-if="!me?.id">
        <div class="or" v-if="me?.smtp">或</div>
        <button
          class="wide"
          :class="me?.smtp ? 'outline' : 'primary'"
          @click="key(false)"
          :disabled="busy"
        >
          <template v-if="busy && pending === '等待设备验证…'"
            ><span class="spinner" />{{ pending }}</template
          ><template v-else><Fingerprint />使用通行密钥登录</template>
        </button>
        <div class="center">
          首次使用？
          <button class="link" @click="switchMode(true)" :disabled="busy">创建通行密钥</button>
        </div>
      </template>
    </template>
  </div>
</template>

<style scoped>
.access-title h2 {
  font-size: 22px;
}
.login-body {
  overflow-wrap: anywhere;
}
.login-body .wide {
  margin-top: 14px;
  min-height: 44px;
}
.login-body label {
  margin-top: 20px;
}
.login-body input {
  background: var(--paper);
  height: 46px;
  font-size: 16px;
}
.login-body p {
  color: var(--muted);
}
.login-body h3 {
  margin-top: 20px;
}
</style>
