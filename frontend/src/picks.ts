import type { HubEvent, IdentityLabel } from './types'
import type { VarGroup, VarItem } from './components/VarPicker.vue'
import type { Picks } from './components/SchemaForm.vue'
import { formatLastContext, indexLabels, resolveActor, resolveConversation, shortIdentityId } from './identities'

export function recentActors(
  events: HubEvent[],
  labels: IdentityLabel[] = [],
  sources?: string[],
  sourceName?: (id: string) => string,
): VarGroup[] {
  const allowed = sources?.length ? new Set(sources) : null
  const idx = indexLabels(labels)
  const seen = new Map<string, VarItem>()

  for (const e of events) {
    if (allowed && !allowed.has(e.source)) continue
    if (!e.actor?.id || e.actor.is_bot) continue
    const dedup = allowed && allowed.size === 1 ? e.actor.id : `${e.source}\0${e.actor.id}`
    if (seen.has(dedup)) continue
    const info = resolveActor(
      e.source,
      e.actor.id,
      labels,
      events,
      { name: e.actor.name, conversation: e.conversation },
      idx,
    )
    const metaParts: string[] = []
    if (info.custom && info.platform && info.platform !== info.custom) metaParts.push(info.platform)
    if (info.named) metaParts.push(info.shortId)
    const ctx = formatLastContext(e)
    const srcTag = !allowed || allowed.size !== 1 ? sourceName?.(e.source) || '' : ''
    seen.set(dedup, {
      expr: e.actor.id,
      label: info.display,
      mono: !info.named,
      badge: srcTag || undefined,
      sample: metaParts.join(' · '),
      detail: ctx,
      editable: {
        source: e.source,
        kind: 'actor',
        id: e.actor.id,
        current: info.directCustom,
        placeholder: info.platform || info.shortId,
      },
    })
  }

  const saved: VarItem[] = []
  for (const l of labels) {
    if (l.kind !== 'actor') continue
    if (allowed && !allowed.has(l.source)) continue
    const dedup = allowed && allowed.size === 1 ? l.id : `${l.source}\0${l.id}`
    if (seen.has(dedup)) continue
    seen.set(dedup, {
      expr: l.id,
      label: l.name,
      badge: !allowed || allowed.size !== 1 ? sourceName?.(l.source) || undefined : undefined,
      sample: shortIdentityId(l.id),
      editable: {
        source: l.source,
        kind: 'actor',
        id: l.id,
        current: l.name,
        placeholder: shortIdentityId(l.id),
      },
    })
    saved.push(seen.get(dedup)!)
  }

  const recent = [...seen.values()].filter((x) => !saved.includes(x))
  const groups: VarGroup[] = [{ title: '最近发过消息的人', items: recent }]
  if (saved.length) groups.push({ title: '已备注的发送者', items: saved })
  return groups
}

export function recentConversations(
  events: HubEvent[],
  source: string | string[],
  labels: IdentityLabel[] = [],
  sourceName?: (id: string) => string,
): VarGroup[] {
  const sources = Array.isArray(source) ? source.filter(Boolean) : source ? [source] : []
  const allowed = sources.length ? new Set(sources) : null
  const single = allowed?.size === 1
  const idx = indexLabels(labels)
  const seen = new Map<string, VarItem>()

  for (const e of events) {
    const c = e.conversation
    if ((allowed && !allowed.has(e.source)) || !c?.id) continue
    const dedup = single ? c.id : `${e.source}\0${c.id}`
    if (seen.has(dedup)) continue
    const info = resolveConversation(
      e.source,
      c.id,
      labels,
      events,
      { kind: c.kind, name: c.name, actor: e.actor },
      idx,
    )
    const sampleParts: string[] = []
    if (!single && sourceName) {
      const srcLabel = sourceName(e.source)
      if (srcLabel) sampleParts.push(srcLabel)
    }
    if (info.custom && info.platform && info.platform !== info.custom) sampleParts.push(info.platform)
    if (info.named) sampleParts.push(info.shortId)
    const ctx = formatLastContext(e)
    seen.set(dedup, {
      expr: c.id,
      label: info.display,
      mono: !info.named,
      badge: info.kindText || undefined,
      sample: sampleParts.join(' · '),
      detail: ctx,
      editable: {
        source: e.source,
        kind: 'conversation',
        id: c.id,
        current: info.directCustom,
        placeholder: info.platform || info.shortId,
      },
    })
  }

  const saved: VarItem[] = []
  for (const l of labels) {
    if (l.kind !== 'conversation') continue
    if (allowed && !allowed.has(l.source)) continue
    const dedup = single ? l.id : `${l.source}\0${l.id}`
    if (seen.has(dedup)) continue
    const sampleParts: string[] = []
    if (!single && sourceName) {
      const srcLabel = sourceName(l.source)
      if (srcLabel) sampleParts.push(srcLabel)
    }
    sampleParts.push(shortIdentityId(l.id))
    saved.push({
      expr: l.id,
      label: l.name,
      sample: sampleParts.join(' · '),
      editable: {
        source: l.source,
        kind: 'conversation',
        id: l.id,
        current: l.name,
        placeholder: shortIdentityId(l.id),
      },
    })
  }

  const groups: VarGroup[] = [{ title: '最近有消息的会话', items: [...seen.values()] }]
  if (saved.length) groups.push({ title: '已备注的会话', items: saved })
  return groups
}

export const picksFor = (
  events: HubEvent[],
  source = '',
  labels: IdentityLabel[] = [],
  sourceName?: (id: string) => string,
): Picks => ({
  actor: recentActors(events, labels, source ? [source] : undefined, sourceName),
  conversation: source ? recentConversations(events, source, labels) : undefined,
})
