import { compile, type Builder } from './condition'
import type { GraphEdge, GraphNode, Rule, Visit } from './types'

export const NODE_W = 208
export const NODE_H = 64
const IMPLICIT_TRIGGER = 'trigger'
export const ELSE = 'else'
export const JUDGE = 'judge'

export interface ENode {
  id: string
  kind: 'trigger' | 'condition' | 'action'
  x: number
  y: number
  sources: string[]
  pickedTypes: string[]
  otherTypes: string
  builder: Builder
  expr: string
  ask: boolean
  choices: string[]
  instance: string
  action: string
  params: Record<string, unknown>
  continue_on_error?: boolean
  timeout_seconds?: number
  retries?: number
  retry_wait_seconds?: number
  stream_reply?: boolean
}
export interface Doc {
  name: string
  enabled: boolean
  nodes: ENode[]
  edges: GraphEdge[]
}

export const edgeKey = (e: GraphEdge) => `${e.from}|${e.to}|${e.branch || ''}`
export const conditionOf = (n: ENode) => (n.builder.mode === 'builder' ? compile(n.builder) : n.expr.trim())
export const parseTypes = (text: string) => text.split(/[,，\s]+/).filter(Boolean)
export const typesOf = (n: ENode) => [...n.pickedTypes, ...parseTypes(n.otherTypes)]

export function blankNode(kind: ENode['kind'], id: string, x = 0, y = 0): ENode {
  return {
    id,
    kind,
    x,
    y,
    sources: [],
    pickedTypes: [],
    otherTypes: '',
    builder: { mode: 'builder', join: 'and', rows: [] },
    expr: '',
    ask: false,
    choices: [],
    instance: '',
    action: '',
    params: {},
  }
}

export const choicesOf = (n: ENode) => [...new Set(n.choices.map((c) => c.trim()).filter((c) => c && c !== ELSE))]
export function outcomes(n: ENode): { branch: string; label?: string }[] {
  if (n.kind !== 'condition') return [{ branch: '' }]
  const list = choicesOf(n)
  if (!list.length)
    return [
      { branch: '', label: '是' },
      { branch: ELSE, label: '否' },
    ]
  return [...list.map((c) => ({ branch: c, label: c })), { branch: ELSE, label: '其他' }]
}

export function freshId(doc: Doc, kind: ENode['kind']): string {
  const prefix = { trigger: 't', condition: 'c', action: 's' }[kind]
  let n = doc.nodes.filter((x) => x.kind === kind).length + 1
  while (doc.nodes.some((x) => x.id === prefix + n)) n++
  return prefix + n
}

export function fromRule(rule: Rule, declared: Set<string>): Doc {
  const doc: Doc = {
    name: rule.name || '',
    enabled: rule.enabled,
    nodes: [],
    edges: [],
  }
  const trigger = (
    id: string,
    sources?: string[],
    types?: string[],
    at?: { x?: number; y?: number },
    params?: Record<string, unknown>,
  ) => {
    const t = blankNode('trigger', id, at?.x, at?.y)
    t.sources = [...(sources || [])]
    t.params = { ...params }
    t.pickedTypes = (types || []).filter((x) => declared.has(x))
    t.otherTypes = (types || []).filter((x) => !declared.has(x)).join(', ')
    doc.nodes.push(t)
    return t
  }
  let placed = false
  if (rule.graph) {
    const stored = rule.graph.nodes || []
    let own = ''
    if (!stored.some((n) => n.kind === 'trigger')) {
      own = 't1'
      while (stored.some((n) => n.id === own)) own += '_'
      trigger(own, rule.sources, rule.types, rule.meta?.trigger)
    }
    for (const n of stored) {
      if (n.kind === 'trigger') {
        trigger(n.id, n.sources, n.types, n.meta, n.params)
        continue
      }
      const node = blankNode(n.kind, n.id, n.meta?.x, n.meta?.y)
      if (n.kind === 'condition') {
        node.expr = n.condition || ''
        node.builder = n.meta?.builder || { mode: n.condition ? 'expr' : 'builder', join: 'and', rows: [] }
        node.choices = [...(n.choices || [])]
        node.ask = !!n.instance
        if (node.ask)
          Object.assign(node, {
            instance: n.instance,
            action: n.action || JUDGE,
            params: n.params || {},
            timeout_seconds: n.timeout_seconds,
          })
      } else {
        Object.assign(node, {
          instance: n.instance,
          action: n.action,
          params: n.params || {},
          continue_on_error: n.continue_on_error,
          timeout_seconds: n.timeout_seconds,
          retries: n.retries,
          retry_wait_seconds: n.retry_wait_seconds,
          stream_reply: n.stream_reply,
        })
      }
      doc.nodes.push(node)
    }
    doc.edges = (rule.graph.edges || []).map((e) => ({
      from: own && e.from === IMPLICIT_TRIGGER ? own : e.from,
      to: e.to,
      ...(e.branch ? { branch: e.branch } : {}),
    }))
    placed = stored.every((n) => typeof n.meta?.x === 'number') && (!own || typeof rule.meta?.trigger?.x === 'number')
  } else {
    let prev = trigger('t1', rule.sources, rule.types).id
    const builder: Builder | undefined = rule.meta?.builder
    if (rule.condition || builder?.rows?.length) {
      const c = blankNode('condition', 'c1')
      c.expr = rule.condition || ''
      c.builder = builder || { mode: 'expr', join: 'and', rows: [] }
      doc.nodes.push(c)
      doc.edges.push({ from: prev, to: c.id })
      prev = c.id
    }
    for (const s of rule.steps || []) {
      const node = blankNode('action', s.id || freshId(doc, 'action'))
      Object.assign(node, {
        instance: s.instance,
        action: s.action,
        params: s.params || {},
        continue_on_error: s.continue_on_error,
        timeout_seconds: s.timeout_seconds,
        retries: s.retries,
        retry_wait_seconds: s.retry_wait_seconds,
        stream_reply: s.stream_reply,
      })
      doc.nodes.push(node)
      doc.edges.push({ from: prev, to: node.id })
      prev = node.id
    }
  }
  if (!placed) layout(doc)
  return doc
}

export function toRule(doc: Doc, base: Rule, asks: (t: ENode) => boolean = () => true): Rule {
  const ways = new Map(doc.nodes.map((n) => [n.id, outcomes(n).map((o) => o.branch)]))
  const edges: GraphEdge[] = doc.edges.filter((e) => ways.get(e.from)?.includes(e.branch || ''))
  const nodes: GraphNode[] = doc.nodes.map((n) => {
    const at = { x: n.x, y: n.y }
    if (n.kind === 'trigger')
      return {
        id: n.id,
        kind: n.kind,
        instance: '',
        action: '',
        sources: n.sources,
        types: typesOf(n),
        ...(Object.keys(n.params).length && asks(n) ? { params: n.params } : {}),
        meta: at,
      }
    if (n.kind === 'condition') {
      const choices = choicesOf(n)
      return {
        id: n.id,
        kind: n.kind,
        instance: n.ask ? n.instance : '',
        action: n.ask ? n.action || JUDGE : '',
        ...(n.ask ? { params: n.params, timeout_seconds: n.timeout_seconds || undefined } : {}),
        condition: n.ask ? '' : conditionOf(n),
        ...(choices.length ? { choices } : {}),
        meta: { ...at, builder: n.builder },
      }
    }
    return {
      id: n.id,
      kind: n.kind,
      instance: n.instance,
      action: n.action,
      params: n.params,
      continue_on_error: n.continue_on_error || undefined,
      timeout_seconds: n.timeout_seconds || undefined,
      retries: n.retries || undefined,
      retry_wait_seconds: (n.retries && n.retry_wait_seconds) || undefined,
      stream_reply: n.stream_reply || undefined,
      meta: at,
    }
  })
  const meta: Record<string, any> = { ...base.meta }
  delete meta.builder
  delete meta.trigger
  const triggers = doc.nodes.filter((n) => n.kind === 'trigger')
  const union = (lists: string[][]) => (lists.some((l) => !l.length) ? [] : [...new Set(lists.flat())])
  return {
    id: base.id,
    name: doc.name,
    enabled: doc.enabled,
    sources: union(triggers.map((t) => t.sources)),
    types: union(triggers.map(typesOf)),
    condition: '',
    steps: [],
    graph: { nodes, edges },
    meta,
  }
}

export function tracePath(doc: Doc, trace: Visit[] = []): { visits: Visit[]; lit: Set<string> } {
  const own = doc.nodes.some((n) => n.id === IMPLICIT_TRIGGER) ? '' : doc.nodes.find((n) => n.kind === 'trigger')?.id
  const at = (id?: string) => (id === IMPLICIT_TRIGGER && own ? own : id)
  const visits = trace.map((v) => ({ ...v, node: at(v.node)!, from: at(v.from) }))
  const lit = new Set(visits.filter((v) => v.from).map((v) => edgeKey({ from: v.from!, to: v.node, branch: v.via })))
  return { visits, lit }
}

export function endlessLoop(doc: Doc, from: string, to: string): boolean {
  const plain = (id: string) => doc.nodes.find((n) => n.id === id)?.kind !== 'condition'
  if (!plain(from) || !plain(to)) return false
  const todo = [to]
  const seen = new Set<string>()
  while (todo.length) {
    const id = todo.pop()!
    if (id === from) return true
    if (seen.has(id)) continue
    seen.add(id)
    for (const e of doc.edges) if (e.from === id && plain(e.to)) todo.push(e.to)
  }
  return false
}

export function backWires(doc: Doc): Set<string> {
  const back = new Set<string>()
  const state = new Map<string, 'on' | 'done'>()
  const visit = (id: string) => {
    state.set(id, 'on')
    for (const e of doc.edges) {
      if (e.from !== id) continue
      if (state.get(e.to) === 'on') back.add(edgeKey(e))
      else if (!state.has(e.to)) visit(e.to)
    }
    state.set(id, 'done')
  }
  for (const n of doc.nodes) if (n.kind === 'trigger') visit(n.id)
  for (const n of doc.nodes) if (!state.has(n.id)) visit(n.id)
  return back
}

export function onLoop(doc: Doc, id: string): boolean {
  const todo = doc.edges.filter((e) => e.from === id).map((e) => e.to)
  const seen = new Set<string>()
  while (todo.length) {
    const at = todo.pop()!
    if (at === id) return true
    if (seen.has(at)) continue
    seen.add(at)
    for (const e of doc.edges) if (e.from === at) todo.push(e.to)
  }
  return false
}

export function upstreamActions(doc: Doc, id: string): ENode[] {
  const seen = new Set<string>()
  const order: string[] = []
  const visit = (at: string) => {
    for (const e of doc.edges) {
      if (e.to !== at || seen.has(e.from)) continue
      seen.add(e.from)
      visit(e.from)
      order.push(e.from)
    }
  }
  visit(id)
  return order
    .map((x) => doc.nodes.find((n) => n.id === x)!)
    .filter((n) => n?.kind === 'action' || (n?.kind === 'condition' && n.ask))
}

export function layout(doc: Doc) {
  const back = backWires(doc)
  const depth = new Map<string, number>()
  const depthOf = (id: string): number => {
    if (depth.has(id)) return depth.get(id)!
    const before = doc.edges.filter((e) => e.to === id && !back.has(edgeKey(e))).map((e) => depthOf(e.from))
    const own = doc.nodes.find((n) => n.id === id)?.kind === 'trigger' ? 0 : 1
    const d = before.length ? Math.max(...before) + 1 : own
    depth.set(id, d)
    return d
  }
  const order: string[] = []
  const walk = (id: string) => {
    if (order.includes(id)) return
    order.push(id)
    const out = doc.edges.filter((x) => x.from === id).sort((a, b) => (a.branch ? 1 : 0) - (b.branch ? 1 : 0))
    for (const e of out) walk(e.to)
  }
  for (const n of doc.nodes) if (n.kind === 'trigger') walk(n.id)
  for (const n of doc.nodes) walk(n.id)
  const cols: string[][] = []
  for (const id of order) (cols[depthOf(id)] ||= []).push(id)
  const gapX = 88
  const gapY = 32
  cols.forEach((ids, c) =>
    ids?.forEach((id, i) => {
      const n = doc.nodes.find((x) => x.id === id)!
      n.x = c * (NODE_W + gapX)
      n.y = Math.round((i - (ids.length - 1) / 2) * (NODE_H + gapY))
    }),
  )
}

export const clipboard: { node: ENode | null } = { node: null }
