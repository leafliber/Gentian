<script setup lang="ts" generic="T extends string | number">
import { computed, nextTick, onBeforeUnmount, ref, useId } from 'vue'
import { Check, ChevronDown } from '@lucide/vue'

const props = defineProps<{
  label: string
  options: readonly { value: T; label: string; image?: string }[]
}>()
const model = defineModel<T>({ required: true })
const id = useId()
const maxHeight = 348
const trigger = ref<HTMLButtonElement>()
const panel = ref<HTMLElement>()
const open = ref(false)
const active = ref(0)
const index = computed(() =>
  Math.max(
    0,
    props.options.findIndex((o) => o.value === model.value),
  ),
)
const selected = computed(() => props.options[index.value])

// Popovers stay inside their owning dialog in the DOM, above any clipping scroll containers.
function position(event?: Event) {
  const menu = panel.value
  if (!menu || !trigger.value || event?.target === menu) return
  const rect = trigger.value.getBoundingClientRect()
  const width = document.documentElement.clientWidth
  const height = window.innerHeight
  if (rect.bottom < 0 || rect.top > height) return close()
  const above = rect.top - 14
  const below = height - rect.bottom - 14
  const room = Math.min(menu.scrollHeight + 2, maxHeight)
  const flip = below < room && above > below
  const size = Math.min(width - 16, Math.max(rect.width, props.options.some((o) => o.image) ? 216 : 164))
  menu.style.width = size + 'px'
  menu.style.maxHeight = Math.max(0, Math.min(flip ? above : below, maxHeight)) + 'px'
  menu.style.left = Math.max(8, Math.min(rect.left, width - size - 8)) + 'px'
  menu.style.top = (flip ? rect.top - 6 - menu.offsetHeight : rect.bottom + 6) + 'px'
}
function outside(event: Event) {
  const target = event.target as Node
  if (!trigger.value?.contains(target) && !panel.value?.contains(target)) close()
}
function close() {
  if (!open.value) return
  panel.value?.hidePopover?.()
  open.value = false
  document.removeEventListener('pointerdown', outside, true)
  document.removeEventListener('focusin', outside, true)
  document.removeEventListener('scroll', position, true)
  window.removeEventListener('resize', position)
}
onBeforeUnmount(close)
function highlight(i: number) {
  active.value = i
  panel.value?.children[i]?.scrollIntoView({ block: 'nearest' })
}
async function expand(start = index.value) {
  if (!props.options.length || open.value) return
  trigger.value?.focus({ preventScroll: true })
  active.value = start
  open.value = true
  await nextTick()
  if (!panel.value) return
  panel.value.showPopover?.()
  position()
  highlight(start)
  document.addEventListener('pointerdown', outside, true)
  document.addEventListener('focusin', outside, true)
  document.addEventListener('scroll', position, true)
  window.addEventListener('resize', position)
}
function choose(i: number) {
  const item = props.options[i]
  if (item) model.value = item.value
  close()
  trigger.value?.focus({ preventScroll: true })
}
function keydown(event: KeyboardEvent) {
  const key = event.key
  if (key === 'Tab') {
    close()
    return
  }
  if (!['ArrowUp', 'ArrowDown', 'Home', 'End', 'Enter', ' ', 'Escape'].includes(key)) return
  if (key === 'Escape' && !open.value) return
  event.preventDefault()
  event.stopPropagation()
  const last = props.options.length - 1
  if (!open.value) return expand(key === 'Home' ? 0 : key === 'End' ? last : index.value)
  switch (key) {
    case 'Escape':
      return close()
    case 'Enter':
    case ' ':
      return choose(active.value)
    case 'Home':
      return highlight(0)
    case 'End':
      return highlight(last)
    case 'ArrowUp':
      return highlight(Math.max(0, active.value - 1))
    case 'ArrowDown':
      return highlight(Math.min(last, active.value + 1))
  }
}
</script>

<template>
  <div class="select-menu">
    <button
      type="button"
      ref="trigger"
      class="select-trigger"
      role="combobox"
      :aria-label="label"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-controls="open ? id : undefined"
      :aria-activedescendant="open ? id + '-' + active : undefined"
      :disabled="!options.length"
      @click="open ? close() : expand()"
      @keydown="keydown"
    >
      <img v-if="selected?.image" :src="selected.image" alt="" /><slot v-else />
      <span>{{ selected?.label }}</span><ChevronDown class="arrow" />
    </button>
    <div
      v-if="open"
      ref="panel"
      :id="id"
      class="select-popup"
      role="listbox"
      :aria-label="label"
      popover="manual"
      @mousedown.prevent
    >
      <div
        v-for="(item, i) in options"
        :key="item.value"
        :id="id + '-' + i"
        role="option"
        :aria-selected="item.value === model"
        :class="{ highlighted: active === i }"
        @pointermove="active = i"
        @click="choose(i)"
      >
        <img v-if="item.image" :src="item.image" alt="" /><span>{{ item.label }}</span>
        <Check v-if="item.value === model" aria-hidden="true" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.select-menu {
  display: inline-flex;
  min-width: 0;
  max-width: 100%;
  vertical-align: middle;
}
.select-menu .select-trigger {
  width: 100%;
  min-width: 0;
  height: var(--select-height, 37px);
  padding: 0 var(--select-pad, 11px);
  gap: var(--select-gap, 7px);
  font-size: var(--select-size, 13px);
  font-weight: 530;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--select-bg, var(--paper));
  color: var(--text);
}
.select-menu .select-trigger:hover,
.select-menu .select-trigger[aria-expanded='true'] {
  border-color: color-mix(in srgb, var(--accent) 64%, var(--line));
  color: var(--accent);
}
.select-trigger[aria-expanded='true'] {
  box-shadow: 0 0 0 3px var(--tint);
}
.select-trigger span,
.select-popup span {
  min-width: 0;
  flex: 1;
  text-align: left;
  white-space: nowrap;
  text-overflow: ellipsis;
  overflow: hidden;
}
.select-menu img {
  width: 22px;
  height: 22px;
  border-radius: 6px;
  flex: none;
  object-fit: cover;
}
.select-trigger :deep(svg),
.select-popup svg {
  width: 16px;
  height: 16px;
}
.select-trigger .arrow {
  color: var(--muted);
  width: 15px;
  transition: transform 0.16s;
}
.select-trigger[aria-expanded='true'] .arrow {
  transform: rotate(180deg);
  color: var(--accent);
}
.select-popup {
  position: fixed;
  z-index: 100;
  inset: auto;
  margin: 0;
  padding: 5px;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-width: thin;
  border: 1px solid var(--line);
  border-radius: 13px;
  background: var(--paper);
  color: var(--ink);
  box-shadow:
    0 9px 30px #0b12351a,
    0 3px 8px #0b12350a;
  font-size: 13px;
  font-weight: 480;
}
.select-popup [role='option'] {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 7px 10px;
  min-height: 37px;
  border-radius: 8px;
  cursor: pointer;
  user-select: none;
}
.select-popup .highlighted {
  background: var(--soft);
}
.select-popup [aria-selected='true'] {
  background: var(--tint);
  color: var(--accent);
  font-weight: 620;
}
.select-popup [aria-selected='true'].highlighted {
  background: color-mix(in srgb, var(--accent) 15%, var(--paper));
}
.select-popup svg {
  stroke-width: 2.35;
}
@media (pointer: coarse) {
  .select-popup [role='option'] {
    min-height: 43px;
    font-size: 14px;
  }
}
</style>
