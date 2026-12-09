<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Check, ChevronDown, Search, X } from 'lucide-vue-next'
import { useOverlay } from '../composables/useOverlay'

export interface SelectOption {
  value: string
  label: string
  note?: string
  title?: string
  disabled?: boolean
}

defineOptions({ inheritAttrs: false })

const props = withDefaults(
  defineProps<{
    modelValue: string
    options: SelectOption[]
    placeholder?: string
    ariaLabel?: string
    disabled?: boolean
    size?: 'md' | 'sm' | 'xs'
    searchable?: boolean
    searchPlaceholder?: string
  }>(),
  { size: 'md', searchable: false, searchPlaceholder: '搜索…' },
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
  change: [value: string]
}>()

const open = ref(false)
const activeIdx = ref(0)
const query = ref('')
const triggerEl = ref<HTMLButtonElement | null>(null)
const menuEl = ref<HTMLElement | null>(null)
const searchEl = ref<HTMLInputElement | null>(null)
const menuStyle = ref<Record<string, string>>({})

const showSearch = computed(() => props.searchable && props.options.length > 6)
const filteredOptions = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return props.options
  return props.options.filter((o) => [o.label, o.value, o.note, o.title].some((t) => t && t.toLowerCase().includes(q)))
})

useOverlay(menuEl, close, {
  active: open,
  trapFocus: false,
  autoFocus: false,
  restoreFocus: false,
})

const selectedOption = computed(() => props.options.find((o) => o.value === props.modelValue))
const displayLabel = computed(() => selectedOption.value?.label ?? props.placeholder ?? props.modelValue ?? '')

function close() {
  if (!open.value) return
  open.value = false
  triggerEl.value?.focus({ preventScroll: true })
}

function position() {
  const trigger = triggerEl.value
  if (!trigger) return
  const r = trigger.getBoundingClientRect()
  const vw = window.innerWidth
  const vh = window.innerHeight
  if (open.value && (r.bottom < 0 || r.top > vh || r.right < 0 || r.left > vw)) {
    open.value = false
    return
  }
  const menuH = Math.min(menuEl.value?.offsetHeight || 260, 264)
  const measuredW = menuEl.value?.offsetWidth || 0
  const maxAllowedW = Math.max(120, vw - 16)
  const desiredW = Math.min(Math.max(r.width, measuredW || 160), maxAllowedW)
  const spaceBelow = vh - r.bottom - 8
  const spaceAbove = r.top - 8
  const above = spaceBelow < Math.min(menuH, 160) && spaceAbove > spaceBelow
  const left = Math.max(8, Math.min(r.left, vw - desiredW - 8))
  const style: Record<string, string> = {
    left: `${left}px`,
    minWidth: `${Math.min(r.width, maxAllowedW)}px`,
    maxWidth: `${vw - left - 8}px`,
  }
  if (above) {
    style.bottom = `${vh - r.top + 6}px`
    style.maxHeight = `${Math.min(264, Math.max(120, spaceAbove))}px`
  } else {
    style.top = `${r.bottom + 6}px`
    style.maxHeight = `${Math.min(264, Math.max(120, spaceBelow))}px`
  }
  menuStyle.value = style
}

function toggle() {
  if (props.disabled) return
  if (open.value) {
    open.value = false
    return
  }
  query.value = ''
  const idx = filteredOptions.value.findIndex((o) => o.value === props.modelValue && !o.disabled)
  activeIdx.value =
    idx >= 0
      ? idx
      : Math.max(
          0,
          filteredOptions.value.findIndex((o) => !o.disabled),
        )
  position()
  open.value = true
  void nextTick(() => {
    position()
    if (showSearch.value) {
      searchEl.value?.focus({ preventScroll: true })
    }
    menuEl.value?.querySelector<HTMLElement>('[data-active="true"]')?.scrollIntoView({ block: 'nearest' })
  })
}

function choose(opt: SelectOption) {
  if (opt.disabled) return
  open.value = false
  query.value = ''
  if (opt.value !== props.modelValue) {
    emit('update:modelValue', opt.value)
    emit('change', opt.value)
  }
  triggerEl.value?.focus({ preventScroll: true })
}

function step(delta: number) {
  const list = filteredOptions.value
  const len = list.length
  if (!len) return
  let next = activeIdx.value
  for (let i = 0; i < len; i++) {
    next = (next + delta + len) % len
    if (!list[next]?.disabled) {
      activeIdx.value = next
      void nextTick(() => {
        menuEl.value?.querySelector<HTMLElement>('[data-active="true"]')?.scrollIntoView({ block: 'nearest' })
      })
      return
    }
  }
}

function onTriggerKey(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229 || props.disabled) return
  if (e.key === 'Tab') {
    open.value = false
    return
  }
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    if (!open.value) toggle()
    else step(e.key === 'ArrowDown' ? 1 : -1)
  } else if (e.key === 'Enter' || e.key === ' ') {
    if (open.value) {
      e.preventDefault()
      const opt = filteredOptions.value[activeIdx.value]
      if (opt && !opt.disabled) choose(opt)
    }
  }
}

function onSearchKey(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    step(e.key === 'ArrowDown' ? 1 : -1)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const opt = filteredOptions.value[activeIdx.value]
    if (opt && !opt.disabled) choose(opt)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    if (query.value) query.value = ''
    else close()
  }
}

function onMenuMouseDown(e: MouseEvent) {
  if ((e.target as HTMLElement | null)?.closest('input')) return
  e.preventDefault()
}

function onBlur(e: FocusEvent) {
  if (!open.value) return
  const next = e.relatedTarget as Node | null
  if (next && (triggerEl.value?.contains(next) || menuEl.value?.contains(next))) return
  open.value = false
}

let swallowScrimClick = false
function onOutside(e: PointerEvent) {
  if (!open.value) return
  const target = e.target as HTMLElement | null
  if (target && (triggerEl.value?.contains(target) || menuEl.value?.contains(target))) return
  open.value = false
  if (target?.classList?.contains('scrim')) {
    swallowScrimClick = true
    window.setTimeout(() => {
      swallowScrimClick = false
    }, 400)
  }
}
function onOutsideClick(e: MouseEvent) {
  if (!swallowScrimClick) return
  swallowScrimClick = false
  if ((e.target as HTMLElement | null)?.classList?.contains('scrim')) {
    e.preventDefault()
    e.stopPropagation()
  }
}

function onScroll(e: Event) {
  if (!open.value) return
  if (menuEl.value && menuEl.value.contains(e.target as Node)) return
  position()
}

watch(query, () => {
  activeIdx.value = Math.max(
    0,
    filteredOptions.value.findIndex((o) => !o.disabled),
  )
})
watch(
  () => filteredOptions.value.length,
  (len) => {
    if (activeIdx.value >= len) activeIdx.value = Math.max(0, len - 1)
    if (open.value) void nextTick(position)
  },
)
watch(open, (isOpen) => {
  if (!isOpen) query.value = ''
})
watch(
  () => props.disabled,
  (d) => {
    if (d) open.value = false
  },
)

onMounted(() => {
  window.addEventListener('pointerdown', onOutside, true)
  window.addEventListener('click', onOutsideClick, true)
  window.addEventListener('resize', position)
  window.addEventListener('scroll', onScroll, true)
})
onBeforeUnmount(() => {
  window.removeEventListener('pointerdown', onOutside, true)
  window.removeEventListener('click', onOutsideClick, true)
  window.removeEventListener('resize', position)
  window.removeEventListener('scroll', onScroll, true)
})
</script>

<template>
  <button
    ref="triggerEl"
    v-bind="$attrs"
    type="button"
    data-select-menu="true"
    class="input flex cursor-pointer items-center justify-between gap-2 text-left select-none disabled:pointer-events-none disabled:opacity-45"
    :class="[
      size === 'sm' ? '!py-1.5 !text-[13px]' : size === 'xs' ? '!py-1.5 !text-xs' : '',
      open ? '!border-accent' : '',
    ]"
    :aria-label="ariaLabel"
    :aria-expanded="open"
    aria-haspopup="listbox"
    :disabled="disabled"
    :title="selectedOption?.title || displayLabel"
    @click="toggle"
    @keydown="onTriggerKey"
    @blur="onBlur"
  >
    <span class="min-w-0 flex-1 truncate" :class="!selectedOption && placeholder ? 'text-faint' : 'text-ink'">
      {{ displayLabel }}
    </span>
    <ChevronDown
      :size="size === 'xs' ? 13 : 14"
      class="shrink-0 text-mute transition-transform duration-200 ease-glide"
      :class="{ 'rotate-180 text-accent': open }"
    />
  </button>

  <Teleport to="body">
    <Transition name="popover">
      <div
        v-if="open"
        ref="menuEl"
        role="listbox"
        class="pop glass fixed z-[65] flex flex-col overflow-hidden !rounded-xl p-1.5"
        :style="menuStyle"
        @mousedown="onMenuMouseDown"
      >
        <div v-if="showSearch" class="relative mb-1 shrink-0 px-0.5 pt-0.5">
          <Search :size="12.5" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-faint" />
          <input
            ref="searchEl"
            v-model="query"
            type="text"
            class="input !py-1 !pr-7 !pl-7 text-xs"
            :placeholder="searchPlaceholder"
            @keydown="onSearchKey"
            @blur="onBlur"
          />
          <button
            v-if="query"
            type="button"
            class="absolute top-1/2 right-2 inline-flex h-5 w-5 -translate-y-1/2 cursor-pointer items-center justify-center rounded text-mute hover:text-ink"
            aria-label="清空搜索"
            @click="query = ''"
          >
            <X :size="11" />
          </button>
        </div>
        <div class="min-h-0 flex-1 overflow-y-auto">
          <button
            v-for="(opt, i) in filteredOptions"
            :key="opt.value"
            type="button"
            role="option"
            :aria-selected="opt.value === modelValue"
            :disabled="opt.disabled"
            :data-active="i === activeIdx"
            :title="opt.title || opt.label"
            class="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[13px] transition-colors disabled:pointer-events-none disabled:opacity-40"
            :class="[
              i === activeIdx ? 'bg-[var(--hover)]' : 'hover:bg-[var(--hover)]',
              opt.value === modelValue ? 'font-medium text-ink' : 'text-ink/90',
            ]"
            @mouseenter="activeIdx = i"
            @click="choose(opt)"
          >
            <Check :size="13" class="shrink-0 text-accent" :class="{ invisible: opt.value !== modelValue }" />
            <span class="min-w-0 flex-1 truncate">{{ opt.label }}</span>
            <span v-if="opt.note" class="max-w-[44%] shrink-0 truncate font-mono text-[11px] text-faint">{{
              opt.note
            }}</span>
          </button>
          <p v-if="!filteredOptions.length" class="px-2.5 py-2 text-xs text-mute">
            {{ query.trim() ? '没有匹配的选项' : '没有可选项' }}
          </p>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
