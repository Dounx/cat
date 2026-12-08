import { clock, summarize } from './hub'
import type { HubEvent, IdentityKind, IdentityLabel } from './types'

const kindNames: Record<string, string> = {
  group: '群聊',
  private: '私聊',
  channel: '频道',
}

export function kindLabel(kind?: string): string {
  if (!kind) return ''
  return kindNames[kind] || kind
}

export function shortIdentityId(id: string): string {
  const s = id.trim()
  if (s.length <= 22 || s.includes('@') || s.includes('/')) return s
  const colon = s.indexOf(':')
  if (colon > 0 && colon < 10) {
    const prefix = s.slice(0, colon)
    const rest = s.slice(colon + 1)
    if (rest.length > 14) {
      return `${prefix}:${rest.slice(0, 8)}…${rest.slice(-5)}`
    }
    return s
  }
  return `${s.slice(0, 10)}…${s.slice(-6)}`
}

export function labelKey(source: string, kind: IdentityKind, id: string): string {
  return `${source}\0${kind}\0${id}`
}

export function indexLabels(labels: IdentityLabel[]): Map<string, string> {
  const m = new Map<string, string>()
  for (const l of labels) {
    if (l.source && l.kind && l.id && l.name) {
      m.set(labelKey(l.source, l.kind, l.id), l.name)
    }
  }
  return m
}

export function previewText(ev?: HubEvent, max = 42): string {
  if (!ev) return ''
  const raw = summarize(ev).replace(/\s+/g, ' ').trim()
  if (raw) return raw.length > max ? raw.slice(0, max - 1) + '…' : raw
  if (ev.type === 'notice') return '收到通知'
  return ''
}

export function formatLastContext(ev?: HubEvent, max = 40): string {
  if (!ev) return ''
  const time = ev.time ? clock(ev.time) : ''
  const text = previewText(ev, max)
  if (time && text) return `${time} · ${text}`
  return text || time
}

export interface ResolvedIdentity {
  id: string
  shortId: string
  kind: string
  kindText: string
  directCustom: string
  custom: string
  platform: string
  display: string
  fullDisplay: string
  named: boolean
  lastText: string
  lastTime: string
  actorId: string
}

export function resolveConversation(
  source: string,
  convId: string,
  labels: IdentityLabel[],
  events: HubEvent[],
  hint?: { kind?: string; name?: string; actor?: { id?: string; name?: string } },
  map?: Map<string, string>,
): ResolvedIdentity {
  const idx = map || indexLabels(labels)
  let kind = hint?.kind || ''
  let platform = hint?.name || ''
  let actorId = hint?.actor?.id || ''
  let actorName = hint?.actor?.name || ''
  let lastText = ''
  let lastTime = ''

  for (const e of events) {
    if (source && e.source !== source) continue
    if (e.conversation?.id !== convId) continue
    if (!kind && e.conversation.kind) kind = e.conversation.kind
    if (!platform && e.conversation.name) platform = e.conversation.name
    if (!actorId && e.actor?.id && !e.actor.is_bot) actorId = e.actor.id
    if (!actorName && e.actor?.name && !e.actor.is_bot) actorName = e.actor.name
    if (!lastTime && e.time) lastTime = clock(e.time)
    if (!lastText) {
      const snippet = previewText(e)
      if (snippet) lastText = snippet
    }
    if (kind && (platform || (kind === 'private' && actorName)) && actorId && lastText && lastTime) break
  }

  if (!platform && kind === 'private' && actorName) platform = actorName
  const directCustom = source ? idx.get(labelKey(source, 'conversation', convId)) || '' : ''
  const inherited =
    !directCustom && source && kind === 'private' && actorId ? idx.get(labelKey(source, 'actor', actorId)) || '' : ''
  const custom = directCustom || inherited
  const shortId = shortIdentityId(convId)

  return {
    id: convId,
    shortId,
    kind,
    kindText: kindLabel(kind),
    directCustom,
    custom,
    platform,
    display: custom || platform || shortId,
    fullDisplay: custom || platform || convId,
    named: Boolean(custom || platform),
    lastText,
    lastTime,
    actorId,
  }
}

export function resolveActor(
  source: string,
  actorId: string,
  labels: IdentityLabel[],
  events: HubEvent[],
  hint?: { name?: string; conversation?: { id?: string; kind?: string } },
  map?: Map<string, string>,
): ResolvedIdentity {
  const idx = map || indexLabels(labels)
  let platform = hint?.name || ''
  let privateConvId = hint?.conversation?.kind === 'private' ? hint.conversation.id || '' : ''
  let lastText = ''
  let lastTime = ''

  for (const e of events) {
    if (source && e.source !== source) continue
    if (e.actor?.id !== actorId) continue
    if (!platform && e.actor.name) platform = e.actor.name
    if (!privateConvId && e.conversation?.kind === 'private' && e.conversation.id) {
      privateConvId = e.conversation.id
    }
    if (!lastTime && e.time) lastTime = clock(e.time)
    if (!lastText) {
      const snippet = previewText(e)
      if (snippet) lastText = snippet
    }
    if (platform && privateConvId && lastText && lastTime) break
  }

  const directCustom = source ? idx.get(labelKey(source, 'actor', actorId)) || '' : ''
  const inherited =
    !directCustom && source && privateConvId ? idx.get(labelKey(source, 'conversation', privateConvId)) || '' : ''
  const custom = directCustom || inherited
  const shortId = shortIdentityId(actorId)

  return {
    id: actorId,
    shortId,
    kind: '',
    kindText: '',
    directCustom,
    custom,
    platform,
    display: custom || platform || shortId,
    fullDisplay: custom || platform || actorId,
    named: Boolean(custom || platform),
    lastText,
    lastTime,
    actorId,
  }
}

export function resolveEventActor(
  ev: HubEvent,
  labels: IdentityLabel[],
  map?: Map<string, string>,
): ResolvedIdentity | null {
  if (!ev.actor?.id) return null
  const idx = map || indexLabels(labels)
  const directCustom = idx.get(labelKey(ev.source, 'actor', ev.actor.id)) || ''
  const inherited =
    !directCustom && ev.conversation?.kind === 'private' && ev.conversation.id
      ? idx.get(labelKey(ev.source, 'conversation', ev.conversation.id)) || ''
      : ''
  const custom = directCustom || inherited
  const platform = ev.actor.name || ''
  const shortId = shortIdentityId(ev.actor.id)
  return {
    id: ev.actor.id,
    shortId,
    kind: '',
    kindText: '',
    directCustom,
    custom,
    platform,
    display: custom || platform || shortId,
    fullDisplay: custom || platform || ev.actor.id,
    named: Boolean(custom || platform),
    lastText: previewText(ev),
    lastTime: ev.time ? clock(ev.time) : '',
    actorId: ev.actor.id,
  }
}

export function resolveEventConversation(
  ev: HubEvent,
  labels: IdentityLabel[],
  map?: Map<string, string>,
): ResolvedIdentity | null {
  if (!ev.conversation?.id) return null
  const idx = map || indexLabels(labels)
  const kind = ev.conversation.kind || ''
  const directCustom = idx.get(labelKey(ev.source, 'conversation', ev.conversation.id)) || ''
  const inherited =
    !directCustom && kind === 'private' && ev.actor?.id ? idx.get(labelKey(ev.source, 'actor', ev.actor.id)) || '' : ''
  const custom = directCustom || inherited
  const platform = ev.conversation.name || (kind === 'private' ? ev.actor?.name || '' : '')
  const shortId = shortIdentityId(ev.conversation.id)
  return {
    id: ev.conversation.id,
    shortId,
    kind,
    kindText: kindLabel(kind),
    directCustom,
    custom,
    platform,
    display: custom || platform || shortId,
    fullDisplay: custom || platform || ev.conversation.id,
    named: Boolean(custom || platform),
    lastText: previewText(ev),
    lastTime: ev.time ? clock(ev.time) : '',
    actorId: ev.actor?.id || '',
  }
}

export function resolveAnyIdentity(
  kind: IdentityKind,
  id: string,
  labels: IdentityLabel[],
  events: HubEvent[],
  sources?: string[],
): { source: string; resolved: ResolvedIdentity } | null {
  const trimmed = id.trim()
  if (!trimmed) return null
  const allowed = sources?.length ? new Set(sources) : null
  const idx = indexLabels(labels)

  for (const l of labels) {
    if (l.kind !== kind || l.id !== trimmed) continue
    if (allowed && !allowed.has(l.source)) continue
    const resolved =
      kind === 'conversation'
        ? resolveConversation(l.source, trimmed, labels, events, undefined, idx)
        : resolveActor(l.source, trimmed, labels, events, undefined, idx)
    return { source: l.source, resolved }
  }

  for (const e of events) {
    if (allowed && !allowed.has(e.source)) continue
    if (kind === 'conversation' && e.conversation?.id === trimmed) {
      return { source: e.source, resolved: resolveConversation(e.source, trimmed, labels, events, undefined, idx) }
    }
    if (kind === 'actor' && e.actor?.id === trimmed) {
      return { source: e.source, resolved: resolveActor(e.source, trimmed, labels, events, undefined, idx) }
    }
  }

  if (sources?.length === 1) {
    const src = sources[0]
    const resolved =
      kind === 'conversation'
        ? resolveConversation(src, trimmed, labels, events, undefined, idx)
        : resolveActor(src, trimmed, labels, events, undefined, idx)
    return { source: src, resolved }
  }

  return null
}
