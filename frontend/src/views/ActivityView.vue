<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Check, ChevronRight, Inbox, RefreshCw, Search, ShieldCheck, X } from 'lucide-vue-next'
import { useHub, clock, summarize, subscribeEvent, subscribeRun } from '../hub'
import { get } from '../api'
import type { ApprovalRequest, HubEvent, Rule, Run, StepResult } from '../types'
import { eventTitle } from '../labels'
import { runStatusDot as statusDot, runStatusText as statusText } from '../runMeta'
import PageHeader from '../components/PageHeader.vue'
import EventDetailDrawer from '../components/EventDetailDrawer.vue'
import RunView from '../components/RunView.vue'

const hub = useHub()
const route = useRoute()
const router = useRouter()
const source = ref('')
const ruleId = ref('')
const onlyFailed = ref(false)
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
    }, 1200),
  )
}

function clearFilters() {
  source.value = ''
  ruleId.value = ''
  onlyFailed.value = false
  keyword.value = ''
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
    if (k && !ev.type.toLowerCase().includes(k) && !JSON.stringify(ev).toLowerCase().includes(k)) {
      return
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

watch([source, ruleId, onlyFailed], () => loadPage(false))
watch(
  () => hub.resyncSeq,
  () => {
    void loadPage(false)
  },
)
watch(keyword, () => {
  clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => loadPage(false), 180)
})

const approvalComments = ref<Record<string, string>>({})
const deciding = ref<Record<string, boolean>>({})
const approvalById = computed(() => new Map(hub.approvals.map((a) => [a.id, a])))
function onApprovalKeydown(e: KeyboardEvent, req: ApprovalRequest) {
  if (e.isComposing || e.key !== 'Enter' || !(e.metaKey || e.ctrlKey)) return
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

function outcome(e: HubEvent): { dot: string; text: string } | null {
  const runs = runsOf.value.get(e.id)
  if (!runs?.length) return null
  const names = [...new Set(runs.map((r) => r.rule_name))]
  const pending = hub.pendingApprovals.find((a) => a.event_id === e.id)
  if (pending) return { dot: 'warn', text: `${pending.rule_name || names.join('、')} · 待人工确认` }
  const worst = runs.find(bad) || runs.find((r) => r.status === 'running') || runs[0]
  if (worst === runs[0] && worst.status === 'ok') {
    const heldStep = worst.steps?.find((s) => s.held)
    if (heldStep) {
      if (heldStep.instance === 'delay') return { dot: 'warn', text: `${names.join('、')} · 延时等待中` }
      if (heldStep.instance === 'approval') {
        const ap = approvalOfStep(heldStep)
        if (ap?.status === 'rejected') return { dot: '', text: `${names.join('、')} · 已拒绝` }
        if (ap?.status === 'expired') return { dot: '', text: `${names.join('、')} · 已超时` }
        return { dot: 'warn', text: `${names.join('、')} · 待人工确认` }
      }
      if (heldStep.instance === 'collect') return { dot: 'warn', text: `${names.join('、')} · 等待凑齐` }
      if (heldStep.instance === 'cooldown') return { dot: '', text: `${names.join('、')} · 冷却跳过` }
    }
  }
  return { dot: statusDot[worst.status], text: `${names.join('、')} · ${statusText[worst.status]}` }
}
const outcomeByEvent = computed(() => {
  const m = new Map<string, { dot: string; text: string }>()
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
    <PageHeader title="记录" hint="收到了什么，规则对它做了什么，实时更新">
      <label class="flex cursor-pointer items-center gap-2 text-sm text-mute"
        ><input v-model="onlyFailed" type="checkbox" />只看失败</label
      >
      <div class="relative">
        <Search :size="14" class="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-mute" />
        <input v-model="keyword" class="input w-48 !pr-7 !pl-8" placeholder="搜索内容、发送者" />
        <button
          v-if="keyword"
          type="button"
          class="absolute top-1/2 right-1.5 inline-flex h-5 w-5 -translate-y-1/2 cursor-pointer items-center justify-center rounded text-mute transition-colors hover:bg-[var(--hover)] hover:text-ink"
          aria-label="清空搜索"
          @click="keyword = ''"
        >
          <X :size="12" />
        </button>
      </div>
      <select v-model="source" class="input w-36">
        <option value="">全部接入</option>
        <option v-for="s in sources" :key="s.id" :value="s.id">{{ s.name }}</option>
      </select>
      <select v-model="ruleId" class="input w-36">
        <option value="">全部规则</option>
        <option v-for="r in hub.rules" :key="r.id" :value="r.id">{{ r.name }}</option>
      </select>
    </PageHeader>

    <div class="gutter flex-1 overflow-y-auto pb-6">
      <Transition name="item">
        <section v-if="hub.pendingApprovals.length" class="mb-4" data-testid="pending-approvals">
          <div class="mb-2 flex items-center gap-2">
            <ShieldCheck :size="15" class="text-warn" />
            <h2 class="text-xs font-semibold tracking-wide text-ink">待人工确认</h2>
            <span
              class="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-warn px-1.5 text-[10px] font-semibold text-warn-fg tabular-nums"
              >{{ hub.pendingApprovals.length }}</span
            >
          </div>
          <TransitionGroup tag="div" name="item" class="space-y-2.5">
            <div
              v-for="req in hub.pendingApprovals"
              :key="req.id"
              class="card border-warn/45 px-4 py-3.5"
              data-testid="approval-card"
            >
              <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-mute">
                <span class="flex items-center gap-2">
                  <span class="dot warn" />
                  <span class="font-medium text-ink">{{ req.rule_name || req.rule_id }}</span>
                  <span class="font-mono tabular-nums">{{ clock(req.created_at) }}</span>
                  <span v-if="req.expires_at" class="chip"
                    >超时：{{ clock(req.expires_at) }}（{{
                      req.on_timeout === 'approve' ? '自动同意' : '自动拒绝'
                    }}）</span
                  >
                </span>
                <button
                  v-if="req.event_id && !req.event_id.startsWith('mock-')"
                  class="btn btn-ghost !px-2 !py-0.5 !text-xs"
                  @click="openEventById(req.event_id)"
                >
                  查看事件
                </button>
              </div>
              <h3 class="mt-1.5 text-[14.5px] font-semibold text-ink">{{ req.title }}</h3>
              <pre
                v-if="req.detail"
                class="mt-2 max-h-32 overflow-y-auto rounded-lg bg-sunken px-3 py-2 font-sans text-xs whitespace-pre-wrap text-ink/90"
                >{{ req.detail }}</pre>
              <div class="mt-3 flex flex-wrap items-center gap-2">
                <input
                  v-model="approvalComments[req.id]"
                  class="input min-w-48 flex-1 text-xs"
                  placeholder="可选：填写审批备注…"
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
        <RefreshCw :size="20" class="spin text-faint" />
        <p>正在加载记录…</p>
      </div>
      <div v-else-if="!filtered.length" class="card empty">
        <Inbox :size="28" :stroke-width="1.5" />
        <template v-if="filtering">
          <p>没有符合筛选条件的记录。</p>
          <button class="btn mt-2" @click="clearFilters">清除筛选条件</button>
        </template>
        <template v-else>
          <p class="text-ink">还没有收到任何东西</p>
          <p class="text-xs">接入一个渠道或监控之后，它收到的每条消息、发现的每次变化都会出现在这里。</p>
        </template>
      </div>
      <div v-else class="list overflow-x-auto">
        <table class="w-full min-w-[34rem] table-fixed text-left">
          <tbody>
            <tr
              v-for="e in filtered"
              :key="e.id"
              tabindex="0"
              class="cursor-pointer"
              :class="{ 'row-arrived': arrivedIds.has(e.id) }"
              @click="selected = e"
              @keydown.enter="selected = e"
              @keydown.space.prevent="selected = e"
            >
              <td class="w-28 py-2.5 pr-3 pl-4 font-mono text-xs whitespace-nowrap text-mute tabular-nums lg:w-36">
                {{ clock(e.time) }}
              </td>
              <td class="w-28 truncate py-2.5 pr-3 text-sm font-medium lg:w-32">{{ hub.instanceName(e.source) }}</td>
              <td class="hidden w-28 truncate py-2.5 pr-3 text-xs text-mute md:table-cell" :title="e.type">
                {{ eventTitle(hub.plugins, e) }}
              </td>
              <td class="truncate py-2.5 pr-3 text-sm">
                <span v-if="e.actor?.name" class="mr-1.5 text-mute">{{ e.actor.name }}：</span>{{ summarize(e) }}
              </td>
              <td class="w-40 truncate py-2.5 pr-3 text-xs lg:w-52">
                <span v-if="outcomeByEvent.get(e.id)" class="flex min-w-0 items-center gap-1.5">
                  <span class="dot shrink-0" :class="outcomeByEvent.get(e.id)!.dot" />
                  <span class="truncate">{{ outcomeByEvent.get(e.id)!.text }}</span>
                </span>
                <span v-else class="text-faint">没有触发规则</span>
              </td>
              <td class="w-8 pr-3 text-faint"><ChevronRight :size="15" /></td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="hasMore" class="mt-4 flex justify-center">
        <button class="btn" :disabled="loadingMore" @click="loadPage(true)">
          {{ loadingMore ? '加载中…' : '加载更多' }}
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
