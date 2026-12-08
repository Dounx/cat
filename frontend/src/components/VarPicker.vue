<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import { Braces, Check, Pencil, Search, X } from 'lucide-vue-next'
import { useOverlay } from '../composables/useOverlay'
import { useHub } from '../hub'
import type { IdentityKind } from '../types'

export interface VarEditable {
  source: string
  kind: IdentityKind
  id: string
  current: string
  placeholder?: string
}

export interface VarItem {
  expr: string
  label?: string
  mono?: boolean
  badge?: string
  sample?: string
  detail?: string
  editable?: VarEditable
}

export interface VarGroup {
  title: string
  items: VarItem[]
}

const props = withDefaults(
  defineProps<{
    groups: VarGroup[]
    text?: string
    icon?: Component
    empty?: string
    compact?: boolean
    title?: string
  }>(),
  {
    text: '插入变量',
    empty: '还没有可引用的值。',
  },
)
const emit = defineEmits<{ pick: [expr: string] }>()
const hub = useHub()

const open = ref(false)
const root = ref<HTMLElement>()
const popEl = ref<HTMLElement | null>(null)
const query = ref('')
const editingKey = ref<string | null>(null)
const editDraft = ref('')
const saving = ref(false)
const editInputEl = ref<HTMLInputElement | null>(null)
const setEditInput = (el: unknown) => {
  editInputEl.value = el instanceof HTMLInputElement ? el : null
}

const isRich = computed(() => props.groups.some((g) => g.items.some((i) => !!(i.detail || i.badge || i.editable))))
const totalItems = computed(() => props.groups.reduce((sum, g) => sum + g.items.length, 0))
const showSearch = computed(() => isRich.value && totalItems.value > 5)

const visibleGroups = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return props.groups
  return props.groups.map((g) => ({
    ...g,
    items: g.items.filter((v) =>
      [v.label, v.expr, v.sample, v.detail, v.badge].some((t) => t && t.toLowerCase().includes(q)),
    ),
  }))
})

const itemKey = (g: VarGroup, v: VarItem) =>
  `${g.title}\0${v.editable ? `${v.editable.source}:${v.editable.kind}:${v.editable.id}` : v.expr}`

useOverlay(
  popEl,
  () => {
    if (editingKey.value) {
      cancelEdit()
      return
    }
    if (query.value) {
      query.value = ''
      return
    }
    open.value = false
  },
  { active: open, trapFocus: false, autoFocus: false, restoreFocus: false },
)

watch(open, (isOpen) => {
  if (!isOpen) {
    query.value = ''
    editingKey.value = null
    editDraft.value = ''
  }
})

function outside(e: MouseEvent) {
  if (open.value && !root.value?.contains(e.target as Node)) open.value = false
}
onMounted(() => {
  window.addEventListener('mousedown', outside)
})
onBeforeUnmount(() => {
  window.removeEventListener('mousedown', outside)
})

function onPopMouseDown(e: MouseEvent) {
  if ((e.target as HTMLElement | null)?.closest('input')) return
  e.preventDefault()
}

function pick(expr: string) {
  open.value = false
  emit('pick', expr)
}

function startEdit(g: VarGroup, v: VarItem) {
  if (!v.editable) return
  editingKey.value = itemKey(g, v)
  editDraft.value = v.editable.current
  void nextTick(() => {
    editInputEl.value?.focus()
    editInputEl.value?.select()
  })
}

function cancelEdit() {
  editingKey.value = null
  editDraft.value = ''
}

async function saveEdit(v: VarItem) {
  if (!v.editable || saving.value) return
  saving.value = true
  try {
    const res = await hub.setLabel(v.editable.source, v.editable.kind, v.editable.id, editDraft.value)
    if (res) {
      editingKey.value = null
      editDraft.value = ''
    }
  } finally {
    saving.value = false
  }
}

function onEditKeydown(e: KeyboardEvent, v: VarItem) {
  if (e.isComposing || e.keyCode === 229) return
  if (e.key === 'Enter') {
    e.preventDefault()
    void saveEdit(v)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    cancelEdit()
  }
}

function onFocusOut(e: FocusEvent) {
  const next = e.relatedTarget as Node | null
  if (open.value && next && !root.value?.contains(next)) {
    open.value = false
  }
}
</script>

<template>
  <span ref="root" class="relative inline-block" @focusout="onFocusOut">
    <button
      type="button"
      class="flex cursor-pointer items-center gap-1 rounded-lg font-medium text-mute transition-colors hover:bg-[var(--hover)] hover:text-accent"
      :class="[
        compact ? 'h-7 w-7 justify-center' : 'px-2 py-0.5 text-[11px]',
        { '!bg-accent-soft !text-accent': open },
      ]"
      :title="title || text"
      :aria-label="title || text"
      :aria-expanded="open"
      aria-haspopup="listbox"
      @mousedown.prevent
      @click="open = !open"
    >
      <component :is="icon || Braces" :size="compact ? 13 : 11.5" />
      <template v-if="!compact">{{ text }}</template>
    </button>
    <Transition name="popover">
      <div
        v-if="open"
        ref="popEl"
        role="listbox"
        class="pop glass absolute right-0 z-20 mt-1.5 max-h-80 max-w-[calc(100vw-2rem)] overflow-y-auto !rounded-xl p-1.5"
        :class="isRich ? 'w-88' : 'w-76'"
        @mousedown="onPopMouseDown"
      >
        <div v-if="showSearch" class="relative mb-1 px-1 pt-0.5">
          <Search :size="12.5" class="pointer-events-none absolute top-1/2 left-3.5 -translate-y-1/2 text-faint" />
          <input
            v-model="query"
            type="text"
            class="input !py-1 !pr-7 !pl-7 text-xs"
            placeholder="搜索备注、ID 或最近消息…"
            @keydown.esc.stop.prevent="query ? (query = '') : (open = false)"
          />
          <button
            v-if="query"
            type="button"
            class="absolute top-1/2 right-2.5 inline-flex h-5 w-5 -translate-y-1/2 cursor-pointer items-center justify-center rounded text-mute hover:text-ink"
            aria-label="清空搜索"
            @click="query = ''"
          >
            <X :size="11" />
          </button>
        </div>

        <template v-for="g in visibleGroups" :key="g.title">
          <template v-if="g.items.length">
            <div class="section-title px-2.5 pt-2 pb-1 text-[10.5px]">{{ g.title }}</div>
            <template v-for="v in g.items" :key="itemKey(g, v)">
              <div
                v-if="editingKey === itemKey(g, v) && v.editable"
                class="my-0.5 flex items-center gap-1 rounded-lg bg-sunken/85 px-2 py-1.5"
              >
                <input
                  :ref="setEditInput"
                  v-model="editDraft"
                  type="text"
                  maxlength="80"
                  class="input min-w-0 flex-1 bg-surface !px-2 !py-1 text-xs"
                  :placeholder="
                    v.editable.current ? '输入备注（留空清除）' : `给 ${v.editable.placeholder || v.expr} 起个名字…`
                  "
                  :disabled="saving"
                  @keydown="onEditKeydown($event, v)"
                />
                <button
                  type="button"
                  class="inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-md bg-accent text-accent-fg transition-opacity hover:opacity-90 disabled:opacity-50"
                  title="保存备注（Enter）"
                  aria-label="保存备注"
                  :disabled="saving"
                  @click.stop="saveEdit(v)"
                >
                  <Check :size="12" />
                </button>
                <button
                  type="button"
                  class="inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-mute transition-colors hover:bg-surface hover:text-ink"
                  title="取消（Esc）"
                  aria-label="取消"
                  @click.stop="cancelEdit"
                >
                  <X :size="12" />
                </button>
              </div>
              <div
                v-else-if="v.detail || v.badge || v.editable"
                class="group/row flex items-start gap-1 rounded-lg transition-colors hover:bg-[var(--hover)]"
              >
                <button
                  type="button"
                  class="min-w-0 flex-1 cursor-pointer px-2.5 py-1.5 text-left"
                  :title="v.expr"
                  @click="pick(v.expr)"
                >
                  <div class="flex min-w-0 items-center gap-1.5">
                    <span
                      class="truncate text-xs font-medium text-ink"
                      :class="{ 'font-mono text-[11.5px]': v.mono || !v.label }"
                    >
                      {{ v.label || v.expr }}
                    </span>
                    <span
                      v-if="v.badge"
                      class="shrink-0 rounded bg-sunken px-1.5 py-0.25 text-[10px] font-medium text-mute"
                    >
                      {{ v.badge }}
                    </span>
                    <span
                      v-if="v.sample"
                      class="min-w-0 truncate text-[11px] text-mute"
                      :class="{ 'font-mono': !!v.editable }"
                    >
                      {{ v.sample }}
                    </span>
                  </div>
                  <div v-if="v.detail" class="mt-0.5 truncate text-[11px] text-mute">
                    {{ v.detail }}
                  </div>
                </button>
                <button
                  v-if="v.editable"
                  type="button"
                  class="mt-1 mr-1 inline-flex h-6 shrink-0 cursor-pointer items-center gap-1 rounded-md px-1.5 text-[11px] text-mute transition-colors hover:bg-surface hover:text-accent"
                  :class="v.editable.current ? 'opacity-60 group-hover/row:opacity-100' : ''"
                  :title="v.editable.current ? '修改备注' : '设置备注'"
                  :aria-label="v.editable.current ? '修改备注' : '设置备注'"
                  @click.stop="startEdit(g, v)"
                >
                  <Pencil :size="11" />
                  <span v-if="!v.editable.current" class="text-[10.5px]">备注</span>
                </button>
              </div>
              <button
                v-else
                type="button"
                class="flex w-full cursor-pointer items-baseline gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-[var(--hover)]"
                :title="v.expr"
                @click="pick(v.expr)"
              >
                <span class="min-w-0 truncate text-xs font-medium text-ink" :class="{ 'font-mono': !v.label }">
                  {{ v.label || v.expr }}
                </span>
                <span v-if="v.sample" class="min-w-0 flex-1 truncate text-right text-[11px] text-mute">{{
                  v.sample
                }}</span>
              </button>
            </template>
          </template>
        </template>
        <p v-if="!visibleGroups.some((g) => g.items.length)" class="px-2.5 py-2 text-xs text-mute">
          {{ query.trim() ? '没有匹配的结果。' : empty }}
        </p>
      </div>
    </Transition>
  </span>
</template>
