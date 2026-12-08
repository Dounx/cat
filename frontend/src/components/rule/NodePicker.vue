<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { CornerDownLeft, Search, X } from 'lucide-vue-next'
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
  <div class="scrim fixed inset-0 z-50 flex items-start justify-center p-4 pt-[11vh]" @click.self="emit('close')">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
      class="pop flex max-h-[72vh] w-full max-w-lg flex-col overflow-hidden outline-none"
    >
      <header class="flex items-center gap-2.5 border-b border-line px-4 py-3">
        <Search :size="15" class="shrink-0 text-mute" />
        <span :id="titleId" class="sr-only">{{ title }}</span>
        <input
          v-model="search"
          v-focus
          class="min-w-0 flex-1 bg-transparent py-0.5 text-sm !outline-none placeholder:text-faint"
          :placeholder="title + '，可以输入名字查找'"
          @keydown="onSearchKey"
        />
        <button class="btn btn-ghost btn-icon !h-7 !w-7" aria-label="关闭" @click="emit('close')">
          <X :size="15" />
        </button>
      </header>
      <div ref="listEl" class="flex-1 overflow-y-auto p-2">
        <template v-for="g in choices" :key="g.title">
          <div class="section-title px-3 pt-2.5 pb-1">{{ g.title }}</div>
          <button
            v-for="c in g.items"
            :key="c.key"
            class="choice"
            :class="{ active: indexOfChoice(c.key) === activeIdx }"
            :data-active="indexOfChoice(c.key) === activeIdx"
            @mouseenter="activeIdx = indexOfChoice(c.key)"
            @click="choose(c)"
          >
            <span class="icon-tile icon-tile-accent h-8 w-8"><component :is="c.icon" :size="15" /></span>
            <span class="min-w-0 flex-1">
              <span class="flex items-center gap-2 text-[13.5px] font-medium text-ink">
                {{ c.name }}<span v-if="c.tag" class="chip !font-sans">{{ c.tag }}</span>
              </span>
              <span class="block truncate text-xs text-mute">{{ c.about }}</span>
            </span>
            <span v-if="c.plugin" class="pill pill-accent shrink-0 !py-0 !text-[11px]">接入</span>
            <CornerDownLeft
              v-else-if="indexOfChoice(c.key) === activeIdx"
              :size="13"
              class="shrink-0 text-mute"
              aria-hidden="true"
            />
          </button>
        </template>
        <p v-if="!choices.length" class="px-3 py-8 text-center text-sm text-mute">没有找到「{{ search }}」</p>
      </div>
      <footer
        class="flex items-center justify-between border-t border-line bg-sunken/45 px-4 py-2 text-[11px] text-mute"
      >
        <div class="flex items-center gap-3">
          <span class="inline-flex items-center gap-1"><kbd class="kbd">↑</kbd><kbd class="kbd">↓</kbd> 选择</span>
          <span class="inline-flex items-center gap-1"><kbd class="kbd">↵</kbd> 确认</span>
        </div>
        <kbd class="kbd">Esc</kbd>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.choice {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 11px;
  padding: 7.5px 10px;
  border-radius: 11px;
  text-align: left;
  cursor: pointer;
  outline: none;
  transition: background-color 0.12s var(--ease-smooth);
}
.choice:hover,
.choice.active,
.choice:focus-visible {
  background: var(--hover);
}
</style>
