<script setup lang="ts">
import { computed, ref, toRaw, useId, watch } from 'vue'
import { History, List, Tag } from 'lucide-vue-next'
import { get } from '../api'
import { useHub } from '../hub'
import { indexLabels, resolveActor, resolveConversation, type ResolvedIdentity } from '../identities'
import type { IdentityKind, Schema } from '../types'
import VarPicker, { type VarGroup } from './VarPicker.vue'
import TemplateInput from './TemplateInput.vue'
import MultiPick, { type Choice } from './MultiPick.vue'
import SelectMenu from './SelectMenu.vue'
import IdentityInlineEdit from './IdentityInlineEdit.vue'

export interface Picks {
  conversation?: VarGroup[]
  actor?: VarGroup[]
}
const props = defineProps<{
  schema?: Schema
  modelValue: Record<string, any>
  templated?: boolean
  variables?: VarGroup[]
  picks?: Picks
  optionsFrom?: string
  source?: string
}>()
const emit = defineEmits<{ 'update:modelValue': [value: Record<string, any>] }>()
const hub = useHub()
const formId = useId()
const jsonDrafts = ref<Record<string, string>>({})
const jsonErrors = ref<Record<string, string>>({})
const lastEmittedJSON = new Map<string, unknown>()
watch(
  () => props.schema,
  () => {
    jsonDrafts.value = {}
    jsonErrors.value = {}
    lastEmittedJSON.clear()
  },
)
watch(
  () => props.modelValue,
  (val) => {
    let changedDrafts = false
    let changedErrors = false
    const nextDrafts = { ...jsonDrafts.value }
    const nextErrors = { ...jsonErrors.value }
    for (const key of new Set([...Object.keys(nextDrafts), ...Object.keys(nextErrors)])) {
      const external = toRaw(val?.[key])
      if (!lastEmittedJSON.has(key) || lastEmittedJSON.get(key) !== external) {
        if (key in nextDrafts) {
          delete nextDrafts[key]
          changedDrafts = true
        }
        if (key in nextErrors) {
          delete nextErrors[key]
          changedErrors = true
        }
        lastEmittedJSON.delete(key)
      }
    }
    if (changedDrafts) jsonDrafts.value = nextDrafts
    if (changedErrors) jsonErrors.value = nextErrors
  },
)

const fields = computed(() => {
  const entries = Object.entries(props.schema?.properties || {})
  const order = props.schema?.['x-order'] || []
  const rank = (k: string) => (order.indexOf(k) < 0 ? order.length : order.indexOf(k))
  return entries.sort((a, b) => rank(a[0]) - rank(b[0]))
})
const required = computed(() => new Set(props.schema?.required || []))

function set(key: string, value: unknown) {
  const next = { ...props.modelValue }
  if (value === '' || value === undefined) delete next[key]
  else next[key] = value
  emit('update:modelValue', next)
}

function kind(s: Schema): string {
  if (s.enum) return s['x-enum-notes'] ? 'choice' : 'enum'
  if (s['x-multi'] && !props.templated) return 'multi'
  if (s.type === 'boolean') return 'boolean'
  if ((s.type === 'number' || s.type === 'integer') && !props.templated) return 'number'
  if (s.type === 'object' || s.type === 'array') return 'json'
  if (s.format === 'textarea' || !s.type) return 'textarea'
  if (s.format === 'password') return 'password'
  return 'text'
}

function show(key: string, s: Schema): string {
  const v = props.modelValue[key]
  if (v === undefined || v === null) return ''
  return typeof v === 'string'
    ? v
    : kind(s) === 'json' || typeof v === 'object'
      ? JSON.stringify(v, null, 2)
      : String(v)
}

function setText(key: string, s: Schema, raw: string) {
  if (props.templated && (s.type === 'number' || s.type === 'integer') && raw.trim() !== '' && !isNaN(Number(raw))) {
    return set(key, Number(raw))
  }
  set(key, raw)
}

type Field = InstanceType<typeof TemplateInput>
const els: Record<string, Field> = {}
const bind = (key: string) => (el: unknown) => {
  if (el) els[key] = el as Field
  else delete els[key]
}
const pickable = (s: Schema) => !!props.variables && (kind(s) === 'text' || kind(s) === 'textarea')

const names = computed(() => {
  const m = new Map<string, string>()
  for (const g of props.variables || []) for (const v of g.items) if (v.label) m.set(v.expr, v.label)
  return m
})
const labelOf = (expr: string) => names.value.get(expr.trim())

const enumTitle = (s: Schema, i: number) => s['x-enum-titles']?.[i] || s.enum![i]

const offered = ref<Record<string, VarGroup[]>>({})
const refused = ref<Record<string, string>>({})
const asking = computed(() => fields.value.filter(([, s]) => s['x-pick'] === 'option').map(([key]) => key))
watch(
  () => [props.optionsFrom, asking.value.join(',')] as const,
  ([from], _old, stale) => {
    offered.value = {}
    refused.value = {}
    if (!from) return
    let current = true
    stale(() => (current = false))
    const sep = from.includes('?') ? '&' : '?'
    for (const key of asking.value) {
      get<{ value: string; title?: string; note?: string }[]>(`${from}${sep}field=${encodeURIComponent(key)}`)
        .then((list) => [
          { title: '可以选的', items: list.map((o) => ({ expr: o.value, label: o.title || o.value, sample: o.note })) },
        ])
        .catch((e: Error) => {
          if (current) refused.value[key] = '没有取到可选项：' + e.message
          return [] as VarGroup[]
        })
        .then((groups) => {
          if (current) offered.value[key] = groups
        })
    }
  },
  { immediate: true },
)

function choices(key: string): Choice[] {
  return (offered.value[key] || []).flatMap((g) =>
    g.items.map((o) => ({ value: o.expr, title: o.label, note: o.sample })),
  )
}
const waiting = (key: string, s: Schema) => s['x-pick'] === 'option' && !!props.optionsFrom && !(key in offered.value)

const picksFor = (key: string, s: Schema) =>
  kind(s) === 'multi'
    ? undefined
    : s['x-pick'] === 'option'
      ? offered.value[key]
      : (s['x-pick'] && props.picks?.[s['x-pick']]) || undefined
function pick(key: string, s: Schema, value: string) {
  const cur = show(key, s)
  const list = cur.split(/[,，\s]+/).filter(Boolean)
  const next = s['x-pick'] === 'actor' ? (list.includes(value) ? list : [...list, value]).join(',') : value
  if (els[key]) els[key].replace(next)
  else set(key, next)
}

const identitiesByField = computed(() => {
  const out: Record<string, { source: string; kind: IdentityKind; info: ResolvedIdentity }> = {}
  if (!props.source || props.source === '$source') return out
  const idx = indexLabels(hub.labels)
  for (const [key, s] of fields.value) {
    const pickKind = s['x-pick']
    if (pickKind !== 'conversation' && pickKind !== 'actor') continue
    const raw = show(key, s).trim()
    if (!raw || raw.includes('{{')) continue
    if (pickKind === 'actor' && /[,，\s]/.test(raw)) continue
    const info =
      pickKind === 'conversation'
        ? resolveConversation(props.source, raw, hub.labels, hub.events, undefined, idx)
        : resolveActor(props.source, raw, hub.labels, hub.events, undefined, idx)
    out[key] = { source: props.source, kind: pickKind, info }
  }
  return out
})

function showJSON(key: string, s: Schema): string {
  if (key in jsonDrafts.value) return jsonDrafts.value[key]
  return show(key, s)
}
function setJSON(key: string, raw: string) {
  jsonDrafts.value = { ...jsonDrafts.value, [key]: raw }
  const trimmed = raw.trim()
  if (trimmed === '') {
    const nextErr = { ...jsonErrors.value }
    delete nextErr[key]
    jsonErrors.value = nextErr
    lastEmittedJSON.set(key, undefined)
    return set(key, undefined)
  }
  try {
    const parsed = JSON.parse(raw)
    const nextErr = { ...jsonErrors.value }
    delete nextErr[key]
    jsonErrors.value = nextErr
    lastEmittedJSON.set(key, parsed)
    set(key, parsed)
  } catch {
    if (props.templated && raw.includes('{{')) {
      const nextErr = { ...jsonErrors.value }
      delete nextErr[key]
      jsonErrors.value = nextErr
    } else {
      jsonErrors.value = { ...jsonErrors.value, [key]: 'JSON 格式有误，请检查引号与括号' }
    }
    lastEmittedJSON.set(key, raw)
    set(key, raw)
  }
}
function blurJSON(key: string) {
  if (!jsonErrors.value[key]) {
    const next = { ...jsonDrafts.value }
    delete next[key]
    jsonDrafts.value = next
    lastEmittedJSON.delete(key)
  }
}
</script>

<template>
  <div class="space-y-3.5">
    <div v-for="[key, s] in fields" :key="key">
      <div v-if="kind(s) !== 'boolean'" class="mb-1.5 flex items-center justify-between gap-2">
        <label class="label !mb-0">
          {{ s.title || key }}<span v-if="required.has(key)" class="text-bad"> *</span>
        </label>
        <span class="flex items-center gap-0.5">
          <VarPicker
            v-if="picksFor(key, s) && s['x-pick'] === 'option'"
            :groups="picksFor(key, s)!"
            :icon="List"
            text="从现有的里选"
            :empty="refused[key] || '没有可选的。'"
            @pick="pick(key, s, $event)"
          />
          <VarPicker
            v-else-if="picksFor(key, s)"
            :groups="picksFor(key, s)!"
            :icon="History"
            text="从最近的里选"
            empty="还没有收到过消息。先在那边发一条，这里就能选了。"
            @pick="pick(key, s, $event)"
          />
          <VarPicker v-if="pickable(s)" :groups="variables!" @pick="els[key]?.insert($event)" />
        </span>
      </div>
      <SelectMenu
        v-if="kind(s) === 'enum'"
        :aria-label="s.title || key"
        :model-value="String(modelValue[key] ?? s.default ?? '')"
        :options="[
          ...(!required.has(key) && s.default === undefined ? [{ value: '', label: '（默认）' }] : []),
          ...(s.enum || []).map((o, i) => ({ value: o, label: enumTitle(s, i) })),
        ]"
        @update:model-value="set(key, $event)"
      />
      <div v-else-if="kind(s) === 'choice'" class="list">
        <label
          v-for="(o, i) in s.enum"
          :key="o"
          class="row link flex cursor-pointer items-start gap-3 px-3.5 py-2.5"
          :class="(modelValue[key] ?? s.default) === o ? 'bg-accent-soft/45' : ''"
        >
          <input
            type="radio"
            class="mt-0.5"
            :name="`${formId}-${key}`"
            :checked="(modelValue[key] ?? s.default) === o"
            @change="set(key, o)"
          />
          <div class="min-w-0 flex-1">
            <div class="text-sm font-medium text-ink">{{ enumTitle(s, i) }}</div>
            <div v-if="s['x-enum-notes']?.[i]" class="mt-0.5 text-xs text-mute">{{ s['x-enum-notes'][i] }}</div>
          </div>
        </label>
      </div>
      <MultiPick
        v-else-if="kind(s) === 'multi'"
        :model-value="show(key, s)"
        :options="choices(key)"
        :loading="waiting(key, s)"
        :empty="refused[key]"
        @update:model-value="set(key, $event)"
      />
      <label v-else-if="kind(s) === 'boolean'" class="flex cursor-pointer items-center gap-2.5 text-sm text-ink">
        <input
          type="checkbox"
          :checked="modelValue[key] ?? s.default ?? false"
          @change="set(key, ($event.target as HTMLInputElement).checked)"
        />
        <span>{{ s.title || key }}</span>
      </label>
      <input
        v-else-if="kind(s) === 'number'"
        type="number"
        class="input"
        :value="modelValue[key] ?? ''"
        :placeholder="String(s.default ?? '')"
        @input="
          set(
            key,
            ($event.target as HTMLInputElement).value === ''
              ? undefined
              : Number(($event.target as HTMLInputElement).value),
          )
        "
      />
      <template v-else-if="kind(s) === 'json'">
        <textarea
          class="input font-mono text-xs leading-relaxed"
          :class="{ '!border-bad': jsonErrors[key] }"
          rows="3"
          :value="showJSON(key, s)"
          placeholder="{ }"
          @input="setJSON(key, ($event.target as HTMLTextAreaElement).value)"
          @blur="blurJSON(key)"
        />
        <p v-if="jsonErrors[key]" class="mt-1.5 text-xs text-bad">{{ jsonErrors[key] }}</p>
      </template>
      <TemplateInput
        v-else-if="pickable(s)"
        :ref="bind(key)"
        :model-value="show(key, s)"
        :multiline="kind(s) === 'textarea'"
        :placeholder="String(s.default ?? '')"
        :label-of="labelOf"
        @update:model-value="setText(key, s, $event)"
      />
      <textarea
        v-else-if="kind(s) === 'textarea'"
        class="input font-mono text-xs leading-relaxed"
        rows="3"
        :value="show(key, s)"
        @input="setText(key, s, ($event.target as HTMLTextAreaElement).value)"
      />
      <input
        v-else
        class="input"
        :type="kind(s) === 'password' ? 'password' : 'text'"
        :value="show(key, s)"
        :placeholder="String(s.default ?? '')"
        autocomplete="off"
        @input="setText(key, s, ($event.target as HTMLInputElement).value)"
      />
      <div
        v-if="identitiesByField[key]"
        class="mt-1.5 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-line/70 bg-sunken/50 px-2.5 py-1.5 text-xs"
      >
        <div class="flex min-w-0 flex-1 items-center gap-1.5">
          <Tag :size="12" class="shrink-0" :class="identitiesByField[key].info.custom ? 'text-accent' : 'text-faint'" />
          <span
            v-if="identitiesByField[key].info.named"
            class="truncate font-medium text-ink"
            :title="identitiesByField[key].info.fullDisplay"
          >
            {{ identitiesByField[key].info.display }}
          </span>
          <span v-else class="text-mute">未备注</span>
          <span
            v-if="identitiesByField[key].info.kindText"
            class="shrink-0 rounded bg-surface px-1.5 py-0.25 text-[10.5px] text-mute"
          >
            {{ identitiesByField[key].info.kindText }}
          </span>
          <span
            v-if="
              identitiesByField[key].info.custom &&
              identitiesByField[key].info.platform &&
              identitiesByField[key].info.platform !== identitiesByField[key].info.custom
            "
            class="truncate text-[11px] text-mute"
          >
            {{ identitiesByField[key].info.platform }}
          </span>
          <span
            v-else-if="identitiesByField[key].info.lastText"
            class="min-w-0 truncate text-[11px] text-mute"
            :title="identitiesByField[key].info.lastText"
          >
            · {{ identitiesByField[key].info.lastTime ? `${identitiesByField[key].info.lastTime} ` : ''
            }}{{ identitiesByField[key].info.lastText }}
          </span>
        </div>
        <IdentityInlineEdit
          :source="identitiesByField[key].source"
          :kind="identitiesByField[key].kind"
          :id="identitiesByField[key].info.id"
          :current="identitiesByField[key].info.directCustom"
          :placeholder="identitiesByField[key].info.platform || identitiesByField[key].info.shortId"
          :button-text="identitiesByField[key].info.directCustom ? '改备注' : '起个名字'"
        />
      </div>
      <p v-if="s.description" class="mt-1 text-xs leading-relaxed text-mute">{{ s.description }}</p>
    </div>
    <p v-if="!fields.length" class="text-xs text-mute">无需配置。</p>
  </div>
</template>
