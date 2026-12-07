<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowUp,
  Check,
  FlaskConical,
  Plus,
  RotateCcw,
  Sparkles,
  Square,
  Trash2,
  X,
} from 'lucide-vue-next'
import { useHub } from '../../hub'
import {
  rememberedAssistInstance,
  saveAssistInstance,
  streamAssist,
  summarizeRuleDiff,
  visibleStreamText,
  type AssistMessage,
} from '../../assist'
import type { Plugin, Rule, TrialOutcome } from '../../types'

interface ChatItem {
  id: number
  role: 'user' | 'assistant'
  content: string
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
const canSend = computed(() => !busy.value && selectedInstance.value?.status === 'running')

const items = ref<ChatItem[]>([])
let seq = 1
const draftText = ref('')
const busy = ref(false)
const streamRaw = ref('')
const streamStatus = ref('')
const listEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLTextAreaElement | null>(null)
let aborter: AbortController | null = null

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
  })
}

function stop() {
  aborter?.abort()
  aborter = null
}

function clear() {
  stop()
  items.value = []
  streamRaw.value = ''
  streamStatus.value = ''
  nextTick(() => inputEl.value?.focus())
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
  streamStatus.value = '正在思考…'
  aborter = new AbortController()

  try {
    const res = await streamAssist(
      {
        instance: selectedId.value,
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
        if (ev.text) streamRaw.value = ev.text
        else if (ev.delta) streamRaw.value += ev.delta
        scrollBottom()
      },
      aborter.signal,
    )

    const item: ChatItem = {
      id: seq++,
      role: 'assistant',
      content: res.reply,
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
    if (e?.name === 'AbortError') {
      items.value.push({
        id: seq++,
        role: 'assistant',
        content: '已停止本次生成。',
        aborted: true,
      })
    } else {
      items.value.push({
        id: seq++,
        role: 'assistant',
        content: '',
        error: e?.message || String(e),
      })
    }
  } finally {
    busy.value = false
    aborter = null
    streamRaw.value = ''
    streamStatus.value = ''
    scrollBottom()
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    void send()
  }
}

const initialConsumed = ref(false)
watch(
  [() => props.initialPrompt, selectedId, () => selectedInstance.value?.status],
  ([prompt, inst, status]) => {
    if (prompt && inst && status === 'running' && !initialConsumed.value && !items.value.length) {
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
    <div class="mb-2.5 flex items-center gap-1.5 border-b border-line pb-2.5">
      <span class="glyph-sm"><Sparkles :size="14" /></span>
      <h3 class="mr-auto text-sm font-semibold">AI 规则助手</h3>
      <button v-if="items.length" class="btn btn-ghost px-1.5" title="清空对话" aria-label="清空对话" @click="clear">
        <Trash2 :size="14" />
      </button>
      <button class="btn btn-ghost px-1.5" title="收起（Esc）" aria-label="收起 AI 助手" @click="emit('close')">
        <X :size="14" />
      </button>
    </div>

    <div v-if="!aiInstances.length" class="flex flex-1 flex-col justify-center gap-4 px-1">
      <div class="space-y-1.5">
        <p class="text-sm font-medium">还没有可用的 AI 接入</p>
        <p class="text-xs leading-relaxed text-mute">
          接入一个大模型或本地 AI 后，就可以直接用自然语言起草、修改和排查规则。助手只会修改当前草稿，不会自动保存。
        </p>
      </div>
      <div v-if="aiPlugins.length" class="list">
        <button
          v-for="p in aiPlugins"
          :key="p.id"
          class="row link flex w-full cursor-pointer items-center gap-2.5 px-3 py-2.5 text-left"
          @click="emit('connect', p)"
        >
          <span class="min-w-0 flex-1">
            <span class="block text-sm font-medium">{{ p.name }}</span>
            <span class="block truncate text-xs text-mute">{{ p.description }}</span>
          </span>
          <span class="btn shrink-0 px-2 py-1 text-xs"><Plus :size="12" />接入</span>
        </button>
      </div>
      <p v-else class="text-xs text-mute">没有检测到支持对话的 AI 插件，请先到「接入」页安装并配置一个 AI 插件。</p>
    </div>

    <template v-else>
      <div class="mb-2.5 flex items-center gap-2">
        <select v-model="selectedId" class="input min-w-0 flex-1 !py-1 text-xs" aria-label="选择 AI 接入">
          <option v-for="inst in aiInstances" :key="inst.id" :value="inst.id">
            {{ inst.name }}{{ inst.status !== 'running' ? `（${inst.status === 'error' ? '异常' : '未运行'}）` : '' }}
          </option>
        </select>
        <span
          v-if="selectedInstance"
          class="dot shrink-0"
          :class="selectedInstance.status === 'running' ? 'ok' : selectedInstance.status === 'error' ? 'bad' : ''"
          :title="selectedInstance.error || selectedInstance.status"
        />
      </div>

      <div ref="listEl" class="min-h-0 flex-1 space-y-3 overflow-y-auto pr-0.5 pb-2">
        <div v-if="!items.length && !busy" class="space-y-3 pt-2">
          <p class="text-xs leading-relaxed text-mute">
            告诉我你想实现的自动化流程，或者想怎么修改当前画布。生成的改动只会写入草稿，确认后再保存。
          </p>
          <div class="space-y-1.5">
            <p class="text-[11px] font-medium text-faint">试试这样说</p>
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

        <div
          v-for="m in items"
          :key="m.id"
          class="flex flex-col gap-1.5"
          :class="m.role === 'user' ? 'items-end' : 'items-start'"
        >
          <div
            v-if="m.role === 'user'"
            class="max-w-[88%] rounded-xl rounded-br-sm bg-accent px-3 py-2 text-[13px] whitespace-pre-wrap text-accent-fg"
          >
            {{ m.content }}
          </div>

          <div v-else class="w-full space-y-2">
            <div v-if="m.error" class="rounded-lg border border-bad/35 bg-bad/8 px-3 py-2 text-xs text-bad">
              {{ m.error }}
            </div>
            <div
              v-else-if="m.content"
              class="rounded-xl rounded-bl-sm bg-sunken px-3 py-2 text-[13px] leading-relaxed whitespace-pre-wrap text-ink"
            >
              {{ m.content }}
            </div>

            <div
              v-if="m.warnings?.length"
              class="space-y-1 rounded-lg border border-warn/35 bg-warn/8 px-3 py-2 text-xs text-warn"
            >
              <div v-for="(w, idx) in m.warnings" :key="idx" class="flex items-start gap-1.5">
                <AlertTriangle :size="13" class="mt-0.5 shrink-0" />
                <span>{{ w }}</span>
              </div>
            </div>

            <div v-if="m.rule" class="proposal-card">
              <div class="flex items-center gap-2">
                <span class="min-w-0 flex-1 truncate text-xs font-semibold">{{ m.rule.name || '规则草稿' }}</span>
                <span v-if="m.repaired" class="chip text-[10.5px]">已自动修正</span>
                <span v-if="m.applied" class="inline-flex items-center gap-1 text-[11px] font-medium text-ok">
                  <Check :size="12" :stroke-width="2.5" />已应用
                </span>
              </div>
              <ul v-if="m.diff?.length" class="mt-1.5 space-y-0.5 text-[11.5px] text-mute">
                <li v-for="(line, i) in m.diff" :key="i">· {{ line }}</li>
              </ul>
              <div class="mt-2.5 flex items-center gap-1.5">
                <button
                  type="button"
                  class="btn flex-1 !py-1 text-xs"
                  :class="m.applied ? '' : 'btn-primary'"
                  @click="applyItem(m)"
                >
                  <template v-if="m.applied"><RotateCcw :size="12" />再次应用到画布</template>
                  <template v-else><Check :size="12" />应用到画布</template>
                </button>
                <button
                  v-if="m.applied"
                  type="button"
                  class="btn !px-2.5 !py-1 text-xs"
                  title="拿历史事件或模拟事件试运行"
                  @click="emit('tryRule')"
                >
                  <FlaskConical :size="12" />试运行
                </button>
              </div>
            </div>
          </div>
        </div>

        <div v-if="busy" class="w-full space-y-2">
          <div
            v-if="streamView.text"
            class="rounded-xl rounded-bl-sm bg-sunken px-3 py-2 text-[13px] leading-relaxed whitespace-pre-wrap text-ink"
          >
            {{ streamView.text }}
          </div>
          <div class="flex items-center gap-2 px-1 text-xs text-mute">
            <span class="spinner" />
            <span>{{ streamView.generatingRule ? '正在生成规则图…' : streamStatus || '正在思考…' }}</span>
          </div>
        </div>
      </div>

      <div class="mt-2 border-t border-line pt-2.5">
        <div
          v-if="trial"
          class="mb-2 flex items-start gap-2 rounded-lg border px-2.5 py-2 text-[11.5px]"
          :class="trialHasProblem ? 'border-bad/30 bg-bad/8 text-ink' : 'border-line bg-sunken text-mute'"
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
                class="inline-flex cursor-pointer items-center gap-1 rounded-md bg-accent-soft px-2 py-0.5 text-[11px] font-medium text-accent hover:opacity-85"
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
        <div class="composer">
          <textarea
            ref="inputEl"
            v-model="draftText"
            rows="2"
            class="composer-input"
            :disabled="busy || selectedInstance?.status !== 'running'"
            :placeholder="
              selectedInstance?.status !== 'running'
                ? '当前选中的 AI 接入未运行，请先启用或切换其他 AI'
                : '描述想要的规则，或如何修改当前草稿…'
            "
            @keydown="onKeydown"
          />
          <button
            v-if="busy"
            type="button"
            class="btn btn-danger !px-2.5 !py-1.5"
            title="停止生成"
            aria-label="停止生成"
            @click="stop"
          >
            <Square :size="13" />
          </button>
          <button
            v-else
            type="button"
            class="btn btn-primary !px-2.5 !py-1.5"
            :disabled="!draftText.trim() || selectedInstance?.status !== 'running'"
            title="发送（Enter）"
            aria-label="发送"
            @click="send()"
          >
            <ArrowUp :size="14" />
          </button>
        </div>
        <p class="mt-1.5 text-[11px] text-faint">Enter 发送 · Shift+Enter 换行 · 仅修改草稿，需手动保存</p>
      </div>
    </template>
  </div>
</template>

<style scoped>
.glyph-sm {
  display: flex;
  width: 24px;
  height: 24px;
  flex: none;
  align-items: center;
  justify-content: center;
  border-radius: 7px;
  background: var(--color-accent-soft);
  color: var(--color-accent);
}

.prompt-chip {
  display: block;
  width: 100%;
  padding: 7px 10px;
  border: 1px solid var(--color-line);
  border-radius: 9px;
  background: var(--color-surface);
  font-size: 12.5px;
  text-align: left;
  color: var(--color-ink);
  cursor: pointer;
  transition:
    border-color 0.12s,
    background-color 0.12s;
}
.prompt-chip:hover {
  border-color: color-mix(in srgb, var(--color-accent) 45%, var(--color-line));
  background: var(--color-sunken);
}
.prompt-chip:disabled {
  opacity: 0.45;
  cursor: default;
  pointer-events: none;
}

.proposal-card {
  padding: 10px 12px;
  border: 1px solid color-mix(in srgb, var(--color-accent) 28%, var(--color-line));
  border-radius: 10px;
  background: color-mix(in srgb, var(--color-accent-soft) 35%, var(--color-surface));
}

.composer {
  display: flex;
  align-items: flex-end;
  gap: 6px;
  padding: 6px 6px 6px 10px;
  border: 1px solid var(--color-line);
  border-radius: 10px;
  background: var(--color-surface);
  transition:
    border-color 0.12s,
    box-shadow 0.12s;
}
.composer:focus-within {
  border-color: var(--color-accent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--color-accent) 18%, transparent);
}
.composer-input {
  flex: 1;
  min-width: 0;
  max-height: 120px;
  resize: none;
  border: none;
  background: transparent;
  font-size: 13px;
  line-height: 1.45;
  color: var(--color-ink);
  outline: none;
}
.composer-input::placeholder {
  color: color-mix(in srgb, var(--color-mute) 60%, transparent);
}

.spinner {
  width: 12px;
  height: 12px;
  border: 1.5px solid var(--color-line);
  border-top-color: var(--color-accent);
  border-radius: 50%;
  animation: spin 0.75s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
