<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { Search, X } from 'lucide-vue-next'
import type { Choice, ChoiceGroup } from '../../editor/picking'
import { useOverlay } from '../../composables/useOverlay'

const props = defineProps<{ title: string; groups: ChoiceGroup[] }>()
const emit = defineEmits<{ pick: [choice: Choice]; close: [] }>()

const panelEl = ref<HTMLElement | null>(null)
const listEl = ref<HTMLElement | null>(null)
const titleId = useId()
useOverlay(panelEl, () => emit('close'))

const search = ref('')
const activeIdx = ref(0)
const choices = computed(() => {
  const q = search.value.trim().toLowerCase()
  const hit = (c: Choice) => !q || (c.name + c.about + (c.tag || '')).toLowerCase().includes(q)
  return props.groups.map((g) => ({ title: g.title, items: g.items.filter(hit) })).filter((g) => g.items.length)
})
const flatChoices = computed(() => choices.value.flatMap((g) => g.items))
const choose = (c: Choice) => emit('pick', c)

watch(search, () => {
  activeIdx.value = 0
})
watch(flatChoices, (list) => {
  if (activeIdx.value >= list.length) activeIdx.value = 0
})

function onSearchKey(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  const n = flatChoices.value.length
  if (!n) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    activeIdx.value = (activeIdx.value + (e.key === 'ArrowDown' ? 1 : n - 1)) % n
    void nextTick(() => {
      listEl.value?.querySelector<HTMLElement>('[data-active="true"]')?.scrollIntoView({ block: 'nearest' })
    })
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const picked = flatChoices.value[activeIdx.value]
    if (picked) choose(picked)
  }
}

function indexOfChoice(key: string): number {
  return flatChoices.value.findIndex((c) => c.key === key)
}

const vFocus = { mounted: (el: HTMLElement) => el.focus() }
</script>

<template>
  <div class="scrim fixed inset-0 z-50 flex items-start justify-center p-4 pt-[12vh]" @click.self="emit('close')">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
      class="pop flex max-h-[70vh] w-full max-w-lg flex-col overflow-hidden outline-none"
    >
      <header class="flex items-center gap-2 border-b border-line px-4 py-2.5">
        <Search :size="15" class="shrink-0 text-mute" />
        <span :id="titleId" class="sr-only">{{ title }}</span>
        <input
          v-model="search"
          v-focus
          class="min-w-0 flex-1 bg-transparent py-1 text-sm !outline-none placeholder:text-mute/70"
          :placeholder="title + '，可以输入名字查找'"
          @keydown="onSearchKey"
        />
        <button class="btn btn-ghost px-1.5" aria-label="关闭" @click="emit('close')"><X :size="16" /></button>
      </header>
      <div ref="listEl" class="flex-1 overflow-y-auto p-2">
        <template v-for="g in choices" :key="g.title">
          <div class="px-3 pt-2 pb-1 text-[11px] font-medium text-mute">{{ g.title }}</div>
          <button
            v-for="c in g.items"
            :key="c.key"
            class="choice"
            :class="{ active: indexOfChoice(c.key) === activeIdx }"
            :data-active="indexOfChoice(c.key) === activeIdx"
            @mouseenter="activeIdx = indexOfChoice(c.key)"
            @click="choose(c)"
          >
            <span class="glyph"><component :is="c.icon" :size="15" /></span>
            <span class="min-w-0 flex-1">
              <span class="flex items-center gap-2 text-sm font-medium">
                {{ c.name }}<span v-if="c.tag" class="chip !font-sans">{{ c.tag }}</span>
              </span>
              <span class="block truncate text-xs text-mute">{{ c.about }}</span>
            </span>
            <span v-if="c.plugin" class="shrink-0 text-xs text-accent">接入</span>
          </button>
        </template>
        <p v-if="!choices.length" class="px-3 py-6 text-center text-sm text-mute">没有找到「{{ search }}」</p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.choice {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 12px;
  padding: 7px 12px;
  border-radius: 9px;
  text-align: left;
  cursor: pointer;
  outline: none;
}
.choice:hover,
.choice.active,
.choice:focus-visible {
  background: var(--hover);
}
.choice .glyph {
  display: flex;
  width: 28px;
  height: 28px;
  flex: none;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  background: var(--color-accent-soft);
  color: var(--color-accent);
}
</style>
