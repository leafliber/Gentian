<script setup lang="ts">
import { codeSummary, hasCodeRule, hasCodes } from './codes'
import CodeOptions from './CodeOptions.vue'
import SelectMenu from './SelectMenu.vue'
import { computed } from 'vue'
import { Check, ArrowLeft, ArrowRight, Monitor, Mail, CalendarPlus } from '@lucide/vue'
import { labels } from './api'
import { busy, me, games, name, logo, kinds } from './store'
import { picks, rule, mail, push, cal, step, edit, resumed, submit } from './setup'
const off = { value: 0, label: '不提醒' }
const hour = { value: 60, label: '1 小时' }
const starts = [off, { value: 15, label: '15 分钟' }, hour]
const ends = [off, hour, { value: 1440, label: '1 天' }]
const canSave = computed(
  () => rule.value.types.length > 0 || (hasCodeRule(rule.value.codes) && picks.value.every(hasCodes)),
)
const eligible = computed(() => picks.value.filter(hasCodes))
const existing = computed(() => picks.value.filter((id) => me.value?.prefs?.games[id]).map(name))
</script>
<template>
  <h2>{{ edit ? name(edit) + ' · 编辑订阅' : '添加订阅' }}</h2>
  <div class="steps">
    <span v-for="(s, i) in ['选择游戏', '订阅内容', '提醒方式']" :class="{ active: step > i }"
      ><i>{{ i + 1 }}</i
      >{{ s }}</span
    >
  </div>
  <div v-if="step === 1">
    <h3>选择想关注的游戏</h3>
    <p>可多选，之后可以为各款游戏单独设置。</p>
    <label class="setting pick" v-for="g in games" :class="{ checked: picks.includes(g.id) }"
      ><img class="icon" :src="logo(g.id)" alt="" /><span
        >{{ g.name }}<small>{{ g.studio }} · {{ g.region }}</small></span
      ><input type="checkbox" v-model="picks" :value="g.id"
    /></label>
  </div>
  <div v-else-if="step === 2">
    <h3>想关注哪些内容？</h3>
    <p>{{ picks.map(name).join('、') }}</p>
    <div class="choices">
      <label
        v-for="k in kinds.filter((k) => k !== 'code')"
        class="pick"
        :class="{ checked: rule.types.includes(k) }"
        ><input type="checkbox" v-model="rule.types" :value="k" />{{ labels[k] }}</label
      >
    </div>
    <template v-if="rule.types.length">
      <h3>何时提醒</h3>
      <div class="fields two">
        <div class="reminder-field">
          开始前<SelectMenu label="开始前" v-model="rule.before" :options="starts" />
        </div>
        <div class="reminder-field">
          结束前<SelectMenu label="结束前" v-model="rule.last" :options="ends" />
        </div>
      </div>
      <p class="hint">只有官方时间明确时才会安排提醒。</p></template
    >
    <template v-if="eligible.length && rule.codes">
      <CodeOptions v-model="rule.codes" />
      <small>适用于 {{ eligible.map(name).join('、') }}，可单独订阅兑换码。</small>
      <p class="hint" v-if="eligible.length !== picks.length && !rule.types.length">
        所选游戏中有尚未支持兑换码的游戏，请至少选择一种日程。
      </p>
    </template>
  </div>
  <div v-else>
    <p v-if="resumed" class="success">已登录，已保留你的选择</p>
    <h3>{{ picks.map(name).join('、') }}</h3>
    <p v-if="rule.types.length">{{ rule.types.map((t) => labels[t]).join('、') }}</p>
    <p v-if="hasCodeRule(rule.codes) && eligible.length">
      前瞻兑换码 · {{ codeSummary(rule.codes) }}（{{ eligible.map(name).join('、') }}）
    </p>
    <p v-if="existing.length && !edit" class="hint">保存将更新 {{ existing.join('、') }} 的订阅规则。</p>
    <label class="setting"
      ><Monitor /><span>浏览器通知<small>当前设备</small></span
      ><input class="switch" type="checkbox" v-model="push"
    /></label>
    <label class="setting"
      ><Mail /><span
        >邮件通知<small>{{ !me?.smtp ? '尚未启用邮件服务' : me.email || '需绑定邮箱' }}</small></span
      ><input type="checkbox" class="switch" v-model="mail" :disabled="!me?.smtp"
    /></label>
    <label class="setting"
      ><CalendarPlus /><span
        >私人日历<small>{{
          me?.calendar ? '已开启，可在订阅管理中撤销' : '生成可持续更新的订阅链接'
        }}</small></span
      ><input type="checkbox" class="switch" v-model="cal" :disabled="!!me?.calendar"
    /></label>
    <p class="hint">已开启的通知渠道也会接收日程变更，可在订阅管理中单独关闭。</p>
  </div>
  <div class="actions">
    <button v-if="step > 1 && (!edit || step === 3)" class="outline" :disabled="busy" @click="step--">
      <ArrowLeft />上一步
    </button>
    <button
      v-if="step < 3"
      class="primary"
      :disabled="!picks.length || (step === 2 && !canSave)"
      @click="step++"
    >
      下一步<ArrowRight />
    </button>
    <button v-else class="primary" :disabled="busy" @click="submit">
      <Check />{{ !me?.id ? '登录后保存' : mail && !me.email ? '绑定邮箱后保存' : '保存订阅' }}
    </button>
  </div>
</template>
