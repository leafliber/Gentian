<script setup lang="ts">
import { computed } from 'vue'
import { CalendarDays, BellRing, Clock3, ListChecks, Gamepad2 } from '@lucide/vue'
import {
  eventTitle,
  format,
  labels,
  type Rule,
  type Item,
  period,
  type CodeDrop,
  type CodeCategory,
} from './api'
import { items, me, name, logo, shortName } from './store'
import { codeSummary, hasCodes, gameCodeSummary, gameCodeRule, codeNames } from './codes'
import { taskName, taskCount } from './tasks'
import { upcoming } from './setup'
const props = defineProps<{
  picks: string[]
  rule: Rule
  now: number
  step: number
  codeGame?: string
  category: CodeCategory
  reminder?: Item
  drop?: CodeDrop
}>()
const preview = computed(() =>
  upcoming(items.value, props.picks, props.rule, props.now, me.value?.prefs),
)
const times = computed(() =>
  [
    props.rule.before ? '开始前 ' + (props.rule.before === 60 ? '1 小时' : '15 分钟') : '',
    props.rule.last ? '结束前 ' + (props.rule.last === 1440 ? '1 天' : '1 小时') : '',
  ]
    .filter(Boolean)
    .join(' · '),
)
const help = [
  { icon: ListChecks, title: '按兴趣筛选', text: '只看想追的活动、卡池、版本或直播。' },
  { icon: BellRing, title: '提前收到提醒', text: '可在开始或截止前收到浏览器或邮件通知。' },
  { icon: CalendarDays, title: '同步到日历', text: '添加一次，后续日程自动更新。' },
]
</script>
<template>
  <section class="preview panel">
    <div class="scenery">
      <h2>{{ reminder ? '单项提醒' : drop ? '本场提醒' : '订阅预览' }}</h2>
      <div v-if="picks.length" class="picked">
        <img v-for="id of picks.slice(0, 4)" :key="id" :src="logo(id)" alt="" />
        <span>{{ picks.length === 1 ? name(picks[0]) : '已选 ' + picks.length + ' 款游戏' }}</span>
      </div>
      <span v-else>选择游戏后，这里会显示近期日程</span>
    </div>
    <div class="preview-copy">
      <template v-if="!picks.length">
        <div class="benefit" v-for="{ title, text, icon } in help" :key="title">
          <component :is="icon" />
          <div>
            <b>{{ title }}</b><small>{{ text }}</small>
          </div>
        </div>
      </template>
      <template v-else-if="reminder">
        <b>{{ reminder.title }}</b><small>{{ period(reminder) }} · 本地时间</small>
      </template>
      <template v-else-if="drop">
        <b>{{ drop.version }} 版本前瞻</b>
        <small>{{ codeSummary(rule.codes) || '本场不提醒' }}</small>
      </template>
      <template v-else-if="codeGame">
        <b>{{ codeNames[category] }}</b>
        <small>{{ codeSummary(gameCodeRule(rule, category), category) || '未开启兑换码提醒' }}</small>
        <p v-if="category === 'live'" class="hint">单独设置过的场次优先使用本场规则。</p>
      </template>
      <template v-else>
        <div class="recap" v-if="step === 3">
          <b class="inline"><Gamepad2 />{{ picks.map(shortName).join('、') }}</b>
          <p v-if="rule.types.length">{{ rule.types.map((t) => labels[t]).join('、') }}</p>
          <small v-if="rule.types.length"><Clock3 /> {{ times || '不发送定时提醒' }}</small>
          <small v-if="gameCodeSummary(rule, picks.some(hasCodes))">{{
            gameCodeSummary(rule, picks.some(hasCodes))
          }}</small>
        </div>
        <p class="hint" v-if="taskCount(rule)">
          周期任务 ·
          {{
            Object.keys(rule.tasks || {})
              .map(taskName)
              .join('、')
          }}
        </p>
        <div v-if="!taskCount(rule) || preview.length" class="bar">
          <b>近期日程</b><span class="muted">本地时间</span>
        </div>
        <div class="preview-row" v-for="m in preview" :key="m.item.id + m.edge">
          <img :src="logo(m.item.game)" alt="" />
          <div>
            <b :title="m.item.title">{{ eventTitle(m.item) }}</b><small
              >{{ format(m.item[m.edge]) }} {{ m.text }} · {{ shortName(m.item.game) }}</small
            >
          </div>
        </div>
        <p v-if="!preview.length && !taskCount(rule)" class="hint">
          {{
            rule.types.length || gameCodeSummary(rule, picks.some(hasCodes))
              ? '暂无符合条件的近期日程。官方公布新时间后会自动更新。'
              : '选择要关注的内容后查看日程。'
          }}
        </p>
      </template>
    </div>
  </section>
</template>
<style scoped>
.preview {
  min-width: 0;
  overflow: hidden;
}
.scenery {
  background:
    linear-gradient(95deg, #121843cc, #17236312),
    #23356a url(/horizon.svg) 81% center / cover;
  padding: 22px;
  color: white;
  display: grid;
  align-content: space-between;
  gap: 16px;
  min-height: 119px;
}
.scenery h2 {
  font-size: 17px;
}
.scenery > span {
  font-size: 13px;
  text-shadow: 0 1px 4px #131236;
}
.picked {
  display: flex;
  align-items: center;
  gap: 0;
  font-weight: 550;
}
.picked img {
  height: 34px;
  width: 34px;
  border: 2px solid white;
  background: white;
  border-radius: 11px;
  object-fit: cover;
}
.picked img + img {
  margin-left: -6px;
}
.picked span {
  margin-left: 10px;
  text-shadow: 0 1px 5px #131236;
}
.preview-copy {
  padding: 21px 22px;
}
.benefit,
.preview-row {
  display: flex;
  gap: 12px;
  align-items: center;
}
.benefit + .benefit {
  margin-top: 20px;
}
.benefit {
  align-items: flex-start;
}
.benefit svg {
  box-sizing: content-box;
  background: var(--tint);
  color: var(--accent);
  padding: 9px;
  border-radius: 11px;
}
.benefit small {
  margin-top: 4px;
}
.preview-row {
  margin-top: 17px;
}
.preview-row div {
  min-width: 0;
}
.preview-row img {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  object-fit: cover;
}
.preview-row b {
  display: block;
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 580;
}
.preview-row small {
  font-variant-numeric: tabular-nums;
  font-size: 12px;
}
.recap {
  border-bottom: 1px solid var(--line);
  padding-bottom: 14px;
  margin-bottom: 14px;
}
.recap b {
  font-size: 14px;
  font-weight: 620;
  justify-content: start;
  white-space: normal;
  color: var(--ink);
}
.recap small svg {
  width: 14px;
}
.recap p {
  font-size: 13px;
  margin: 5px 0;
}
.recap small {
  margin-top: 6px;
}
@media (max-width: 800px) {
  .scenery {
    display: none;
  }
  .preview-copy {
    padding: 16px;
  }
  .preview:has(.benefit) {
    display: none;
  }
  .preview-row {
    margin-top: 12px;
  }
}
</style>
