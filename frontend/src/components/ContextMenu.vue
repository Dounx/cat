<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import { useOverlay } from '../composables/useOverlay'

export interface MenuItem {
  label: string
  icon?: Component
  hint?: string
  danger?: boolean
  disabled?: boolean
  divided?: boolean
  run: () => void
}

const props = defineProps<{ x: number; y: number; items: MenuItem[] }>()
const emit = defineEmits<{ close: [] }>()

const root = ref<HTMLElement>()
const pos = ref({ left: props.x, top: props.y })
useOverlay(root, () => emit('close'), { trapFocus: false, autoFocus: false })

function outside(e: Event) {
  if (!root.value?.contains(e.target as Node)) emit('close')
}
const close = () => emit('close')

function place() {
  void nextTick(() => {
    const el = root.value
    if (!el) return
    pos.value = {
      left: Math.max(6, Math.min(props.x, window.innerWidth - el.offsetWidth - 6)),
      top: Math.max(6, Math.min(props.y, window.innerHeight - el.offsetHeight - 6)),
    }
    el.querySelector<HTMLElement>('button:not(:disabled)')?.focus({ preventScroll: true })
  })
}

watch(() => [props.x, props.y, props.items], place)

onMounted(() => {
  place()
  window.addEventListener('mousedown', outside, true)
  window.addEventListener('wheel', close, true)
  window.addEventListener('blur', close)
  window.addEventListener('resize', close)
})
onBeforeUnmount(() => {
  window.removeEventListener('mousedown', outside, true)
  window.removeEventListener('wheel', close, true)
  window.removeEventListener('blur', close)
  window.removeEventListener('resize', close)
})

function choose(item: MenuItem) {
  emit('close')
  item.run()
}
function step(e: KeyboardEvent, d: number) {
  const list = [...(root.value?.querySelectorAll<HTMLElement>('button:not(:disabled)') || [])]
  const i = list.indexOf(e.target as HTMLElement)
  list[(i + d + list.length) % list.length]?.focus()
}
</script>

<template>
  <div
    ref="root"
    role="menu"
    class="pop glass fixed z-50 min-w-48 !rounded-xl p-1.5"
    :style="{ left: pos.left + 'px', top: pos.top + 'px' }"
    @contextmenu.prevent
    @keydown.down.prevent="step($event, 1)"
    @keydown.up.prevent="step($event, -1)"
    @keydown.tab="close"
  >
    <template v-for="item in items" :key="item.label">
      <div v-if="item.divided" class="mx-1.5 my-1.5 border-t border-line" />
      <button
        type="button"
        role="menuitem"
        class="item"
        :class="{ danger: item.danger }"
        :disabled="item.disabled"
        @click="choose(item)"
      >
        <component :is="item.icon" v-if="item.icon" :size="14" class="shrink-0 opacity-80" />
        <span>{{ item.label }}</span>
        <span v-if="item.hint" class="ml-auto pl-6 font-mono text-[11px] text-faint">{{ item.hint }}</span>
      </button>
    </template>
  </div>
</template>

<style scoped>
.item {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 9px;
  padding: 6px 10px;
  border-radius: 8px;
  font-size: 13px;
  text-align: left;
  white-space: nowrap;
  color: var(--color-ink);
  cursor: pointer;
  outline: none;
  transition:
    background-color 0.12s var(--ease-smooth),
    color 0.12s var(--ease-smooth);
}
.item:hover,
.item:focus-visible {
  background: var(--hover);
}
.item:disabled {
  opacity: 0.38;
  cursor: default;
  pointer-events: none;
}
.item.danger {
  color: var(--color-bad);
}
.item.danger:hover,
.item.danger:focus-visible {
  background: var(--color-bad-soft);
}
</style>
