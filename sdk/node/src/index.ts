import { randomBytes } from 'node:crypto'
import { chmod, mkdir, rename, rm, writeFile } from 'node:fs/promises'
import { basename, dirname, extname, join } from 'node:path'
import { createInterface } from 'node:readline'

export const PROTOCOL_VERSION = 1

export interface Attachment {
  kind: 'image' | 'audio' | 'video' | 'file'
  name: string
  mime: string
  type: string
  size: number
  path: string
  rel: string
}

export interface FileRef {
  path: string
  name?: string
}

export interface Conversation {
  id: string
  kind?: 'private' | 'group' | 'channel'
  name?: string
}
export interface Actor {
  id: string
  name?: string
  is_bot?: boolean
}

export interface CatEvent {
  id?: string
  source?: string
  plugin?: string
  type: string
  time?: string
  conversation?: Conversation
  actor?: Actor
  payload?: Record<string, unknown>
  raw?: unknown
  triggers?: string[]
}

export interface Trigger {
  id: string
  params: Record<string, any>
}

export interface ActionContext {
  event?: CatEvent
  rule_id?: string
  run_id?: string
  step_id?: string
  call_id?: string
  progress?(data: Record<string, unknown>): void
  stream?(text: string, delta: string): void
}

export interface IngressRequest {
  method: string
  path: string
  query?: Record<string, string[]>
  headers?: Record<string, string>
  body: Uint8Array
}
export interface IngressResponse {
  status: number
  headers?: Record<string, string>
  body?: Uint8Array | string
}

export type StepKind = 'info' | 'progress' | 'qrcode' | 'link' | 'form' | 'confirm'
export interface Step {
  kind: StepKind
  title: string
  description?: string
  text?: string
  image?: string
  url?: string
  progress?: number
  schema?: Record<string, unknown>
  values?: Record<string, unknown>
  danger?: boolean
}

export class CancelledError extends Error {
  constructor() {
    super('cancelled by user')
  }
}

export class RpcError extends Error {
  constructor(
    public code: number,
    message: string,
    public data?: unknown,
  ) {
    super(message)
  }
}

const CODE_METHOD_NOT_FOUND = -32601
const CODE_INTERNAL = -32603
const CODE_CANCELLED = -32800

type Handler = (params: any, signal: AbortSignal) => unknown | Promise<unknown>

class Conn {
  private handlers = new Map<string, Handler>()
  private pending = new Map<number, { resolve: (v: any) => void; reject: (e: Error) => void }>()
  private inflight = new Map<string, AbortController>()
  private nextId = 0
  closed = false
  onClose = () => {}

  constructor(
    input: NodeJS.ReadableStream,
    private output: NodeJS.WritableStream,
  ) {
    const rl = createInterface({ input, crlfDelay: Infinity })
    rl.on('line', (line) => {
      if (line.trim()) this.dispatch(line)
    })
    rl.on('close', () => {
      this.closed = true
      for (const c of this.inflight.values()) c.abort()
      for (const p of this.pending.values()) p.reject(new Error('connection closed'))
      this.onClose()
    })
  }

  handle(method: string, h: Handler) {
    this.handlers.set(method, h)
  }

  private write(msg: Record<string, unknown>) {
    if (!this.closed) this.output.write(JSON.stringify({ jsonrpc: '2.0', ...msg }) + '\n')
  }

  private async dispatch(line: string) {
    let m: any
    try {
      m = JSON.parse(line)
    } catch {
      return
    }
    if (!m.method) {
      const p = this.pending.get(m.id)
      if (!p) return
      this.pending.delete(m.id)
      if (m.error) p.reject(new RpcError(m.error.code, m.error.message, m.error.data))
      else p.resolve(m.result)
      return
    }
    if (m.method === '$/cancel') {
      this.inflight.get(JSON.stringify(m.params?.id))?.abort()
      return
    }
    const h = this.handlers.get(m.method)
    const isRequest = m.id !== undefined && m.id !== null
    if (!h) {
      if (isRequest)
        this.write({ id: m.id, error: { code: CODE_METHOD_NOT_FOUND, message: 'method not found: ' + m.method } })
      return
    }
    const key = JSON.stringify(m.id)
    const ctl = new AbortController()
    if (isRequest) this.inflight.set(key, ctl)
    try {
      const result = await h(m.params ?? {}, ctl.signal)
      if (isRequest) this.write({ id: m.id, result: result ?? null })
    } catch (e: any) {
      if (!isRequest) return
      const error =
        e instanceof RpcError
          ? { code: e.code, message: e.message, data: e.data }
          : { code: CODE_INTERNAL, message: e?.message ?? String(e), data: e?.output }
      this.write({ id: m.id, error })
    } finally {
      this.inflight.delete(key)
    }
  }

  call<T = any>(method: string, params?: unknown, signal?: AbortSignal): Promise<T> {
    if (this.closed) return Promise.reject(new Error('connection closed'))
    const id = ++this.nextId
    return new Promise<T>((resolve, reject) => {
      this.pending.set(id, { resolve, reject })
      signal?.addEventListener(
        'abort',
        () => {
          if (!this.pending.delete(id)) return
          this.notify('$/cancel', { id })
          reject(new Error('aborted'))
        },
        { once: true },
      )
      this.write({ id, method, params })
    })
  }

  notify(method: string, params?: unknown) {
    this.write({ method, params })
  }
}

export class Host {
  config: Record<string, any> = {}
  instanceId = ''
  dataDir = ''
  blobsDir = ''
  triggers: Trigger[] = []

  constructor(private conn: Conn) {}

  async emit(event: CatEvent): Promise<string> {
    return (await this.conn.call<{ id: string }>('event.emit', event)).id
  }
  log(level: 'debug' | 'info' | 'warn' | 'error', message: string) {
    this.conn.notify('log', { level, message })
  }
  setStatus(status: 'running' | 'error', message = '') {
    this.conn.notify('status', { status, message })
  }
  async stateGet(key: string): Promise<string | undefined> {
    const out = await this.conn.call<{ value: string; found: boolean }>('state.get', { key })
    return out.found ? out.value : undefined
  }
  async stateSet(key: string, value: string): Promise<void> {
    await this.conn.call('state.set', { key, value })
  }
  async saveBlob(name: string, mimeType: string, data: Uint8Array, maxBytes = 10 << 20): Promise<Attachment> {
    const dir = this.blobsDir || (this.dataDir ? join(this.dataDir, 'blobs') : '')
    if (!dir) throw new Error('blobs directory is not set')
    if (data.byteLength > maxBytes) {
      throw new Error(`附件超过 ${maxBytes >> 20} MB 限制`)
    }
    const cleanMime =
      (mimeType || 'application/octet-stream').split(';')[0].trim().toLowerCase() || 'application/octet-stream'
    const cleanName = sanitizeBlobName(name)
    let kind: Attachment['kind'] = 'file'
    if (cleanMime.startsWith('image/')) kind = 'image'
    else if (cleanMime.startsWith('audio/')) kind = 'audio'
    else if (cleanMime.startsWith('video/')) kind = 'video'
    const day = new Date().toISOString().slice(0, 10).replace(/-/g, '')
    const prefix = randomBytes(6).toString('hex')
    const rel = `${day}/${prefix}-${cleanName}`
    const abs = join(dir, day, `${prefix}-${cleanName}`)
    await mkdir(dirname(abs), { recursive: true, mode: 0o700 })
    const tmp = join(dirname(abs), `.blob-${randomBytes(6).toString('hex')}`)
    try {
      await writeFile(tmp, data)
      await chmod(tmp, 0o600)
      await rename(tmp, abs)
    } catch (e) {
      await rm(tmp, { force: true }).catch(() => {})
      throw e
    }
    return { kind, name: cleanName, mime: cleanMime, type: cleanMime, size: data.byteLength, path: abs, rel }
  }
  async dependency(name: string, signal?: AbortSignal): Promise<string> {
    return (await this.conn.call<{ path: string }>('host.dependency', { name }, signal)).path
  }
}

export class Setup {
  constructor(
    readonly host: Host,
    private conn: Conn,
    readonly existing: Record<string, any>,
    private signal: AbortSignal,
  ) {}

  async show(step: Step): Promise<void> {
    await this.conn.call('setup.show', step)
  }
  async ask(step: Step): Promise<Record<string, any>> {
    try {
      return await this.conn.call('setup.ask', step, this.signal)
    } catch (e) {
      if (e instanceof RpcError && e.code === CODE_CANCELLED) throw new CancelledError()
      throw e
    }
  }
  progress(title: string, fraction = -1) {
    return this.show({ kind: 'progress', title, progress: fraction })
  }
  async confirm(title: string, description?: string): Promise<boolean> {
    return (await this.ask({ kind: 'confirm', title, description })).confirmed === true
  }
}

export class ActionError extends Error {
  constructor(
    message: string,
    public output?: Record<string, unknown>,
  ) {
    super(message)
  }
}

export type Action = (
  params: Record<string, any>,
  ctx: ActionContext,
  host: Host,
  signal: AbortSignal,
) => unknown | Promise<unknown>

export interface Plugin {
  start?(host: Host, signal: AbortSignal): void | Promise<void>
  stop?(): void | Promise<void>
  actions?: Record<string, Action>
  ingress?(req: IngressRequest, host: Host): IngressResponse | Promise<IngressResponse>
  setup?(setup: Setup, signal: AbortSignal): Promise<Record<string, unknown>>
  options?(action: string, field: string, host: Host, signal: AbortSignal): Option[] | Promise<Option[]>
  triggers?(list: Trigger[], host: Host): void | Record<string, string> | Promise<void | Record<string, string>>
}

export interface Option {
  value: string
  title?: string
  note?: string
}

export function run(
  plugin: Plugin,
  io: { input: NodeJS.ReadableStream; output: NodeJS.WritableStream } = {
    input: process.stdin,
    output: process.stdout,
  },
) {
  const conn = new Conn(io.input, io.output)
  const host = new Host(conn)
  const life = new AbortController()
  let stopped = false
  const stop = async () => {
    if (stopped) return
    stopped = true
    life.abort()
    await plugin.stop?.()
  }

  conn.handle('initialize', (p) => {
    host.config = p.config ?? {}
    host.instanceId = p.instance?.id ?? ''
    host.dataDir = p.data_dir ?? ''
    host.blobsDir = p.blobs_dir ?? (host.dataDir ? host.dataDir + '/blobs' : '')
    return { protocol: PROTOCOL_VERSION }
  })
  conn.handle('start', () => plugin.start?.(host, life.signal))
  conn.handle('stop', stop)
  conn.handle('action.invoke', async (p, signal) => {
    const fn = plugin.actions?.[p.action]
    if (!fn) throw new RpcError(CODE_METHOD_NOT_FOUND, 'unknown action: ' + p.action)
    const rawCtx = (p.context ?? {}) as ActionContext
    const callId = typeof rawCtx.call_id === 'string' ? rawCtx.call_id : ''
    const progress = (data: Record<string, unknown>) => {
      if (!callId) return
      conn.notify('action.progress', { ...data, call_id: callId })
    }
    const ctx: ActionContext = {
      ...rawCtx,
      progress,
      stream: (text: string, delta: string) => progress({ text, delta }),
    }
    return (await fn(p.params ?? {}, ctx, host, signal)) ?? {}
  })
  conn.handle('triggers.set', async (p) => {
    host.triggers = p.triggers ?? []
    return { errors: (await plugin.triggers?.(host.triggers, host)) ?? {} }
  })
  conn.handle('options.list', async (p, signal) => ({
    options: (await plugin.options?.(p.action ?? '', p.field ?? '', host, signal)) ?? [],
  }))
  conn.handle('ingress.request', async (p) => {
    if (!plugin.ingress) return { status: 404 }
    const resp = await plugin.ingress({ ...p, body: Buffer.from(p.body ?? '', 'base64') }, host)
    const body = resp.body === undefined ? undefined : Buffer.from(resp.body as any).toString('base64')
    return { ...resp, body }
  })
  conn.handle('setup.run', async (p, signal) => {
    if (!plugin.setup) throw new Error('this plugin has no setup wizard')
    try {
      return { config: await plugin.setup(new Setup(host, conn, p.existing ?? {}, signal), signal) }
    } catch (e) {
      if (e instanceof CancelledError) throw new RpcError(CODE_CANCELLED, 'cancelled')
      throw e
    }
  })

  conn.onClose = () => {
    stop().finally(() => process.exit(0))
  }
}

function sanitizeBlobName(name: string): string {
  const base = basename(
    String(name || '')
      .replace(/\\/g, '/')
      .trim(),
  )
    .replace(/[\x00-\x1f/\\:*?"<>|]/g, '_')
    .replace(/^[.\s]+|[.\s]+$/g, '')
  if (!base || base === '.' || base === '..') return 'attachment'
  const chars = [...base]
  if (chars.length <= 80) return base
  const ext = extname(base)
  const extLen = [...ext].length
  return chars.slice(0, Math.max(1, 80 - extLen)).join('') + ext
}

export function files(params?: Record<string, any>): string[] {
  return namedFiles(params).map((f) => f.path)
}

export function namedFiles(params?: Record<string, any>): FileRef[] {
  if (!params) return []
  return extractFileRefs(params.files)
}

function extractFileRefs(v: unknown): FileRef[] {
  if (typeof v === 'string') {
    const trimmed = v.trim()
    if (trimmed.startsWith('[') || trimmed.startsWith('{')) {
      try {
        return extractFileRefs(JSON.parse(trimmed))
      } catch {}
    }
    return v
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean)
      .map((path) => ({ path }))
  }
  if (Array.isArray(v)) {
    return v.flatMap((item) => extractFileRefs(item))
  }
  if (v && typeof v === 'object') {
    const obj = v as Record<string, unknown>
    const path = typeof obj.path === 'string' ? obj.path.trim() : ''
    if (!path) return []
    const name = typeof obj.name === 'string' ? obj.name.trim() : undefined
    return [{ path, ...(name ? { name } : {}) }]
  }
  return []
}
