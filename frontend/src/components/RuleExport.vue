<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { AlertTriangle, Check, Copy, Download, X } from 'lucide-vue-next'
import { useHub } from '../hub'
import { exportRule, fileName } from '../share'
import type { Rule } from '../types'
import { useOverlay } from '../composables/useOverlay'
import { useClipboard } from '../composables/useClipboard'

const props = defineProps<{ rule: Rule }>()
const emit = defineEmits<{ close: [] }>()
const hub = useHub()
const panelEl = ref<HTMLElement | null>(null)
const titleId = useId()
useOverlay(panelEl, () => emit('close'))

const text = computed(() => JSON.stringify(exportRule(props.rule, hub.instances), null, 2))
const { copied, copy: copyText } = useClipboard(1500)
const copy = () => copyText(text.value, 'rule')
function download() {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([text.value], { type: 'application/json' }))
  a.download = fileName(props.rule.name)
  a.click()
  URL.revokeObjectURL(a.href)
}
</script>

<template>
  <div class="scrim fixed inset-0 z-50 flex items-start justify-center p-4 pt-[9vh]" @click.self="emit('close')">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
      class="pop flex max-h-[80vh] w-full max-w-xl flex-col overflow-hidden outline-none"
    >
      <header class="flex items-center gap-2 border-b border-line px-5 py-3.5">
        <h2 :id="titleId" class="mr-auto text-[15.5px] font-semibold tracking-[-0.015em]">导出规则</h2>
        <button class="btn btn-ghost btn-icon" aria-label="关闭" @click="emit('close')"><X :size="16" /></button>
      </header>
      <div class="flex min-h-0 flex-1 flex-col gap-3.5 p-5">
        <p class="text-sm text-mute">
          把下面这段发给别人，或存成文件；对方在「规则」页点「导入」，选自己的接入来顶替你的，就得到同一条规则。
        </p>
        <textarea class="input min-h-52 flex-1 font-mono text-xs leading-relaxed" readonly :value="text" />
        <div
          class="flex items-start gap-2.5 rounded-xl border border-warn/25 bg-warn-soft px-3.5 py-2.5 text-xs text-warn"
        >
          <AlertTriangle :size="14" class="mt-0.5 shrink-0" />
          <p class="leading-relaxed">
            节点里填的内容会原样带上：地址、请求头里的密钥、会话
            ID、提示词。发出去之前看一眼，该删的先删。接入本身的密钥不在里面。
          </p>
        </div>
        <div class="flex justify-end gap-2">
          <button class="btn" @click="download"><Download :size="14" />存成文件</button>
          <button class="btn btn-primary" @click="copy">
            <Check v-if="copied" :size="14" class="tick" />
            <Copy v-else :size="14" />
            {{ copied ? '已复制' : '复制' }}
          </button>
        </div>
      </div>
    </section>
  </div>
</template>
