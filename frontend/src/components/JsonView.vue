<script setup lang="ts">
import { computed } from 'vue'
import { Check, Copy } from 'lucide-vue-next'
import { useClipboard } from '../composables/useClipboard'

const props = defineProps<{ value: unknown }>()
const { copied, copy } = useClipboard(1400)

const isString = computed(() => typeof props.value === 'string')
const raw = computed(() => (isString.value ? (props.value as string) : JSON.stringify(props.value, null, 2)))

interface Token {
  cls?: string
  text: string
}

const MAX_HIGHLIGHT_CHARS = 50_000
const TOKEN_RE = /"(?:\\.|[^"\\])*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|\btrue\b|\bfalse\b|\bnull\b/g

function isFollowedByColon(src: string, pos: number): boolean {
  for (let i = pos; i < src.length; i++) {
    const ch = src.charCodeAt(i)
    if (ch === 58) return true
    if (ch !== 32 && ch !== 9 && ch !== 10 && ch !== 13) return false
  }
  return false
}

const tokens = computed<Token[]>(() => {
  const src = raw.value || ''
  if (isString.value || src.length > MAX_HIGHLIGHT_CHARS) return [{ text: src }]
  const out: Token[] = []
  let last = 0
  for (const m of src.matchAll(TOKEN_RE)) {
    const idx = m.index!
    if (idx > last) out.push({ text: src.slice(last, idx) })
    const s = m[0]
    let cls = 'jv-num'
    if (s.charCodeAt(0) === 34) {
      cls = isFollowedByColon(src, idx + s.length) ? 'jv-key' : 'jv-str'
    } else if (s === 'true' || s === 'false') {
      cls = 'jv-bool'
    } else if (s === 'null') {
      cls = 'jv-null'
    }
    out.push({ cls, text: s })
    last = idx + s.length
  }
  if (last < src.length) out.push({ text: src.slice(last) })
  return out
})
</script>

<template>
  <div class="group relative">
    <pre
      class="max-h-96 overflow-auto rounded-xl border border-line/80 bg-sunken/70 p-3 pr-10 font-mono text-xs leading-relaxed break-all whitespace-pre-wrap text-ink"
    ><template v-for="(t, i) in tokens" :key="i"><span :class="t.cls">{{ t.text }}</span></template></pre>
    <button
      v-if="raw"
      type="button"
      class="copy-btn btn btn-ghost absolute top-2 right-2 !h-7 !w-7 !rounded-lg !bg-surface/85 !p-0 opacity-0 shadow-sm backdrop-blur-sm transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
      :class="{ '!opacity-100': copied }"
      :title="copied ? '已复制' : '复制内容'"
      :aria-label="copied ? '已复制' : '复制内容'"
      @click="copy(raw, 'json')"
    >
      <Check v-if="copied" :size="13" class="tick text-ok" />
      <Copy v-else :size="13" />
    </button>
  </div>
</template>

<style scoped>
.jv-key {
  color: var(--json-key);
}
.jv-str {
  color: var(--json-str);
}
.jv-num {
  color: var(--json-num);
}
.jv-bool {
  color: var(--json-bool);
  font-weight: 500;
}
.jv-null {
  color: var(--json-null);
  font-style: italic;
}
@media (hover: none) {
  .copy-btn {
    opacity: 1;
  }
}
</style>
