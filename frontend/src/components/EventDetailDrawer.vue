<script setup lang="ts">
import { computed, ref } from 'vue'
import { Check, Plus, RotateCcw, Square, Workflow, X } from 'lucide-vue-next'
import { useHub, clock, summarize } from '../hub'
import { post } from '../api'
import type { ApprovalRequest, HubEvent, Run, StepResult } from '../types'
import { eventTitle } from '../labels'
import { formatTokens, stepTokens, tokenBreakdown } from '../metrics'
import {
  blobURL,
  formatBytes,
  resumedLabel,
  runDuration as duration,
  runStatusDot as statusDot,
  runStatusText as statusText,
} from '../runMeta'
import Drawer from './Drawer.vue'
import JsonView from './JsonView.vue'

const props = defineProps<{
  event: HubEvent
  runs: Run[]
  approvalComments: Record<string, string>
  deciding: Record<string, boolean>
}>()
const emit = defineEmits<{
  close: []
  view: [run: Run]
  decide: [req: ApprovalRequest, decision: 'approve' | 'reject']
}>()

const hub = useHub()
const replaying = ref(false)
const cancelling = ref<Record<string, boolean>>({})

const approvalById = computed(() => new Map(hub.approvals.map((a) => [a.id, a])))
const approvalStatusText: Record<ApprovalRequest['status'], string> = {
  pending: '待人工确认',
  approved: '已同意',
  rejected: '已拒绝',
  expired: '已超时',
}

function approvalOfStep(s: StepResult): ApprovalRequest | undefined {
  const id = typeof s.output?.approval_id === 'string' ? s.output.approval_id : ''
  return id ? approvalById.value.get(id) : undefined
}

function heldDot(s: StepResult): string {
  if (s.error) return 'bad'
  if (s.held) {
    if (s.instance === 'approval') {
      const ap = approvalOfStep(s)
      if (!ap || ap.status === 'pending') return 'warn'
      return ap.status === 'approved' ? 'ok' : ''
    }
    if (s.instance === 'delay' || s.instance === 'collect') return 'warn'
  }
  return 'ok'
}

function stepTitle(s: StepResult): string {
  if (s.action === 'condition' && !s.instance) return '条件'
  if (s.action === 'loop' && !s.instance) return '循环'
  const action = hub.pluginOf(hub.instanceOf(s.instance)?.plugin || '')?.actions?.find((a) => a.name === s.action)
  return `${hub.instanceName(s.instance)} · ${action?.title || s.action}`
}

function stepText(s: StepResult): string {
  return typeof s.output?.text === 'string' ? s.output.text : ''
}

const enrichedRuns = computed(() =>
  props.runs.map((r) => ({
    run: r,
    steps: (r.steps || []).map((s) => ({
      step: s,
      tokens: stepTokens(s),
      text: stepText(s),
      approval: s.held && s.instance === 'approval' ? approvalOfStep(s) : undefined,
      dot: s.running ? 'warn' : heldDot(s),
    })),
  })),
)

function onApprovalKeydown(e: KeyboardEvent, req: ApprovalRequest) {
  if (e.isComposing || e.key !== 'Enter' || !(e.metaKey || e.ctrlKey)) return
  e.preventDefault()
  emit('decide', req, 'approve')
}

async function replay() {
  if (replaying.value) return
  replaying.value = true
  try {
    const out = await hub.run(() => post<{ matched: number }>(`/events/${props.event.id}/replay`))
    if (out) hub.notify(out.matched ? `已重放，触发了 ${out.matched} 条规则` : '已重放，没有规则被触发')
  } finally {
    replaying.value = false
  }
}

async function cancelRun(r: Run) {
  if (cancelling.value[r.id]) return
  cancelling.value = { ...cancelling.value, [r.id]: true }
  try {
    await post(`/runs/${encodeURIComponent(r.id)}/cancel`)
  } catch (e: any) {
    hub.notify(e.message || '停止失败', true)
  } finally {
    const next = { ...cancelling.value }
    delete next[r.id]
    cancelling.value = next
  }
}
</script>

<template>
  <Drawer :title="eventTitle(hub.plugins, event)" wide @close="emit('close')">
    <template #actions>
      <button class="btn" :disabled="replaying" title="把这个事件再交给规则处理一遍" @click="replay">
        <RotateCcw :size="14" :class="{ spin: replaying }" />{{ replaying ? '重放中…' : '重放' }}
      </button>
    </template>
    <dl class="mb-4 grid grid-cols-[5rem_1fr] gap-y-1.5 text-sm">
      <dt class="text-mute">时间</dt>
      <dd>{{ new Date(event.time).toLocaleString() }}</dd>
      <dt class="text-mute">来自</dt>
      <dd>{{ hub.instanceName(event.source) }}</dd>
      <template v-if="event.actor">
        <dt class="text-mute">发送者</dt>
        <dd>
          {{ event.actor.name || event.actor.id }} <span class="chip ml-1">{{ event.actor.id }}</span>
        </dd>
      </template>
      <template v-if="event.conversation">
        <dt class="text-mute">会话</dt>
        <dd>
          {{ event.conversation.name || event.conversation.id }}
          <span v-if="event.conversation.name" class="chip ml-1">{{ event.conversation.id }}</span>
        </dd>
      </template>
      <template v-if="summarize(event) && typeof event.payload.text === 'string'">
        <dt class="text-mute">内容</dt>
        <dd class="whitespace-pre-wrap">{{ event.payload.text }}</dd>
      </template>
      <template v-if="Array.isArray(event.payload?.attachments) && event.payload.attachments.length">
        <dt class="text-mute">附件</dt>
        <dd class="flex flex-col gap-2">
          <div
            v-for="(att, idx) in event.payload.attachments"
            :key="att?.rel || att?.path || idx"
            class="flex flex-col gap-1"
          >
            <a
              v-if="att?.rel && (att.kind === 'image' || String(att.mime || att.type || '').startsWith('image/'))"
              :href="blobURL(att.rel)"
              target="_blank"
              rel="noopener"
              class="inline-block w-fit overflow-hidden rounded border border-line bg-black/20"
            >
              <img :src="blobURL(att.rel)" :alt="att.name || 'image'" class="max-h-48 max-w-full object-contain" />
            </a>
            <div class="flex flex-wrap items-center gap-2 text-xs">
              <a
                v-if="att?.rel"
                :href="blobURL(att.rel)"
                :download="att.name || undefined"
                target="_blank"
                rel="noopener"
                class="inline-flex items-center gap-1.5 rounded border border-line px-2 py-0.5 text-ink hover:border-mute"
              >
                <span>{{ att.name || '附件' }}</span>
                <span v-if="att.size" class="text-mute">({{ formatBytes(att.size) }})</span>
              </a>
              <span v-else class="inline-flex items-center gap-1.5 rounded border border-line px-2 py-0.5 text-ink">
                <span>{{ att?.name || att?.path || '附件' }}</span>
                <span v-if="att?.size" class="text-mute">({{ formatBytes(att.size) }})</span>
              </span>
              <span v-if="att?.mime || att?.type" class="text-mute">{{ att.mime || att.type }}</span>
            </div>
          </div>
        </dd>
      </template>
    </dl>

    <h3 class="label">规则对它做了什么</h3>
    <div v-if="!enrichedRuns.length" class="card flex items-center gap-3 px-4 py-3 text-sm">
      <span class="min-w-0 flex-1 text-mute">没有规则被它触发。</span>
      <RouterLink :to="{ path: '/rules', query: { event: event.id } }" class="btn shrink-0">
        <Plus :size="14" />用它建一条规则
      </RouterLink>
    </div>
    <div v-for="{ run: r, steps } in enrichedRuns" :key="r.id" class="mb-3 rounded-xl border border-line">
      <div class="flex items-center justify-between gap-3 px-4 py-2.5 text-sm">
        <span class="min-w-0 truncate font-medium">
          {{ r.rule_name }}<span v-if="r.replay" class="chip ml-2">重放 / 试运行</span
          ><span v-if="r.resumed" class="chip ml-2">{{ resumedLabel(r) }}</span>
        </span>
        <span class="flex shrink-0 items-center gap-1.5 text-xs text-mute">
          <span class="dot" :class="statusDot[r.status]" />{{ statusText[r.status] }}
          <template v-if="duration(r)">· {{ duration(r) }}</template>
          <button
            v-if="r.trace?.length"
            class="btn ml-2"
            title="在规则的图上看这次走过的路径和每个节点的结果"
            @click="emit('view', r)"
          >
            <Workflow :size="14" />看流程
          </button>
        </span>
      </div>
      <div
        v-for="({ step: s, tokens, text, approval, dot }, i) in steps"
        :key="s.id + i"
        class="border-t border-line px-4 py-2.5"
      >
        <div class="flex items-center justify-between gap-3 text-sm">
          <span class="flex min-w-0 items-center gap-2">
            <span
              class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-sunken text-[11px] text-mute tabular-nums"
              >{{ i + 1 }}</span
            >
            <span class="truncate">{{ stepTitle(s) }}</span>
          </span>
          <span class="flex shrink-0 items-center gap-1.5 font-mono text-xs text-mute">
            <span class="dot" :class="dot" />
            <template v-if="s.running">流式输出中 · {{ s.duration_ms }} ms</template>
            <template v-else>
              <template v-if="s.attempts">试了 {{ s.attempts }} 次 · </template>
              <template v-if="tokens">
                <span :title="tokenBreakdown(tokens, '本步')">{{ formatTokens(tokens.total) }} tokens</span> ·
              </template>
              {{ s.duration_ms }} ms
            </template>
          </span>
        </div>
        <div v-if="s.error" class="mt-2 rounded-lg bg-bad/10 px-3 py-2 text-sm text-bad">
          {{ s.error }}
        </div>
        <div
          v-else-if="text"
          class="mt-2 rounded-lg border border-line bg-sunken/60 px-3 py-2 text-sm leading-relaxed text-ink"
        >
          <div class="max-h-60 overflow-y-auto whitespace-pre-wrap break-words">
            {{ text }}<span v-if="s.running" class="stream-caret" aria-hidden="true" />
          </div>
          <div v-if="!s.running && tokens" class="mt-1.5 flex items-center gap-2 text-[11px] text-mute">
            <span class="chip">Token：输入 {{ tokens.prompt }} · 输出 {{ tokens.completion }}</span>
            <span v-if="s.output?.streamed_message_id" class="chip">已流式更新回复</span>
          </div>
        </div>
        <p v-if="s.held" class="mt-1.5 text-xs text-mute">
          {{
            typeof s.output?.note === 'string' && s.output.note
              ? s.output.note
              : `已收下，现在攒了 ${s.output?.count ?? '?'} 条。规则先停在这里，后面的等这一批发出时再运行。`
          }}
        </p>
        <div v-if="approval" class="mt-2 rounded-lg border border-line bg-sunken/60 px-3 py-2 text-xs">
          <template v-if="approval.status === 'pending'">
            <div class="flex flex-wrap items-center gap-2">
              <input
                v-model="approvalComments[approval.id]"
                class="input min-w-36 flex-1 bg-surface text-xs"
                placeholder="可选：填写审批备注…"
                :disabled="deciding[approval.id]"
                @keydown="onApprovalKeydown($event, approval)"
              />
              <button
                class="btn btn-danger !px-2.5 !py-1 !text-xs"
                :disabled="deciding[approval.id]"
                @click="emit('decide', approval, 'reject')"
              >
                <X :size="13" />拒绝
              </button>
              <button
                class="btn btn-primary !px-2.5 !py-1 !text-xs"
                :disabled="deciding[approval.id]"
                @click="emit('decide', approval, 'approve')"
              >
                <Check :size="13" />同意继续
              </button>
            </div>
          </template>
          <div v-else class="flex flex-wrap items-center gap-2 text-mute">
            <span class="chip">{{ approvalStatusText[approval.status] }}</span>
            <span v-if="approval.comment">{{ approval.comment }}</span>
            <span v-if="approval.decided_at" class="font-mono tabular-nums">{{ clock(approval.decided_at) }}</span>
          </div>
        </div>
        <p
          v-if="r.resumed === s.id && s.instance === 'approval' && s.output"
          class="mt-1.5 flex flex-wrap items-center gap-2 text-xs text-mute"
        >
          <span class="chip">{{ s.output.approved ? '人工确认：已同意' : '人工确认：已拒绝' }}</span>
          <span v-if="typeof s.output.comment === 'string' && s.output.comment">备注：{{ s.output.comment }}</span>
        </p>
        <details class="mt-1.5 text-xs text-mute">
          <summary class="cursor-pointer">用了什么、得到什么</summary>
          <h4 class="label mt-2">参数</h4>
          <JsonView :value="s.params ?? {}" />
          <h4 class="label mt-3">输出</h4>
          <JsonView :value="s.output ?? null" />
        </details>
      </div>
      <div
        v-if="r.status === 'running'"
        class="flex items-center justify-between gap-2 border-t border-line px-4 py-2.5 text-sm text-mute"
      >
        <span class="flex items-center gap-2"><span class="dot warn" />运行中…</span>
        <button class="btn btn-danger" :disabled="cancelling[r.id]" title="停止这次运行" @click="cancelRun(r)">
          <Square :size="12" />{{ cancelling[r.id] ? '正在停止…' : '停止' }}
        </button>
      </div>
      <p v-if="r.status === 'cancelled'" class="border-t border-line px-4 py-2.5 text-sm text-mute">
        已手动停止这次运行。
      </p>
      <p v-if="r.status === 'interrupted'" class="border-t border-line px-4 py-2.5 text-sm text-bad">
        Cat 在这次运行跑完之前退出了，后面的没有再执行。
      </p>
    </div>

    <details class="mt-4">
      <summary class="label cursor-pointer">完整数据</summary>
      <p class="mb-2 text-xs text-mute">
        规则里能用到的全部字段。事件类型 <code class="chip">{{ event.type }}</code
        >，事件 ID <code class="chip">{{ event.id }}</code>
      </p>
      <JsonView :value="event.payload" />
      <h4 class="label mt-3">平台发来的原始数据</h4>
      <JsonView :value="event.raw ?? null" />
    </details>
  </Drawer>
</template>
