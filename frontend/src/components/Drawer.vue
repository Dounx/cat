<script setup lang="ts">
import { ref, useId } from 'vue'
import { X } from 'lucide-vue-next'
import { useOverlay } from '../composables/useOverlay'

const props = defineProps<{
  title: string
  ariaLabel?: string
  wide?: boolean
  full?: boolean
  interceptEscape?: () => boolean
}>()
const emit = defineEmits<{ close: [] }>()

const panelEl = ref<HTMLElement | null>(null)
const titleId = useId()

useOverlay(panelEl, () => {
  if (props.interceptEscape?.()) return
  emit('close')
})
</script>

<template>
  <div
    class="scrim fixed inset-0 z-40 flex justify-end"
    :class="full ? 'p-0' : 'p-2 sm:p-3'"
    @click.self="emit('close')"
  >
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="title ? titleId : undefined"
      :aria-label="!title ? ariaLabel : undefined"
      tabindex="-1"
      class="pop flex h-full w-full flex-col overflow-hidden outline-none"
      :class="full ? 'max-w-none !rounded-none !border-0' : wide ? 'max-w-3xl' : 'max-w-xl'"
    >
      <slot name="header" :title-id="titleId">
        <header class="flex items-center justify-between gap-3 border-b border-line bg-surface px-5 py-3.5">
          <h2 :id="titleId" class="truncate text-[15.5px] font-semibold tracking-[-0.015em]">{{ title }}</h2>
          <div class="flex items-center gap-2">
            <slot name="actions" />
            <button class="btn btn-ghost btn-icon" aria-label="关闭" @click="emit('close')"><X :size="16" /></button>
          </div>
        </header>
      </slot>
      <slot name="top" />
      <div :class="full ? 'relative flex min-h-0 flex-1' : 'flex-1 overflow-y-auto p-5'"><slot /></div>
      <footer
        v-if="$slots.footer"
        class="flex items-center justify-end gap-2 border-t border-line bg-sunken/35 px-5 py-3"
      >
        <slot name="footer" />
      </footer>
    </section>
  </div>
</template>
