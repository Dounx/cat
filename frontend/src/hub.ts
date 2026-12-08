import { defineStore } from 'pinia'
import { auth, del, get, post, put } from './api'
import type {
  ApprovalRequest,
  HubEvent,
  IdentityKind,
  IdentityLabel,
  Instance,
  LogEntry,
  Plugin,
  Rule,
  RuleStats,
  Run,
  Update,
  UpdateChannel,
} from './types'

export const UPDATE_CHANNELS: { id: UpdateChannel; label: string; desc: string }[] = [
  { id: 'latest', label: '最新版', desc: '跟随 main 分支最新提交' },
  { id: 'stable', label: '稳定版', desc: '仅跟随正式发布标签（tag）' },
]

const MAX_EVENTS = 500
const MAX_RUNS = 300
let statsRefreshTimer: ReturnType<typeof setTimeout> | undefined
let toastTimer: ReturnType<typeof setTimeout> | undefined
let toastRemaining = 0
let toastStartedAt = 0
let toastSeq = 0
let stream: EventSource | null = null
let hadStreamOpen = false
let pendingUpdateNotice = false
let updateCheckEpoch = 0
const eventListeners = new Set<(ev: HubEvent) => void>()
const runListeners = new Set<(run: Run) => void>()
const logListeners = new Set<(entry: LogEntry) => void>()

export function subscribeEvent(fn: (ev: HubEvent) => void): () => void {
  eventListeners.add(fn)
  return () => eventListeners.delete(fn)
}
export function subscribeRun(fn: (run: Run) => void): () => void {
  runListeners.add(fn)
  return () => runListeners.delete(fn)
}
export function subscribeLog(fn: (entry: LogEntry) => void): () => void {
  logListeners.add(fn)
  return () => logListeners.delete(fn)
}

function parseJSON<T>(raw: string): T | null {
  try {
    return JSON.parse(raw) as T
  } catch {
    return null
  }
}

export const useHub = defineStore('hub', {
  state: () => ({
    plugins: [] as Plugin[],
    instances: [] as Instance[],
    rules: [] as Rule[],
    events: [] as HubEvent[],
    runs: [] as Run[],
    approvals: [] as ApprovalRequest[],
    labels: [] as IdentityLabel[],
    publicURL: '',
    marketURL: '',
    update: { version: '', state: 'off', auto_check: true, auto_restart: false } as Update,
    checkPending: false,
    switchingChannel: false,
    applyingUpdate: false,
    connected: false,
    needAuth: false,
    loaded: false,
    loading: false,
    loadError: '',
    desktop: false,
    paused: false,
    togglingPause: false,
    resyncSeq: 0,
    updateCheckSeq: 0,
    toast: null as null | { id: number; text: string; bad: boolean; duration: number; paused: boolean },
    signals: {} as Record<string, unknown>,
    lastLog: null as LogEntry | null,
    lastRun: null as Run | null,
  }),
  getters: {
    pluginOf: (s) => (id: string) => s.plugins.find((p) => p.id === id),
    instanceOf: (s) => (id: string) => s.instances.find((i) => i.id === id),
    instanceName: (s) => (id: string) => s.instances.find((i) => i.id === id)?.name || id,
    given: (s) => (i: { id: string; plugin: string }) => {
      const p = s.plugins.find((p) => p.id === i.plugin)
      return !!p && (!!p.singleton || (!!p.default_instance && i.id === p.id))
    },
    ingressBase: (s) => s.publicURL || location.origin,
    troubled(): Instance[] {
      return this.instances.filter((i) => i.status === 'error' && !this.given(i))
    },
    rulesUsing: (s) => (id: string) => s.rules.filter((r) => named(r).has(id)),
    rulesHearingAll: (s) => s.rules.filter(hearsAll),
    pendingApprovals: (s) => s.approvals.filter((a) => a.status === 'pending'),
    checkingUpdate: (s) =>
      !!s.update.checking || (s.checkPending && s.update.state !== 'downloading' && s.update.state !== 'restarting'),
  },
  actions: {
    async init() {
      auth.onUnauthorized = () => {
        this.needAuth = true
      }
      await this.reload()
      this.listen()
    },
    async reload() {
      this.loading = true
      this.loadError = ''
      try {
        const [plugins, instances, rules, events, runs, settings, approvals, labels, status] = await Promise.all([
          get<Plugin[]>('/plugins'),
          get<Instance[]>('/instances'),
          get<Rule[]>('/rules'),
          get<HubEvent[]>('/events?limit=200'),
          get<Run[]>('/runs?limit=200'),
          get<{ public_url: string; market_url?: string }>('/settings'),
          get<ApprovalRequest[]>('/approvals').catch(() => [] as ApprovalRequest[]),
          get<IdentityLabel[]>('/labels').catch(() => [] as IdentityLabel[]),
          get<{ desktop?: boolean; paused?: boolean }>('/status').catch(() => ({ desktop: false, paused: false })),
        ])
        Object.assign(this, {
          plugins,
          instances,
          rules,
          events,
          runs,
          approvals,
          labels,
          desktop: !!status.desktop,
          paused: !!status.paused,
          loaded: true,
          needAuth: false,
        })
        this.publicURL = settings.public_url
        this.marketURL = settings.market_url || ''
        this.update = await get<Update>('/update')
      } catch (e: any) {
        if (!this.needAuth) this.loadError = e?.message || '无法连接到 Cat 服务'
      } finally {
        this.loading = false
      }
    },
    upsertApproval(req: ApprovalRequest) {
      const i = this.approvals.findIndex((a) => a.id === req.id)
      if (i >= 0) this.approvals[i] = req
      else this.approvals.unshift(req)
      this.approvals.sort((a, b) => {
        const pa = a.status === 'pending' ? 1 : 0
        const pb = b.status === 'pending' ? 1 : 0
        if (pa !== pb) return pb - pa
        const ta = new Date(a.decided_at || a.created_at).getTime()
        const tb = new Date(b.decided_at || b.created_at).getTime()
        return tb - ta
      })
    },
    async decideApproval(id: string, decision: 'approve' | 'reject', comment = '') {
      const updated = await post<ApprovalRequest>(`/approvals/${encodeURIComponent(id)}/decide`, { decision, comment })
      this.upsertApproval(updated)
      return updated
    },
    async reloadRules() {
      this.rules = await get<Rule[]>('/rules')
    },
    async reloadRuleStats() {
      const stats = await get<Record<string, RuleStats>>('/rules/stats').catch(() => null)
      if (!stats) return
      for (const r of this.rules) {
        r.stats = stats[r.id]
      }
    },
    scheduleRuleStatsRefresh() {
      clearTimeout(statsRefreshTimer)
      statsRefreshTimer = setTimeout(() => void this.reloadRuleStats(), 500)
    },
    async reloadPlugins() {
      this.plugins = await get<Plugin[]>('/plugins')
    },
    async reloadInstances() {
      this.instances = await get<Instance[]>('/instances')
    },
    async reloadLabels() {
      this.labels = await get<IdentityLabel[]>('/labels').catch(() => this.labels)
    },
    upsertLabelLocal(label: IdentityLabel) {
      const idx = this.labels.findIndex((l) => l.source === label.source && l.kind === label.kind && l.id === label.id)
      if (!label.name) {
        if (idx >= 0) this.labels.splice(idx, 1)
        return
      }
      if (idx >= 0) this.labels[idx] = label
      else this.labels.push(label)
    },
    async setLabel(source: string, kind: IdentityKind, id: string, name: string): Promise<IdentityLabel | undefined> {
      const trimmed = name.trim()
      const saved = await this.run(
        () => put<IdentityLabel>('/labels', { source, kind, id, name: trimmed }),
        trimmed ? `已备注为「${trimmed}」` : '已清除备注',
      )
      if (saved) this.upsertLabelLocal(saved)
      return saved
    },
    async deleteLabel(source: string, kind: IdentityKind, id: string): Promise<boolean> {
      const qs = new URLSearchParams({ source, kind, id }).toString()
      const ok = await this.run(() => del<{ ok: boolean }>(`/labels?${qs}`), '已清除备注')
      if (ok) this.upsertLabelLocal({ source, kind, id, name: '' })
      return !!ok
    },
    listen() {
      stream?.close()
      const es = new EventSource('/api/stream')
      stream = es
      es.onopen = () => {
        const reconnected = hadStreamOpen && !this.connected
        hadStreamOpen = true
        this.connected = true
        pendingUpdateNotice = false
        if (reconnected) {
          if (this.update.version) {
            const was = this.update.version
            get<Update>('/update')
              .then((u) => (u.version === was ? (this.update = u) : location.reload()))
              .catch(() => {})
          }
          this.resyncSeq++
          void this.reload()
        } else if (!this.loaded && !this.loading && !this.needAuth) {
          void this.reload()
        }
      }
      es.onerror = () => {
        this.connected = false
        pendingUpdateNotice = false
      }
      es.addEventListener('event', (m) => {
        const ev = parseJSON<HubEvent>((m as MessageEvent).data)
        if (!ev) return
        this.events.unshift(ev)
        if (this.events.length > MAX_EVENTS) this.events.length = MAX_EVENTS
        for (const fn of eventListeners) fn(ev)
      })
      es.addEventListener('run', (m) => {
        const run = parseJSON<Run>((m as MessageEvent).data)
        if (!run) return
        const i = this.runs.findIndex((r) => r.id === run.id)
        if (i >= 0) this.runs[i] = run
        else this.runs.unshift(run)
        if (this.runs.length > MAX_RUNS) this.runs.length = MAX_RUNS
        this.lastRun = run
        this.scheduleRuleStatsRefresh()
        for (const fn of runListeners) fn(run)
      })
      es.addEventListener('instance', (m) => {
        const inst = parseJSON<Instance>((m as MessageEvent).data)
        if (!inst) return
        const i = this.instances.findIndex((x) => x.id === inst.id)
        if (i >= 0) this.instances[i] = inst
        else this.instances.push(inst)
      })
      es.addEventListener('rules', () => void this.reloadRules())
      es.addEventListener('labels', (m) => {
        const msg = parseJSON<Partial<IdentityLabel> & { deleted?: boolean; changed?: boolean }>(
          (m as MessageEvent).data,
        )
        if (!msg || msg.changed) {
          void this.reloadLabels()
          return
        }
        if (msg.source && msg.kind && msg.id) {
          this.upsertLabelLocal({
            source: msg.source,
            kind: msg.kind,
            id: msg.id,
            name: msg.deleted ? '' : msg.name || '',
            updated_at: msg.updated_at,
          })
        } else {
          void this.reloadLabels()
        }
      })
      es.addEventListener('update', (m) => {
        const u = parseJSON<Update>((m as MessageEvent).data)
        if (!u) return
        const startedDownloading = this.update.state !== 'downloading' && u.state === 'downloading'
        this.update = u
        if (startedDownloading && (pendingUpdateNotice || this.checkPending)) {
          this.notify(`发现新版本 ${u.latest}，正在后台下载…`)
        }
      })
      es.addEventListener('update_check', (m) => {
        const notice = parseJSON<{ phase?: string; status?: Update }>((m as MessageEvent).data)
        if (!notice) return
        if (notice.status) this.update = notice.status
        if (notice.phase === 'start') {
          pendingUpdateNotice = true
          this.notify('正在检查更新…')
        } else if (notice.phase === 'done') {
          pendingUpdateNotice = false
          this.updateCheckSeq++
          if (notice.status) this.notifyUpdateResult(notice.status)
        }
      })
      es.addEventListener('log', (m) => {
        const log = parseJSON<LogEntry>((m as MessageEvent).data)
        if (!log) return
        this.lastLog = log
        for (const fn of logListeners) fn(log)
      })
      es.addEventListener('approval', (m) => {
        const ap = parseJSON<ApprovalRequest>((m as MessageEvent).data)
        if (ap) this.upsertApproval(ap)
      })
      es.addEventListener('engine', (m) => {
        const st = parseJSON<{ paused?: boolean }>((m as MessageEvent).data)
        if (st && typeof st.paused === 'boolean') this.paused = st.paused
      })
      for (const kind of ['setup', 'download', 'plugins']) {
        es.addEventListener(kind, (m) => {
          const sig = parseJSON<unknown>((m as MessageEvent).data)
          if (sig !== null) this.signals[kind] = sig
        })
      }
    },
    notifyUpdateResult(u: Update) {
      if (u.state === 'current') this.notify(`当前已是最新版本 ${u.version}`)
      else if (u.state === 'ready')
        this.notify(
          u.auto_restart ? `新版本 ${u.latest} 已就绪，即将自动安装并重启` : `新版本 ${u.latest} 已就绪，可点击更新`,
        )
      else if (u.state === 'manual') this.notify(`发现新版本 ${u.latest}，请手动下载安装`)
      else if (u.state === 'downloading') this.notify(`正在下载新版本 ${u.latest}`)
      else if (u.state === 'restarting') this.notify('正在重新启动…')
      else if (u.state === 'failed') this.notify(u.reason || '检查更新失败', true)
      else if (u.state === 'off') this.notify('当前版本未启用自动更新')
    },
    notify(text: string, bad = false) {
      clearTimeout(toastTimer)
      toastRemaining = bad ? 6000 : 2800
      this.toast = { id: ++toastSeq, text, bad, duration: toastRemaining, paused: false }
      toastStartedAt = Date.now()
      toastTimer = setTimeout(() => {
        this.toast = null
        toastRemaining = 0
      }, toastRemaining)
    },
    pauseToast() {
      if (!this.toast || !toastTimer) return
      clearTimeout(toastTimer)
      toastTimer = undefined
      this.toast.paused = true
      toastRemaining = Math.max(400, toastRemaining - (Date.now() - toastStartedAt))
    },
    resumeToast() {
      if (!this.toast || toastTimer) return
      this.toast.paused = false
      toastStartedAt = Date.now()
      toastTimer = setTimeout(() => {
        this.toast = null
        toastRemaining = 0
      }, toastRemaining || 1500)
    },
    dismissToast() {
      clearTimeout(toastTimer)
      toastTimer = undefined
      toastRemaining = 0
      this.toast = null
    },
    async run<T>(fn: () => Promise<T>, okText?: string): Promise<T | undefined> {
      try {
        const out = await fn()
        if (okText) this.notify(okText)
        return out
      } catch (e: any) {
        this.notify(e.message || String(e), true)
      }
    },
    async checkUpdate() {
      if (this.checkingUpdate) return
      const epoch = ++updateCheckEpoch
      const startChannel = this.update.channel
      this.checkPending = true
      try {
        const u = await this.run(() => post<Update>('/update/check'))
        if (!u || epoch !== updateCheckEpoch) return
        if (startChannel && u.channel && u.channel !== startChannel) return
        this.update = u
        this.notifyUpdateResult(u)
      } finally {
        this.checkPending = false
      }
    },
    async selectUpdateChannel(channel: UpdateChannel) {
      if (this.switchingChannel || this.update.channel_locked || this.update.channel === channel) return
      this.switchingChannel = true
      updateCheckEpoch++
      const seq = this.updateCheckSeq
      try {
        const label = channel === 'stable' ? '稳定版' : '最新版'
        const u = await this.run(() => put<Update>('/update/channel', { channel }))
        if (!u) return
        if (!this.connected || this.update.channel !== u.channel) this.update = u
        if (this.updateCheckSeq === seq) {
          this.notify(u.state === 'off' ? `已切换到${label}` : `已切换到${label}，正在检查更新`)
        }
      } finally {
        this.switchingChannel = false
      }
    },
    async setUpdateSettings(patch: { auto_check?: boolean; auto_restart?: boolean }) {
      const u = await this.run(() => put<Update>('/update/settings', patch))
      if (u) {
        if (this.connected && this.update.version === u.version) {
          this.update = {
            ...this.update,
            auto_check: u.auto_check,
            auto_restart: u.auto_restart,
          }
        } else {
          this.update = u
        }
      }
      return u
    },
    async applyUpdate() {
      if (this.applyingUpdate) return
      this.applyingUpdate = true
      try {
        const u = await this.run(() => post<Update>('/update/apply'))
        if (u) this.update = u
      } finally {
        this.applyingUpdate = false
      }
    },
    async setPaused(paused: boolean) {
      if (this.togglingPause) return
      this.togglingPause = true
      try {
        const res = await this.run(
          () => post<{ paused: boolean }>(paused ? '/pause' : '/resume'),
          paused ? '已暂停规则执行' : '已恢复规则执行',
        )
        if (res) this.paused = !!res.paused
      } finally {
        this.togglingPause = false
      }
    },
  },
})

function named(r: Rule): Set<string> {
  const ids = [...(r.sources || []), ...(r.steps || []).map((s) => s.instance)]
  for (const n of r.graph?.nodes || []) ids.push(...(n.sources || []), n.instance)
  return new Set(ids.filter(Boolean))
}
function hearsAll(r: Rule): boolean {
  const triggers = r.graph?.nodes.filter((n) => n.kind === 'trigger') || []
  return triggers.length ? triggers.some((t) => !t.sources?.length) : !r.sources?.length
}

export function clock(iso: string): string {
  const d = new Date(iso)
  const today = new Date().toDateString() === d.toDateString()
  const t = d.toLocaleTimeString('zh-CN', { hour12: false })
  return today ? t : `${d.getMonth() + 1}/${d.getDate()} ${t}`
}

export function summarize(ev: HubEvent): string {
  const p = ev.payload || {}
  const atts = Array.isArray(p.attachments) ? p.attachments : []
  const attTag = atts.length ? `[附件 ${atts.map((a: any) => a?.name || a?.kind || '文件').join(', ')}]` : ''
  if (typeof p.text === 'string' && p.text) {
    return attTag ? `${p.text} ${attTag}` : p.text
  }
  if (attTag) return attTag
  const s = JSON.stringify(p)
  return s === '{}' ? '' : s
}
