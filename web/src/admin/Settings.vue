<script setup lang="ts">
import { ref } from 'vue'
import { Cpu, Check, Activity, ArrowRight, RotateCcw } from '@lucide/vue'
import {
  status as state,
  activeAI as active,
  states,
  busy as working,
  change,
  navigate,
  run,
  refresh,
} from './manage'

const key = ref(''),
  clear = ref(false)
const rewardAI = [
  { key: 'permanentAI', name: '常驻兑换码' },
  { key: 'welfareAI', name: '活动福利码' },
] as const
const draft = ref({ ...state.value!.config })
function reset() {
  draft.value = { ...state.value!.config }
  key.value = ''
  clear.value = false
}
async function perform(action: 'test' | 'save') {
  const save = action === 'save'
  if (
    (await change(
      save ? 'config' : 'test',
      save ? '配置已保存并生效' : 'Responses 接口已通过测试',
      { ...draft.value, key: key.value, clear: clear.value },
      save ? 'PUT' : 'POST',
    )) &&
    save
  )
    reset()
}
async function reload() {
  if (await run(refresh)) reset()
}
</script>
<template>
  <div v-if="state" class="admin preferences">
    <p v-if="state.config.revision !== draft.revision" class="admin-warning">
      配置已在其他页面更改。<button class="link" @click="reload"><RotateCcw />重新加载</button>
    </p>
    <div class="layout">
      <section class="panel padded">
        <div class="bar">
          <h2><Cpu />解析引擎</h2>
          <span class="tag" :class="active && !state.counts.retry ? 'green' : 'amber'">{{
            !active
              ? '规则运行中'
              : state.calls >= state.config.daily
                ? '额度已用尽'
                : state.counts.retry
                  ? '部分退回规则'
                  : 'AI 优先'
          }}</span>
        </div>
        <p class="hint" v-if="!state.config.hasKey && state.config.enabled">
          尚未配置 API 密钥，正在使用规则。保存密钥后会自动启动 AI 解析。
        </p>
        <form @submit.prevent="perform('save')">
          <label class="setting"
            ><span>优先使用 AI<small>解析失败时自动使用规则并退避重试</small></span
            ><input class="switch" type="checkbox" v-model="draft.enabled"
          /></label>
          <label class="setting"
            ><span>识别公告图片<small>优先处理海报、多阶段活动和复杂文本</small></span
            ><input class="switch" type="checkbox" v-model="draft.images"
          /></label>
          <label class="setting" v-if="draft.enabled && draft.images"
            ><span
              >自动复核海报时间<small
                >没有其他公告佐证时，独立复读海报。只确认日期时不发定时提醒。长图按批次计费。</small
              ></span
            ><input class="switch" type="checkbox" v-model="draft.verifyImages"
          /></label>
          <label v-if="draft.enabled" class="setting">
            <span
              >自动交叉核对日程<small
                >关联同一游戏的版本说明、活动公告和海报，合并重复日程。AI
                复核计入每日额度，关闭后保留已有结果。</small
              ></span
            >
            <input class="switch" type="checkbox" v-model="draft.crossCheck" />
          </label>
          <label class="setting" v-for="option in rewardAI" :key="option.key">
            <span
              >{{ option.name }} AI 补查<small
                >仅补查官方复杂图文，共用每日额度。图片需开启识图和复核。{{
                  draft.enabled ? '' : '当前 AI 总开关已关闭。'
                }}</small
              ></span
            >
            <input class="switch" type="checkbox" v-model="draft[option.key]" />
          </label>
          <label
            >OpenAI Responses 接口<input
              required
              v-model.trim="draft.endpoint"
              type="url"
              placeholder="https://api.openai.com/v1/responses"
          /></label>
          <label
            >模型名称<input required v-model.trim="draft.model" placeholder="支持图像和结构化输出的模型"
          /></label>
          <label
            >API 密钥 <span class="muted">{{ draft.hasKey ? '已加密保存' : '尚未配置' }}</span><input
              type="password"
              autocomplete="off"
              v-model.trim="key"
              :disabled="clear"
              :placeholder="draft.hasKey ? '留空保留原密钥' : '输入密钥后启用 AI'"
          /></label>
          <label v-if="draft.hasKey" class="inline"
            ><input type="checkbox" v-model="clear" />清除已保存的密钥</label
          >
          <div class="fields">
            <label
              >每日请求上限<input required type="number" min="1" max="5000" v-model.number="draft.daily"
            /></label>
            <label
              >单次请求超时（秒）<input
                required
                type="number"
                min="5"
                max="90"
                v-model.number="draft.timeout"
            /></label>
            <label
              >采集间隔（分）<input
                required
                type="number"
                min="5"
                max="1440"
                v-model.number="draft.interval"
            /></label>
          </div>
          <p class="hint">
            测试会发起一次文本请求。更改接口、模型、密钥或解析开关后，最近 7
            天内见过的公告将自动重新处理。测试和复核均计入每日上限，可能产生费用。模型只接收公开公告或测试样本。
          </p>
          <div class="actions">
            <button class="outline" type="button" :disabled="working" @click="perform('test')">
              测试连接</button
            ><button class="primary" :disabled="working"><Check />保存配置</button>
          </div>
        </form>
      </section>
      <aside>
        <section class="panel padded">
          <h2><Activity />运行概况</h2>
          <div class="metric">
            <span>今日请求</span><b>{{ state.calls }} / {{ state.config.daily }}</b>
          </div>
          <progress :value="state.calls" :max="state.config.daily"></progress>
          <small>输入 {{ state.inputs }} · 输出 {{ state.outputs }} tokens</small>
          <div class="metric">
            <span>已收录日程</span><b>{{ state.events }}</b>
          </div>
          <div v-for="(text, id) in states" class="metric" :key="id">
            <span>{{ text }}</span><b>{{ state.counts[id] || 0 }}</b>
          </div>
        </section>
        <section class="panel padded">
          <h2>自动采集</h2>
          <p class="hint">
            自动采集已开启的游戏，每
            {{ state.config.interval }} 分钟检查更新。单个游戏的采集状态可以在游戏管理中调整。
          </p>
          <button class="link" @click="navigate('/admin/games')">管理游戏 <ArrowRight /></button>
        </section>
      </aside>
    </div>
  </div>
</template>
