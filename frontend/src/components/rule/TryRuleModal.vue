<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { FlaskConical, Play, RotateCcw, ShieldCheck, X } from 'lucide-vue-next'
import { useHub, clock, summarize } from '../../hub'
import { post } from '../../api'
import { useOverlay } from '../../composables/useOverlay'
import { resolveEventActor } from '../../identities'
import { eventTitle } from '../../labels'
import { typesOf } from '../../graph'
import {
  buildSampleEvent,
  cloneHistoryEvent,
  defaultEventType,
  formatMockEvent,
  parseMockEventJson,
  readMockPayloadText,
  writeMockPayloadText,
} from '../../mockEvent'
import { useEditor } from '../../editor/context'
import type { Rule, Run, TrialOutcome } from '../../types'
import SegmentedControl from '../SegmentedControl.vue'
import SelectMenu from '../SelectMenu.vue'

const props = defineProps<{ buildRule: () => Rule }>()
const emit = defineEmits<{ done: [result: TrialOutcome]; close: [] }>()

const hub = useHub()
const { sourceInstances, triggers, allListening, eventsOf, scopedEvents, testEventId } = useEditor()

const panelEl = ref<HTMLElement | null>(null)
const titleId = useId()
const datalistId = useId()
useOverlay(panelEl, () => emit('close'))

const tryBusy = ref(false)
const tryMode = ref<'history' | 'mock'>(scopedEvents.value.length ? 'history' : 'mock')
const dryRun = ref(true)
const mockSource = ref('')
const mockType = ref('')
const mockJson = ref('')
const mockDirty = ref(false)

const mockEventTypes = computed(() => {
  const pluginId = hub.instanceOf(mockSource.value)?.plugin || ''
  const declared = pluginId ? eventsOf(pluginId) : []
  const trigTypes = triggers.value.flatMap((t) => typesOf(t)).filter((t) => t && !t.includes('*'))
  const seen = new Map<string, string>()
  for (const e of declared) seen.set(e.type, e.title)
  for (const t of trigTypes) if (!seen.has(t)) seen.set(t, t)
  if (mockType.value && !seen.has(mockType.value)) seen.set(mockType.value, mockType.value)
  return [...seen.entries()].map(([type, title]) => ({ type, title }))
})

const mockParsed = computed(() =>
  parseMockEventJson(mockJson.value, {
    source: mockSource.value,
    plugin: hub.instanceOf(mockSource.value)?.plugin || '',
    type: mockType.value,
  }),
)

const mockPayloadText = computed({
  get: () => readMockPayloadText(mockJson.value),
  set: (text: string) => {
    const next = writeMockPayloadText(mockJson.value, text)
    if (next !== null) {
      mockJson.value = next
      mockDirty.value = true
    }
  },
})

function resetMockSample(source = mockSource.value, type = mockType.value) {
  const pluginId = hub.instanceOf(source)?.plugin || ''
  const ev = buildSampleEvent(source, pluginId, type)
  mockSource.value = ev.source
  mockType.value = ev.type
  mockJson.value = formatMockEvent(ev)
  mockDirty.value = false
}

function initMockFromTrigger() {
  const t = triggers.value[0]
  const src = t?.sources[0] || allListening.value[0]?.id || sourceInstances.value[0]?.id || ''
  const pluginId = hub.instanceOf(src)?.plugin || ''
  const explicitType = t ? typesOf(t).find((x) => x && !x.includes('*')) : undefined
  const declaredType = pluginId ? eventsOf(pluginId)[0]?.type : undefined
  const type = explicitType || declaredType || defaultEventType(pluginId)
  resetMockSample(src, type)
}

onMounted(initMockFromTrigger)

function onMockSourceChange() {
  const pluginId = hub.instanceOf(mockSource.value)?.plugin || ''
  const declared = pluginId ? eventsOf(pluginId) : []
  if (declared.length && !declared.some((e) => e.type === mockType.value)) {
    mockType.value = declared[0].type
  } else if (!mockType.value) {
    mockType.value = defaultEventType(pluginId)
  }
  if (!mockDirty.value) {
    resetMockSample(mockSource.value, mockType.value)
    return
  }
  const parsed = mockParsed.value.event
  if (parsed) {
    parsed.source = mockSource.value
    if (pluginId) parsed.plugin = pluginId
    else delete parsed.plugin
    parsed.type = mockType.value
    mockJson.value = formatMockEvent(parsed)
  }
}

function onMockTypeChange() {
  if (!mockDirty.value) {
    resetMockSample(mockSource.value, mockType.value)
    return
  }
  const parsed = mockParsed.value.event
  if (parsed) {
    parsed.type = mockType.value
    mockJson.value = formatMockEvent(parsed)
  }
}

function cloneSelectedHistoryToMock() {
  const id = testEventId.value || scopedEvents.value[0]?.id
  const ev = hub.events.find((e) => e.id === id) || scopedEvents.value[0]
  if (!ev) return
  const cloned = cloneHistoryEvent(ev)
  mockSource.value = cloned.source
  mockType.value = cloned.type
  mockJson.value = formatMockEvent(cloned)
  mockDirty.value = true
  tryMode.value = 'mock'
}

const canTry = computed(() => {
  if (tryBusy.value) return false
  if (tryMode.value === 'history') return scopedEvents.value.length > 0
  return !mockParsed.value.error
})

async function tryOut() {
  const payload: Record<string, unknown> = {
    rule: props.buildRule(),
    dry_run: dryRun.value,
  }
  let testedEventId: string | undefined
  let testedEvent: TrialOutcome['event']
  if (tryMode.value === 'history') {
    const id = testEventId.value || scopedEvents.value[0]?.id
    if (!id) return hub.notify('还没有收到过可以用来试的事件', true)
    payload.event_id = id
    testedEventId = id
  } else {
    if (mockParsed.value.error || !mockParsed.value.event) {
      return hub.notify(mockParsed.value.error || '模拟事件格式不正确', true)
    }
    payload.event = mockParsed.value.event
    testedEvent = mockParsed.value.event
  }
  tryBusy.value = true
  try {
    const out = await hub.run(() => post<{ run: Run | null; error?: string }>('/rules/try', payload))
    if (out) emit('done', { ...out, event_id: testedEventId, event: testedEvent })
  } finally {
    tryBusy.value = false
  }
}
</script>

<template>
  <div class="scrim fixed inset-0 z-50 flex items-center justify-center p-4" @click.self="emit('close')">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
      class="pop flex max-h-[90vh] w-full max-w-lg flex-col overflow-hidden outline-none"
    >
      <header class="flex items-center justify-between border-b border-line px-5 py-3.5">
        <div class="flex items-center gap-2.5">
          <span class="icon-tile icon-tile-accent h-7 w-7 !rounded-lg"><FlaskConical :size="14" /></span>
          <h2 :id="titleId" class="text-[15.5px] font-semibold tracking-[-0.015em]">试运行</h2>
        </div>
        <button class="btn btn-ghost btn-icon" aria-label="关闭" @click="emit('close')"><X :size="16" /></button>
      </header>
      <div class="space-y-4 overflow-y-auto p-5">
        <SegmentedControl
          v-model="tryMode"
          full
          :options="[
            { value: 'history', label: '选择历史事件' },
            { value: 'mock', label: '模拟事件' },
          ]"
        />

        <Transition name="swap" mode="out-in">
          <div v-if="tryMode === 'history'" key="history" class="space-y-3.5">
            <p class="text-sm text-mute">拿一条收到过的历史事件，把这条规则现在的样子跑一遍，不用先保存。</p>
            <div v-if="scopedEvents.length" class="space-y-2">
              <label class="label">用哪个事件</label>
              <SelectMenu
                v-model="testEventId"
                aria-label="选择历史事件"
                :options="[
                  { value: '', label: '最近的一个' },
                  ...scopedEvents.map((e) => {
                    const who = resolveEventActor(e, hub.labels)
                    const whoText = who?.named ? `${who.display} · ` : ''
                    return {
                      value: e.id,
                      label: `${clock(e.time)} · ${eventTitle(hub.plugins, e)} · ${whoText}${summarize(e).slice(0, 50)}`,
                    }
                  }),
                ]"
              />
              <div class="flex justify-end">
                <button type="button" class="btn btn-ghost btn-sm" @click="cloneSelectedHistoryToMock">
                  基于当前历史事件修改
                </button>
              </div>
            </div>
            <div v-else class="rounded-2xl border border-dashed border-line bg-sunken/50 p-5 text-center">
              <p class="text-sm text-mute">触发节点选的接入还没有收到过事件。</p>
              <button type="button" class="btn btn-sm mt-3" @click="tryMode = 'mock'">改用模拟事件</button>
            </div>
          </div>

          <div v-else key="mock" class="space-y-3.5">
            <div class="grid grid-cols-2 gap-2.5">
              <div>
                <label class="label">来源接入</label>
                <SelectMenu
                  v-model="mockSource"
                  aria-label="来源接入"
                  :options="[
                    { value: '', label: '不指定（任意）' },
                    ...sourceInstances.map((inst) => ({ value: inst.id, label: inst.name || inst.id })),
                    ...(mockSource && !sourceInstances.some((i) => i.id === mockSource)
                      ? [{ value: mockSource, label: mockSource }]
                      : []),
                  ]"
                  @change="onMockSourceChange"
                />
              </div>
              <div>
                <label class="label">事件类型</label>
                <input
                  v-model="mockType"
                  class="input font-mono text-xs"
                  :list="datalistId"
                  placeholder="webhook.received"
                  @change="onMockTypeChange"
                />
                <datalist :id="datalistId">
                  <option v-for="et in mockEventTypes" :key="et.type" :value="et.type">{{ et.title }}</option>
                </datalist>
              </div>
            </div>

            <div>
              <label class="label">快捷内容（payload.text）</label>
              <input v-model="mockPayloadText" class="input" placeholder="输入测试消息内容，会自动同步到下方 JSON" />
            </div>

            <div>
              <div class="mb-1.5 flex items-center justify-between">
                <label class="label !mb-0">模拟事件 JSON</label>
                <button
                  type="button"
                  class="btn btn-ghost btn-sm"
                  title="按当前来源和事件类型重新生成示例"
                  @click="resetMockSample()"
                >
                  <RotateCcw :size="12" />重置示例
                </button>
              </div>
              <textarea
                v-model="mockJson"
                class="input font-mono text-xs leading-relaxed"
                rows="8"
                spellcheck="false"
                @input="mockDirty = true"
              />
              <p v-if="mockParsed.error" class="mt-1.5 text-xs text-bad">{{ mockParsed.error }}</p>
              <p v-else class="mt-1.5 text-xs text-mute">模拟事件仅用于本次试运行，不会写入事件历史。</p>
            </div>
          </div>
        </Transition>

        <div class="rounded-2xl border border-line bg-sunken/45 p-3.5">
          <label class="flex cursor-pointer items-center justify-between gap-3">
            <span class="flex items-start gap-2.5">
              <span
                class="icon-tile mt-0.5 h-7 w-7 !rounded-lg"
                :class="dryRun ? 'icon-tile-accent' : 'icon-tile-warn'"
              >
                <ShieldCheck v-if="dryRun" :size="14" />
                <Play v-else :size="14" />
              </span>
              <span>
                <span class="block text-sm font-medium text-ink">仅演练（不真实执行动作）</span>
                <span class="block text-xs text-mute">校验触发、条件分支与参数模板渲染，避免误发消息或请求</span>
              </span>
            </span>
            <input v-model="dryRun" type="checkbox" aria-label="仅演练（不真实执行动作）" />
          </label>
        </div>

        <p v-if="dryRun" class="rounded-xl bg-accent-soft px-3.5 py-2.5 text-xs leading-relaxed text-accent">
          演练模式：动作与模型判断不会真实调用，也不会写入运行记录；完成后点亮起节点可查看渲染后的参数。
        </p>
        <p v-else class="rounded-xl bg-warn-soft px-3.5 py-2.5 text-xs leading-relaxed text-warn">
          真实执行：动作会真的执行——消息会发出去，AI 会被调用，HTTP 请求和脚本会运行。
        </p>
      </div>
      <footer class="flex justify-end gap-2 border-t border-line bg-sunken/35 px-5 py-3">
        <button class="btn" @click="emit('close')">取消</button>
        <button class="btn btn-primary" :disabled="!canTry" @click="tryOut">
          <FlaskConical :size="14" />{{ tryBusy ? '运行中…' : '试运行' }}
        </button>
      </footer>
    </section>
  </div>
</template>
