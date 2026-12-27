<script setup lang="ts">
import { ref } from 'vue'
import { startAuthentication, startRegistration } from '@simplewebauthn/browser'
import { Fingerprint, Mail, ArrowRight, ShieldCheck } from '@lucide/vue'
import { api } from './api'
import { authMode, authenticated, busy, error, me, loginTitle, loginHint, run } from './store'

const email = ref(''),
  code = ref(''),
  sent = ref(false)
const creating = ref(authMode.value === 'add')
const base = authMode.value === 'login' ? 'auth/' : 'me/'
function emailStep() {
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
  <div class="login-art">
    <h2>{{ creating ? '创建通行密钥' : sent ? '验证邮箱' : loginTitle }}</h2>
  </div>
  <div class="login-body">
    <template v-if="creating">
      <h3><ShieldCheck />{{ me?.id ? '为当前账号添加通行密钥' : '仅用设备创建订阅账号' }}</h3>
      <p>
        {{
          me?.id ? '下次可通过此设备登录。' : '无需提供邮箱。如果已有账号，请先登录后再添加通行密钥。'
        }}建议设置备用登录方式，以免更换设备后丢失订阅。
      </p>
      <button class="primary wide" @click="key(true)" :disabled="busy">
        <Fingerprint />{{ me?.id ? '添加到当前账号' : '创建并登录' }}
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
          v-model="code"
      /></label>
      <button class="wide primary" :disabled="busy">{{ me?.id ? '验证并绑定' : '验证并登录' }}</button>
      <button type="button" class="link wide" :disabled="busy" @click="switchMode(false)">
        更换邮箱或重新发送
      </button>
    </form>
    <template v-else>
      <p v-if="loginHint" class="login-hint">{{ loginHint }}</p>
      <form v-if="me?.smtp" @submit.prevent="emailStep">
        <p>
          {{ me?.id ? '验证此邮箱用于登录，邮件提醒需单独开启。' : '首次验证邮箱后自动创建订阅账号。' }}
        </p>
        <label
          >邮箱地址<input
            type="email"
            v-model.trim="email"
            autocomplete="email"
            placeholder="name@example.com"
            required
        /></label>
        <button class="primary wide" :disabled="busy"><Mail />获取验证码<ArrowRight /></button>
      </form>
      <p v-else>此站点尚未启用邮箱服务，可直接使用设备上的通行密钥。</p>
      <template v-if="!me?.id">
        <div class="or" v-if="me?.smtp">或</div>
        <button
          class="wide"
          :class="me?.smtp ? 'outline' : 'primary'"
          @click="key(false)"
          :disabled="busy"
        >
          <Fingerprint />使用通行密钥登录（Passkey）
        </button>
        <div class="center">
          首次使用？
          <button class="link" @click="switchMode(true)" :disabled="busy">创建通行密钥</button>
        </div>
      </template>
    </template>
  </div>
</template>
