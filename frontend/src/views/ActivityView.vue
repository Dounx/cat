<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Check, ChevronRight, Clock, Inbox, RefreshCw, RotateCcw, Search, ShieldCheck, X } from 'lucide-vue-next'
import { useHub, clock, summarize, subscribeEvent, subscribeRun } from '../hub'
import { get } from '../api'
import type { ApprovalRequest, HubEvent, Rule, Run, StepResult } from '../types'
import { indexLabels, resolveEventActor, resolveEventConversation } from '../identities'
import { eventTitle } from '../labels'
import { runStatusDot as statusDot, runStatusText as statusText } from '../runMeta'
import { iconForPlugin, tileForPlugin } from '../pluginMeta'
import PageHeader from '../components/PageHeader.vue'
import EventDetailDrawer from '../components/EventDetailDrawer.vue'
import RunView from '../components/RunView.vue'
import SegmentedControl from '../components/SegmentedControl.vue'
import SelectMenu from '../components/SelectMenu.vue'

const hub = useHub()
const route = useRoute()
const router = useRouter()
const mod = /Mac|iP(hone|ad)/.test(navigator.platform) ? '⌘' : 'Ctrl+'
const source = ref('')
const ruleId = ref('')
const statusFilter = ref<'all' | 'failed'>('all')
const onlyFailed = computed(() => statusFilter.value === 'failed')
const keyword = ref('')
const selected = ref<HubEvent | null>(null)
const selectedRuns = ref<Run[]>([])

const PAGE_SIZE = 80
const pageEvents = ref<HubEvent[]>([])
const pageRuns = ref<Run[]>([])
const hasMore = ref(false)
const loading = ref(true)
const loadingMore = ref(false)
let reqSeq = 0
let searchTimer: number | undefined
let unsubEvent: (() => void) | null = null
let unsubRun: (() => void) | null = null
const arrivedIds = ref<Set<string>>(new Set())
const arriveTimers = new Map<string, number>()

function markArrived(id: string) {
  const prev = arriveTimers.get(id)
  if (prev) clearTimeout(prev)
  const next = new Set(arrivedIds.value)
  next.add(id)
  arrivedIds.value = next
  arriveTimers.set(
    id,
    window.setTimeout(() => {
      arriveTimers.delete(id)
      const cleaned = new Set(arrivedIds.value)
      cleaned.delete(id)
      arrivedIds.value = cleaned
    }, 1500),
  )
}

let suppressFilterWatch = false
function clearFilters() {
  suppressFilterWatch = true
  clearTimeout(searchTimer)
  source.value = ''
  ruleId.value = ''
  statusFilter.value = 'all'
  keyword.value = ''
  void nextTick(() => {
    suppressFilterWatch = false
    void loadPage(false)
  })
}

const sources = computed(() => hub.instances.filter((i) => hub.pluginOf(i.plugin)?.capabilities.includes('source')))
const runsOf = computed(() => {
  const byId = new Map<string, Run>()
  for (const r of pageRuns.value) byId.set(r.id, r)
  for (const r of hub.runs) byId.set(r.id, r)
  const m = new Map<string, Run[]>()
  for (const r of byId.values()) {
    const list = m.get(r.event_id) || []
    list.push(r)
    m.set(r.event_id, list)
  }
  for (const list of m.values()) {
    list.sort((a, b) => (a.id < b.id ? 1 : a.id > b.id ? -1 : 0))
  }
  return m
})
const bad = (r: Run) => r.status === 'error' || r.status === 'interrupted'
const filtering = computed(() => !!(source.value || ruleId.value || onlyFailed.value || keyword.value.trim()))
const filtered = computed(() => pageEvents.value)
const labelIndex = computed(() => indexLabels(hub.labels))
const eventMeta = computed(() => {
  const m = new Map<string, { actor: string; conv: string }>()
  const idx = labelIndex.value
  for (const e of filtered.value) {
    const a = resolveEventActor(e, hub.labels, idx)
    const c = resolveEventConversation(e, hub.labels, idx)
    const actor = a?.named ? a.display : ''
    const conv = c?.named && c.display !== actor ? c.display : ''
    if (actor || conv) m.set(e.id, { actor, conv })
  }
  return m
})

async function loadPage(append = false) {
  const seq = ++reqSeq
  if (append) loadingMore.value = true
  else loading.value = true
  try {
    const qs = new URLSearchParams({ with_runs: '1', limit: String(PAGE_SIZE) })
    if (source.value) qs.set('source', source.value)
    if (ruleId.value) qs.set('rule_id', ruleId.value)
    if (onlyFailed.value) qs.set('failed', '1')
    const q = keyword.value.trim()
    if (q) qs.set('q', q)
    if (append && pageEvents.value.length) {
      qs.set('before', pageEvents.value[pageEvents.value.length - 1].id)
    }
    const res = await get<{ events: HubEvent[]; runs: Run[]; has_more: boolean }>(`/events?${qs.toString()}`)
    if (seq !== reqSeq) return
    if (append) {
      const seen = new Set(pageEvents.value.map((e) => e.id))
      pageEvents.value = [...pageEvents.value, ...(res.events || []).filter((e) => !seen.has(e.id))]
      const runMap = new Map(pageRuns.value.map((r) => [r.id, r]))
      for (const r of res.runs || []) runMap.set(r.id, r)
      pageRuns.value = [...runMap.values()]
    } else {
      pageEvents.value = res.events || []
      pageRuns.value = res.runs || []
    }
    hasMore.value = !!res.has_more
  } catch (e: any) {
    if (seq === reqSeq) hub.notify(e.message || '加载记录失败', true)
  } finally {
    if (seq === reqSeq) {
      loading.value = false
      loadingMore.value = false
    }
  }
}

onMounted(() => {
  void loadPage(false)
  unsubEvent = subscribeEvent((ev) => {
    if (ruleId.value || onlyFailed.value) return
    if (source.value && ev.source !== source.value) return
    const k = keyword.value.trim().toLowerCase()
    if (k) {
      const actor = resolveEventActor(ev, hub.labels, labelIndex.value)?.display.toLowerCase() || ''
      const conv = resolveEventConversation(ev, hub.labels, labelIndex.value)?.display.toLowerCase() || ''
      if (
        !ev.type.toLowerCase().includes(k) &&
        !actor.includes(k) &&
        !conv.includes(k) &&
        !JSON.stringify(ev).toLowerCase().includes(k)
      ) {
        return
      }
    }
    if (!pageEvents.value.some((x) => x.id === ev.id)) {
      pageEvents.value = [ev, ...pageEvents.value]
      markArrived(ev.id)
    }
  })
  unsubRun = subscribeRun((run) => {
    if (!selected.value || run.event_id !== selected.value.id) return
    const i = selectedRuns.value.findIndex((r) => r.id === run.id)
    if (i >= 0) selectedRuns.value[i] = run
    else selectedRuns.value.unshift(run)
  })
})
onBeforeUnmount(() => {
  clearTimeout(searchTimer)
  for (const t of arriveTimers.values()) clearTimeout(t)
  arriveTimers.clear()
  unsubEvent?.()
  unsubRun?.()
})

watch([source, ruleId, statusFilter], () => {
  if (suppressFilterWatch) return
  clearTimeout(searchTimer)
  void loadPage(false)
})
watch(
  () => hub.resyncSeq,
  () => {
    void loadPage(false)
  },
)
watch(keyword, () => {
  if (suppressFilterWatch) return
  clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => loadPage(false), 180)
})

const approvalComments = ref<Record<string, string>>({})
const deciding = ref<Record<string, boolean>>({})
const approvalById = computed(() => new Map(hub.approvals.map((a) => [a.id, a])))
function onApprovalKeydown(e: KeyboardEvent, req: ApprovalRequest) {
  if (e.isComposing || e.keyCode === 229 || e.key !== 'Enter' || !(e.metaKey || e.ctrlKey)) return
  e.preventDefault()
  void decide(req, 'approve')
}
async function decide(req: ApprovalRequest, decision: 'approve' | 'reject') {
  if (deciding.value[req.id]) return
  deciding.value = { ...deciding.value, [req.id]: true }
  try {
    const comment = (approvalComments.value[req.id] || '').trim()
    await hub.decideApproval(req.id, decision, comment)
    delete approvalComments.value[req.id]
    hub.notify(decision === 'approve' ? `已同意「${req.title}」，规则正在继续执行` : `已拒绝「${req.title}」`)
  } catch (e: any) {
    hub.notify(e.message || '处理失败', true)
  } finally {
    const next = { ...deciding.value }
    delete next[req.id]
    deciding.value = next
  }
}
async function openEventById(id: string) {
  if (!id) return
  const ev =
    pageEvents.value.find((e) => e.id === id) ||
    hub.events.find((e) => e.id === id) ||
    (await get<HubEvent>(`/events/${id}`).catch(() => null))
  if (!ev) {
    hub.notify('该事件记录不存在或为模拟事件', true)
    return
  }
  selected.value = ev
}
function approvalOfStep(s: StepResult): ApprovalRequest | undefined {
  const id = typeof s.output?.approval_id === 'string' ? s.output.approval_id : ''
  return id ? approvalById.value.get(id) : undefined
}

function outcome(e: HubEvent): { dot: string; pill: string; text: string } | null {
  const runs = runsOf.value.get(e.id)
  if (!runs?.length) return null
  const names = [...new Set(runs.map((r) => r.rule_name))]
  const pending = hub.pendingApprovals.find((a) => a.event_id === e.id)
  if (pending) return { dot: 'warn', pill: 'pill-warn', text: `${pending.rule_name || names.join('、')} · 待人工确认` }
  const worst = runs.find(bad) || runs.find((r) => r.status === 'running') || runs[0]
  if (worst === runs[0] && worst.status === 'ok') {
    const heldStep = worst.steps?.find((s) => s.held)
    if (heldStep) {
      if (heldStep.instance === 'delay')
        return { dot: 'warn', pill: 'pill-warn', text: `${names.join('、')} · 延时等待中` }
      if (heldStep.instance === 'approval') {
        const ap = approvalOfStep(heldStep)
        if (ap?.status === 'rejected') return { dot: '', pill: 'pill-mute', text: `${names.join('、')} · 已拒绝` }
        if (ap?.status === 'expired') return { dot: '', pill: 'pill-mute', text: `${names.join('、')} · 已超时` }
        return { dot: 'warn', pill: 'pill-warn', text: `${names.join('、')} · 待人工确认` }
      }
      if (heldStep.instance === 'collect')
        return { dot: 'warn', pill: 'pill-warn', text: `${names.join('、')} · 等待凑齐` }
      if (heldStep.instance === 'cooldown')
        return { dot: '', pill: 'pill-mute', text: `${names.join('、')} · 冷却跳过` }
    }
  }
  const pill =
    worst.status === 'ok' ? 'pill-ok' : worst.status === 'running' ? 'pill-warn' : bad(worst) ? 'pill-bad' : 'pill-mute'
  return { dot: statusDot[worst.status], pill, text: `${names.join('、')} · ${statusText[worst.status]}` }
}
const outcomeByEvent = computed(() => {
  const m = new Map<string, { dot: string; pill: string; text: string }>()
  for (const e of filtered.value) {
    const out = outcome(e)
    if (out) m.set(e.id, out)
  }
  return m
})

watch(selected, async (ev) => {
  viewing.value = null
  if (!ev) {
    selectedRuns.value = []
    return
  }
  selectedRuns.value = [...(runsOf.value.get(ev.id) || [])]
  const fetched = await get<Run[]>(`/runs?event_id=${ev.id}`).catch(() => [])
  if (selected.value?.id !== ev.id) return
  const merged = new Map<string, Run>()
  for (const r of fetched) merged.set(r.id, r)
  for (const r of hub.runs) {
    if (r.event_id === ev.id) merged.set(r.id, r)
  }
  selectedRuns.value = [...merged.values()].sort((a, b) => (a.id < b.id ? 1 : a.id > b.id ? -1 : 0))
})

const viewing = ref<null | { id: string; rule: Rule }>(null)
const viewed = computed(() => selectedRuns.value.find((r) => r.id === viewing.value?.id))
async function view(r: Run) {
  const full = await hub.run(() => get<Run>(`/runs/${r.id}`))
  if (full?.rule) viewing.value = { id: r.id, rule: full.rule }
}

watch(
  () => route.query,
  async (q) => {
    let id = typeof q.event === 'string' ? q.event : ''
    if (!id && typeof q.run === 'string') {
      const run = hub.runs.find((r) => r.id === q.run) || (await get<Run>(`/runs/${q.run}`).catch(() => null))
      id = run?.event_id || ''
    }
    if (!id) return
    selected.value =
      hub.events.find((e) => e.id === id) || (await get<HubEvent>(`/events/${id}`).catch(() => null)) || null
    router.replace({ path: '/activity' })
  },
  { immediate: true },
)
</script>

<template>
  <div class="flex h-full flex-col">
    <PageHeader title="记录" hint="收到的事件与规则的每一步执行轨迹，实时更新">
      <button class="btn" :disabled="loading" @click="loadPage(false)">
        <RefreshCw :size="14" :class="{ spin: loading }" />刷新
      </button>
    </PageHeader>

    <div class="gutter flex-1 space-y-4 overflow-y-auto pb-8">
      <div class="flex flex-wrap items-center gap-2.5">
        <SegmentedControl
          v-model="statusFilter"
          :options="[
            { value: 'all', label: '全部记录' },
            { value: 'failed', label: '仅看失败' },
          ]"
          aria-label="筛选记录状态"
        />

        <div class="relative min-w-44 flex-1 sm:max-w-64">
          <Search :size="14" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-faint" />
          <input v-model="keyword" class="input !py-1.5 !pr-8 !pl-8.5 text-[13px]" placeholder="搜索内容、发送者…" />
          <button
            v-if="keyword"
            type="button"
            class="absolute top-1/2 right-1.5 inline-flex h-6 w-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-lg text-mute transition-colors hover:bg-[var(--hover)] hover:text-ink"
            aria-label="清空搜索"
            @click="keyword = ''"
          >
            <X :size="12" />
          </button>
        </div>

        <SelectMenu
          v-model="source"
          size="sm"
          class="w-36"
          aria-label="按接入筛选"
          :options="[{ value: '', label: '全部接入' }, ...sources.map((s) => ({ value: s.id, label: s.name }))]"
        />

        <SelectMenu
          v-model="ruleId"
          size="sm"
          class="w-36"
          aria-label="按规则筛选"
          :options="[
            { value: '', label: '全部规则' },
            ...hub.rules.map((r) => ({ value: r.id, label: r.name || '未命名规则' })),
          ]"
        />

        <button v-if="filtering" class="btn btn-ghost btn-sm" @click="clearFilters">
          <RotateCcw :size="12" />清空筛选
        </button>
      </div>

      <Transition name="item">
        <section v-if="hub.pendingApprovals.length" data-testid="pending-approvals">
          <div class="mb-2.5 flex items-center gap-2">
            <span class="icon-tile icon-tile-warn h-6 w-6 !rounded-lg">
              <ShieldCheck :size="13.5" />
            </span>
            <h2 class="text-xs font-semibold tracking-wide text-ink">待人工确认</h2>
            <span class="pill pill-warn !px-2 !py-0 !text-[11px] tabular-nums">{{ hub.pendingApprovals.length }}</span>
          </div>
          <TransitionGroup tag="div" name="item" class="space-y-3">
            <div
              v-for="req in hub.pendingApprovals"
              :key="req.id"
              class="card !border-warn/40 p-4"
              style="
                background: linear-gradient(
                  135deg,
                  color-mix(in srgb, var(--color-warn-soft) 50%, var(--color-surface)),
                  var(--color-surface)
                );
              "
              data-testid="approval-card"
            >
              <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-mute">
                <span class="flex flex-wrap items-center gap-2">
                  <span class="dot warn live" />
                  <span class="font-semibold text-ink">{{ req.rule_name || req.rule_id }}</span>
                  <span class="font-mono tabular-nums">{{ clock(req.created_at) }}</span>
                  <span v-if="req.expires_at" class="pill pill-warn !py-0 !text-[10.5px]">
                    <Clock :size="10.5" />超时：{{ clock(req.expires_at) }}（{{
                      req.on_timeout === 'approve' ? '自动同意' : '自动拒绝'
                    }}）
                  </span>
                </span>
                <button
                  v-if="req.event_id && !req.event_id.startsWith('mock-')"
                  class="btn btn-ghost btn-sm"
                  @click="openEventById(req.event_id)"
                >
                  查看事件
                </button>
              </div>
              <h3 class="mt-2 text-[15px] font-semibold tracking-[-0.01em] text-ink">{{ req.title }}</h3>
              <pre
                v-if="req.detail"
                class="mt-2 max-h-36 overflow-y-auto rounded-xl border border-line/70 bg-surface/85 px-3.5 py-2.5 font-sans text-xs leading-relaxed whitespace-pre-wrap text-ink/90"
                >{{ req.detail }}</pre>
              <div class="mt-3 flex flex-wrap items-center gap-2">
                <input
                  v-model="approvalComments[req.id]"
                  class="input min-w-48 flex-1 !py-1.5 text-xs"
                  :placeholder="`可选：填写审批备注（${mod}↵ 直接同意）…`"
                  :disabled="deciding[req.id]"
                  @keydown="onApprovalKeydown($event, req)"
                />
                <button class="btn btn-danger" :disabled="deciding[req.id]" @click="decide(req, 'reject')">
                  <X :size="14" />拒绝
                </button>
                <button class="btn btn-primary" :disabled="deciding[req.id]" @click="decide(req, 'approve')">
                  <Check :size="14" />{{ deciding[req.id] ? '处理中…' : '同意继续' }}
                </button>
              </div>
            </div>
          </TransitionGroup>
        </section>
      </Transition>

      <div v-if="loading && !filtered.length" class="card empty">
        <div class="empty-icon"><RefreshCw :size="20" class="spin text-accent" /></div>
        <p>正在加载记录…</p>
      </div>

      <div v-else-if="!filtered.length" class="card empty">
        <div class="empty-icon"><Inbox :size="22" :stroke-width="1.6" /></div>
        <template v-if="filtering">
          <p class="font-medium text-ink">没有符合筛选条件的记录</p>
          <p class="text-xs">试试放宽筛选范围或清空搜索词。</p>
          <button class="btn mt-2" @click="clearFilters">清除筛选条件</button>
        </template>
        <template v-else>
          <p class="font-semibold text-ink">还没有收到任何事件</p>
          <p class="max-w-sm text-xs leading-relaxed">
            接入一个渠道或监控之后，它收到的每条消息、发现的每次变化都会实时出现在这里。
          </p>
        </template>
      </div>

      <div v-else class="list">
        <div
          v-for="e in filtered"
          :key="e.id"
          tabindex="0"
          role="button"
          class="row link group flex cursor-pointer items-center gap-3 px-4 py-3 outline-none"
          :class="{ 'row-arrived': arrivedIds.has(e.id) }"
          @click="selected = e"
          @keydown.enter="selected = e"
          @keydown.space.prevent="selected = e"
        >
          <span class="icon-tile h-8 w-8 shrink-0" :class="tileForPlugin(hub.pluginOf(e.plugin))">
            <component :is="iconForPlugin(hub.pluginOf(e.plugin))" :size="14.5" />
          </span>

          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-x-2 gap-y-0.5">
              <span class="truncate text-[13.5px] font-semibold text-ink">{{ hub.instanceName(e.source) }}</span>
              <span class="chip !py-0 !font-sans !text-[11px]" :title="e.type">{{ eventTitle(hub.plugins, e) }}</span>
              <span
                v-if="eventMeta.get(e.id)?.conv"
                class="chip max-w-40 truncate !py-0 !font-sans !text-[11px]"
                :title="e.conversation?.id"
              >
                {{ eventMeta.get(e.id)!.conv }}
              </span>
              <span class="ml-auto font-mono text-[11.5px] whitespace-nowrap text-faint tabular-nums sm:ml-0">
                {{ clock(e.time) }}
              </span>
            </div>
            <div class="mt-0.5 truncate text-[13px] text-ink/90">
              <span v-if="eventMeta.get(e.id)?.actor" class="mr-1 font-medium text-mute">
                {{ eventMeta.get(e.id)!.actor }}:
              </span>
              <span>{{ summarize(e) || '（无文本内容）' }}</span>
            </div>
            <div v-if="outcomeByEvent.get(e.id)" class="mt-1.5 flex sm:hidden">
              <span class="pill max-w-full !py-0 !text-[11px]" :class="outcomeByEvent.get(e.id)!.pill">
                <span class="dot !h-1.5 !w-1.5 shrink-0" :class="outcomeByEvent.get(e.id)!.dot" />
                <span class="truncate">{{ outcomeByEvent.get(e.id)!.text }}</span>
              </span>
            </div>
          </div>

          <div class="hidden shrink-0 items-center justify-end sm:flex sm:max-w-56">
            <span v-if="outcomeByEvent.get(e.id)" class="pill max-w-full" :class="outcomeByEvent.get(e.id)!.pill">
              <span class="dot !h-1.5 !w-1.5 shrink-0" :class="outcomeByEvent.get(e.id)!.dot" />
              <span class="truncate">{{ outcomeByEvent.get(e.id)!.text }}</span>
            </span>
            <span v-else class="text-xs text-faint">未触发规则</span>
          </div>

          <ChevronRight
            :size="15"
            class="shrink-0 text-faint transition-transform duration-200 ease-spring group-hover:translate-x-0.5 group-hover:text-mute"
          />
        </div>
      </div>

      <div v-if="hasMore" class="flex justify-center pt-1">
        <button class="btn" :disabled="loadingMore" @click="loadPage(true)">
          <RefreshCw v-if="loadingMore" :size="13.5" class="spin" />
          {{ loadingMore ? '加载中…' : '加载更多记录' }}
        </button>
      </div>
    </div>

    <Transition name="drawer">
      <EventDetailDrawer
        v-if="selected"
        :event="selected"
        :runs="selectedRuns"
        :approval-comments="approvalComments"
        :deciding="deciding"
        @close="selected = null"
        @view="view"
        @decide="decide"
      />
    </Transition>
    <Transition name="drawer">
      <RunView
        v-if="selected && viewing && viewed"
        :key="viewing.id"
        :run="viewed"
        :rule="viewing.rule"
        :event="selected"
        @close="viewing = null"
      />
    </Transition>
  </div>
</template>
