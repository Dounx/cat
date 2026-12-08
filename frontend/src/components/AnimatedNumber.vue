<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'

const props = withDefaults(
  defineProps<{
    value: number
    format?: (n: number) => string
    duration?: number
  }>(),
  { duration: 380 },
)

const shown = ref(props.value)
let raf = 0

function reducedMotion() {
  if (typeof window === 'undefined') return true
  if (document.documentElement.dataset.motion === 'reduced') return true
  return window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false
}

watch(
  () => props.value,
  (to) => {
    cancelAnimationFrame(raf)
    if (reducedMotion() || !Number.isFinite(to)) {
      shown.value = to
      return
    }
    const from = shown.value
    if (from === to) return
    const start = performance.now()
    const step = (now: number) => {
      const p = Math.min(1, (now - start) / props.duration)
      const eased = 1 - Math.pow(1 - p, 3)
      shown.value = from + (to - from) * eased
      if (p < 1) raf = requestAnimationFrame(step)
      else shown.value = to
    }
    raf = requestAnimationFrame(step)
  },
)

onBeforeUnmount(() => cancelAnimationFrame(raf))

const display = computed(() => {
  const n = Math.round(shown.value)
  return props.format ? props.format(n) : n.toLocaleString('en-US')
})
</script>

<template>
  <span class="tabular-nums">{{ display }}</span>
</template>
