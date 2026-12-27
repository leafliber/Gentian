<script setup lang="ts">
import SelectMenu from '../SelectMenu.vue'
import { ref, computed, watch } from 'vue'
import { Search, RotateCcw } from '@lucide/vue'
import { gameChoices, choicesFor } from '../store'
import { useResource, states, navigate, route, type Summary, type Page } from './manage'
import DocList from './DocList.vue'
import Pager from './Pager.vue'
const stateChoices = choicesFor(states, '全部状态')
const query = computed(() => new URLSearchParams(route.value.split('?')[1]))
const search = ref('')
watch(
  query,
  (q) => {
    search.value = q.get('q') || ''
  },
  { immediate: true },
)
const { data, failure } = useResource<Page<Summary>>(() => 'docs?' + query.value)
function filter(key: string, value: string | number) {
  const q = new URLSearchParams(query.value)
  if (key !== 'page') q.delete('page')
  if (value) q.set(key, String(value))
  else q.delete(key)
  navigate('/admin/announcements' + (q.size ? '?' + q : ''), true)
  if (key === 'page') window.scrollTo({ top: 0 })
}
function clear() {
  search.value = ''
  navigate('/admin/announcements', true)
}
</script>
<template>
  <section class="panel">
    <div class="admin-tools">
      <form class="admin-query" role="search" @submit.prevent="filter('q', search.trim())">
        <input
          type="search"
          v-model="search"
          placeholder="搜索标题、正文或公告 ID"
          maxlength="128"
          aria-label="搜索公告"
          @search="filter('q', search.trim())"
        />
        <button aria-label="搜索公告" title="搜索公告"><Search /></button>
      </form>
      <SelectMenu
        label="按游戏筛选"
        :model-value="query.get('game') || ''"
        :options="gameChoices"
        @update:model-value="filter('game', $event)"
      />
      <SelectMenu
        label="按解析状态筛选"
        :model-value="query.get('state') || ''"
        :options="stateChoices"
        @update:model-value="filter('state', $event)"
      />
      <label class="inline"
        ><input
          type="checkbox"
          :checked="query.get('recent') === '1'"
          @change="filter('recent', ($event.target as HTMLInputElement).checked ? '1' : '')"
        />近 7 天采集</label
      >
      <label class="inline"
        ><input
          type="checkbox"
          :checked="query.get('edited') === '1'"
          @change="filter('edited', ($event.target as HTMLInputElement).checked ? '1' : '')"
        />有修订</label
      >
      <button class="quiet" @click="clear"><RotateCcw />重置</button>
    </div>
    <p v-if="failure" class="error board" role="alert">{{ failure }}</p>
    <template v-if="data">
      <DocList :items="data.items" />
      <Pager :data="data" @page="filter('page', $event)" />
    </template>
    <div v-else-if="!failure" class="admin-empty">正在加载公告…</div>
  </section>
</template>
