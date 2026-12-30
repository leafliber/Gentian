<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { Sparkles, Clock3, Copy, Check, ArrowLeft, ArrowRight, Eye, RefreshCw } from '@lucide/vue'
import { api, errMessage, RequestError } from './api'
import { toast, shortName, logo, useDraft, me } from './store'
import { jobPrompt, sections, ranges, type BriefingSettings, type Connection } from './assistant'
import SelectMenu from './SelectMenu.vue'

const props = defineProps<{ connections: Connection[]; visible: boolean }>()
defineEmits<{ connect: [] }>()
interface Profile {
  revision: number
  settings: BriefingSettings
}
interface Preview {
  tasks: { game: string; title: string; endLocal: string }[]
  schedule: {
    edge?: string
    event: { id: string; game: string; title: string; start: string; end: string; tentative: boolean }
  }[]
  changes: { reason: string; current: { game: string; title: string } }[]
  codes: {
    category?: string
    source?: string
    game: string
    code: string
    reward: string
    end: string
  }[]
  briefs: { game: string; title: string; label: string; text: string }[]
  focus: { game: string; ids: string[]; titles: string[]; edge: string; at: string }[]
  from: string
  until: string
  limitReached: boolean
}
const saved = ref<Profile>(),
  settings = ref<BriefingSettings>()
const loading = ref(false),
  saving = ref(false),
  failure = ref(''),
  conflict = ref(false)
const preview = ref<Preview>(),
  reading = ref(false),
  previewError = ref(''),
  grant = ref('')
const dirty = computed(() => JSON.stringify(saved.value?.settings) !== JSON.stringify(settings.value))
useDraft(
  () => dirty.value,
  '简报偏好',
  (route) => route.split('?')[0] === '/subscriptions/ai',
)
const valid = computed(() => !!settings.value?.time && !!settings.value.sections.length)
const rangeLabel = computed(() => ranges.find((r) => r.value === settings.value?.range)?.label)
const clients = computed(() =>
  props.connections.map((c, i) => ({ value: c.id, label: c.name + ' · ' + (i + 1) })),
)
const using = computed(() => props.connections.find((c) => c.id === grant.value))
const localZone = Intl.DateTimeFormat().resolvedOptions().timeZone
const zones = computed(() =>
  [
    ...new Set([
      'Asia/Shanghai',
      localZone,
      settings.value?.timezone || 'UTC',
      'UTC',
      'Asia/Tokyo',
      'America/Los_Angeles',
      'America/New_York',
      'Europe/London',
      ...(Intl.supportedValuesOf?.('timeZone') || []),
    ]),
  ].map((value) => ({ value, label: value === 'Asia/Shanghai' ? '北京时间' : value })),
)
const instruction = computed(() => (saved.value ? jobPrompt(saved.value.settings) : ''))
function apply(profile: Profile) {
  saved.value = profile
  settings.value = { ...profile.settings, sections: [...profile.settings.sections] }
  failure.value = ''
  conflict.value = false
}
async function load() {
  loading.value = true
  try {
    apply(await api<Profile>('me/briefing'))
  } catch (e) {
    failure.value = errMessage(e)
  } finally {
    loading.value = false
  }
}
async function save() {
  if (saving.value || !saved.value || !valid.value || !dirty.value) return
  saving.value = true
  try {
    apply(
      await api<Profile>('me/briefing', 'PUT', {
        revision: saved.value.revision,
        settings: settings.value,
      }),
    )
    toast('已保存简报偏好。时刻或时区变动后，请同步助手计划。')
  } catch (e) {
    failure.value = errMessage(e)
    conflict.value = e instanceof RequestError && e.status === 409
  } finally {
    saving.value = false
  }
}
async function copy() {
  try {
    await navigator.clipboard.writeText(instruction.value)
    toast('已复制，请交给支持计划任务的助手')
  } catch {
    toast('未获得剪贴板权限，请展开指令手动复制')
  }
}
watch(
  () => props.visible,
  (open) => {
    if (open && !saved.value && !loading.value) void load()
  },
  { immediate: true },
)
watch(
  clients,
  (options) => {
    if (!options.some((c) => c.value === grant.value)) grant.value = options[0]?.value || ''
  },
  { immediate: true },
)
const expanded = ref(false)
const previewing = ref(false)
const previewButton = ref<HTMLButtonElement>()
const backButton = ref<HTMLButtonElement>()
async function togglePreview() {
  previewing.value = !previewing.value
  await nextTick()
  const target = previewing.value ? backButton.value : previewButton.value
  target?.focus({ preventScroll: true })
  target?.scrollIntoView({ block: 'nearest' })
}
const retry = ref(0)
watch(
  [
    () => props.visible,
    () => JSON.stringify(settings.value),
    grant,
    retry,
    () => me.value?.revision,
    () => using.value?.games.join(','),
  ],
  (_, __, cleanup) => {
    expanded.value = false
    preview.value = undefined
    previewError.value = ''
    if (!props.visible || !valid.value) {
      reading.value = false
      return
    }
    reading.value = true
    let stale = false
    const timer = window.setTimeout(async () => {
      try {
        const result = await api<Preview>('me/briefing/preview', 'POST', {
          settings: settings.value,
          grant: grant.value,
        })
        if (!stale) preview.value = result
      } catch (e) {
        if (!stale) previewError.value = errMessage(e)
      } finally {
        if (!stale) reading.value = false
      }
    }, 360)
    cleanup(() => {
      stale = true
      window.clearTimeout(timer)
    })
  },
)
function clock(value: string) {
  if (!value) return '未公布'
  if (value.length === 10) return value.slice(5).replace('-', '/') + ' · 仅日期'
  return value.slice(5, 16).replace('-', '/').replace('T', ' ')
}
const rows = computed(() => {
  const p = preview.value
  if (!p) return []
  const grouped = new Set(p.focus.flatMap((n) => n.ids))
  return [
    ...p.changes.map((c) => ({ game: c.current.game, title: c.current.title, detail: c.reason })),
    ...p.tasks.map((t) => ({ game: t.game, title: t.title, detail: clock(t.endLocal) + ' 刷新' })),
    ...p.focus.map((f) => ({
      game: f.game,
      title: f.titles.join('、'),
      detail:
        clock(f.at) +
        (f.edge === 'end' ? ' 截止' : ' 开始') +
        (f.ids.length > 1 ? ' · 共 ' + f.ids.length + ' 项' : ''),
    })),
    ...p.codes.map((c) => ({
      game: c.game,
      title: c.code,
      detail: [
        c.source,
        c.reward,
        c.category === 'permanent' ? '常驻兑换码' : c.end ? clock(c.end) + ' 截止' : '截止时间未公布',
      ]
        .filter(Boolean)
        .join(' · '),
    })),
    ...p.schedule
      .filter((e) => !grouped.has(e.event.id))
      .map(({ event: e, edge }) => ({
        game: e.game,
        title: e.title,
        detail: e.tentative
          ? '待确认'
          : edge === 'end'
            ? clock(e.end) + ' 截止'
            : clock(e.start) + ' 开始',
      })),
    ...p.briefs.map((b) => ({ game: b.game, title: b.title, detail: b.label + ' · ' + b.text })),
  ]
})
</script>
<template>
  <div class="briefing" :class="{ previewing }">
    <section class="panel">
      <div class="bar">
        <h2><Clock3 />简报偏好</h2>
        <small class="save-state" v-if="saved">{{
          dirty ? '有未保存的调整' : saved.revision ? '已保存' : '默认设置'
        }}</small>
        <button ref="previewButton" v-if="settings" class="link preview-toggle" @click="togglePreview">
          <Eye />预览简报
        </button>
      </div>
      <p v-if="loading" role="status"><span class="spinner" />正在读取偏好…</p>
      <p v-if="failure" role="alert">
        {{ failure }} <button v-if="conflict || !saved" class="link" @click="load">重新读取</button>
      </p>
      <template v-if="settings">
        <p class="scope">所有助手共用偏好，各自只能查看已授权的游戏。</p>
        <fieldset :disabled="saving || loading">
          <div class="times">
            <label>每日简报时间<input type="time" v-model="settings.time" required /></label>
            <div>
              简报时区<SelectMenu label="简报时区" v-model="settings.timezone" :options="zones" />
            </div>
          </div>
          <button
            v-if="settings.timezone !== localZone"
            class="link local"
            @click="settings.timezone = localZone"
          >
            使用本地时区 · {{ localZone }}
          </button>
          <div class="bar horizon">
            <b>日程范围</b><SelectMenu label="日程范围" v-model="settings.range" :options="ranges" />
          </div>
          <b>关注内容</b>
          <div class="topics">
            <label v-for="o in sections" :key="o.value"
              ><input type="checkbox" v-model="settings.sections" :value="o.value" />{{ o.label }}</label
            >
          </div>
          <small v-if="!valid" role="alert">请填写时间，并至少选择一项内容。</small>
          <label class="setting"
            ><span>只提醒新增和变动<small>定时查询时，跳过该助手上次已列出的内容。</small></span>
            <input type="checkbox" class="switch" v-model="settings.dedupe"
          /></label>
          <label class="setting"
            ><span>没有内容时跳过发送</span>
            <input type="checkbox" class="switch" v-model="settings.skipEmpty"
          /></label>
        </fieldset>
        <div class="bar save" :class="{ dirty }">
          <button class="quiet" :disabled="!dirty || saving" @click="saved && apply(saved)">
            放弃调整
          </button>
          <button
            class="primary"
            :disabled="!dirty || !valid || saving || conflict || loading"
            @click="save"
          >
            <span v-if="saving" class="spinner" /><Check v-else />保存偏好
          </button>
        </div>
      </template>
    </section>
    <aside>
      <button ref="backButton" class="link preview-toggle" @click="togglePreview">
        <ArrowLeft />返回简报偏好
      </button>
      <section class="panel preview-panel">
        <div class="preview-heading">
          <div class="bar">
            <h2><Sparkles />简报预览</h2>
            <button :disabled="reading" @click="retry++"><RefreshCw />刷新</button>
          </div>
          <div v-if="settings" class="preview-time">
            <strong>{{ settings.time || '—' }}</strong>
            {{ settings.timezone === 'Asia/Shanghai' ? '北京时间' : settings.timezone }}
          </div>
        </div>
        <SelectMenu v-if="clients.length > 1" label="预览连接" :options="clients" v-model="grant" />
        <p>
          {{ using ? using.name + ' · ' + using.games.map(shortName).join('、') : '当前账号 · 全部订阅'
          }}<br />按当前时间预览，保留重复内容，不改变已读状态。
        </p>
        <div class="sample" aria-live="polite">
          <div v-if="reading" class="placeholder" role="status">
            <span class="spinner" />正在整理简报…
          </div>
          <div v-else-if="previewError" role="alert">{{ previewError }}</div>
          <template v-else-if="preview && settings">
            <div class="bar" v-if="rows.length">
              <b>{{ rangeLabel }}</b><small>共 {{ rows.length }} 项</small>
            </div>
            <div class="placeholder" v-if="!rows.length">
              {{
                settings.skipEmpty ? '当前没有待办，助手会跳过这次消息。' : '当前没有需要处理的事项。'
              }}
            </div>
            <div v-else class="preview-rows">
              <div
                v-for="(item, i) of expanded ? rows : rows.slice(0, 4)"
                :key="i"
                class="preview-entry"
              >
                <img :src="logo(item.game)" alt="" />
                <div>
                  <b>{{ item.title }}</b><small>{{ shortName(item.game) }} · {{ item.detail }}</small>
                </div>
              </div>
            </div>
            <button
              v-if="rows.length > 4"
              class="link expand"
              :aria-expanded="expanded"
              @click="expanded = !expanded"
            >
              {{ expanded ? '收起简报' : '查看全部 ' + rows.length + ' 项' }}
            </button>
            <small v-if="preview.limitReached">仅展示部分日程，缩短范围可查看详情。</small>
          </template>
          <div v-else class="placeholder">选好时间和关注内容后即可预览。</div>
        </div>
      </section>
      <section class="panel job">
        <h2>在助手中启用定时简报</h2>
        <p>
          保存偏好后，把指令交给支持计划任务的助手。修改时间或时区后需同步助手里的计划。Gentian
          不会自行发送定时简报。
        </p>
        <button v-if="!connections.length" class="link" @click="$emit('connect')">
          先连接助手 <ArrowRight />
        </button>
        <button v-else class="outline wide" @click="copy" :disabled="dirty || !saved || saving">
          <Copy />{{ dirty ? '请先保存简报偏好' : '复制定时指令' }}
        </button>
        <details v-if="saved && !dirty">
          <summary>查看定时指令</summary>
          <p>{{ instruction }}</p>
        </details>
      </section>
    </aside>
  </div>
</template>
<style scoped>
.preview-toggle {
  display: none;
}
.briefing {
  display: grid;
  grid-template-columns: 1.08fr 1fr;
  align-items: start;
  gap: 20px;
}
.briefing > * {
  min-width: 0;
}
section {
  --pad: 22px;
  padding: var(--pad);
  overflow-wrap: anywhere;
}
h2 {
  display: flex;
  align-items: center;
  gap: 8px;
  font-weight: 650;
  margin: 0;
}
h2 svg {
  color: var(--accent);
  margin-right: 0;
}
fieldset {
  margin: 0;
  padding: 0;
  min-width: 0;
  border: 0;
}
p {
  font-size: 13px;
  color: var(--text);
  margin: 10px 0 16px;
}
.times {
  display: grid;
  grid-template-columns: 0.8fr 1.2fr;
  gap: 14px;
  font-weight: 600;
}
.times > * {
  min-width: 0;
  margin: 0;
}
.times input,
.times :deep(.select-menu) {
  margin-top: 7px;
  min-height: 42px;
  width: 100%;
  min-width: 0;
}
.times input,
.times :deep(.select-trigger) {
  height: 44px;
  font-size: 14px;
}
.local {
  margin-top: 8px;
  font-size: 12px;
}
.horizon {
  border-top: 1px solid var(--line);
  margin: 19px 0;
  padding-top: 18px;
}
.topics {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  margin: 10px 0;
}
.topics label {
  margin: 0;
  display: flex;
  gap: 6px;
  align-items: center;
  font-size: 13px;
  background: var(--soft);
  border: 1px solid transparent;
  border-radius: 10px;
  cursor: pointer;
  padding: 8px 7px;
  color: var(--text);
}
.topics label:has(:checked) {
  background: var(--tint);
  color: var(--accent);
  border-color: color-mix(in srgb, var(--fill) 26%, transparent);
}
.briefing .setting {
  padding: 12px 0;
}
.save {
  margin-top: 8px;
  border-top: 1px solid var(--line);
  padding-top: 18px;
}
.job details {
  font-size: 13px;
  margin-top: 14px;
  color: var(--muted);
}
summary {
  cursor: pointer;
}
.preview-panel {
  overflow: hidden;
}
.preview-heading {
  margin: calc(-1 * var(--pad)) calc(-1 * var(--pad)) 16px;
  padding: 10px var(--pad) 14px;
  background:
    linear-gradient(90deg, #151e55 2%, #151e5540),
    url('/horizon.svg') right center / cover;
  color: white;
  font-size: 13px;
}
.preview-heading h2,
.preview-heading svg,
.preview-heading button {
  color: inherit;
  font-size: 14px;
}
.preview-heading button {
  min-height: 40px;
}
.preview-time {
  display: flex;
  align-items: baseline;
  gap: 10px;
}
.preview-time strong {
  font-size: 30px;
  font-variant-numeric: tabular-nums;
  line-height: 1.3;
}
.sample {
  font-size: 13px;
}
.placeholder {
  padding: 20px 0;
  text-align: center;
  color: var(--muted);
}
.expand {
  width: 100%;
  justify-content: center;
  padding-top: 10px;
  border-top: 1px solid var(--line);
}
.preview-rows {
  margin-top: 8px;
}
.preview-entry {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 0;
  border-top: 1px solid var(--line);
}
.preview-entry:first-child {
  border-top: none;
}
.preview-entry img {
  width: 34px;
  height: 34px;
  object-fit: cover;
  border-radius: 9px;
}
.preview-entry small {
  display: block;
  color: var(--text);
  margin-top: 2px;
}
aside .bar {
  flex-wrap: wrap;
}
@container (max-width: 700px) {
  .briefing {
    grid-template-columns: minmax(0, 1fr);
  }
  .briefing.previewing > section,
  .briefing:not(.previewing) > aside,
  .save-state {
    display: none;
  }
  .preview-toggle {
    display: inline-flex;
    justify-self: start;
    min-height: 44px;
    font-size: 13px;
  }
  aside .preview-toggle {
    margin-bottom: -12px;
  }
  .save button {
    min-height: 44px;
  }
  .scope {
    margin: 2px 0 10px;
  }
  .save.dirty {
    position: sticky;
    bottom: 0;
    background: var(--paper);
    padding-bottom: max(10px, env(safe-area-inset-bottom));
    margin-bottom: -10px;
    z-index: 1;
  }
  fieldset > * {
    scroll-margin-bottom: 80px;
  }
}
@container (max-width: 830px) {
  section {
    --pad: 16px;
  }
  .times {
    grid-template-columns: 1fr 1.3fr;
    gap: 8px;
  }
  .times input {
    padding: 6px;
  }
  .topics label {
    padding: 9px 6px;
    font-size: 12.5px;
  }
  .topics {
    gap: 6px;
  }
  .horizon {
    margin: 14px 0;
    padding-top: 14px;
  }
  .save {
    padding-top: 12px;
  }
}
@container (max-width: 335px) {
  .times {
    grid-template-columns: 1fr;
  }
  .save button {
    padding-inline: 10px;
  }
}
</style>
