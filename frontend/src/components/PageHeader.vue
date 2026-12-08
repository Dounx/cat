<script setup lang="ts">
defineProps<{ title: string; hint?: string }>()
</script>

<template>
  <header class="gutter flex shrink-0 flex-wrap items-center justify-between gap-x-4 gap-y-3 pt-6 pb-4">
    <div class="min-w-0">
      <h1 class="text-[22px] leading-tight font-semibold tracking-[-0.025em] text-ink">{{ title }}</h1>
      <p v-if="hint" class="mt-0.5 truncate text-[13px] text-mute">{{ hint }}</p>
    </div>
    <div v-if="$slots.default" class="flex flex-wrap items-center gap-2"><slot /></div>
  </header>
</template>
