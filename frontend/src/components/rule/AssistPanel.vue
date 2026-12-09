<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowRight,
  ArrowUp,
  Bot,
  Brain,
  Check,
  ChevronDown,
  FlaskConical,
  List,
  LoaderCircle,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Sparkles,
  Square,
  Trash2,
  Wrench,
  X,
} from 'lucide-vue-next'
import { get } from '../../api'
import { useHub } from '../../hub'
import {
  applyAssistStep,
  formatElapsed,
  rememberedAssistInstance,
  rememberedAssistModel,
  saveAssistInstance,
  saveAssistModel,
  streamAssist,
  summarizeRuleDiff,
  visibleStreamText,
  type AssistMessage,
  type AssistStep,
} from '../../assist'
import { iconForPlugin, tileForPlugin } from '../../pluginMeta'
import type { Plugin, Rule, TrialOutcome } from '../../types'
import SelectMenu, { type SelectOption } from '../SelectMenu.vue'

interface ChatItem {
  id: number
  role: 'user' | 'assistant'
  content: string
  thinking?: string
  steps?: AssistStep[]
  durationMs?: number
  processOpen?: boolean
  rule?: Rule
  baseSnapshot?: string
  diff?: string[]
  warnings?: string[]
  repaired?: boolean
  applied?: boolean
  aborted?: boolean
  error?: string
}

const props = defineProps<{
  buildRule: () => Rule
  trial: TrialOutcome | null
  trialText?: string
  initialPrompt?: string
  hasNodes: boolean
}>()

const emit = defineEmits<{
  close: []
  apply: [rule: Rule]
  tryRule: []
  clearTrial: []
  connect: [plugin: Plugin]
}>()

const hub = useHub()

const hasChat = (p?: Plugin) => !!p?.actions?.some((a) => a.name === 'chat')
const aiInstances = computed(() =>
  hub.instances
    .filter((i) => hasChat(hub.pluginOf(i.plugin)))
    .sort((a, b) => Number(b.status === 'running') - Number(a.status === 'running')),
)
const aiPlugins = computed(() => hub.plugins.filter((p) => !p.singleton && !p.default_instance && hasChat(p)))

const selectedId = ref('')
watch(
  aiInstances,
  (list) => {
    const ids = list.map((i) => i.id)
    if (!ids.includes(selectedId.value)) {
      selectedId.value = rememberedAssistInstance(ids)
    }
  },
  { immediate: true },
)
watch(selectedId, (id) => {
  if (id) saveAssistInstance(id)
})

const selectedInstance = computed(() => hub.instanceOf(selectedId.value))
const chatAction = computed(() =>
  hub.pluginOf(selectedInstance.value?.plugin || '')?.actions?.find((a) => a.name === 'chat'),
)
const modelSchema = computed(() => chatAction.value?.params?.properties?.model)
const hasModelField = computed(() => !!modelSchema.value)
const modelRequired = computed(
  () =>
    !!chatAction.value?.params?.required?.includes('model') &&
    !String(selectedInstance.value?.config?.model || '').trim(),
)
const modelPickable = computed(() => modelSchema.value?.['x-pick'] === 'option')

const selectedModel = ref('')
const rawModelOptions = ref<{ value: string; title?: string; note?: string }[]>([])
const modelLoading = ref(false)
const modelError = ref('')
const manualModelMode = ref(false)
const modelReloadTick = ref(0)

watch(
  selectedId,
  (id) => {
    selectedModel.value = rememberedAssistModel(id)
    manualModelMode.value = false
  },
  { immediate: true },
)
watch(selectedModel, (val) => {
  if (selectedId.value) saveAssistModel(selectedId.value, val)
})
watch(
  () => [selectedId.value, selectedInstance.value?.status, modelPickable.value, modelReloadTick.value] as const,
  ([id, status, pickable], _old, onCleanup) => {
    rawModelOptions.value = []
    modelError.value = ''
    modelLoading.value = false
    if (!id || !pickable || status !== 'running') return
    let current = true
    modelLoading.value = true
    onCleanup(() => {
      current = false
    })
    get<{ value: string; title?: string; note?: string }[]>(`/instances/${id}/options?action=chat&field=model`)
      .then((list) => {
        if (!current) return
        rawModelOptions.value = list || []
        if (modelRequired.value && !selectedModel.value.trim() && rawModelOptions.value.length > 0) {
          selectedModel.value = rawModelOptions.value[0].value
        }
      })
      .catch((e: Error) => {
        if (current) modelError.value = '没有取到模型列表：' + e.message
      })
      .finally(() => {
        if (current) modelLoading.value = false
      })
  },
  { immediate: true },
)

const modelSelectOptions = computed<SelectOption[]>(() => {
  const opts: SelectOption[] = []
  if (!modelRequired.value) {
    opts.push({ value: '', label: '默认模型（由接入决定）' })
  }
  const seen = new Set<string>(opts.map((o) => o.value))
  for (const o of rawModelOptions.value) {
    if (!o.value || seen.has(o.value)) continue
    seen.add(o.value)
    const label = o.title || o.value
    opts.push({
      value: o.value,
      label,
      note: o.note && o.note !== label ? o.note : undefined,
      title: o.note && o.note !== label ? `${label} (${o.note})` : label,
    })
  }
  const cur = selectedModel.value.trim()
  if (cur && !seen.has(cur)) {
    opts.push({ value: cur, label: cur })
  }
  return opts
})

const showModelSelect = computed(
  () => modelPickable.value && !manualModelMode.value && (rawModelOptions.value.length > 0 || modelLoading.value),
)

const canSend = computed(
  () =>
    !busy.value &&
    selectedInstance.value?.status === 'running' &&
    (!modelRequired.value || !!selectedModel.value.trim()),
)

const items = ref<ChatItem[]>([])
let seq = 1
const draftText = ref('')
const busy = ref(false)
const streamRaw = ref('')
const streamThinking = ref('')
const streamSteps = ref<AssistStep[]>([])
const streamStatus = ref('')
const streamProcessOpen = ref(true)
const streamElapsedMs = ref(0)
const listEl = ref<HTMLElement | null>(null)
const thinkingBoxEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLTextAreaElement | null>(null)
let aborter: AbortController | null = null
let elapsedTimer: number | null = null

const streamView = computed(() => visibleStreamText(streamRaw.value))

const trialHasProblem = computed(
  () =>
    !!props.trial &&
    (!!props.trial.error ||
      !props.trial.run ||
      props.trial.run.status === 'error' ||
      props.trial.run.steps.some((s) => !!s.error)),
)

const suggestions = computed(() => {
  const out: string[] = []
  if (trialHasProblem.value) {
    out.push('分析刚才试运行为什么没通过，并帮我修好')
  }
  if (!props.hasNodes) {
    out.push('每天 9 点把最新内容交给 AI 汇总并通知我')
    out.push('收到消息被 @ 时交给 AI 回复，忽略机器人消息')
    out.push('监控内容变化并按关键词过滤后通知我')
  } else {
    out.push('帮我检查这条规则的条件和模板有没有问题')
    out.push('给动作加上失败重试，并在失败时发出提醒')
    out.push('加一个条件节点，只在包含指定关键词时才继续')
  }
  return out.slice(0, 3)
})

function scrollBottom() {
  nextTick(() => {
    if (listEl.value) listEl.value.scrollTop = listEl.value.scrollHeight
    if (thinkingBoxEl.value) thinkingBoxEl.value.scrollTop = thinkingBoxEl.value.scrollHeight
  })
}

function stopTimer() {
  if (elapsedTimer !== null) {
    window.clearInterval(elapsedTimer)
    elapsedTimer = null
  }
}

function stop() {
  aborter?.abort()
  aborter = null
  stopTimer()
}

function clear() {
  stop()
  items.value = []
  streamRaw.value = ''
  streamThinking.value = ''
  streamSteps.value = []
  streamStatus.value = ''
  streamElapsedMs.value = 0
  nextTick(() => inputEl.value?.focus())
}

function finalizeSteps(steps: AssistStep[], errored = false): AssistStep[] {
  return steps.map((s) => (s.state === 'running' ? { ...s, state: errored ? 'error' : 'done' } : { ...s }))
}

function processSummary(item: ChatItem): string {
  const parts: string[] = []
  if (item.durationMs && item.durationMs > 0) {
    parts.push(`用时 ${formatElapsed(item.durationMs)}`)
  }
  if (item.steps?.length) {
    parts.push(`${item.steps.length} 个步骤`)
  }
  return parts.length ? `思考过程 · ${parts.join(' · ')}` : '思考过程'
}

function applyItem(item: ChatItem) {
  if (!item.rule) return
  emit('apply', JSON.parse(JSON.stringify(item.rule)))
  for (const x of items.value) x.applied = false
  item.applied = true
}

function effectiveRuleContext(before: Rule, beforeSnapshot: string): Rule {
  for (let i = items.value.length - 1; i >= 0; i--) {
    const m = items.value[i]
    if (m.rule) {
      if (!m.applied && m.baseSnapshot === beforeSnapshot) return m.rule
      break
    }
  }
  return before
}

async function send(text?: string, autoApply = false) {
  const content = (text ?? draftText.value).trim()
  if (!content || !canSend.value) return
  if (text === undefined) draftText.value = ''

  const before = props.buildRule()
  const beforeSnapshot = JSON.stringify(before)
  const contextRule = effectiveRuleContext(before, beforeSnapshot)
  items.value.push({ id: seq++, role: 'user', content })
  scrollBottom()

  const history: AssistMessage[] = items.value
    .filter((m) => !m.error && !m.aborted)
    .map((m) => ({ role: m.role, content: m.content }))

  busy.value = true
  streamRaw.value = ''
  streamThinking.value = ''
  streamSteps.value = []
  streamStatus.value = '正在思考…'
  streamProcessOpen.value = true
  const startedAt = Date.now()
  streamElapsedMs.value = 0
  stopTimer()
  elapsedTimer = window.setInterval(() => {
    streamElapsedMs.value = Date.now() - startedAt
  }, 500)
  aborter = new AbortController()

  try {
    const res = await streamAssist(
      {
        instance: selectedId.value,
        model: selectedModel.value.trim() || undefined,
        messages: history,
        rule: contextRule,
        trial: props.trial
          ? {
              event_id: props.trial.event_id,
              event: props.trial.event,
              error: props.trial.error,
              run: props.trial.run,
            }
          : undefined,
      },
      (ev) => {
        if (ev.message) streamStatus.value = ev.message
        if (ev.thinking) streamThinking.value = ev.thinking
        else if (ev.thinking_delta) streamThinking.value += ev.thinking_delta
        if (ev.phase === 'validating' || ev.phase === 'repairing') {
          if (streamSteps.value.some((s) => s.id === 'assist:rule' && s.state === 'running')) {
            streamSteps.value = applyAssistStep(streamSteps.value, {
              id: 'assist:rule',
              state: 'done',
            })
          }
        }
        if (ev.step) streamSteps.value = applyAssistStep(streamSteps.value, ev.step)
        if (ev.text) streamRaw.value = ev.text
        else if (ev.delta) streamRaw.value += ev.delta
        if (
          ev.phase !== 'validating' &&
          ev.phase !== 'repairing' &&
          visibleStreamText(streamRaw.value).generatingRule
        ) {
          streamSteps.value = applyAssistStep(streamSteps.value, {
            id: 'assist:rule',
            kind: 'status',
            title: '构建规则图结构',
            state: 'running',
          })
        }
        scrollBottom()
      },
      aborter.signal,
    )

    const elapsed = Date.now() - startedAt
    const steps = finalizeSteps(streamSteps.value)
    const thinking = streamThinking.value.trim() || undefined
    const item: ChatItem = {
      id: seq++,
      role: 'assistant',
      content: res.reply,
      thinking,
      steps: steps.length ? steps : undefined,
      durationMs: elapsed,
      processOpen: false,
      rule: res.rule,
      baseSnapshot: res.rule ? beforeSnapshot : undefined,
      diff: res.rule ? summarizeRuleDiff(props.hasNodes ? before : null, res.rule) : undefined,
      warnings: res.warnings,
      repaired: res.repaired,
    }
    items.value.push(item)
    if (autoApply && item.rule) {
      applyItem(item)
    }
  } catch (e: any) {
    const elapsed = Date.now() - startedAt
    const steps = finalizeSteps(streamSteps.value, e?.name !== 'AbortError')
    const thinking = streamThinking.value.trim() || undefined
    if (e?.name === 'AbortError') {
      items.value.push({
        id: seq++,
        role: 'assistant',
        content: '已停止本次生成。',
        thinking,
        steps: steps.length ? steps : undefined,
        durationMs: elapsed,
        processOpen: false,
        aborted: true,
      })
    } else {
      items.value.push({
        id: seq++,
        role: 'assistant',
        content: '',
        thinking,
        steps: steps.length ? steps : undefined,
        durationMs: elapsed,
        processOpen: false,
        error: e?.message || String(e),
      })
    }
  } finally {
    stopTimer()
    busy.value = false
    aborter = null
    streamRaw.value = ''
    streamThinking.value = ''
    streamSteps.value = []
    streamStatus.value = ''
    streamElapsedMs.value = 0
    scrollBottom()
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
    e.preventDefault()
    void send()
  }
}

const initialConsumed = ref(false)
watch(
  [() => props.initialPrompt, selectedId, () => selectedInstance.value?.status, selectedModel, modelRequired],
  ([prompt, inst, status, model, reqModel]) => {
    if (
      prompt &&
      inst &&
      status === 'running' &&
      (!reqModel || !!model.trim()) &&
      !initialConsumed.value &&
      !items.value.length
    ) {
      initialConsumed.value = true
      void send(prompt, true)
    }
  },
  { immediate: true },
)

function focusInput() {
  nextTick(() => inputEl.value?.focus())
}

defineExpose({ focusInput, send })

onBeforeUnmount(() => stop())
</script>

<template>
  <div class="flex h-full flex-col">
    <div class="mb-3 flex items-center gap-2 border-b border-line pb-3">
      <span class="icon-tile icon-tile-ai h-7 w-7 !rounded-lg">
        <Sparkles :size="14" />
      </span>
      <div class="mr-auto min-w-0">
        <h3 class="text-[14.5px] leading-tight font-semibold tracking-[-0.015em]">AI 规则助手</h3>
      </div>
      <button
        v-if="items.length"
        class="btn btn-ghost btn-icon !h-7 !w-7"
        title="清空对话"
        aria-label="清空对话"
        @click="clear"
      >
        <Trash2 :size="14" />
      </button>
      <button
        class="btn btn-ghost btn-icon !h-7 !w-7"
        title="收起（Esc）"
        aria-label="收起 AI 助手"
        @click="emit('close')"
      >
        <X :size="14" />
      </button>
    </div>

    <div v-if="!aiInstances.length" class="flex flex-1 flex-col items-center justify-center gap-4 px-3 text-center">
      <span class="icon-tile icon-tile-ai h-12 w-12"><Bot :size="22" /></span>
      <div class="space-y-1.5">
        <p class="text-sm font-semibold text-ink">还没有可用的 AI 接入</p>
        <p class="text-xs leading-relaxed text-mute">
          接入一个大模型或本地 AI 后，就可以直接用自然语言起草、修改和排查规则。助手只会修改当前草稿，不会自动保存。
        </p>
      </div>
      <div v-if="aiPlugins.length" class="list w-full text-left">
        <button
          v-for="p in aiPlugins"
          :key="p.id"
          class="row link flex w-full cursor-pointer items-center gap-3 px-3.5 py-2.5 text-left"
          @click="emit('connect', p)"
        >
          <span class="icon-tile h-8 w-8" :class="tileForPlugin(p)">
            <component :is="iconForPlugin(p)" :size="15" />
          </span>
          <span class="min-w-0 flex-1">
            <span class="block text-sm font-medium text-ink">{{ p.name }}</span>
            <span class="block truncate text-xs text-mute">{{ p.description }}</span>
          </span>
          <span class="btn btn-sm shrink-0"><Plus :size="12" />接入</span>
        </button>
      </div>
      <div v-else class="flex flex-col items-center gap-3">
        <p class="text-xs leading-relaxed text-mute">
          当前没有检测到支持对话的 AI 插件，请先到「接入」页安装并配置一个 AI 插件。
        </p>
        <RouterLink to="/connections" class="btn btn-primary btn-sm"> 前往接入页<ArrowRight :size="13" /> </RouterLink>
      </div>
    </div>

    <template v-else>
      <div class="mb-2 flex items-center gap-2">
        <SelectMenu
          v-model="selectedId"
          size="xs"
          class="min-w-0 flex-1"
          aria-label="选择 AI 接入"
          :options="
            aiInstances.map((inst) => ({
              value: inst.id,
              label:
                inst.name + (inst.status !== 'running' ? `（${inst.status === 'error' ? '异常' : '未运行'}）` : ''),
            }))
          "
        />
        <span
          v-if="selectedInstance"
          class="dot shrink-0"
          :class="selectedInstance.status === 'running' ? 'ok live' : selectedInstance.status === 'error' ? 'bad' : ''"
          :title="selectedInstance.error || selectedInstance.status"
        />
      </div>
      <div v-if="hasModelField" class="mb-3 space-y-1">
        <div class="flex items-center gap-1.5">
          <template v-if="showModelSelect">
            <SelectMenu
              v-model="selectedModel"
              size="xs"
              class="min-w-0 flex-1"
              searchable
              search-placeholder="搜索模型…"
              aria-label="选择模型"
              :disabled="modelLoading && !rawModelOptions.length"
              :placeholder="
                modelLoading ? '正在加载模型列表…' : modelRequired ? '选择模型（必填）' : '默认模型（由接入决定）'
              "
              :options="modelSelectOptions"
            />
            <button
              type="button"
              class="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-mute transition-colors hover:bg-[var(--hover)] hover:text-accent"
              title="手动输入模型"
              aria-label="手动输入模型"
              @click="manualModelMode = true"
            >
              <Pencil :size="12.5" />
            </button>
          </template>
          <template v-else>
            <input
              v-model="selectedModel"
              class="input min-w-0 flex-1 !py-1.5 text-xs"
              :placeholder="modelRequired ? '填写或选择模型（必填）' : '模型（可选，留空使用默认）'"
              aria-label="模型"
            />
            <button
              v-if="modelPickable && rawModelOptions.length"
              type="button"
              class="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-mute transition-colors hover:bg-[var(--hover)] hover:text-accent"
              title="从下拉列表选择模型"
              aria-label="从下拉列表选择模型"
              @click="manualModelMode = false"
            >
              <List :size="13" />
            </button>
            <button
              v-else-if="modelPickable && selectedInstance?.status === 'running'"
              type="button"
              class="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-mute transition-colors hover:bg-[var(--hover)] hover:text-accent"
              title="重新加载模型列表"
              aria-label="重新加载模型列表"
              @click="modelReloadTick++"
            >
              <RefreshCw :size="12.5" :class="{ spin: modelLoading }" />
            </button>
          </template>
        </div>
        <p v-if="modelError && !showModelSelect" class="truncate px-0.5 text-[11px] text-mute" :title="modelError">
          {{ modelError }}
        </p>
      </div>

      <div ref="listEl" class="min-h-0 flex-1 overflow-y-auto pr-0.5 pb-2">
        <Transition name="swap" mode="out-in">
          <div v-if="!items.length && !busy" key="empty" class="space-y-3 pt-1">
            <div class="rounded-2xl border border-line bg-sunken/50 p-3.5">
              <p class="text-xs leading-relaxed text-mute">
                告诉我你想实现的自动化流程，或者想怎么修改当前画布。生成的改动只会写入草稿，确认后再保存。
              </p>
            </div>
            <div class="space-y-1.5">
              <p class="section-title px-1">试试这样说</p>
              <button
                v-for="s in suggestions"
                :key="s"
                type="button"
                class="prompt-chip"
                :disabled="!canSend"
                @click="send(s)"
              >
                {{ s }}
              </button>
            </div>
          </div>

          <div v-else key="chat" class="space-y-3">
            <TransitionGroup name="item" tag="div" class="space-y-3">
              <div
                v-for="m in items"
                :key="m.id"
                class="flex flex-col gap-1.5"
                :class="m.role === 'user' ? 'items-end' : 'items-start'"
              >
                <div
                  v-if="m.role === 'user'"
                  class="max-w-[88%] rounded-2xl rounded-br-sm bg-accent px-3.5 py-2 text-[13px] leading-relaxed whitespace-pre-wrap text-accent-fg shadow-xs"
                >
                  {{ m.content }}
                </div>

                <div v-else class="w-full space-y-2">
                  <div v-if="m.steps?.length || m.thinking" class="process-card">
                    <button
                      type="button"
                      class="flex w-full cursor-pointer items-center gap-1.5 px-3 py-2 text-left text-[11.5px] text-mute transition-colors hover:text-ink"
                      @click="m.processOpen = !m.processOpen"
                    >
                      <Brain :size="12.5" class="shrink-0 text-ai" />
                      <span class="min-w-0 flex-1 truncate">{{ processSummary(m) }}</span>
                      <ChevronDown
                        :size="13"
                        class="shrink-0 text-faint transition-transform duration-150"
                        :class="{ 'rotate-180': m.processOpen }"
                      />
                    </button>
                    <div v-if="m.processOpen" class="space-y-2 border-t border-line/60 px-3 py-2.5">
                      <ul v-if="m.steps?.length" class="space-y-1.5">
                        <li v-for="(st, si) in m.steps" :key="st.id || si" class="flex items-start gap-2 text-[11.5px]">
                          <AlertTriangle v-if="st.state === 'error'" :size="12" class="mt-0.5 shrink-0 text-bad" />
                          <Wrench v-else-if="st.kind === 'tool'" :size="12" class="mt-0.5 shrink-0 text-ok" />
                          <Brain v-else-if="st.kind === 'thinking'" :size="12" class="mt-0.5 shrink-0 text-ai" />
                          <Check v-else :size="12" class="mt-0.5 shrink-0 text-ok" />
                          <div class="min-w-0 flex-1">
                            <span class="text-ink/90">{{ st.title }}</span>
                            <span v-if="st.detail" class="ml-1.5 font-mono text-[10.5px] text-mute">{{
                              st.detail
                            }}</span>
                          </div>
                        </li>
                      </ul>
                      <div
                        v-if="m.thinking"
                        class="max-h-40 overflow-y-auto rounded-lg border border-line/60 bg-surface/60 px-2.5 py-2 text-[11.5px] leading-relaxed whitespace-pre-wrap text-mute"
                      >
                        {{ m.thinking }}
                      </div>
                    </div>
                  </div>
                  <div
                    v-if="m.error"
                    class="rounded-xl border border-bad/30 bg-bad-soft px-3.5 py-2.5 text-xs text-bad"
                  >
                    {{ m.error }}
                  </div>
                  <div
                    v-else-if="m.content"
                    class="rounded-2xl rounded-bl-sm border border-line/70 bg-sunken/75 px-3.5 py-2.5 text-[13px] leading-relaxed whitespace-pre-wrap text-ink"
                  >
                    {{ m.content }}
                  </div>

                  <div
                    v-if="m.warnings?.length"
                    class="space-y-1 rounded-xl border border-warn/30 bg-warn-soft px-3.5 py-2.5 text-xs text-warn"
                  >
                    <div v-for="(w, idx) in m.warnings" :key="idx" class="flex items-start gap-1.5">
                      <AlertTriangle :size="13" class="mt-0.5 shrink-0" />
                      <span>{{ w }}</span>
                    </div>
                  </div>

                  <div v-if="m.rule" class="proposal-card">
                    <div class="flex items-center gap-2">
                      <span class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{{
                        m.rule.name || '规则草稿'
                      }}</span>
                      <span v-if="m.repaired" class="pill pill-accent !px-2 !py-0 !text-[10.5px]">已自动修正</span>
                      <span v-if="m.applied" class="pill pill-ok !px-2 !py-0 !text-[10.5px]">
                        <Check :size="11" :stroke-width="2.6" />已应用
                      </span>
                    </div>
                    <ul v-if="m.diff?.length" class="mt-2 space-y-1 text-[11.5px] text-mute">
                      <li v-for="(line, i) in m.diff" :key="i" class="flex items-start gap-1.5">
                        <span class="mt-1.5 h-1 w-1 shrink-0 rounded-full bg-ai/70" />
                        <span>{{ line }}</span>
                      </li>
                    </ul>
                    <div class="mt-3 flex items-center gap-1.5">
                      <button
                        type="button"
                        class="btn btn-sm flex-1"
                        :class="m.applied ? '' : 'btn-ai'"
                        @click="applyItem(m)"
                      >
                        <template v-if="m.applied"><RotateCcw :size="12" />再次应用到画布</template>
                        <template v-else><Check :size="12" />应用到画布</template>
                      </button>
                      <button
                        v-if="m.applied"
                        type="button"
                        class="btn btn-sm"
                        title="拿历史事件或模拟事件试运行"
                        @click="emit('tryRule')"
                      >
                        <FlaskConical :size="12" />试运行
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </TransitionGroup>

            <div v-if="busy" class="w-full space-y-2">
              <div class="process-card process-card-live">
                <button
                  type="button"
                  class="flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left text-xs text-ink"
                  @click="streamProcessOpen = !streamProcessOpen"
                >
                  <LoaderCircle :size="13.5" class="spin shrink-0 text-ai" />
                  <span class="min-w-0 flex-1 truncate font-medium">
                    {{ streamView.generatingRule ? '正在构建规则图…' : streamStatus || '正在思考…' }}
                  </span>
                  <span v-if="streamElapsedMs >= 1000" class="shrink-0 font-mono text-[11px] text-faint">
                    {{ formatElapsed(streamElapsedMs) }}
                  </span>
                  <ChevronDown
                    v-if="streamSteps.length || streamThinking"
                    :size="13"
                    class="shrink-0 text-faint transition-transform duration-150"
                    :class="{ 'rotate-180': streamProcessOpen }"
                  />
                </button>
                <div
                  v-if="streamProcessOpen && (streamSteps.length || streamThinking)"
                  class="space-y-2 border-t border-line/60 px-3 py-2.5"
                >
                  <ul v-if="streamSteps.length" class="space-y-1.5">
                    <li v-for="(st, si) in streamSteps" :key="st.id || si" class="flex items-start gap-2 text-[11.5px]">
                      <LoaderCircle v-if="st.state === 'running'" :size="12" class="spin mt-0.5 shrink-0 text-ai" />
                      <AlertTriangle v-else-if="st.state === 'error'" :size="12" class="mt-0.5 shrink-0 text-bad" />
                      <Wrench v-else-if="st.kind === 'tool'" :size="12" class="mt-0.5 shrink-0 text-ok" />
                      <Brain v-else-if="st.kind === 'thinking'" :size="12" class="mt-0.5 shrink-0 text-ai" />
                      <Check v-else :size="12" class="mt-0.5 shrink-0 text-ok" />
                      <div class="min-w-0 flex-1">
                        <span :class="st.state === 'running' ? 'font-medium text-ink' : 'text-mute'">{{
                          st.title
                        }}</span>
                        <span v-if="st.detail" class="ml-1.5 font-mono text-[10.5px] text-faint">{{ st.detail }}</span>
                      </div>
                    </li>
                  </ul>
                  <div
                    v-if="streamThinking"
                    ref="thinkingBoxEl"
                    class="max-h-36 overflow-y-auto rounded-lg border border-line/60 bg-surface/60 px-2.5 py-2 text-[11.5px] leading-relaxed whitespace-pre-wrap text-mute"
                  >
                    {{ streamThinking }}<span class="stream-caret" aria-hidden="true" />
                  </div>
                </div>
              </div>
              <div
                v-if="streamView.text"
                class="rounded-2xl rounded-bl-sm border border-line/70 bg-sunken/75 px-3.5 py-2.5 text-[13px] leading-relaxed whitespace-pre-wrap text-ink"
              >
                {{ streamView.text }}<span class="stream-caret" aria-hidden="true" />
              </div>
            </div>
          </div>
        </Transition>
      </div>

      <div class="mt-2 border-t border-line pt-3">
        <div
          v-if="trial"
          class="mb-2.5 flex items-start gap-2 rounded-xl border px-3 py-2 text-[11.5px]"
          :class="trialHasProblem ? 'border-bad/30 bg-bad-soft text-ink' : 'border-line bg-sunken/70 text-mute'"
        >
          <span
            class="dot mt-1 !h-1.5 !w-1.5 shrink-0"
            :class="trialHasProblem ? 'bad' : trial.run?.dry_run ? 'dry' : 'ok'"
          />
          <div class="min-w-0 flex-1 space-y-1.5">
            <p class="leading-snug">{{ trialText || '将自动附带当前试运行结果作为参考' }}</p>
            <div v-if="trialHasProblem && canSend" class="flex items-center gap-2">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-ai-soft px-2 py-0.5 text-[11px] font-medium text-ai transition-opacity hover:opacity-85"
                @click="send('分析刚才试运行为什么没通过，并帮我修好')"
              >
                <Sparkles :size="11" />分析并修复
              </button>
            </div>
          </div>
          <button
            type="button"
            class="shrink-0 cursor-pointer text-mute hover:text-ink"
            aria-label="清除试运行结果"
            @click="emit('clearTrial')"
          >
            <X :size="13" />
          </button>
        </div>

        <div class="composer ai-aura">
          <textarea
            ref="inputEl"
            v-model="draftText"
            rows="2"
            class="composer-input"
            :disabled="!canSend"
            :placeholder="
              selectedInstance?.status !== 'running'
                ? '当前选中的 AI 接入未运行，请先启用或切换其他 AI'
                : modelRequired && !selectedModel.trim()
                  ? '请先在上方选择或填写模型'
                  : '描述想要的规则，或如何修改当前草稿…'
            "
            @keydown="onKeydown"
          />
          <button
            v-if="busy"
            type="button"
            class="btn btn-danger btn-icon !h-8 !w-8 !rounded-xl"
            title="停止生成"
            aria-label="停止生成"
            @click="stop"
          >
            <Square :size="13" />
          </button>
          <button
            v-else
            type="button"
            class="btn btn-ai btn-icon !h-8 !w-8 !rounded-xl"
            :disabled="!draftText.trim() || !canSend"
            title="发送（Enter）"
            aria-label="发送"
            @click="send()"
          >
            <ArrowUp :size="15" />
          </button>
        </div>
        <p class="mt-1.5 text-[11px] text-faint">Enter 发送 · Shift+Enter 换行 · 仅修改草稿，需手动保存</p>
      </div>
    </template>
  </div>
</template>

<style scoped>
.prompt-chip {
  display: block;
  width: 100%;
  padding: 8px 11px;
  border: 1px solid var(--color-line);
  border-radius: 11px;
  background: var(--color-surface);
  font-size: 12.5px;
  text-align: left;
  color: var(--color-ink);
  cursor: pointer;
  transition:
    border-color 0.16s var(--ease-smooth),
    background-color 0.16s var(--ease-smooth),
    transform 0.14s var(--ease-spring);
}
.prompt-chip:hover {
  border-color: color-mix(in srgb, var(--color-ai) 45%, var(--color-line));
  background: var(--color-sunken);
  transform: translateX(2px);
}
.prompt-chip:disabled {
  opacity: 0.45;
  cursor: default;
  pointer-events: none;
}

.proposal-card {
  padding: 12px;
  border: 1px solid color-mix(in srgb, var(--color-ai) 28%, var(--color-line));
  border-radius: 14px;
  background: linear-gradient(
    145deg,
    color-mix(in srgb, var(--color-ai-soft) 45%, var(--color-surface)),
    var(--color-surface)
  );
  box-shadow: var(--card-edge);
}

.process-card {
  overflow: hidden;
  border: 1px solid color-mix(in srgb, var(--color-line) 85%, transparent);
  border-radius: 12px;
  background: color-mix(in srgb, var(--color-sunken) 55%, transparent);
}
.process-card-live {
  border-color: color-mix(in srgb, var(--color-ai) 28%, var(--color-line));
  background: color-mix(in srgb, var(--color-ai-soft) 24%, var(--color-sunken));
}

.composer {
  display: flex;
  align-items: flex-end;
  gap: 8px;
  padding: 7px 7px 7px 12px;
  border-radius: 14px;
}
.composer-input {
  flex: 1;
  min-width: 0;
  max-height: 120px;
  resize: none;
  border: none;
  background: transparent;
  font-size: 13px;
  line-height: 1.5;
  color: var(--color-ink);
  outline: none;
}
.composer-input::placeholder {
  color: var(--color-faint);
}
</style>
