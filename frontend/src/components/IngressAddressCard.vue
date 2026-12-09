<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { AlertTriangle, Check, Copy, Globe } from 'lucide-vue-next'
import { put } from '../api'
import { useClipboard } from '../composables/useClipboard'
import { useHub } from '../hub'
import { ingressURL, isLocalHostname } from '../ingress'

const props = defineProps<{
  instanceId?: string
}>()

const hub = useHub()
const { copied, copy } = useClipboard(1400)
const origin = location.origin
const inputId = useId()

const localOnly = computed(() => !hub.publicURL && isLocalHostname(location.hostname))
const fullURL = computed(() => (props.instanceId ? ingressURL(hub.ingressBase, props.instanceId) : ''))

const editingPublic = ref(false)
const draft = ref('')
const saving = ref(false)
const inputEl = ref<HTMLInputElement | null>(null)

watch(
  () => props.instanceId,
  () => {
    editingPublic.value = false
  },
)

function openEditor() {
  draft.value = hub.publicURL
  editingPublic.value = true
  nextTick(() => inputEl.value?.focus())
}

function closeEditor() {
  if (!editingPublic.value) return false
  editingPublic.value = false
  return true
}

async function savePublicURL() {
  if (saving.value) return
  saving.value = true
  try {
    const clearing = !draft.value.trim()
    const saved = await hub.run(
      () => put<{ public_url: string }>('/settings', { public_url: draft.value }),
      clearing ? '已恢复默认地址' : '对外地址已保存',
    )
    if (!saved) return
    hub.publicURL = saved.public_url
    editingPublic.value = false
  } finally {
    saving.value = false
  }
}

function onEnterSave(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  e.preventDefault()
  savePublicURL()
}

defineExpose({ closeEditor })
</script>

<template>
  <div class="space-y-2.5 rounded-2xl border border-line bg-sunken/45 p-3.5">
    <div class="flex items-center justify-between gap-2">
      <div class="flex items-center gap-1.5 text-xs font-medium text-ink">
        <Globe :size="13.5" class="text-accent" />
        <span>接收地址</span>
      </div>
      <button
        v-if="!editingPublic && !localOnly"
        type="button"
        class="cursor-pointer text-xs font-medium text-accent hover:underline"
        @click="openEditor"
      >
        {{ hub.publicURL ? '更改对外地址' : '设置对外地址' }}
      </button>
    </div>

    <div
      v-if="fullURL"
      class="flex items-center gap-2 rounded-xl border border-line bg-surface px-3 py-2 font-mono text-xs text-ink"
    >
      <span class="min-w-0 flex-1 break-all">{{ fullURL }}</span>
      <button type="button" class="btn btn-sm shrink-0" @click="copy(fullURL)">
        <Check v-if="copied === fullURL" :size="13" class="tick text-ok" />
        <Copy v-else :size="13" />
        {{ copied === fullURL ? '已复制' : '复制' }}
      </button>
    </div>
    <div v-else class="rounded-xl border border-dashed border-line bg-surface/70 px-3 py-2 font-mono text-xs break-all">
      <span class="text-ink">{{ hub.ingressBase }}/ingress/</span><span class="text-faint">&lt;保存后生成&gt;</span>
    </div>

    <div v-if="editingPublic" class="space-y-2 rounded-xl border border-line bg-surface p-3">
      <label :for="inputId" class="label !mb-1">对外地址</label>
      <input
        :id="inputId"
        ref="inputEl"
        v-model="draft"
        class="input font-mono text-xs"
        placeholder="https://cat.example.com"
        @keydown.enter="onEnterSave"
      />
      <p class="text-[11.5px] leading-relaxed text-mute">
        填写反向代理域名或内网穿透地址（留空恢复默认 {{ origin }}）；只改展示与复制的地址，不影响 Cat 监听端口。
      </p>
      <div class="flex items-center justify-end gap-2 pt-0.5">
        <button type="button" class="btn btn-sm" @click="editingPublic = false">取消</button>
        <button type="button" class="btn btn-primary btn-sm" :disabled="saving" @click="savePublicURL">
          {{ saving ? '保存中…' : '保存' }}
        </button>
      </div>
    </div>

    <div
      v-else-if="localOnly"
      class="flex flex-wrap items-center gap-2 rounded-xl border border-warn/30 bg-warn-soft/60 px-3 py-2 text-xs"
    >
      <AlertTriangle :size="14" class="shrink-0 text-warn" />
      <p class="min-w-0 flex-1 leading-relaxed text-ink">
        当前为本机地址，外部服务访问不到。如需接收公网回调，请填写对外地址。
      </p>
      <button type="button" class="btn btn-sm shrink-0" @click="openEditor">填写对外地址</button>
    </div>

    <p v-else-if="hub.publicURL" class="text-[11.5px] leading-relaxed text-mute">
      当前使用对外地址 <code class="chip">{{ hub.publicURL }}</code> 作为前缀。
    </p>

    <p v-else class="text-[11.5px] leading-relaxed text-mute">
      当前沿用页面地址 <code class="chip">{{ hub.ingressBase }}</code
      >，外部通过其他域名访问时可设置对外地址。
    </p>
  </div>
</template>
