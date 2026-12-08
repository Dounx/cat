<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { AlertCircle, Check, Plus, RotateCcw, Square, Workflow, X } from 'lucide-vue-next'
import { useHub, clock, summarize } from '../hub'
import { post } from '../api'
import type { ApprovalRequest, HubEvent, Run, StepResult } from '../types'
import { resolveEventActor, resolveEventConversation } from '../identities'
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
import IdentityInlineEdit from './IdentityInlineEdit.vue'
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
const openedDetails = ref<Record<string, boolean>>({})

watch(
  () => props.event.id,
  () => {
    openedDetails.value = {}
  },
)

function onDetailsToggle(key: string, e: Event) {
  if ((e.currentTarget as HTMLDetailsElement).open) {
    openedDetails.value = { ...openedDetails.value, [key]: true }
  }
}

const approvalById = computed(() => new Map(hub.approvals.map((a) => [a.id, a])))
const actorInfo = computed(() => resolveEventActor(props.event, hub.labels))
const convInfo = computed(() => resolveEventConversation(props.event, hub.labels))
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
  if (e.isComposing || e.keyCode === 229 || e.key !== 'Enter' || !(e.metaKey || e.ctrlKey)) return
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
      <button class="btn btn-sm" :disabled="replaying" title="把这个事件再交给规则处理一遍" @click="replay">
        <RotateCcw :size="13" :class="{ spin: replaying }" />{{ replaying ? '重放中…' : '重放事件' }}
      </button>
    </template>

    <dl class="card mb-5 grid grid-cols-[5rem_1fr] gap-y-2 p-4 text-sm">
      <dt class="text-xs text-mute">时间</dt>
      <dd class="tabular-nums">{{ new Date(event.time).toLocaleString() }}</dd>
      <dt class="text-xs text-mute">来自</dt>
      <dd class="font-medium">{{ hub.instanceName(event.source) }}</dd>
      <template v-if="event.actor && actorInfo">
        <dt class="text-xs text-mute">发送者</dt>
        <dd class="flex min-w-0 flex-wrap items-center gap-1.5">
          <span v-if="actorInfo.named" class="font-medium text-ink">{{ actorInfo.display }}</span>
          <span
            v-if="actorInfo.custom && actorInfo.platform && actorInfo.platform !== actorInfo.custom"
            class="text-xs text-mute"
          >
            ({{ actorInfo.platform }})
          </span>
          <span class="chip max-w-full truncate" :title="event.actor.id">{{ event.actor.id }}</span>
          <IdentityInlineEdit
            v-if="event.source && !event.actor.is_bot"
            :source="event.source"
            kind="actor"
            :id="event.actor.id"
            :current="actorInfo.directCustom"
            :placeholder="actorInfo.platform || actorInfo.shortId"
          />
        </dd>
      </template>
      <template v-if="event.conversation && convInfo">
        <dt class="text-xs text-mute">会话</dt>
        <dd class="flex min-w-0 flex-wrap items-center gap-1.5">
          <span v-if="convInfo.named" class="font-medium text-ink">{{ convInfo.display }}</span>
          <span v-if="convInfo.kindText" class="chip !font-sans">{{ convInfo.kindText }}</span>
          <span
            v-if="convInfo.custom && convInfo.platform && convInfo.platform !== convInfo.custom"
            class="text-xs text-mute"
          >
            ({{ convInfo.platform }})
          </span>
          <span class="chip max-w-full truncate" :title="event.conversation.id">{{ event.conversation.id }}</span>
          <IdentityInlineEdit
            v-if="event.source"
            :source="event.source"
            kind="conversation"
            :id="event.conversation.id"
            :current="convInfo.directCustom"
            :placeholder="convInfo.platform || convInfo.shortId"
          />
        </dd>
      </template>
      <template v-if="summarize(event) && typeof event.payload.text === 'string'">
        <dt class="text-xs text-mute">内容</dt>
        <dd class="leading-relaxed whitespace-pre-wrap">{{ event.payload.text }}</dd>
      </template>
      <template v-if="Array.isArray(event.payload?.attachments) && event.payload.attachments.length">
        <dt class="text-xs text-mute">附件</dt>
        <dd class="flex flex-col gap-2">
          <div
            v-for="(att, idx) in event.payload.attachments"
            :key="att?.rel || att?.path || idx"
            class="flex flex-col gap-1.5"
          >
            <a
              v-if="att?.rel && (att.kind === 'image' || String(att.mime || att.type || '').startsWith('image/'))"
              :href="blobURL(att.rel)"
              target="_blank"
              rel="noopener"
              class="inline-block w-fit overflow-hidden rounded-xl border border-line bg-sunken"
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
                class="inline-flex items-center gap-1.5 rounded-lg border border-line bg-sunken/60 px-2.5 py-1 text-ink transition-colors hover:border-accent/50"
              >
                <span>{{ att.name || '附件' }}</span>
                <span v-if="att.size" class="text-mute">({{ formatBytes(att.size) }})</span>
              </a>
              <span v-else class="inline-flex items-center gap-1.5 rounded-lg border border-line px-2.5 py-1 text-ink">
                <span>{{ att?.name || att?.path || '附件' }}</span>
                <span v-if="att?.size" class="text-mute">({{ formatBytes(att.size) }})</span>
              </span>
              <span v-if="att?.mime || att?.type" class="text-mute">{{ att.mime || att.type }}</span>
            </div>
          </div>
        </dd>
      </template>
    </dl>

    <h3 class="section-title mb-2.5">规则执行记录</h3>
    <div v-if="!enrichedRuns.length" class="card flex items-center gap-3 px-4 py-3.5 text-sm">
      <span class="min-w-0 flex-1 text-mute">没有规则被这个事件触发。</span>
      <RouterLink :to="{ path: '/rules', query: { event: event.id } }" class="btn btn-primary btn-sm shrink-0">
        <Plus :size="13.5" />用它建一条规则
      </RouterLink>
    </div>

    <div v-for="{ run: r, steps } in enrichedRuns" :key="r.id" class="card mb-3.5 overflow-hidden">
      <div class="flex flex-wrap items-center justify-between gap-2.5 bg-sunken/40 px-4 py-3 text-sm">
        <span class="flex min-w-0 items-center gap-2 font-semibold text-ink">
          <span class="truncate">{{ r.rule_name }}</span>
          <span v-if="r.replay" class="pill pill-accent !py-0 !text-[10.5px]">重放 / 试运行</span>
          <span v-if="r.resumed" class="pill pill-warn !py-0 !text-[10.5px]">{{ resumedLabel(r) }}</span>
        </span>
        <span class="flex shrink-0 items-center gap-2 text-xs text-mute">
          <span
            class="pill !py-0 !text-[11px]"
            :class="
              r.status === 'ok'
                ? 'pill-ok'
                : r.status === 'running'
                  ? 'pill-warn'
                  : r.status === 'error' || r.status === 'interrupted'
                    ? 'pill-bad'
                    : 'pill-mute'
            "
          >
            <span class="dot !h-1.5 !w-1.5" :class="statusDot[r.status]" />
            {{ statusText[r.status] }}
            <template v-if="duration(r)">· {{ duration(r) }}</template>
          </span>
          <button
            v-if="r.trace?.length"
            class="btn btn-sm"
            title="在规则的图上看这次走过的路径和每个节点的结果"
            @click="emit('view', r)"
          >
            <Workflow :size="13" />看流程
          </button>
        </span>
      </div>

      <div v-if="steps.length" class="relative border-t border-line px-4 py-3">
        <div
          v-for="({ step: s, tokens, text, approval, dot }, i) in steps"
          :key="s.id + i"
          class="relative flex gap-3 pb-4 last:pb-0"
        >
          <span v-if="i < steps.length - 1" class="absolute top-6 bottom-0 left-2.5 w-px bg-line" aria-hidden="true" />
          <span
            class="relative z-1 mt-0.5 flex h-5.5 w-5.5 shrink-0 items-center justify-center rounded-full text-[11px] font-semibold tabular-nums"
            :class="
              dot === 'bad'
                ? 'bg-bad-soft text-bad'
                : dot === 'warn'
                  ? 'bg-warn-soft text-warn'
                  : dot === 'ok'
                    ? 'bg-ok-soft text-ok'
                    : 'bg-sunken text-mute'
            "
          >
            <AlertCircle v-if="dot === 'bad'" :size="12" />
            <Check v-else-if="dot === 'ok' && !s.held" :size="11.5" :stroke-width="2.8" />
            <template v-else>{{ i + 1 }}</template>
          </span>

          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
              <span class="truncate font-medium text-ink">{{ stepTitle(s) }}</span>
              <span class="flex shrink-0 items-center gap-1.5 font-mono text-[11.5px] text-mute tabular-nums">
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

            <div v-if="s.error" class="mt-2 rounded-xl bg-bad-soft px-3 py-2 text-xs leading-relaxed text-bad">
              {{ s.error }}
            </div>
            <div
              v-else-if="text"
              class="mt-2 rounded-xl border border-line bg-sunken/55 px-3.5 py-2.5 text-sm leading-relaxed text-ink"
            >
              <div class="max-h-60 overflow-y-auto break-words whitespace-pre-wrap">
                {{ text }}<span v-if="s.running" class="stream-caret" aria-hidden="true" />
              </div>
              <div v-if="!s.running && tokens" class="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-mute">
                <span class="chip">Token：输入 {{ tokens.prompt }} · 输出 {{ tokens.completion }}</span>
                <span v-if="s.output?.streamed_message_id" class="chip !font-sans">已流式更新回复</span>
              </div>
            </div>

            <p v-if="s.held" class="mt-1.5 text-xs text-mute">
              {{
                typeof s.output?.note === 'string' && s.output.note
                  ? s.output.note
                  : `已收下，现在攒了 ${s.output?.count ?? '?'} 条。规则先停在这里，后面的等这一批发出时再运行。`
              }}
            </p>

            <div v-if="approval" class="mt-2 rounded-xl border border-line bg-sunken/55 px-3 py-2.5 text-xs">
              <template v-if="approval.status === 'pending'">
                <div class="flex flex-wrap items-center gap-2">
                  <input
                    v-model="approvalComments[approval.id]"
                    class="input min-w-36 flex-1 bg-surface !py-1 text-xs"
                    placeholder="可选：填写审批备注…"
                    :disabled="deciding[approval.id]"
                    @keydown="onApprovalKeydown($event, approval)"
                  />
                  <button
                    class="btn btn-danger btn-sm"
                    :disabled="deciding[approval.id]"
                    @click="emit('decide', approval, 'reject')"
                  >
                    <X :size="12.5" />拒绝
                  </button>
                  <button
                    class="btn btn-primary btn-sm"
                    :disabled="deciding[approval.id]"
                    @click="emit('decide', approval, 'approve')"
                  >
                    <Check :size="12.5" />同意继续
                  </button>
                </div>
              </template>
              <div v-else class="flex flex-wrap items-center gap-2 text-mute">
                <span class="chip !font-sans">{{ approvalStatusText[approval.status] }}</span>
                <span v-if="approval.comment">{{ approval.comment }}</span>
                <span v-if="approval.decided_at" class="font-mono tabular-nums">{{ clock(approval.decided_at) }}</span>
              </div>
            </div>

            <p
              v-if="r.resumed === s.id && s.instance === 'approval' && s.output"
              class="mt-1.5 flex flex-wrap items-center gap-2 text-xs text-mute"
            >
              <span class="chip !font-sans">{{ s.output.approved ? '人工确认：已同意' : '人工确认：已拒绝' }}</span>
              <span v-if="typeof s.output.comment === 'string' && s.output.comment">备注：{{ s.output.comment }}</span>
            </p>

            <details class="disclosure mt-2 !px-3 !py-2" @toggle="onDetailsToggle(`${r.id}:${i}`, $event)">
              <summary>查看输入参数与输出结果</summary>
              <template v-if="openedDetails[`${r.id}:${i}`]">
                <h4 class="label mt-2.5">参数</h4>
                <JsonView :value="s.params ?? {}" />
                <h4 class="label mt-3">输出</h4>
                <JsonView :value="s.output ?? null" />
              </template>
            </details>
          </div>
        </div>
      </div>

      <div
        v-if="r.status === 'running'"
        class="flex items-center justify-between gap-2 border-t border-line bg-warn-soft/50 px-4 py-2.5 text-sm text-ink"
      >
        <span class="flex items-center gap-2"><span class="dot warn live" />运行中…</span>
        <button class="btn btn-danger btn-sm" :disabled="cancelling[r.id]" title="停止这次运行" @click="cancelRun(r)">
          <Square :size="12" />{{ cancelling[r.id] ? '正在停止…' : '停止' }}
        </button>
      </div>
      <p v-if="r.status === 'cancelled'" class="border-t border-line px-4 py-2.5 text-xs text-mute">
        已手动停止这次运行。
      </p>
      <p v-if="r.status === 'interrupted'" class="border-t border-line bg-bad-soft/60 px-4 py-2.5 text-xs text-bad">
        Cat 在这次运行跑完之前退出了，后面的没有再执行。
      </p>
    </div>

    <details class="disclosure mt-5" @toggle="onDetailsToggle('event', $event)">
      <summary>完整事件数据与原始负载</summary>
      <template v-if="openedDetails.event">
        <p class="mt-2.5 mb-2 text-xs text-mute">
          规则里能用到的全部字段。事件类型 <code class="chip">{{ event.type }}</code
          >，事件 ID
          <code class="chip">{{ event.id }}</code>
        </p>
        <JsonView :value="event.payload" />
        <h4 class="label mt-3">平台发来的原始数据</h4>
        <JsonView :value="event.raw ?? null" />
      </template>
    </details>
  </Drawer>
</template>
