<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import {
  ArrowLeft,
  ClipboardPaste,
  Copy,
  CopyPlus,
  Filter,
  FlaskConical,
  LayoutGrid,
  Play,
  Maximize,
  Redo2,
  Settings2,
  Share2,
  Sparkles,
  Trash2,
  Undo2,
  Unlink,
  X,
  Zap,
} from 'lucide-vue-next'
import { useHub } from '../hub'
import { del, post, put } from '../api'
import { activeConfirm, confirmAction } from '../confirm'
import type { Plugin, Rule, TrialOutcome } from '../types'
import { picksFor } from '../picks'
import { ELSE, NODE_H, NODE_W, choicesOf, clipboard, fromRule, outcomes, toRule, type Doc, type ENode } from '../graph'
import { createEditor, provideEditor } from '../editor/context'
import { useGraphEditing } from '../editor/editing'
import { useHistory } from '../editor/history'
import Drawer from './Drawer.vue'
import ContextMenu, { type MenuItem } from './ContextMenu.vue'
import FlowCanvas, { type CanvasNode, type Point } from './FlowCanvas.vue'
import ConnectDialog from './ConnectDialog.vue'
import RuleExport from './RuleExport.vue'
import ActionPanel from './rule/ActionPanel.vue'
import AssistPanel from './rule/AssistPanel.vue'
import ConditionPanel from './rule/ConditionPanel.vue'
import NodePicker from './rule/NodePicker.vue'
import TriggerPanel from './rule/TriggerPanel.vue'
import TryRuleModal from './rule/TryRuleModal.vue'

const props = defineProps<{ rule: Rule; openAssist?: boolean; assistPrompt?: string }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const hub = useHub()

const declared = new Set(hub.plugins.flatMap((p) => p.events?.map((e) => e.type) || []))

const doc = reactive<Doc>(fromRule(props.rule, declared))
const canvas = ref<InstanceType<typeof FlowCanvas>>()

const assisting = ref(!!props.openAssist)
const assistRef = ref<InstanceType<typeof AssistPanel>>()
const sel = ref<string | null>(props.openAssist || props.rule.id ? null : (doc.nodes[0]?.id ?? null))
const PANEL_W = 468
const panels = { trigger: TriggerPanel, condition: ConditionPanel, action: ActionPanel }

const editor = createEditor(doc, sel)
provideEditor(editor)
const { node, trial, picker, connecting, triggerSchema } = editor
const { onMove, addNode, connect, splice, removeNode, removeEdge, unlink, removeSelected, paste, copy, tidy } =
  useGraphEditing(editor, canvas)
const { state, settle, undo, redo } = useHistory(doc, () => {
  if (sel.value && !doc.nodes.some((n) => n.id === sel.value)) sel.value = null
})

const adding = {
  trigger: { name: '触发…', icon: Zap, pick: editor.pickSource, title: '添加触发：事件从哪里来' },
  condition: { name: '条件…', icon: Filter, pick: editor.pickCondition, title: '添加条件：怎么判断' },
  action: { name: '动作…', icon: Play, pick: editor.pickAction, title: '添加动作：用什么来执行' },
}
function add(kind: ENode['kind'], make: (pick: string) => void = (pick) => addNode(kind, undefined, undefined, pick)) {
  adding[kind].pick(adding[kind].title, make)
}

const trying = ref(false)
function openTry() {
  trying.value = true
}
function buildCurrentRule(): Rule {
  settle()
  return toRule(doc, props.rule, (t) => !!triggerSchema(t))
}
function onTrialDone(out: TrialOutcome) {
  trying.value = false
  trial.value = out
  sel.value = null
}
const trialText = computed(() => {
  const t = trial.value
  if (!t) return ''
  if (t.error) return '规则有问题：' + t.error
  if (!t.run) return '这个事件不会触发这条规则：触发节点不接收它，或者条件没通过'
  const failed = t.run.steps.filter((s) => s.error).length
  if (t.run.dry_run) {
    return failed
      ? `演练发现问题：${t.run.steps.length} 步里有 ${failed} 步报错，点红色的节点看原因`
      : `演练完成（未真实执行动作）：经过 ${t.run.steps.length} 步，亮起的是走过的路径，点节点看渲染后的参数`
  }
  return failed
    ? `试运行完成：${t.run.steps.length} 步里有 ${failed} 步失败，点红色的节点看原因`
    : `试运行成功：执行了 ${t.run.steps.length} 步，亮起的连线是走过的路径，点节点看结果`
})

const trialHasProblem = computed(
  () =>
    !!trial.value &&
    (!!trial.value.error ||
      !trial.value.run ||
      trial.value.run.status === 'error' ||
      trial.value.run.steps.some((s) => !!s.error)),
)
const hasMeaningfulNodes = computed(
  () =>
    doc.nodes.length > 1 ||
    doc.nodes.some((n) => n.kind !== 'trigger' || n.sources.length > 0 || n.pickedTypes.length > 0 || !!n.otherTypes),
)
function toggleAssist() {
  if (assisting.value && !node.value) {
    assisting.value = false
    return
  }
  sel.value = null
  assisting.value = true
  nextTick(() => assistRef.value?.focusInput())
}
function askAssistAboutTrial() {
  sel.value = null
  assisting.value = true
  nextTick(() => assistRef.value?.send('分析刚才试运行为什么没通过，并帮我修好'))
}
function applyAssistRule(nextRule: Rule) {
  settle()
  const nextDoc = fromRule(nextRule, declared)
  doc.name = nextDoc.name
  doc.enabled = nextDoc.enabled
  doc.nodes.splice(0, doc.nodes.length, ...nextDoc.nodes)
  doc.edges.splice(0, doc.edges.length, ...nextDoc.edges)
  if (sel.value && !doc.nodes.some((n) => n.id === sel.value)) sel.value = null
  trial.value = null
  settle()
  nextTick(() => canvas.value?.fit())
  hub.notify('已应用到草稿，可随时撤销或试运行')
}
function connectAssistPlugin(p: Plugin) {
  editor.connect(p, () => {})
}

const nodes = computed<CanvasNode[]>(() => doc.nodes.map(editor.canvasNode))

const menu = ref<null | { x: number; y: number; items: MenuItem[] }>(null)
const mod = /Mac|iP(hone|ad)/.test(navigator.platform) ? '⌘' : 'Ctrl+'
function show(e: MouseEvent, items: MenuItem[]) {
  menu.value = { x: e.clientX, y: e.clientY, items }
}
function nextItems(from: string, branch: string, at?: Point): MenuItem[] {
  const src = doc.nodes.find((n) => n.id === from)!
  const nth = Math.max(
    0,
    outcomes(src).findIndex((o) => o.branch === branch),
  )
  const where = at || { x: src.x + NODE_W + 88, y: src.y + nth * (NODE_H + 24) }
  const lead =
    src.kind !== 'condition'
      ? ''
      : branch === ELSE
        ? choicesOf(src).length
          ? '其他情况 '
          : '不满足时 '
        : branch
          ? `「${branch}」时 `
          : '满足时 '
  return makers(
    (name) => `${lead}→ ${name}`,
    (kind, pick) => addNode(kind, where, { id: from, branch }, pick),
  )
}
function makers(label: (name: string) => string, make: (kind: ENode['kind'], pick: string) => void): MenuItem[] {
  return (['action', 'condition'] as const).map((kind) => maker(kind, label, make))
}
function maker(
  kind: ENode['kind'],
  label: (name: string) => string,
  make: (kind: ENode['kind'], pick: string) => void,
): MenuItem {
  return { label: label(adding[kind].name), icon: adding[kind].icon, run: () => add(kind, (pick) => make(kind, pick)) }
}
function onSpawn(from: string, branch: string, at: Point, e: MouseEvent) {
  show(e, nextItems(from, branch, at))
}
function onMenu(target: { node?: string; edge?: string } | null, at: Point, e: MouseEvent) {
  const n = doc.nodes.find((x) => x.id === target?.node)
  if (target?.edge) {
    sel.value = target.edge
    return show(e, [
      ...makers(
        (name) => `插入：${name}`,
        (kind, pick) => splice(target.edge!, kind, at, pick),
      ),
      {
        label: '删除连线',
        icon: Trash2,
        hint: 'Del',
        danger: true,
        divided: true,
        run: () => removeEdge(target.edge!),
      },
    ])
  }
  if (n) {
    const wired = doc.edges.some((x) => x.from === n.id || x.to === n.id)
    return show(e, [
      { label: '配置', icon: Settings2, run: () => (sel.value = n.id) },
      { label: '复制', icon: Copy, hint: mod + 'C', divided: true, run: () => copy(n) },
      { label: '创建副本', icon: CopyPlus, hint: mod + 'D', run: () => paste(n) },
      { label: '断开所有连线', icon: Unlink, disabled: !wired, run: () => unlink(n.id) },
      { label: '删除', icon: Trash2, hint: 'Del', danger: true, divided: true, run: () => removeNode(n.id) },
    ])
  }
  const here = { x: at.x - NODE_W / 2, y: at.y - NODE_H / 2 }
  const putHere = (kind: ENode['kind'], pick: string) => addNode(kind, here, undefined, pick)
  show(e, [
    ...makers((name) => `添加：${name}`, putHere),
    maker('trigger', (name) => `添加：${name}`, putHere),
    {
      label: '粘贴',
      icon: ClipboardPaste,
      hint: mod + 'V',
      disabled: !clipboard.node,
      run: () => paste(clipboard.node!, here),
    },
    { label: '撤销', icon: Undo2, hint: mod + 'Z', divided: true, disabled: !state.undo, run: undo },
    { label: '重做', icon: Redo2, hint: mod + '⇧Z', disabled: !state.redo, run: redo },
    { label: '整理布局', icon: LayoutGrid, divided: true, run: tidy },
    { label: '适应窗口', icon: Maximize, run: () => canvas.value?.fit() },
  ])
}

function onKey(e: KeyboardEvent) {
  if (connecting.value || picker.value || trying.value || sharing.value || activeConfirm.value) return
  const cmd = e.metaKey || e.ctrlKey
  const key = e.key.toLowerCase()
  if (cmd && key === 's') {
    e.preventDefault()
    return save()
  }
  const t = e.target as HTMLElement
  if (menu.value || t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) return
  if (e.key === 'Delete' || e.key === 'Backspace') removeSelected()
  else if (cmd && key === 'z') e.shiftKey ? redo() : undo()
  else if (cmd && key === 'y') redo()
  else if (cmd && key === 'd' && node.value) paste(node.value)
  else if (cmd && key === 'c' && node.value) copy(node.value)
  else if (cmd && key === 'v' && clipboard.node) paste(clipboard.node)
  else return
  e.preventDefault()
}
function interceptEscape(): boolean {
  if (menu.value) {
    menu.value = null
    return true
  }
  if (sel.value) {
    ;(document.activeElement as HTMLElement | null)?.blur?.()
    sel.value = null
    return true
  }
  if (assisting.value) {
    ;(document.activeElement as HTMLElement | null)?.blur?.()
    assisting.value = false
    return true
  }
  return false
}
onMounted(() => {
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKey)
})

async function close() {
  settle()
  if (
    state.dirty &&
    !(await confirmAction({
      title: '放弃未保存的修改？',
      message: '关闭后，当前未保存的更改将会丢失。',
      confirmText: '放弃并关闭',
      cancelText: '继续编辑',
      danger: true,
    }))
  ) {
    return
  }
  emit('close')
}
const saving = ref(false)
async function save() {
  if (saving.value) return
  saving.value = true
  try {
    settle()
    const body = toRule(doc, props.rule, (t) => !!triggerSchema(t))
    const ok = await hub.run(
      () => (props.rule.id ? put(`/rules/${props.rule.id}`, body) : post('/rules', body)),
      '规则已保存',
    )
    if (ok) emit('saved')
  } finally {
    saving.value = false
  }
}
const sharing = ref<Rule | null>(null)
function share() {
  settle()
  sharing.value = toRule(doc, props.rule, (t) => !!triggerSchema(t))
}
const removing = ref(false)
async function remove() {
  if (removing.value) return
  if (
    !(await confirmAction({
      title: '删除规则',
      message: `删除规则「${doc.name || '未命名规则'}」？此操作不可撤销。`,
      confirmText: '删除规则',
      danger: true,
    }))
  ) {
    return
  }
  removing.value = true
  try {
    const ok = await hub.run(() => del(`/rules/${props.rule.id}`), '已删除')
    if (ok) emit('saved')
  } finally {
    removing.value = false
  }
}
</script>

<template>
  <Drawer title="" full :intercept-escape="interceptEscape" @close="close">
    <template #header>
      <header class="flex items-center gap-3 border-b border-line px-3 py-2">
        <div class="flex min-w-0 flex-1 items-center gap-2">
          <button class="btn btn-ghost px-1.5" title="返回规则列表" aria-label="返回规则列表" @click="close">
            <ArrowLeft :size="16" />
          </button>
          <input v-model="doc.name" class="name" placeholder="未命名规则" aria-label="规则名称" />
          <span v-if="state.dirty" class="shrink-0 text-xs text-mute">未保存</span>
        </div>

        <div class="tools shrink-0">
          <button :disabled="!state.undo" :title="`撤销（${mod}Z）`" aria-label="撤销" @click="undo">
            <Undo2 :size="15" />
          </button>
          <button :disabled="!state.redo" :title="`重做（${mod}⇧Z）`" aria-label="重做" @click="redo">
            <Redo2 :size="15" />
          </button>
          <i />
          <button
            title="再添加一个触发节点：另一批来源和事件，走自己的流程"
            aria-label="添加触发节点"
            @click="add('trigger')"
          >
            <Zap :size="14" /><span class="hidden lg:inline">触发</span>
          </button>
          <i />
          <button
            title="添加一个动作节点：交给 AI、发消息、发请求、跑脚本…"
            aria-label="添加动作节点"
            @click="add('action')"
          >
            <Play :size="14" /><span class="hidden lg:inline">动作</span>
          </button>
          <i />
          <button
            title="添加一个条件节点：按字段、按表达式，或者交给模型判断"
            aria-label="添加条件节点"
            @click="add('condition')"
          >
            <Filter :size="14" /><span class="hidden lg:inline">条件</span>
          </button>
          <i />
          <button title="自动排列所有节点" aria-label="整理布局" @click="tidy">
            <LayoutGrid :size="14" /><span class="hidden lg:inline">整理</span>
          </button>
          <i />
          <button title="不用保存，拿历史事件或模拟事件把这条规则跑一遍" aria-label="试运行" @click="openTry">
            <FlaskConical :size="14" /><span class="hidden lg:inline">试运行</span>
          </button>
          <i />
          <button
            :class="{ on: assisting && !node }"
            title="用自然语言让 AI 帮忙起草、修改或排查当前规则"
            aria-label="AI 助手"
            @click="toggleAssist"
          >
            <Sparkles :size="14" /><span class="hidden lg:inline">AI 助手</span>
          </button>
        </div>

        <div class="flex shrink-0 items-center justify-end gap-2 lg:flex-1">
          <label class="mr-1 flex cursor-pointer items-center gap-2 text-sm whitespace-nowrap text-mute"
            ><input v-model="doc.enabled" type="checkbox" /><span class="hidden sm:inline">启用</span></label
          >
          <button class="btn btn-ghost px-1.5" title="导出规则，发给别人" aria-label="导出规则" @click="share">
            <Share2 :size="15" />
          </button>
          <button
            v-if="rule.id"
            class="btn btn-ghost btn-danger px-1.5"
            :disabled="removing"
            title="删除规则"
            aria-label="删除规则"
            @click="remove"
          >
            <Trash2 :size="15" />
          </button>
          <button class="btn btn-primary" :disabled="saving" :title="`保存（${mod}S）`" @click="save">
            {{ saving ? '保存中…' : '保存' }}
          </button>
        </div>
      </header>
    </template>

    <FlowCanvas
      ref="canvas"
      class="min-w-0 flex-1"
      :nodes="nodes"
      :edges="doc.edges"
      :selected="sel"
      :lit="editor.trialPath.value.lit"
      :pad-right="node || assisting ? PANEL_W : 0"
      @select="sel = $event"
      @move="onMove"
      @connect="connect"
      @spawn="onSpawn"
      @menu="onMenu"
    />
    <p
      v-if="trial && !node && !assisting"
      class="hint trial"
      :class="{ bad: trial.error || trial.run?.status === 'error' }"
    >
      <span
        class="dot"
        :class="
          trial.error || trial.run?.status === 'error' ? 'bad' : trial.run?.dry_run ? 'dry' : trial.run ? 'ok' : ''
        "
      />
      {{ trialText }}
      <button
        v-if="trialHasProblem"
        class="ml-1 inline-flex cursor-pointer items-center gap-1 rounded-md bg-accent-soft px-2 py-0.5 text-xs font-medium text-accent hover:opacity-85"
        @click="askAssistAboutTrial"
      >
        <Sparkles :size="11" />问 AI 排查
      </button>
      <button class="ml-1 cursor-pointer text-mute hover:text-ink" aria-label="清除试运行结果" @click="trial = null">
        <X :size="13" />
      </button>
    </p>
    <p v-else-if="!node && !assisting" class="hint">
      拖动节点右侧的圆点连线，点一下圆点添加下一步 · 右键查看更多操作 · 滚轮平移，{{ mod === '⌘' ? '⌘' : 'Ctrl' }} +
      滚轮缩放
    </p>
    <Teleport to="body">
      <Transition name="popover">
        <ContextMenu v-if="menu" v-bind="menu" @close="menu = null" />
      </Transition>
      <Transition name="modal">
        <RuleExport v-if="sharing" :rule="sharing" @close="sharing = null" />
      </Transition>
      <Transition name="modal" mode="out-in">
        <NodePicker
          v-if="picker"
          :title="picker.title"
          :groups="picker.groups"
          @pick="editor.choose"
          @close="picker = null"
        />
        <ConnectDialog
          v-else-if="connecting"
          :key="connecting.plugin.id"
          :plugin="connecting.plugin"
          :picks="picksFor(hub.events)"
          ok-text="接入并选用"
          @done="editor.connected"
          @close="connecting = null"
        />
        <TryRuleModal v-else-if="trying" :build-rule="buildCurrentRule" @done="onTrialDone" @close="trying = false" />
      </Transition>
    </Teleport>

    <Transition name="panel" mode="out-in">
      <aside
        v-if="node"
        :key="node.id"
        class="pop absolute top-3 right-3 bottom-3 max-w-[calc(100%-1.5rem)] overflow-y-auto p-5"
        :style="{ width: PANEL_W - 24 + 'px' }"
      >
        <component :is="panels[node.kind]" :node="node" @remove="removeNode(node.id)" />
      </aside>
    </Transition>
    <Transition name="panel">
      <aside
        v-show="assisting && !node"
        class="pop absolute top-3 right-3 bottom-3 flex max-w-[calc(100%-1.5rem)] flex-col overflow-hidden p-4"
        :style="{ width: PANEL_W - 24 + 'px' }"
      >
        <AssistPanel
          ref="assistRef"
          :build-rule="buildCurrentRule"
          :trial="trial"
          :trial-text="trialText"
          :initial-prompt="props.assistPrompt"
          :has-nodes="hasMeaningfulNodes"
          @close="assisting = false"
          @apply="applyAssistRule"
          @try-rule="openTry"
          @clear-trial="trial = null"
          @connect="connectAssistPlugin"
        />
      </aside>
    </Transition>
  </Drawer>
</template>

<style scoped>
.name {
  width: 100%;
  max-width: 22rem;
  min-width: 0;
  padding: 3px 8px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  font-size: 15px;
  font-weight: 600;
  outline: none;
  transition:
    border-color 0.12s,
    background-color 0.12s;
}
.name::placeholder {
  color: var(--color-faint);
}
.name:hover {
  background: var(--color-sunken);
}
.name:focus {
  border-color: var(--color-accent);
  background: var(--color-surface);
}

.tools {
  display: flex;
  align-items: center;
  gap: 2px;
  padding: 3px;
  border-radius: 10px;
  background: var(--seg-track);
}
.tools > button {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 9px;
  border-radius: 7px;
  font-size: 13px;
  white-space: nowrap;
  color: var(--color-mute);
  cursor: pointer;
  transition:
    color 0.12s,
    background-color 0.12s,
    transform 0.14s var(--ease-snap);
}
.tools > button:hover {
  background: var(--seg-thumb);
  box-shadow: var(--seg-edge);
  color: var(--color-ink);
}
.tools > button.on {
  background: var(--color-accent-soft);
  color: var(--color-accent);
}
.tools > button:active {
  transform: scale(0.95);
}
.tools > button:disabled {
  opacity: 0.35;
  cursor: default;
  pointer-events: none;
}
.tools > i {
  width: 1px;
  height: 16px;
  margin: 0 4px;
  background: var(--color-line);
}

.hint.trial {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  border: 1px solid var(--color-line);
  border-radius: 999px;
  background: var(--color-surface);
  box-shadow: var(--card-edge);
  font-size: 12.5px;
  color: var(--color-ink);
  pointer-events: auto;
}
.hint {
  position: absolute;
  bottom: 14px;
  left: 50%;
  max-width: min(calc(100% - 14rem), 42rem);
  overflow: hidden;
  font-size: 11.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--color-mute);
  transform: translateX(-50%);
  pointer-events: none;
}
</style>
