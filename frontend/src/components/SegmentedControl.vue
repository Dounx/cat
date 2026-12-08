<script setup lang="ts" generic="T extends string">
import { nextTick, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'

export interface SegmentOption<V extends string = string> {
  value: V
  label: string
  icon?: Component
  badge?: string | number
  disabled?: boolean
}

const props = withDefaults(
  defineProps<{
    modelValue: T
    options: SegmentOption<T>[]
    full?: boolean
    compact?: boolean
    ariaLabel?: string
  }>(),
  { full: false, compact: false },
)

const emit = defineEmits<{ 'update:modelValue': [value: T] }>()

const root = ref<HTMLElement | null>(null)
const thumb = ref({ x: 0, w: 0, moving: false })
let ro: ResizeObserver | null = null

function measure(animate = true) {
  const el = root.value
  if (!el) return
  const active = el.querySelector<HTMLElement>('button[data-on="true"]')
  if (!active) {
    thumb.value = { x: thumb.value.x, w: 0, moving: false }
    return
  }
  const hasPrev = thumb.value.w > 0
  thumb.value = {
    x: active.offsetLeft,
    w: active.offsetWidth,
    moving: animate && hasPrev,
  }
}

watch(
  () => [props.modelValue, props.options.map((o) => `${o.value}:${o.label}:${o.badge ?? ''}`).join('|')],
  () => void nextTick(() => measure(true)),
)

onMounted(() => {
  void nextTick(() => measure(false))
  if (typeof ResizeObserver !== 'undefined' && root.value) {
    ro = new ResizeObserver(() => measure(false))
    ro.observe(root.value)
  }
  document.fonts?.ready.then(() => measure(false))
})

onBeforeUnmount(() => {
  ro?.disconnect()
})
</script>

<template>
  <div ref="root" class="seg" :class="{ 'w-full': full, '!p-0.5': compact }" role="group" :aria-label="ariaLabel">
    <span
      v-if="thumb.w > 0"
      class="thumb"
      :class="{ moving: thumb.moving, '!top-0.5 !bottom-0.5 !rounded-md': compact }"
      :style="{ width: thumb.w + 'px', transform: `translateX(${thumb.x}px)` }"
    />
    <button
      v-for="opt in options"
      :key="opt.value"
      type="button"
      :data-on="modelValue === opt.value"
      :class="{
        on: modelValue === opt.value,
        'flex-1': full,
        '!rounded-md !px-2.5 !py-0.5 !text-xs': compact,
      }"
      :aria-pressed="modelValue === opt.value"
      :disabled="opt.disabled"
      @click="!opt.disabled && emit('update:modelValue', opt.value)"
    >
      <component :is="opt.icon" v-if="opt.icon" :size="compact ? 12 : 13" class="shrink-0" />
      <span>{{ opt.label }}</span>
      <span
        v-if="opt.badge !== undefined && opt.badge !== '' && opt.badge !== 0"
        class="inline-flex h-4 min-w-4 items-center justify-center rounded-full px-1 text-[10px] leading-none font-semibold tabular-nums"
        :class="modelValue === opt.value ? 'bg-accent-soft text-accent' : 'bg-surface/75 text-mute'"
      >
        {{ opt.badge }}
      </span>
    </button>
  </div>
</template>
