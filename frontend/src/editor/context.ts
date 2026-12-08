import { computed, inject, provide, reactive, ref, type Component, type InjectionKey, type Ref } from 'vue'
import {
  Bell,
  BrainCircuit,
  Cable,
  Cat,
  Clock,
  Database,
  Filter,
  Globe,
  Layers,
  Play,
  Reply,
  ShieldCheck,
  Terminal,
  Timer,
  Webhook,
  Wrench,
  Zap,
} from 'lucide-vue-next'
import { useHub } from '../hub'
import { commonFields, operators } from '../condition'
import { ELSE, outcomes, tracePath, typesOf, upstreamActions, type Doc, type ENode } from '../graph'
import { resolveActor, resolveAnyIdentity, resolveConversation } from '../identities'
import { fieldLabel, isKnownField } from '../labels'
import type { ActionSpec, TrialOutcome, Visit } from '../types'
import type { CanvasNode } from '../components/FlowCanvas.vue'
import type { VarGroup } from '../components/VarPicker.vue'
import { SELF, SOURCE, kindIcon, usePicking } from './picking'

const brief = (v: unknown) =>
  v === undefined || v === null ? '' : (typeof v === 'string' ? v : JSON.stringify(v)).replace(/\s+/g, ' ').slice(0, 40)
const dig = (obj: unknown, path: string) => path.split('.').reduce((o: any, k) => o?.[k], obj)

export function createEditor(doc: Doc, sel: Ref<string | null>) {
  const hub = useHub()
  const node = computed(() => doc.nodes.find((n) => n.id === sel.value))

  const sourceInstances = computed(() =>
    hub.instances.filter((i) => hub.pluginOf(i.plugin)?.capabilities.includes('source')),
  )
  const triggers = computed(() => doc.nodes.filter((n) => n.kind === 'trigger'))
  const listening = (t: ENode) =>
    sourceInstances.value.filter((i) => (t.sources.length ? t.sources.includes(i.id) : i.id !== SELF))
  const allListening = computed(() => {
    const ids = new Set(triggers.value.flatMap((t) => listening(t).map((i) => i.id)))
    return sourceInstances.value.filter((i) => ids.has(i.id))
  })
  const eventsOf = (pluginId: string) => hub.pluginOf(pluginId)?.events || []
  const typeTitle = (type: string) => hub.plugins.flatMap((p) => p.events || []).find((e) => e.type === type)?.title
  const narrowed = reactive(new Set<string>())
  const anyType = (t: ENode) => !typesOf(t).length && !narrowed.has(t.id + ':type')
  function triggerSchema(t: ENode) {
    const plugins = new Set(t.sources.map((id) => hub.instanceOf(id)?.plugin || ''))
    return plugins.size === 1 ? hub.pluginOf([...plugins][0])?.trigger_params : undefined
  }
  const asked = (t: ENode) =>
    triggerSchema(t)
      ? Object.values(t.params)
          .filter((v): v is string => typeof v === 'string')
          .flatMap((v) => v.split('\n'))
          .map((line) => line.trim())
          .filter((line) => line && !line.startsWith('#'))
      : []
  const triggerTitle = (t: ENode) => (t.sources.length ? t.sources.map(hub.instanceName).join('、') : '所有接入')
  const triggerSummary = (t: ENode) => {
    const types = typesOf(t)
    const lines = asked(t)
    const of = lines.length ? `${lines[0]}${lines.length > 1 ? ` 等 ${lines.length} 个` : ''} · ` : ''
    const what = of + (types.length ? types.map((x) => typeTitle(x) || x).join('、') : '任何事件')
    return what
  }

  const testEventId = ref('')
  const scopedEvents = computed(() => {
    const ids = new Set(allListening.value.map((i) => i.id))
    return hub.events.filter((e) => ids.has(e.source)).slice(0, 30)
  })
  const sampleEvent = computed(() => hub.events.find((e) => e.id === testEventId.value) || scopedEvents.value[0])
  const fieldHints = computed(() => {
    const extra = Object.keys(sampleEvent.value?.payload || {}).map((k) => `payload.${k}`)
    return [...new Set([...commonFields, ...extra])]
  })

  function conditionValueDisplay(field: string, opId: string, raw: string): string {
    const f = field.trim()
    if (f !== 'conversation.id' && f !== 'actor.id') return raw
    const kind = f === 'conversation.id' ? 'conversation' : 'actor'
    const sources = allListening.value.map((i) => i.id)
    const resolveOne = (v: string) => {
      const hit = resolveAnyIdentity(kind, v, hub.labels, hub.events, sources)
      return hit?.resolved.named ? hit.resolved.display : v
    }
    if (opId === 'in') {
      return raw
        .split(/[,，\s]+/)
        .filter(Boolean)
        .map(resolveOne)
        .join('、')
    }
    return resolveOne(raw)
  }

  function conditionTitle(n: ENode): string {
    if (n.ask)
      return (
        named(String(n.params?.prompt || ''), n)
          .replace(/\s+/g, ' ')
          .trim() || '还没写要判断什么'
      )
    if (n.builder.mode === 'expr' && n.choices.length) return n.expr.trim() || '还没写表达式'
    if (n.builder.mode === 'expr') return n.expr.trim() || '总是成立'
    const rows = n.builder.rows.filter((r) => r.field.trim())
    if (!rows.length) return '总是成立'
    return rows
      .map((r) => {
        const op = operators.find((o) => o.id === r.op)
        const val = op?.noValue ? '' : conditionValueDisplay(r.field, r.op, r.value)
        return [fieldLabel(r.field), op?.label, val].filter(Boolean).join(' ')
      })
      .join(n.builder.join === 'and' ? ' 且 ' : ' 或 ')
  }
  const typedRows = reactive(new Set<object>())
  function verdict(n: ENode, v?: Visit): string {
    if (!v) return ''
    if (v.error) return '没能判断'
    if (!n.choices.length) return `判断为：${v.branch === ELSE ? '否' : '是'}`
    return `判断为：${v.branch === ELSE ? `其他${v.value == null ? '' : `（${brief(v.value)}）`}` : v.branch}`
  }

  function actionsFor(n: ENode): ActionSpec[] {
    if (n.instance !== SOURCE) return hub.pluginOf(hub.instanceOf(n.instance)?.plugin || '')?.actions || []
    const seen = new Map<string, ActionSpec>()
    for (const i of allListening.value) for (const a of hub.pluginOf(i.plugin)?.actions || []) seen.set(a.name, a)
    return [...seen.values()]
  }
  const specOf = (n: ENode) => actionsFor(n).find((a) => a.name === n.action)
  const targetName = (n: ENode) => (n.instance === SOURCE ? '原路回复' : hub.instanceName(n.instance) || '未选择')
  const actionTitle = (n: ENode) => specOf(n)?.title || n.action || '未选择动作'
  function actionSummary(n: ENode): string {
    if (n.instance === 'delay') {
      const secs = n.params?.seconds ?? 60
      const note = typeof n.params?.note === 'string' ? n.params.note.trim() : ''
      return note ? `等待 ${secs} 秒 · ${named(note, n)}` : `等待 ${secs} 秒`
    }
    if (n.instance === 'cooldown') {
      const secs = n.params?.seconds ?? 60
      const key = typeof n.params?.key === 'string' ? n.params.key.trim() : ''
      return key ? `冷却 ${secs} 秒 · ${named(key, n)}` : `冷却 ${secs} 秒`
    }
    if (n.instance === 'approval') {
      const title = typeof n.params?.title === 'string' ? n.params.title.trim() : ''
      if (title) return named(title, n).replace(/\s+/g, ' ')
    }
    const schema = specOf(n)?.params
    const props = schema?.properties || {}
    const order = schema?.['x-order'] || []
    const entries = Object.entries(n.params || {}).sort(([a], [b]) => {
      const ra = order.indexOf(a)
      const rb = order.indexOf(b)
      return (ra < 0 ? order.length : ra) - (rb < 0 ? order.length : rb)
    })
    const text = entries.find(([k, v]) => typeof v === 'string' && v.trim() && !props[k]?.enum)
    let body = ''
    if (text) {
      const [key, val] = text
      const raw = String(val)
      const pickKind = props[key]?.['x-pick']
      if (
        (pickKind === 'conversation' || pickKind === 'actor') &&
        !raw.includes('{{') &&
        n.instance &&
        n.instance !== SOURCE
      ) {
        const info =
          pickKind === 'conversation'
            ? resolveConversation(n.instance, raw.trim(), hub.labels, hub.events)
            : resolveActor(n.instance, raw.trim(), hub.labels, hub.events)
        body = info.display
      } else {
        body = named(raw, n).replace(/\s+/g, ' ')
      }
    }
    if (n.stream_reply) return body ? `流式回复 · ${body}` : '流式回复'
    return body
  }
  function resetParams(n: ENode) {
    const params: Record<string, unknown> = {}
    for (const [key, s] of Object.entries(specOf(n)?.params?.properties || {})) {
      if (s.default !== undefined) params[key] = s.default
    }
    n.params = params
  }
  const pluginIcons: Record<string, Component> = {
    bell: Bell,
    cable: Cable,
    cat: Cat,
    clock: Clock,
    database: Database,
    globe: Globe,
    layers: Layers,
    'shield-check': ShieldCheck,
    terminal: Terminal,
    timer: Timer,
    webhook: Webhook,
  }
  function targetIcon(instance: string): Component {
    if (instance === SOURCE) return Reply
    const p = hub.pluginOf(hub.instanceOf(instance)?.plugin || '')
    if (!p) return Play
    if (p.icon && pluginIcons[p.icon]) return pluginIcons[p.icon]
    return p.singleton ? Wrench : kindIcon[p.category]
  }

  const trial = ref<null | TrialOutcome>(null)
  const trialSteps = (id: string) => trial.value?.run?.steps.filter((s) => s.id === id) || []
  const trialStep = (id: string) => trialSteps(id).pop()
  const trialPath = computed(() => tracePath(doc, trial.value?.run?.trace))
  const trialVisits = (id: string) => trialPath.value.visits.filter((v) => v.node === id)

  function canvasNode(n: ENode): CanvasNode {
    const at = { id: n.id, kind: n.kind, x: n.x, y: n.y }
    const came = trialVisits(n.id).pop()
    const ran = trialStep(n.id)
    if (n.kind === 'trigger')
      return {
        ...at,
        icon: Zap,
        label: '触发',
        title: triggerTitle(n),
        sub: triggerSummary(n),
        state: came ? 'ok' : undefined,
      }
    if (n.kind === 'condition') {
      const failed = !!came?.error || !!ran?.error
      const isDry = !!ran?.dry_run && !failed
      return {
        ...at,
        icon: n.ask ? BrainCircuit : Filter,
        label: n.ask ? `模型判断 · ${hub.instanceName(n.instance) || '未选择'}` : '条件',
        title: conditionTitle(n),
        sub: verdict(n, came),
        outs: outcomes(n),
        bad: (n.ask && (!specOf(n) || !String(n.params?.prompt || '').trim())) || failed,
        state: came || ran ? (failed ? 'bad' : isDry ? 'dry' : 'ok') : undefined,
        badge: isDry ? '仅演练' : undefined,
      }
    }
    const isDry = !!ran?.dry_run && !ran?.error
    return {
      ...at,
      icon: targetIcon(n.instance),
      label: targetName(n),
      title: actionTitle(n),
      sub: actionSummary(n),
      bad: !specOf(n) || !!ran?.error,
      state: ran ? (ran.error ? 'bad' : isDry ? 'dry' : 'ok') : undefined,
      badge: isDry ? '仅演练' : undefined,
    }
  }

  function variablesFor(n: ENode): VarGroup[] {
    const groups: VarGroup[] = [
      {
        title: '事件',
        items: fieldHints.value
          .filter((f) => !sampleEvent.value || f === 'payload.text' || dig(sampleEvent.value, f) !== undefined)
          .map((f) => ({ expr: f, label: fieldLabel(f), sample: brief(dig(sampleEvent.value, f)) })),
      },
    ]
    for (const prev of upstreamActions(doc, n.id)) {
      const tried = trialStep(prev.id)
      let output = tried?.held ? undefined : tried?.output
      for (const run of output ? [] : hub.runs) {
        output = run.steps?.find((s) => s.action === prev.action && s.output && !s.held)?.output
        if (output) break
      }
      const keys = Object.keys(output || {})
      const who = targetName(prev)
      groups.push({
        title: `${who} · ${actionTitle(prev)}`,
        items: keys.length
          ? keys.map((k) => ({
              expr: `steps.${prev.id}.${k}`,
              label: k === 'text' ? `${who} 的输出` : `${who} 的 ${k}`,
              sample: brief(output![k]),
            }))
          : [{ expr: `steps.${prev.id}`, label: `${who} 的全部输出`, sample: '试运行一次后可以选具体的值' }],
      })
    }
    return groups
  }
  function named(text: string, n: ENode): string {
    if (!text.includes('{{')) return text
    const names = new Map<string, string>()
    for (const g of variablesFor(n)) for (const v of g.items) if (v.label) names.set(v.expr, v.label)
    return text.replace(/\{\{\s*([^{}]+?)\s*\}\}/g, (raw, expr: string) => {
      const label = names.get(expr) || (isKnownField(expr) ? fieldLabel(expr) : '')
      return label ? `「${label}」` : raw
    })
  }

  const picking = usePicking(sourceInstances, targetIcon)

  return {
    doc,
    sel,
    node,
    sourceInstances,
    triggers,
    listening,
    allListening,
    eventsOf,
    typeTitle,
    narrowed,
    anyType,
    triggerSchema,
    triggerTitle,
    triggerSummary,
    testEventId,
    scopedEvents,
    fieldHints,
    conditionTitle,
    typedRows,
    verdict,
    actionsFor,
    specOf,
    targetName,
    actionTitle,
    actionSummary,
    resetParams,
    targetIcon,
    trial,
    trialStep,
    trialSteps,
    trialPath,
    trialVisits,
    canvasNode,
    variablesFor,
    ...picking,
  }
}

export type Editor = ReturnType<typeof createEditor>

const KEY: InjectionKey<Editor> = Symbol('rule-editor')
export const provideEditor = (editor: Editor) => provide(KEY, editor)
export const useEditor = () => inject(KEY)!
