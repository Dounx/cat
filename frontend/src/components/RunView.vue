<script setup lang="ts">
import { computed, reactive, ref, watchEffect } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, Pencil, Square, X } from 'lucide-vue-next'
import { useHub, summarize } from '../hub'
import { post } from '../api'
import type { HubEvent, Rule, Run, StepResult, Visit } from '../types'
import { resolveEventActor, resolveEventConversation } from '../identities'
import { eventTitle } from '../labels'
import { resumedLabel, runDuration, runStatusDot as statusDot, runStatusText as statusText } from '../runMeta'
import { conditionOf, fromRule, type Doc, type ENode } from '../graph'
import { createEditor, provideEditor } from '../editor/context'
import Drawer from './Drawer.vue'
import FlowCanvas, { type CanvasNode } from './FlowCanvas.vue'
import JsonView from './JsonView.vue'

const props = defineProps<{ run: Run; rule: Rule; event: HubEvent }>()
const emit = defineEmits<{ close: [] }>()
const hub = useHub()
const router = useRouter()

const declared = new Set(hub.plugins.flatMap((p) => p.events?.map((e) => e.type) || []))
const doc = reactive<Doc>(fromRule(props.rule, declared))
const sel = ref<string | null>(null)
const editor = createEditor(doc, sel)
provideEditor(editor)
const { node, trialPath, trialVisits } = editor
watchEffect(() => (editor.trial.value = { run: props.run }))
const PANEL_W = 476

const brief = (v: unknown) => (typeof v === 'string' ? v : JSON.stringify(v)).replace(/\s+/g, ' ').slice(0, 60)
const gist = (out: Record<string, unknown>) =>
  brief(out.text ?? Object.values(out).find((v) => typeof v === 'string' && v.trim()) ?? out)
interface Pass {
  visit: Visit
  step?: StepResult
}
function passes(n: ENode): Pass[] {
  const steps = n.kind === 'action' || n.ask ? props.run.steps.filter((s) => s.id === n.id && s.action !== 'loop') : []
  return trialVisits(n.id).map((visit, i) => ({ visit, step: steps[i] }))
}
const failed = (p: Pass) => !!(p.visit.error || p.step?.error)
const unfinished = (n: ENode, p: Pass) => props.run.status === 'interrupted' && n.kind === 'action' && !p.step

const held = (s: StepResult) =>
  typeof s.output?.note === 'string' && s.output.note
    ? s.output.note
    : `已收下，现在攒了 ${s.output?.count ?? '?'} 条，后面的等这一批发出时再运行`

function heldTitle(s: StepResult): string {
  if (s.instance === 'delay') return '延时等待中'
  if (s.instance === 'approval') return '等待人工确认'
  if (s.instance === 'cooldown') return '冷却跳过'
  if (s.instance === 'state') return '重复跳过'
  return typeof s.output?.note === 'string' && s.output.note ? '已跳过' : '已收下，先停在这里'
}

const resumedTitle = computed(() => resumedLabel(props.run))

const cut = computed(() => props.run.status === 'interrupted')
const going = computed(() =>
  cut.value ? '被打断，没有做完' : props.run.status === 'cancelled' ? '已手动停止' : '运行中…',
)

const nodes = computed<CanvasNode[]>(() =>
  doc.nodes.map((n) => {
    const all = passes(n)
    const last = all[all.length - 1]
    const base = editor.canvasNode(n)
    const times = all.length > 1 ? ` · ${all.length} 次` : ''
    let sub = base.sub
    if (!last) sub = '没有走到'
    else if (n.kind === 'action')
      sub = last.step
        ? last.step.running
          ? last.step.output?.text
            ? brief(last.step.output.text)
            : going.value
          : last.step.error || (last.step.held ? held(last.step) : last.step.output ? gist(last.step.output) : '完成')
        : going.value
    return {
      ...base,
      sub: last && n.kind !== 'trigger' ? sub + times : sub,
      dim: !last,
      bad: !!last && (failed(last) || unfinished(n, last)),
      state: last
        ? failed(last) || unfinished(n, last)
          ? 'bad'
          : (last.step && !last.step.running) || n.kind !== 'action'
            ? 'ok'
            : undefined
        : undefined,
    }
  }),
)

const cancelling = ref(false)
async function cancelRun() {
  if (cancelling.value) return
  cancelling.value = true
  try {
    await post(`/runs/${encodeURIComponent(props.run.id)}/cancel`)
  } catch (e: any) {
    hub.notify(e.message || '停止失败', true)
  } finally {
    cancelling.value = false
  }
}
const duration = computed(() => runDuration(props.run))
const stopped = computed(() => props.run.steps.find((s) => s.action === 'loop' && !s.instance)?.error)
const came = computed(() => new Set(trialPath.value.visits.map((v) => v.node)).size)
const current = computed(() => hub.rules.find((r) => r.id === props.run.rule_id))

const triggerActor = computed(() => resolveEventActor(props.event, hub.labels))
const triggerConv = computed(() => resolveEventConversation(props.event, hub.labels))
const picked = computed(() => (node.value ? passes(node.value) : []))
const heading = computed(() => {
  const n = node.value
  if (!n) return ''
  if (n.kind === 'trigger') return `触发 · ${editor.triggerTitle(n)}`
  if (n.kind === 'condition') return n.ask ? `模型判断 · ${hub.instanceName(n.instance)}` : '条件'
  return `${editor.targetName(n)} · ${editor.actionTitle(n)}`
})

function interceptEscape(): boolean {
  if (!sel.value) return false
  sel.value = null
  return true
}
</script>

<template>
  <Drawer title="" aria-label="流程回放" full :intercept-escape="interceptEscape" @close="emit('close')">
    <template #header>
      <header class="flex items-center gap-3 border-b border-line bg-surface px-3.5 py-2.5">
        <button class="btn btn-ghost btn-icon" title="返回记录" aria-label="返回记录" @click="emit('close')">
          <ArrowLeft :size="16" />
        </button>
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <h2 class="truncate text-[15px] font-semibold tracking-[-0.015em]">{{ run.rule_name }}</h2>
          <span v-if="run.replay" class="pill pill-accent !py-0 !text-[11px]">重放 / 试运行</span>
          <span v-if="run.resumed" class="pill pill-warn !py-0 !text-[11px]">{{ resumedTitle }}</span>
          <span
            class="pill !py-0 !text-[11px]"
            :class="
              run.status === 'ok'
                ? 'pill-ok'
                : run.status === 'running'
                  ? 'pill-warn'
                  : run.status === 'error' || run.status === 'interrupted'
                    ? 'pill-bad'
                    : 'pill-mute'
            "
          >
            <span class="dot !h-1.5 !w-1.5" :class="statusDot[run.status]" />
            {{ statusText[run.status] }}
            <template v-if="duration">· {{ duration }}</template>
          </span>
          <span class="hidden text-xs text-mute tabular-nums sm:inline">{{
            new Date(run.started_at).toLocaleString()
          }}</span>
        </div>
        <div class="ml-auto flex shrink-0 items-center gap-2">
          <button
            v-if="run.status === 'running'"
            class="btn btn-danger shrink-0"
            :disabled="cancelling"
            title="停止这次运行"
            @click="cancelRun"
          >
            <Square :size="12" />{{ cancelling ? '正在停止…' : '停止' }}
          </button>
          <button
            v-if="current"
            class="btn shrink-0"
            title="打开这条规则现在的样子"
            @click="router.push({ path: '/rules', query: { rule: current.id } })"
          >
            <Pencil :size="14" />编辑规则
          </button>
        </div>
      </header>
    </template>

    <FlowCanvas
      class="min-w-0 flex-1"
      :nodes="nodes"
      :edges="doc.edges"
      :selected="sel"
      :lit="trialPath.lit"
      :pad-right="node ? PANEL_W : 0"
      readonly
      @select="sel = $event"
    />

    <Transition name="toast">
      <p v-if="!node" class="hint pop glass" :class="{ bad: stopped }">
        <span class="dot" :class="statusDot[run.status]" />
        <template v-if="stopped">{{ stopped }}</template>
        <template v-else>亮起的是这次走过的路径，经过 {{ came }} 个节点 · 点击任意节点查看详情</template>
      </p>
    </Transition>

    <Transition name="panel" mode="out-in">
      <aside
        v-if="node"
        :key="node.id"
        class="pop absolute top-3 right-3 bottom-3 z-20 max-w-[calc(100%-1.5rem)] overflow-y-auto p-5"
        :style="{ width: PANEL_W - 24 + 'px' }"
      >
        <div class="mb-4 flex items-center gap-2 border-b border-line pb-3">
          <h3 class="mr-auto truncate text-[14.5px] font-semibold">{{ heading }}</h3>
          <button class="btn btn-ghost btn-icon !h-7 !w-7" title="收起（Esc）" aria-label="收起" @click="sel = null">
            <X :size="14" />
          </button>
        </div>

        <template v-if="node.kind === 'condition' && !node.ask">
          <h4 class="label">条件</h4>
          <p class="mb-2 text-sm text-ink">{{ editor.conditionTitle(node) }}</p>
          <JsonView v-if="conditionOf(node) !== editor.conditionTitle(node)" :value="conditionOf(node)" />
        </template>

        <p v-if="!picked.length" class="mt-3 rounded-xl bg-sunken px-3.5 py-2.5 text-sm text-mute">
          这次没有走到这个节点。
        </p>

        <template v-if="node.kind === 'trigger' && picked.length">
          <p class="mb-3 text-xs text-mute">事件从这里进入规则。</p>
          <dl class="card mb-4 grid grid-cols-[4.25rem_1fr] gap-y-2 p-3.5 text-sm">
            <dt class="text-xs text-mute">时间</dt>
            <dd class="tabular-nums">{{ new Date(event.time).toLocaleString() }}</dd>
            <dt class="text-xs text-mute">来自</dt>
            <dd class="font-medium">{{ hub.instanceName(event.source) }}</dd>
            <dt class="text-xs text-mute">事件</dt>
            <dd>
              {{ eventTitle(hub.plugins, event) }} <code class="chip ml-1">{{ event.type }}</code>
            </dd>
            <template v-if="event.actor && triggerActor">
              <dt class="text-xs text-mute">发送者</dt>
              <dd class="flex flex-wrap items-center gap-1.5">
                <span>{{ triggerActor.display }}</span>
                <code v-if="triggerActor.named" class="chip">{{ event.actor.id }}</code>
              </dd>
            </template>
            <template v-if="event.conversation && triggerConv">
              <dt class="text-xs text-mute">会话</dt>
              <dd class="flex flex-wrap items-center gap-1.5">
                <span>{{ triggerConv.display }}</span>
                <code v-if="triggerConv.named" class="chip">{{ event.conversation.id }}</code>
              </dd>
            </template>
            <template v-if="typeof event.payload.text === 'string' && summarize(event)">
              <dt class="text-xs text-mute">内容</dt>
              <dd class="whitespace-pre-wrap">{{ event.payload.text }}</dd>
            </template>
          </dl>
          <h4 class="label">事件带的数据</h4>
          <JsonView :value="event.payload" />
        </template>

        <template v-else>
          <div v-for="(p, i) in picked" :key="i" class="card mt-3 overflow-hidden">
            <div class="flex items-center justify-between gap-3 bg-sunken/45 px-3.5 py-2.5 text-sm">
              <span class="min-w-0 truncate font-medium">
                <template v-if="picked.length > 1">第 {{ i + 1 }} 次 · </template>
                <template v-if="node.kind === 'condition'">{{ editor.verdict(node, p.visit) }}</template>
                <template v-else>{{
                  p.step
                    ? p.step.running
                      ? '流式输出中…'
                      : p.step.error
                        ? '失败'
                        : p.step.held
                          ? heldTitle(p.step)
                          : '完成'
                    : going
                }}</template>
              </span>
              <span class="flex shrink-0 items-center gap-1.5 font-mono text-xs text-mute">
                <span
                  class="dot"
                  :class="
                    failed(p) || (cut && !p.step)
                      ? 'bad'
                      : (p.step && !p.step.running) || node.kind === 'condition'
                        ? 'ok'
                        : 'warn'
                  "
                />
                <template v-if="p.step?.attempts">试了 {{ p.step.attempts }} 次 · </template>
                <template v-if="p.step">{{ p.step.duration_ms }} ms</template>
              </span>
            </div>
            <div v-if="failed(p) || p.step || p.visit.value !== undefined" class="border-t border-line px-3.5 py-3">
              <p v-if="failed(p)" class="rounded-xl bg-bad-soft px-3 py-2 text-sm text-bad">
                {{ p.step?.error || p.visit.error }}
              </p>
              <p
                v-if="p.step?.held && typeof p.step.output?.note === 'string' && p.step.output.note"
                class="mb-2 text-xs text-mute"
              >
                {{ p.step.output.note }}
              </p>
              <div
                v-if="p.step && !p.step.error && typeof p.step.output?.text === 'string' && p.step.output.text"
                class="mb-2.5 rounded-xl border border-line bg-sunken/60 px-3 py-2.5 text-sm leading-relaxed break-words whitespace-pre-wrap"
              >
                {{ p.step.output.text }}<span v-if="p.step.running" class="stream-caret" aria-hidden="true" />
              </div>
              <template v-if="node.kind === 'condition' && !node.ask && !p.visit.error">
                <h4 class="label">表达式的结果</h4>
                <JsonView :value="p.visit.value ?? null" />
              </template>
              <template v-if="p.step?.params">
                <h4 class="label" :class="{ 'mt-3': failed(p) }">
                  {{ node.kind === 'condition' ? '问了什么' : '参数' }}
                </h4>
                <JsonView :value="p.step.params" />
              </template>
              <template v-if="p.step && !p.step.error">
                <h4 class="label mt-3">{{ node.kind === 'condition' ? '模型的回答' : '输出' }}</h4>
                <JsonView :value="p.step.output ?? null" />
              </template>
            </div>
          </div>
        </template>
      </aside>
    </Transition>
  </Drawer>
</template>

<style scoped>
.hint {
  position: absolute;
  bottom: 14px;
  left: 50%;
  display: flex;
  max-width: min(calc(100% - 16rem), 44rem);
  align-items: center;
  gap: 8px;
  padding: 6px 14px;
  overflow: hidden;
  border-radius: 999px;
  font-size: 12.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
  translate: -50% 0;
}
.hint.bad {
  border-color: color-mix(in srgb, var(--color-bad) 38%, var(--color-line));
  color: var(--color-bad);
}
</style>
