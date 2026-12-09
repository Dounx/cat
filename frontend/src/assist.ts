import { ApiError, auth } from './api'
import type { Rule, TrialOutcome } from './types'

export interface AssistMessage {
  role: 'user' | 'assistant'
  content: string
}

export interface AssistStep {
  id?: string
  kind?: string
  title?: string
  detail?: string
  state?: string
}

export interface AssistProgress {
  phase?: 'thinking' | 'validating' | 'repairing'
  message?: string
  text?: string
  delta?: string
  thinking?: string
  thinking_delta?: string
  step?: AssistStep
}

export function applyAssistStep(steps: AssistStep[], incoming: AssistStep): AssistStep[] {
  const next = steps.slice()
  if (incoming.id) {
    const idx = next.findIndex((s) => s.id === incoming.id)
    if (idx >= 0) {
      const prev = next[idx]
      next[idx] = {
        ...prev,
        ...incoming,
        title: incoming.title || prev.title,
        kind: incoming.kind || prev.kind,
        detail: incoming.detail !== undefined ? incoming.detail : prev.detail,
        state: incoming.state || prev.state,
      }
      return next
    }
  }
  next.push({ ...incoming })
  return next
}

export function formatElapsed(ms: number): string {
  const sec = Math.max(1, Math.round(ms / 1000))
  if (sec < 60) return `${sec}s`
  const min = Math.floor(sec / 60)
  const rem = sec % 60
  return rem ? `${min}m ${rem}s` : `${min}m`
}

export interface AssistResult {
  reply: string
  rule?: Rule
  warnings?: string[]
  repaired?: boolean
}

export interface AssistRequest {
  instance: string
  model?: string
  messages: AssistMessage[]
  rule?: Rule
  trial?: TrialOutcome
  stream?: boolean
}

const STORAGE_KEY = 'cat.assist.instance'
const MODEL_STORAGE_PREFIX = 'cat.assist.model.'

export function rememberedAssistInstance(availableIds: string[]): string {
  if (!availableIds.length) return ''
  try {
    const saved = localStorage.getItem(STORAGE_KEY) || ''
    if (saved && availableIds.includes(saved)) return saved
  } catch {}
  return availableIds[0]
}

export function saveAssistInstance(id: string) {
  try {
    if (id) localStorage.setItem(STORAGE_KEY, id)
    else localStorage.removeItem(STORAGE_KEY)
  } catch {}
}

export function rememberedAssistModel(instanceId: string): string {
  if (!instanceId) return ''
  try {
    return localStorage.getItem(MODEL_STORAGE_PREFIX + instanceId) || ''
  } catch {
    return ''
  }
}

export function saveAssistModel(instanceId: string, model: string) {
  if (!instanceId) return
  try {
    const key = MODEL_STORAGE_PREFIX + instanceId
    if (model.trim()) localStorage.setItem(key, model.trim())
    else localStorage.removeItem(key)
  } catch {}
}

export function visibleStreamText(raw: string): { text: string; generatingRule: boolean } {
  const fence = raw.search(/```(?:cat-rule|json)?/i)
  if (fence < 0) return { text: raw.trim(), generatingRule: false }
  const head = raw.slice(0, fence).trim()
  const tail = raw.slice(fence)
  const isRuleFence = /^```cat-rule\b/i.test(tail) || tail.includes('"graph"') || /^```(?:json)?\s*$/i.test(tail)
  if (!isRuleFence) return { text: raw.trim(), generatingRule: false }
  return { text: head, generatingRule: true }
}

const KIND_LABELS: Record<string, string> = {
  trigger: '触发',
  condition: '条件',
  action: '动作',
}

export function summarizeRuleDiff(before: Rule | null, after: Rule): string[] {
  const items: string[] = []
  const afterNodes = after.graph?.nodes || []
  const afterEdges = after.graph?.edges || []
  const beforeNodes = before?.graph?.nodes || []
  const beforeEdges = before?.graph?.edges || []

  if (!before || !beforeNodes.length) {
    const counts = { trigger: 0, condition: 0, action: 0 }
    for (const n of afterNodes) {
      if (n.kind in counts) counts[n.kind as keyof typeof counts]++
    }
    const parts = (Object.entries(counts) as [string, number][])
      .filter(([, n]) => n > 0)
      .map(([k, n]) => `${n} 个${KIND_LABELS[k] || k}`)
    if (parts.length) items.push(`共 ${parts.join('、')}，${afterEdges.length} 条连线`)
    return items
  }

  if (after.name && after.name !== before.name) {
    items.push(`名称：「${after.name}」`)
  }

  const prevMap = new Map(beforeNodes.map((n) => [n.id, n]))
  const nextMap = new Map(afterNodes.map((n) => [n.id, n]))

  let added = 0
  let updated = 0
  let removed = 0

  for (const [id, n] of nextMap) {
    const old = prevMap.get(id)
    if (!old) {
      added++
      continue
    }
    const cleanOld = { ...old, meta: undefined }
    const cleanNew = { ...n, meta: undefined }
    if (JSON.stringify(cleanOld) !== JSON.stringify(cleanNew)) updated++
  }
  for (const id of prevMap.keys()) {
    if (!nextMap.has(id)) removed++
  }

  const changes: string[] = []
  if (added) changes.push(`新增 ${added} 个节点`)
  if (updated) changes.push(`调整 ${updated} 个节点`)
  if (removed) changes.push(`移除 ${removed} 个节点`)
  if (changes.length) items.push(changes.join('，'))

  if (JSON.stringify(beforeEdges) !== JSON.stringify(afterEdges)) {
    items.push(`连线更新为 ${afterEdges.length} 条`)
  }

  if (!items.length) items.push(`保持 ${afterNodes.length} 个节点、${afterEdges.length} 条连线`)
  return items
}

export function parseSSEChunks(buffer: string, onEvent: (eventName: string, data: string) => void): string {
  const normalized = buffer.replace(/\r\n/g, '\n')
  const parts = normalized.split('\n\n')
  const rest = parts.pop() || ''
  for (const frame of parts) {
    if (!frame.trim()) continue
    let eventName = 'message'
    const dataLines: string[] = []
    for (const line of frame.split('\n')) {
      if (line.startsWith('event:')) eventName = line.slice(6).trim()
      else if (line.startsWith('data:')) dataLines.push(line.slice(5).trimStart())
    }
    if (dataLines.length) onEvent(eventName, dataLines.join('\n'))
  }
  return rest
}

export async function streamAssist(
  req: AssistRequest,
  onProgress: (ev: AssistProgress) => void,
  signal?: AbortSignal,
): Promise<AssistResult> {
  const res = await fetch('/api/rules/assist', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...req, stream: true }),
    signal,
  })
  if (res.status === 401) auth.onUnauthorized()
  if (!res.ok) {
    const errBody = await res.json().catch(() => ({}))
    throw new ApiError(res.status, errBody.error || res.statusText)
  }

  const ct = res.headers.get('Content-Type') || ''
  if (!ct.includes('text/event-stream') || !res.body) {
    return (await res.json()) as AssistResult
  }

  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let done: AssistResult | null = null
  let streamErr = ''

  const handle = (eventName: string, data: string) => {
    let parsed: any
    try {
      parsed = JSON.parse(data)
    } catch {
      return
    }
    if (eventName === 'progress') onProgress(parsed as AssistProgress)
    else if (eventName === 'done') done = parsed as AssistResult
    else if (eventName === 'error') streamErr = parsed?.error || '生成失败'
  }

  try {
    while (true) {
      const { value, done: eof } = await reader.read()
      if (value) {
        buffer = parseSSEChunks(buffer + decoder.decode(value, { stream: true }), handle)
      }
      if (eof) {
        if (buffer.trim()) parseSSEChunks(buffer + '\n\n', handle)
        break
      }
    }
  } finally {
    reader.releaseLock()
  }

  if (streamErr) throw new Error(streamErr)
  if (!done) throw new Error('助手未返回完整结果')
  return done
}
