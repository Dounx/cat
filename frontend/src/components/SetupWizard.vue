<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import QRCode from 'qrcode'
import { CircleCheck, CircleX, ExternalLink, LoaderCircle, X } from 'lucide-vue-next'
import { useHub } from '../hub'
import { get, post } from '../api'
import type { Plugin, Schema } from '../types'
import { useOverlay } from '../composables/useOverlay'
import { iconForPlugin, tileForPlugin } from '../pluginMeta'
import SchemaForm from './SchemaForm.vue'

interface Step {
  kind: string
  title: string
  description?: string
  text?: string
  image?: string
  url?: string
  progress?: number
  schema?: Schema
  values?: Record<string, any>
  danger?: boolean
  notice?: string
}
interface Session {
  id: string
  plugin: string
  instance_id: string
  state: string
  step?: Step
  error?: string
}

const props = defineProps<{ plugin: Plugin; instanceId?: string }>()
const emit = defineEmits<{ close: []; rule: [] }>()
const hub = useHub()

const panelEl = ref<HTMLElement | null>(null)
const titleId = useId()
useOverlay(panelEl, () => {
  void cancel()
})
const session = ref<Session | null>(null)
const startError = ref('')
const values = ref<Record<string, any>>({})
const qr = ref('')
const busy = ref(false)
const cancelling = ref(false)
let unmounted = false
let timer: ReturnType<typeof setInterval> | undefined

const step = computed(() => session.value?.step)
const finished = computed(() => ['done', 'error', 'cancelled'].includes(session.value?.state || ''))
const waiting = computed(() => session.value?.state === 'waiting')

function apply(s: Session) {
  if (!session.value || s.id !== session.value.id) return
  const changed = JSON.stringify(s.step) !== JSON.stringify(session.value.step)
  session.value = s
  if (changed) values.value = { ...(s.step?.values || {}) }
  if (s.state === 'cancelled') emit('close')
}

watch(
  () => hub.signals.setup,
  (s) => s && apply(s as Session),
)
watch(
  step,
  async (s) => {
    qr.value = s?.kind === 'qrcode' && s.text ? await QRCode.toDataURL(s.text, { margin: 2, width: 240 }) : ''
  },
  { immediate: true },
)

watch(
  () => step.value?.notice,
  (notice) => notice && hub.notify(notice),
)

onMounted(async () => {
  try {
    const created = await post<Session>('/setup', { plugin: props.plugin.id, instance_id: props.instanceId || '' })
    if (unmounted || cancelling.value) {
      void post(`/setup/${created.id}/answer`, { cancel: true }).catch(() => {})
      return
    }
    session.value = created
    values.value = { ...(created.step?.values || {}) }
  } catch (e: any) {
    if (!unmounted && !cancelling.value) startError.value = e.message
    return
  }
  const refresh = async () => {
    if (unmounted || cancelling.value || !session.value || finished.value) return
    const latest = await get<Session>(`/setup/${session.value.id}`).catch(() => null)
    if (!unmounted && !cancelling.value && latest) apply(latest)
  }
  void refresh()
  timer = setInterval(refresh, 1500)
})
onBeforeUnmount(() => {
  unmounted = true
  clearInterval(timer)
  if (session.value && !finished.value && !cancelling.value) {
    void post(`/setup/${session.value.id}/answer`, { cancel: true }).catch(() => {})
  }
})

async function answer(v: Record<string, any>) {
  if (busy.value || !session.value) return
  busy.value = true
  try {
    await hub.run(async () => apply(await post<Session>(`/setup/${session.value!.id}/answer`, { values: v })))
  } finally {
    busy.value = false
  }
}
async function cancel() {
  if (cancelling.value) return
  cancelling.value = true
  clearInterval(timer)
  if (session.value && !finished.value)
    await post(`/setup/${session.value.id}/answer`, { cancel: true }).catch(() => {})
  emit('close')
}
</script>

<template>
  <div class="scrim fixed inset-0 z-50 flex items-center justify-center p-4">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
      class="pop flex max-h-[88vh] w-full max-w-md flex-col overflow-hidden outline-none"
    >
      <header class="flex items-center justify-between border-b border-line px-5 py-3.5">
        <div class="flex items-center gap-2.5">
          <span class="icon-tile h-7 w-7 !rounded-lg" :class="tileForPlugin(plugin)">
            <component :is="iconForPlugin(plugin)" :size="14" />
          </span>
          <h2 :id="titleId" class="text-[15.5px] font-semibold tracking-[-0.015em]">接入 {{ plugin.name }}</h2>
        </div>
        <button class="btn btn-ghost btn-icon" aria-label="关闭" @click="cancel"><X :size="16" /></button>
      </header>

      <div class="min-h-44 flex-1 overflow-y-auto p-5">
        <Transition name="swap" mode="out-in">
          <div
            :key="
              startError
                ? 'start'
                : session?.state === 'done' || session?.state === 'error'
                  ? session.state
                  : step
                    ? `${step.kind}:${step.title}`
                    : 'boot'
            "
          >
            <p v-if="startError" class="rounded-xl bg-bad-soft px-3.5 py-2.5 text-sm text-bad">{{ startError }}</p>

            <template v-else-if="session?.state === 'done'">
              <div class="flex flex-col items-center py-3 text-center">
                <span class="icon-tile icon-tile-ok mb-3 h-12 w-12">
                  <CircleCheck :size="24" class="tick" />
                </span>
                <h3 class="text-base font-semibold text-ink">接入完成</h3>
                <p v-if="step?.kind === 'info'" class="mt-1 text-sm font-medium text-ink">{{ step.title }}</p>
                <p class="mt-1 text-sm leading-relaxed whitespace-pre-line text-mute">
                  {{
                    step?.kind === 'info' ? step.description : '已保存并启动。接下来建一条规则，告诉 Cat 用它做什么。'
                  }}
                </p>
              </div>
            </template>

            <template v-else-if="session?.state === 'error'">
              <div class="flex items-start gap-3 rounded-2xl border border-bad/30 bg-bad-soft p-4">
                <CircleX :size="20" class="tick mt-0.5 shrink-0 text-bad" />
                <div class="min-w-0">
                  <h3 class="text-sm font-semibold text-bad">接入失败</h3>
                  <p class="mt-1 text-xs leading-relaxed whitespace-pre-line text-ink">{{ session.error }}</p>
                </div>
              </div>
            </template>

            <template v-else-if="step">
              <h3 class="mb-1 text-base font-semibold text-ink">{{ step.title }}</h3>
              <p v-if="step.description" class="mb-3.5 text-sm leading-relaxed whitespace-pre-line text-mute">
                {{ step.description }}
              </p>
              <a v-if="step.url" :href="step.url" target="_blank" rel="noopener" class="btn mb-3.5">
                <ExternalLink :size="14" />打开链接
              </a>

              <div v-if="step.kind === 'progress'" class="h-2 overflow-hidden rounded-full bg-sunken">
                <div
                  v-if="(step.progress ?? -1) >= 0"
                  class="h-full rounded-full bg-accent transition-[width] duration-300 ease-glide"
                  :style="{ width: Math.round((step.progress || 0) * 100) + '%' }"
                />
                <div v-else class="bar-sweep h-full w-1/3 rounded-full bg-accent" />
              </div>
              <div v-else-if="step.kind === 'qrcode'" class="flex justify-center py-2">
                <div class="rounded-2xl border border-line bg-white p-3 shadow-sm">
                  <img :src="step.image || qr" alt="二维码" class="h-56 w-56" />
                </div>
              </div>
              <form v-else-if="step.kind === 'form'" @submit.prevent="answer(values)">
                <SchemaForm v-model="values" :schema="step.schema" />
                <button class="btn btn-primary mt-4 w-full py-2" :disabled="busy">继续</button>
              </form>
            </template>

            <div v-else class="flex items-center justify-center gap-2.5 py-10 text-sm text-mute">
              <LoaderCircle :size="16" class="spin text-accent" />正在启动接入向导…
            </div>
          </div>
        </Transition>
      </div>

      <footer class="flex justify-end gap-2 border-t border-line bg-sunken/35 px-5 py-3">
        <template v-if="step?.kind === 'confirm' && waiting">
          <button class="btn" :disabled="busy" @click="answer({ confirmed: false })">取消</button>
          <button
            class="btn"
            :class="step.danger ? 'btn-danger-solid' : 'btn-primary'"
            :disabled="busy"
            @click="answer({ confirmed: true })"
          >
            确认
          </button>
        </template>
        <template v-else-if="session?.state === 'done' && !instanceId">
          <button class="btn" @click="emit('close')">完成</button>
          <button class="btn btn-primary" @click="emit('rule')">用它建一条规则</button>
        </template>
        <button v-else-if="finished || startError" class="btn btn-primary" @click="emit('close')">完成</button>
        <button v-else class="btn" @click="cancel">取消接入</button>
      </footer>
    </section>
  </div>
</template>
