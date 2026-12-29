<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ArrowRight, CalendarDays, ChevronLeft, ChevronRight, Pause, Play } from '@lucide/vue'
import { period, versionDisplay } from './api'
import { cover, subscribedGames as games, latestVersion, logo, modal } from './store'

const slide = defineModel<string>({ required: true })
const emit = defineEmits<{ detail: [id: string]; choose: [id: string] }>()
const index = computed(() =>
  Math.max(
    0,
    games.value.findIndex((g) => g.id === slide.value),
  ),
)
const current = computed(() => games.value[index.value])
const version = computed(() => latestVersion(current.value.id))
const headline = computed(() =>
  version.value ? versionDisplay(version.value) : { title: current.value.name, badge: '' },
)
const adjacent = (step: number) =>
  games.value[(index.value + step + games.value.length) % games.value.length]

const motion = window.matchMedia('(prefers-reduced-motion: reduce)')
const paused = ref(motion.matches)
const hidden = ref(document.hidden)
const updateMotion = () => (paused.value = motion.matches)
const updateVisibility = () => (hidden.value = document.hidden)
onMounted(() => {
  motion.addEventListener('change', updateMotion)
  document.addEventListener('visibilitychange', updateVisibility)
})
onUnmounted(() => {
  motion.removeEventListener('change', updateMotion)
  document.removeEventListener('visibilitychange', updateVisibility)
})

// The progress animation is the clock. Remount just the fill when reselecting the same dot.
const replay = ref(0)
function select(id: string) {
  if (current.value.id === id) replay.value++
  slide.value = id
}
</script>

<template>
  <article
    class="hero"
    aria-label="游戏版本"
    aria-roledescription="轮播图"
    :class="{ frozen: paused || hidden || modal }"
  >
    <Transition name="hero-fade">
      <img class="hero-art" :key="current.id" :src="cover(current.id)" alt="" />
    </Transition>
    <div class="hero-copy" :aria-live="paused ? 'polite' : 'off'">
      <div>
        <img :src="logo(current.id)" alt="" />{{ current.name
        }}<span v-if="headline.badge">{{ headline.badge }}</span>
      </div>
      <h1 :title="headline.title">{{ headline.title }}</h1>
      <p v-if="version">
        <CalendarDays />{{ period(version)
        }}{{ headline.title !== '版本维护' && headline.title !== '闪断更新' ? ' 更新维护' : '' }} ·
        {{ version.start.length === 10 ? '公告日期' : '本地时间' }}
      </p>
      <p v-else>{{ current.studio }} · {{ current.region }}</p>
      <button @click="version ? emit('detail', version.id) : emit('choose', current.id)">
        {{ version ? '查看详情' : '查看日程' }}<ArrowRight />
      </button>
    </div>
    <template v-if="games.length > 1">
      <img hidden :src="cover(adjacent(1).id)" fetchpriority="low" alt="" />
      <div class="dots">
        <button
          v-for="g in games"
          :key="g.id"
          :aria-label="g.name + '版本'"
          :aria-current="g.id === current.id"
          :class="{ on: g.id === current.id }"
          @click="select(g.id)"
        >
          <span v-if="g.id === current.id" :key="replay" class="hero-track">
            <span class="hero-progress" @animationend.self="select(adjacent(1).id)"></span>
          </span>
        </button>
      </div>
      <div class="slides">
        <button :aria-label="paused ? '播放轮播' : '暂停轮播'" @click="paused = !paused">
          <Play v-if="paused" /><Pause v-else />
        </button>
        <button aria-label="上一个版本" @click="select(adjacent(-1).id)"><ChevronLeft /></button>
        <button aria-label="下一个版本" @click="select(adjacent(1).id)"><ChevronRight /></button>
      </div>
    </template>
  </article>
</template>
