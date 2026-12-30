<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import {
  ArrowRight,
  Check,
  CheckCheck,
  ChevronLeft,
  ChevronRight,
  CircleCheck,
  Clock3,
  Copy,
  Gift,
  Plus,
  RefreshCw,
  Sparkles,
  X,
} from '@lucide/vue'
import { api, dayOf, errMessage, eventTitle, eventStage, labels, localDay, type Item } from './api'
import {
  briefs,
  changeText,
  cluster,
  dayHeading,
  focusLabel,
  homeDeadlines,
  todayFocus,
  type Change,
  type pendingCodes,
} from './personal'
import {
  availableGames,
  busy,
  completed,
  cover,
  fallback,
  go,
  items,
  logo,
  match,
  me,
  openPanel,
  personalDrops,
  run,
  shortName,
  subscribedGames,
  toast,
  useAssistantInvite,
} from './store'
import { codeExpiry, codePath, dropTitle, sourceLabel } from './codes'
import { assistantInvitePath, weeklyExample } from './assistant'
import { newSubscription } from './setup'
import { useRedemption } from './redemption'
import HeroCarousel from './HeroCarousel.vue'
import TaskList from './TaskList.vue'
import EventAction from './EventAction.vue'
import DeadlineCards from './DeadlineCards.vue'

const props = defineProps<{ now: number; pending: ReturnType<typeof pendingCodes> }>()
const emit = defineEmits<{ detail: [id: string]; choose: [id: string]; remind: [item: Item] }>()
const slide = ref('')
const { copy, mark, copied } = useRedemption()
const ticket = computed(() => props.pending[0])
const mine = computed(() => items.value.filter((e) => !me.value?.id || match(e)))
const available = computed(() => mine.value.filter((e) => !completed(e)))
const deadlines = computed(() =>
  me.value?.id ? homeDeadlines(available.value, items.value, props.now) : [],
)
const focus = computed(() => todayFocus(available.value, props.now))
const day = computed(() =>
  new Date(props.now).toLocaleDateString('zh-CN', { month: 'long', day: 'numeric', weekday: 'short' }),
)
const finished = computed(() =>
  mine.value.some(
    (e) =>
      e.kind !== 'code' &&
      completed(e) &&
      [e.start, e.end].some((d) => dayOf(d) === localDay(new Date(props.now))),
  ),
)
const emptyAccount = computed(
  () =>
    me.value?.id &&
    !subscribedGames.value.length &&
    !mine.value.length &&
    !personalDrops.value.length &&
    !Object.values(me.value.prefs.overrides).some(Boolean),
)
const assistantPath = computed(() => assistantInvitePath(me.value))
const { inviteDismissed, dismissInvite } = useAssistantInvite()
const crowded = computed(() => cluster(available.value, props.now))
const groupKey = ref('')
const group = computed(() => focus.value.today.find((n) => n.key === groupKey.value))
const todayPanel = ref<HTMLElement>()
function summary(entries: Item[]) {
  const counts = new Map<string, number>()
  for (const entry of entries) {
    const kind = labels[entry.kind].replace(/^限时/, '')
    counts.set(kind, (counts.get(kind) ?? 0) + 1)
  }
  return [...counts].map(([kind, n]) => n + ' 个' + kind).join('、')
}
function selectGroup(key: string) {
  const previous = groupKey.value
  groupKey.value = key
  nextTick(() => {
    const panel = todayPanel.value
    const target = key
      ? panel?.querySelector<HTMLButtonElement>('.return')
      : Array.from(panel?.querySelectorAll<HTMLButtonElement>('[data-deadline]') ?? []).find(
          (b) => b.dataset.deadline === previous,
        )
    ;(target ?? panel)?.focus({ preventScroll: true })
  })
}
watch(group, (current, previous) => {
  if (previous && !current && groupKey.value) selectGroup('')
})
function openDeadlines(list: Item[]) {
  const params = new URLSearchParams()
  for (const e of list) params.append('event', e.id)
  go('/calendar?' + params)
}
const notes = computed(() => briefs(available.value, items.value, props.now))
const offset = ref(0)
const excerpts = computed(() => {
  const list = notes.value
  if (list.length <= 2) return list
  return [list[offset.value % list.length], list[(offset.value + 1) % list.length]]
})
const changes = ref<Change[]>([])
const expanded = ref(false)
const issue = ref('')
const rows = computed(() =>
  changes.value
    .filter((c) => {
      const e = items.value.find(
        (item) => item.id === c.current.id || item.aliases?.includes(c.current.id),
      )
      return !me.value?.id || !e || (match(e) && !completed(e))
    })
    .map((c) => ({ ...c, ...changeText(c) })),
)
let request = 0
async function refreshChanges() {
  const id = ++request
  try {
    const next = await api<Change[]>(me.value?.id ? 'me/changes' : 'changes')
    if (id === request) {
      changes.value = next
      issue.value = ''
    }
  } catch (e) {
    if (id === request) issue.value = errMessage(e)
  }
}
watch([() => props.now, () => me.value?.id, () => me.value?.revision], refreshChanges, {
  immediate: true,
})
function markRead(ids: number[], seen = true) {
  const uid = me.value?.id
  if (!uid) return
  run(async () => {
    await api('me/changes', 'PUT', { ids, seen })
    if (uid !== me.value?.id) return
    expanded.value = false
    if (seen) changes.value = changes.value.filter((c) => !ids.includes(c.id))
    toast(
      seen ? '变动已读，日程和提醒保持不变' : '已恢复为未读',
      seen
        ? () => {
            if (uid === me.value?.id) markRead(ids, false)
          }
        : undefined,
    )
    await refreshChanges()
  })
}
</script>
<template>
  <section v-if="emptyAccount" class="panel setup-invite">
    <img src="/mark.svg" alt="" />
    <h1>先选你玩的游戏</h1>
    <p>订阅后，首页会显示你关注的版本、日程调整和兑换码。</p>
    <button class="primary" @click="openPanel(newSubscription)"><Plus />选择游戏</button>
    <button class="link" @click="go('/calendar?scope=all')">先看看全部日历 <ArrowRight /></button>
  </section>
  <template v-else>
    <section v-if="ticket" class="ticket panel">
      <div class="ticket-caption">
        <span class="gift"><Gift /></span>
        <div>
          <h3>
            {{ shortName(ticket.drop.game) }} · {{ dropTitle(ticket.drop)
            }}{{ ticket.drop.category ? '' : '兑换码' }}
          </h3>
          <small>{{ sourceLabel(ticket.drop) }} · {{ codeExpiry(ticket.drop, now) }}</small>
        </div>
      </div>
      <div class="quickcode" :key="ticket.code.id">
        <code>{{ ticket.code.value }}</code>
        <button class="primary" @click="copy(ticket.code.id, ticket.code.value)">
          <Check v-if="copied === ticket.code.id" /><Copy v-else />{{
            copied === ticket.code.id ? '已复制' : '复制'
          }}
        </button>
        <button class="link" :disabled="busy" @click="mark(ticket.code.id)">
          <CircleCheck />标记已兑
        </button>
      </div>
      <a
        class="more-codes"
        :href="codePath(ticket.drop.category)"
        @click.prevent="go(codePath(ticket.drop.category))"
        >查看兑换码 · {{ pending.length }} <ChevronRight
      /></a>
    </section>
    <section class="board" :class="{ single: !subscribedGames.length }">
      <HeroCarousel
        v-if="subscribedGames.length"
        v-model="slide"
        @detail="emit('detail', $event)"
        @choose="emit('choose', $event)"
      />
      <aside class="panel today" ref="todayPanel" tabindex="-1" aria-label="今日关注">
        <template v-if="group">
          <div class="bar">
            <button class="return" @click="selectGroup('')" aria-label="返回今日关注">
              <ChevronLeft />{{ shortName(group.item.game) }} · {{ group.entries.length }} 项
            </button>
            <time class="ending" :datetime="group.item.end">{{ focusLabel(group, now) }}</time>
          </div>
          <div class="daylist grouped">
            <div v-for="entry of group.entries" :key="entry.id" class="dayitem">
              <button class="topic" @click="emit('detail', entry.id)" :title="entry.title">
                <span class="kind">{{ labels[entry.kind].replace(/^限时/, '') }}</span>
                <span
                  ><b
                    >{{ eventTitle(entry)
                    }}<template v-if="eventStage(entry)"> · {{ eventStage(entry) }}</template></b
                  ></span
                >
              </button>
              <EventAction :item="entry" :now="now" :expired="false" @remind="emit('remind', $event)" />
            </div>
          </div>
          <button class="daylink" @click="openDeadlines(group.entries)">
            在日历中查看 <ArrowRight />
          </button>
        </template>
        <template v-else>
          <div class="bar">
            <h2>今日关注</h2>
            <time>{{ day.replace(/周/, ' · 周') }}</time>
          </div>
          <div class="daylist">
            <div v-for="n in focus.today" :key="n.key" class="dayitem">
              <button
                v-if="n.entries.length > 1"
                class="topic bundle"
                :data-deadline="n.key"
                @click="selectGroup(n.key)"
              >
                <img :src="logo(n.item.game)" alt="" />
                <span>
                  <b>{{ shortName(n.item.game) }} · {{ n.entries.length }} 项</b>
                  <small
                    ><em class="ending">{{ focusLabel(n, now) }}</em> · {{ summary(n.entries) }}</small
                  >
                </span>
                <span class="unfold">展开 <ChevronRight /></span>
              </button>
              <template v-else>
                <button class="topic" @click="emit('detail', n.item.id)" :title="n.item.title">
                  <img :src="logo(n.item.game)" alt="" />
                  <span
                    ><b
                      >{{ eventTitle(n.item)
                      }}<template v-if="eventStage(n.item)"> · {{ eventStage(n.item) }}</template></b
                    >
                    <small
                      >{{ shortName(n.item.game) }} ·
                      <em
                        :class="
                          n.edge === 'end' ? 'ending' : n.at !== null && n.at <= now ? 'started' : ''
                        "
                        >{{ focusLabel(n, now) }}</em
                      ></small
                    >
                  </span>
                </button>
                <EventAction
                  v-if="n.edge === 'end' || n.at === null || n.at > now || n.item.end"
                  :item="n.item"
                  :now="now"
                  :expired="false"
                  @remind="emit('remind', $event)"
                />
              </template>
            </div>
            <div v-if="!focus.today.length" class="today-clear">
              <CircleCheck /><b>{{ finished ? '今日事项已完成' : '今天没有要处理的日程' }}</b>
              <button v-if="focus.next" @click="emit('detail', focus.next.item.id)">
                下一项 · {{ dayHeading(focus.next.day, now) }}
                {{ focus.next.at === null ? focus.next.text : focusLabel(focus.next, now) }}<br />
                {{ shortName(focus.next.item.game) }} · {{ eventTitle(focus.next.item) }}
              </button>
            </div>
            <button v-if="finished && me?.id" class="done-jump" @click="go('/calendar?progress=done')">
              查看已完成的日程<ChevronRight />
            </button>
          </div>
          <div class="daylinks">
            <button v-if="crowded.length" class="deadlink" @click="openDeadlines(crowded)">
              <Clock3 />{{ dayHeading(dayOf(crowded[0].end), now) }} {{ crowded.length }} 项截止
            </button>
            <button class="daylink" @click="go('/calendar')">
              {{ me?.id ? '我的日历' : '完整日历' }}<ArrowRight />
            </button>
          </div>
        </template>
      </aside>
    </section>
    <DeadlineCards
      v-if="deadlines.length"
      class="home-deadlines"
      :deadlines="deadlines"
      @detail="emit('detail', $event)"
      @all="openDeadlines"
    />
    <TaskList mode="home" />
  </template>
  <aside v-if="assistantPath && !inviteDismissed" class="panel assistant-invite" aria-label="AI 订阅">
    <a :href="assistantPath" @click.prevent="go(assistantPath)">
      <Sparkles aria-hidden="true" />
      <h3>用你喜欢的 AI 订阅游戏提醒</h3>
      <small>“{{ weeklyExample.text }}”</small>
      <span class="inline link">{{ me?.id ? '连接助手' : '看看怎么用' }} <ArrowRight /></span>
    </a>
    <button aria-label="本次浏览不再提示 AI 订阅" title="本次浏览不再提示" @click="dismissInvite">
      <X />
    </button>
  </aside>
  <template v-if="!emptyAccount">
    <p v-if="issue" role="status">
      日程变动暂时无法加载。<button class="link" @click="refreshChanges">重试</button>
    </p>
    <section v-if="rows.length" class="panel deltas">
      <div class="bar insight-head">
        <h2>
          {{ me?.id ? '订阅变动' : '近期调整'
          }}<small>{{ me?.id ? rows.length + ' 条未读' : '最近 24 小时' }}</small>
        </h2>
        <button
          v-if="me?.id"
          class="dim"
          :disabled="busy"
          @click="markRead(rows.slice(0, expanded ? rows.length : 3).map((c) => c.id))"
        >
          <CheckCheck />标为已读
        </button>
      </div>
      <button
        v-for="c in rows.slice(0, expanded ? rows.length : 3)"
        class="delta-row"
        :key="c.id"
        @click="emit('detail', c.current.id)"
      >
        <img :src="logo(c.current.game)" alt="" />
        <span class="delta-name"
          ><b>{{ c.current.title }}</b
          ><small>{{ shortName(c.current.game) }}</small></span
        >
        <span class="shift" :class="{ early: /提前|取消|撤回/.test(c.label) }">{{ c.label }}</span>
        <span class="time-diff"
          ><s>{{ c.before }}</s
          ><ArrowRight /><strong>{{ c.after }}</strong></span
        ><ChevronRight />
      </button>
      <button class="dim wide" v-if="rows.length > 3" @click="expanded = !expanded">
        {{ expanded ? '收起' : '展开全部 ' + rows.length + ' 条' }}
      </button>
    </section>
    <section class="briefs" v-if="excerpts.length">
      <div class="bar insight-head">
        <h2>公告速读</h2>
        <button v-if="notes.length > 2" class="dim" @click="offset = (offset + 2) % notes.length">
          <RefreshCw />换一组
        </button>
      </div>
      <div class="brief-grid">
        <button
          class="panel brief-top"
          v-for="{ item, text, label } in excerpts"
          :key="item.id"
          @click="emit('detail', item.id)"
        >
          <span class="brief-cover">
            <img :src="item.cover || cover(item.game)" @error="fallback($event, item.game)" alt="" />
            <span>{{ shortName(item.game) }}</span>
          </span>
          <span class="brief-text">
            <small
              ><strong>{{ label }}</strong> · {{ item.brief ? '原文摘录' : 'AI 摘要' }}</small
            >
            <b>{{ eventTitle(item) }}</b>
            <span class="note-text">{{ text }}</span>
          </span>
          <ChevronRight />
        </button>
      </div>
    </section>
    <div v-if="availableGames.length" class="bottom-guide">
      <span>{{ me?.id ? '还玩其他游戏？' : '想只看自己玩的游戏？' }}</span><a
        :href="newSubscription"
        @click.prevent="openPanel(newSubscription)"
        >{{ me?.id ? '订阅更多游戏' : '选择要订阅的游戏' }} <ArrowRight
      /></a>
    </div>
  </template>
</template>
<style scoped src="./home.css"></style>
