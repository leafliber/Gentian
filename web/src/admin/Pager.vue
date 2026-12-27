<script setup lang="ts">
import { computed } from 'vue'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { type Pagination } from './manage'
const props = defineProps<{ data: Pagination }>()
const emit = defineEmits<{ page: [n: number] }>()
const pages = computed(() => Math.max(1, Math.ceil(props.data.total / props.data.size)))
</script>
<template>
  <div class="admin-pager">
    <span>共 {{ data.total }} 条</span>
    <template v-if="pages > 1 || data.page > 1">
      <button
        :disabled="data.page <= 1"
        class="outline"
        @click="emit('page', data.page - 1)"
        aria-label="上一页"
      >
        <ChevronLeft />
      </button>
      <span>{{ data.page }} / {{ pages }}</span>
      <button
        :disabled="data.page >= pages"
        class="outline"
        @click="emit('page', data.page + 1)"
        aria-label="下一页"
      >
        <ChevronRight />
      </button>
    </template>
  </div>
</template>
