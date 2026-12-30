<script setup lang="ts">
import { computed } from 'vue'
import { Check, ChevronRight, Circle, Copy, CopyPlus } from '@lucide/vue'
import type { CodeDrop } from './api'
import { codeExpiry, sourceCaption } from './codes'
import { busy, logo, shortName } from './store'
import { useRedemption } from './redemption'

const props = defineProps<{ items: CodeDrop[]; now: number }>()
const emit = defineEmits<{ open: [id: string] }>()
const { copy, mark, copied } = useRedemption()
const groups = computed(() => {
  const byGame = new Map<string, CodeDrop[]>()
  for (const d of props.items) {
    if (!byGame.has(d.game)) byGame.set(d.game, [])
    byGame.get(d.game)!.push(d)
  }
  return byGame
})
function copyGroup(game: string, rows: CodeDrop[]) {
  copy(game, rows.map((d) => d.codes[0].value).join('\n'), rows.length)
}
</script>
<template>
  <section v-for="[game, rows] in groups" :key="game" class="rewards panel">
    <div class="bar">
      <h2>
        <img :src="logo(game)" alt="" />{{ shortName(game) }}<small>{{ rows.length }} 个待兑换</small>
      </h2>
      <button v-if="rows.length > 1" class="link" @click="copyGroup(game, rows)">
        <Check v-if="copied === game" /><CopyPlus v-else />{{ copied === game ? '已复制' : '复制全部' }}
      </button>
    </div>
    <div class="reward" v-for="d in rows" :key="d.id">
      <div>
        <code>{{ d.codes[0].value }}</code>
        <p v-if="d.codes[0].reward">{{ d.codes[0].reward }}</p>
        <div class="info">
          <button
            @click="emit('open', d.id)"
            :aria-label="d.codes[0].value + ' · ' + sourceCaption(d) + ' · 查看详情'"
          >
            {{ sourceCaption(d) }}<ChevronRight />
          </button>
          <span v-if="d.category === 'welfare'">{{ codeExpiry(d, now) }}</span>
        </div>
      </div>
      <div class="reward-tools">
        <button
          class="primary"
          :aria-label="'复制 ' + d.codes[0].value"
          @click="copy(d.codes[0].id, d.codes[0].value)"
        >
          <Check v-if="copied === d.codes[0].id" /><Copy v-else />{{
            copied === d.codes[0].id ? '已复制' : '复制'
          }}
        </button>
        <button
          :disabled="busy"
          :aria-label="'标记已兑换 ' + d.codes[0].value"
          @click="mark(d.codes[0].id)"
        >
          <Circle />标记已兑
        </button>
      </div>
    </div>
    <small v-if="rows[0].category === 'permanent'">长期收录，实际可用性以游戏内兑换结果为准。</small>
  </section>
</template>
<style scoped>
.rewards {
  padding: 18px 22px 10px;
}
.bar {
  margin-bottom: 14px;
}
h2 {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 0;
}
h2 img {
  width: 36px;
  height: 36px;
  object-fit: cover;
  border-radius: 10px;
}
h2 small {
  margin: 0;
  font-weight: 400;
}
.reward,
.reward-tools,
.info {
  display: flex;
  align-items: center;
  gap: 10px;
}
.reward {
  padding: 16px 0;
  justify-content: space-between;
  border-top: 1px solid var(--line);
}
code {
  font-size: 17px;
  line-height: 1.5;
  letter-spacing: 0.035em;
  font-weight: 670;
  overflow-wrap: anywhere;
  user-select: all;
}
.reward p {
  margin: 4px 0 0;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.info {
  flex-wrap: wrap;
  row-gap: 5px;
  color: var(--muted);
  font-size: 12px;
  margin-top: 7px;
}
.info button {
  font-size: 12px;
  gap: 0;
  background: var(--soft);
  color: var(--muted);
  padding: 3px 5px 3px 8px;
  border-radius: 6px;
}
.info button:hover {
  color: var(--accent);
}
.info svg {
  width: 14px;
  height: 14px;
}
.reward-tools {
  flex-shrink: 0;
  margin: 0;
}
.reward-tools button,
.link {
  font-size: 13px;
  gap: 5px;
  white-space: nowrap;
}
.reward-tools button {
  padding: 9px 12px;
}
.reward-tools button:last-child {
  padding-inline: 4px;
  color: var(--muted);
}
.reward-tools button:last-child:hover {
  color: var(--good);
}
.reward-tools svg,
.link svg {
  width: 16px;
  height: 16px;
}
.rewards > small {
  margin: 0 0 8px;
}
@media (max-width: 980px) and (min-width: 756px), (max-width: 570px) {
  .rewards {
    padding: 15px 15px 6px;
  }
  .reward {
    align-items: flex-start;
    flex-direction: column;
    gap: 12px;
  }
  .reward-tools {
    width: 100%;
    gap: 18px;
    justify-content: flex-end;
  }
  .reward-tools button {
    padding: 8px 15px;
  }
  h2 small {
    display: none;
  }
}
</style>
