<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, type Component } from 'vue'
import { Braces } from 'lucide-vue-next'
import { useOverlay } from '../composables/useOverlay'

export interface VarGroup {
  title: string
  items: { expr: string; label?: string; sample?: string }[]
}

withDefaults(defineProps<{ groups: VarGroup[]; text?: string; icon?: Component; empty?: string }>(), {
  text: '插入变量',
  empty: '还没有可引用的值。',
})
const emit = defineEmits<{ pick: [expr: string] }>()

const open = ref(false)
const root = ref<HTMLElement>()
const popEl = ref<HTMLElement | null>(null)
useOverlay(popEl, () => (open.value = false), { active: open, trapFocus: false, autoFocus: false, restoreFocus: false })

function outside(e: MouseEvent) {
  if (open.value && !root.value?.contains(e.target as Node)) open.value = false
}
onMounted(() => {
  window.addEventListener('mousedown', outside)
})
onBeforeUnmount(() => {
  window.removeEventListener('mousedown', outside)
})

function pick(expr: string) {
  open.value = false
  emit('pick', expr)
}
function onFocusOut(e: FocusEvent) {
  if (open.value && !root.value?.contains(e.relatedTarget as Node | null)) {
    open.value = false
  }
}
</script>

<template>
  <span ref="root" class="relative inline-block" @focusout="onFocusOut" @keydown.tab="open = false">
    <button
      type="button"
      class="flex cursor-pointer items-center gap-1 rounded-lg px-2 py-0.5 text-[11px] font-medium text-mute transition-colors hover:bg-[var(--hover)] hover:text-accent"
      :class="{ '!bg-accent-soft !text-accent': open }"
      :aria-expanded="open"
      aria-haspopup="listbox"
      @mousedown.prevent
      @click="open = !open"
    >
      <component :is="icon || Braces" :size="11.5" />{{ text }}
    </button>
    <Transition name="popover">
      <div
        v-if="open"
        ref="popEl"
        role="listbox"
        class="pop glass absolute right-0 z-20 mt-1.5 max-h-72 w-76 max-w-[calc(100vw-2rem)] overflow-y-auto !rounded-xl p-1.5"
        @mousedown.prevent
      >
        <template v-for="g in groups" :key="g.title">
          <template v-if="g.items.length">
            <div class="section-title px-2.5 pt-2 pb-1 text-[10.5px]">{{ g.title }}</div>
            <button
              v-for="v in g.items"
              :key="v.expr"
              type="button"
              class="flex w-full cursor-pointer items-baseline gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-[var(--hover)]"
              :title="v.expr"
              @click="pick(v.expr)"
            >
              <span class="shrink-0 text-xs font-medium text-ink" :class="{ 'font-mono': !v.label }">{{
                v.label || v.expr
              }}</span>
              <span class="truncate text-[11px] text-mute">{{ v.sample }}</span>
            </button>
          </template>
        </template>
        <p v-if="!groups.some((g) => g.items.length)" class="px-2.5 py-2 text-xs text-mute">{{ empty }}</p>
      </div>
    </Transition>
  </span>
</template>
