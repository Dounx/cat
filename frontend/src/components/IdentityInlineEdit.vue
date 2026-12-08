<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { Check, Pencil, X } from 'lucide-vue-next'
import { useOverlay } from '../composables/useOverlay'
import { useHub } from '../hub'
import type { IdentityKind } from '../types'

const props = defineProps<{
  source: string
  kind: IdentityKind
  id: string
  current: string
  placeholder?: string
  buttonText?: string
}>()

const hub = useHub()
const editing = ref(false)
const draft = ref('')
const saving = ref(false)
const formEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLInputElement | null>(null)

useOverlay(formEl, cancel, { active: editing, trapFocus: false, autoFocus: false, restoreFocus: false })

function openEdit() {
  draft.value = props.current
  editing.value = true
  void nextTick(() => {
    inputEl.value?.focus()
    inputEl.value?.select()
  })
}

function cancel() {
  editing.value = false
  draft.value = ''
}

async function save() {
  if (saving.value) return
  saving.value = true
  try {
    const res = await hub.setLabel(props.source, props.kind, props.id, draft.value)
    if (res) {
      editing.value = false
      draft.value = ''
    }
  } finally {
    saving.value = false
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  if (e.key === 'Enter') {
    e.preventDefault()
    void save()
  } else if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    cancel()
  }
}
</script>

<template>
  <span v-if="editing" ref="formEl" class="inline-flex min-w-0 items-center gap-1" @click.stop>
    <input
      ref="inputEl"
      v-model="draft"
      type="text"
      maxlength="80"
      class="input w-36 max-w-full !px-2 !py-0.5 text-xs"
      :placeholder="placeholder || '输入备注（留空清除）'"
      :disabled="saving"
      @keydown="onKeydown"
    />
    <button
      type="button"
      class="inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-md bg-accent text-accent-fg transition-opacity hover:opacity-90 disabled:opacity-50"
      title="保存备注（Enter）"
      aria-label="保存备注"
      :disabled="saving"
      @click="save"
    >
      <Check :size="12" />
    </button>
    <button
      type="button"
      class="inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-mute transition-colors hover:bg-[var(--hover)] hover:text-ink"
      title="取消（Esc）"
      aria-label="取消"
      @click="cancel"
    >
      <X :size="12" />
    </button>
  </span>
  <button
    v-else
    type="button"
    class="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium text-mute transition-colors hover:bg-[var(--hover)] hover:text-accent"
    :title="current ? '修改备注' : '设置备注'"
    @click.stop="openEdit"
  >
    <Pencil :size="11" />
    <span>{{ buttonText || (current ? '改备注' : '备注') }}</span>
  </button>
</template>
