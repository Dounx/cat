<script setup lang="ts">
import { ref, useId } from 'vue'
import { X } from 'lucide-vue-next'
import { useOverlay } from '../composables/useOverlay'

const props = defineProps<{ title: string; wide?: boolean; full?: boolean; interceptEscape?: () => boolean }>()
const emit = defineEmits<{ close: [] }>()

const panelEl = ref<HTMLElement | null>(null)
const titleId = useId()

useOverlay(panelEl, () => {
  if (props.interceptEscape?.()) return
  emit('close')
})
</script>

<template>
  <div class="scrim fixed inset-0 z-40 flex justify-end p-2" @click.self="emit('close')">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="title ? titleId : undefined"
      tabindex="-1"
      class="pop flex h-full w-full flex-col overflow-hidden outline-none"
      :class="full ? 'max-w-none' : wide ? 'max-w-3xl' : 'max-w-xl'"
    >
      <slot name="header">
        <header class="flex items-center justify-between gap-3 border-b border-line px-5 py-3">
          <h2 :id="titleId" class="truncate text-[15px] font-semibold">{{ title }}</h2>
          <div class="flex items-center gap-2">
            <slot name="actions" />
            <button class="btn btn-ghost px-1.5" aria-label="关闭" @click="emit('close')"><X :size="16" /></button>
          </div>
        </header>
      </slot>
      <slot name="top" />
      <div :class="full ? 'relative flex min-h-0 flex-1' : 'flex-1 overflow-y-auto p-5'"><slot /></div>
      <footer v-if="$slots.footer" class="flex justify-end gap-2 border-t border-line px-5 py-3">
        <slot name="footer" />
      </footer>
    </section>
  </div>
</template>
