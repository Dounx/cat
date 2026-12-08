<script setup lang="ts">
import { computed, onMounted, ref, watch, type Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  AlertCircle,
  ArrowRight,
  ChevronRight,
  Cpu,
  FileDown,
  Filter,
  Play,
  Plus,
  Search,
  Sparkles,
  Workflow,
  X,
  Zap,
} from 'lucide-vue-next'
import { useHub } from '../hub'
import { get, put } from '../api'
import type { HubEvent, Rule, RuleStats } from '../types'
import { formatTokens, relativeTime, summarizeRules, tokenBreakdown } from '../metrics'
import { ruleFromEvent } from '../templates'
import { iconForTarget } from '../pluginMeta'
import PageHeader from '../components/PageHeader.vue'
import RuleEditor from '../components/RuleEditor.vue'
import TemplatePicker from '../components/TemplatePicker.vue'
import RuleImport from '../components/RuleImport.vue'
import SegmentedControl, { type SegmentOption } from '../components/SegmentedControl.vue'
import AnimatedNumber from '../components/AnimatedNumber.vue'

const hub = useHub()
const route = useRoute()
const router = useRouter()
const editing = ref<Rule | null>(null)
const editingOptions = ref<{ openAssist?: boolean; assistPrompt?: string }>({})
const editingKey = ref(0)
const choosing = ref(false)
const importing = ref(false)

type FilterMode = 'all' | 'enabled' | 'disabled' | 'failed'
const filter = ref<FilterMode>('all')
const search = ref('')

function openRule(rule: Rule, options: { openAssist?: boolean; assistPrompt?: string } = {}) {
  editingKey.value++
  editingOptions.value = options
  editing.value = rule
}

const summary = computed(() => summarizeRules(hub.rules))
const enabledCount = computed(() => hub.rules.filter((r) => r.enabled).length)
const disabledCount = computed(() => hub.rules.length - enabledCount.value)
const issueCount = computed(() => hub.rules.filter((r) => !!r.error || (r.stats?.failed_24h || 0) > 0).length)
const successRate = computed(() => {
  if (!summary.value.runs24h) return null
  return Math.round((summary.value.ok24h / summary.value.runs24h) * 100)
})

const filterOptions = computed<SegmentOption<FilterMode>[]>(() => {
  const opts: SegmentOption<FilterMode>[] = [
    { value: 'all', label: '全部', badge: hub.rules.length },
    { value: 'enabled', label: '已启用', badge: enabledCount.value },
    { value: 'disabled', label: '已停用', badge: disabledCount.value },
  ]
  if (issueCount.value > 0) opts.push({ value: 'failed', label: '异常', badge: issueCount.value })
  return opts
})

watch(issueCount, (n) => {
  if (n === 0 && filter.value === 'failed') filter.value = 'all'
})

onMounted(() => {
  if (hub.rules.length) void hub.reloadRuleStats()
})

function statsDot(st: RuleStats): string {
  if (st.running > 0) return 'warn'
  if (st.failed_24h > 0) return 'bad'
  if (st.runs_24h > 0) return 'ok'
  return ''
}

function onSaved() {
  editing.value = null
  hub.reloadRules()
}
function start(rule: Rule, options?: { openAssist?: boolean; assistPrompt?: string }) {
  choosing.value = importing.value = false
  openRule(rule, options)
}

watch(
  () => route.query,
  async (q) => {
    if (typeof q.event === 'string') {
      choosing.value = false
      importing.value = false
      const ev =
        hub.events.find((e) => e.id === q.event) || (await get<HubEvent>(`/events/${q.event}`).catch(() => null))
      if (ev) openRule(ruleFromEvent(ev, hub.instanceName(ev.source)))
    } else if (typeof q.rule === 'string') {
      choosing.value = false
      importing.value = false
      const rule = hub.rules.find((r) => r.id === q.rule)
      if (rule) openRule(JSON.parse(JSON.stringify(rule)))
    } else if ('new' in q) {
      importing.value = false
      editing.value = null
      choosing.value = true
    } else return
    router.replace({ path: '/rules' })
  },
  { immediate: true },
)

const toggling = ref<Record<string, boolean>>({})
async function toggle(r: Rule, e: Event) {
  const input = e.target as HTMLInputElement
  if (toggling.value[r.id]) {
    input.checked = r.enabled
    return
  }
  toggling.value = { ...toggling.value, [r.id]: true }
  try {
    const ok = await hub.run(() =>
      put(`/rules/${r.id}`, { ...r, enabled: !r.enabled, error: undefined, stats: undefined }),
    )
    if (ok) await hub.reloadRules()
    else input.checked = r.enabled
  } finally {
    const next = { ...toggling.value }
    delete next[r.id]
    toggling.value = next
  }
}

function actionTitle(instance: string, action: string): string {
  const plugins = instance === '$source' ? hub.plugins : [hub.pluginOf(hub.instanceOf(instance)?.plugin || '')]
  return plugins.flatMap((p) => p?.actions || []).find((a) => a.name === action)?.title || action
}

interface PipelineSummary {
  from: string
  conditions: number
  actions: { label: string; icon: Component }[]
  extra: number
  text: string
}

function pipelineOf(r: Rule): PipelineSummary {
  const triggers = r.graph ? r.graph.nodes.filter((n) => n.kind === 'trigger') : []
  const triggerSources = r.graph ? [...new Set(triggers.flatMap((n) => n.sources || []))] : r.sources || []
  const hearsAll = r.graph ? triggers.some((n) => !n.sources?.length) : !triggerSources.length
  const from = triggerSources.length
    ? hearsAll
      ? `${triggerSources.map(hub.instanceName).join('、')} 等`
      : triggerSources.map(hub.instanceName).join('、')
    : '所有接入'
  const condNodes = r.graph ? r.graph.nodes.filter((n) => n.kind === 'condition') : r.condition ? [r.condition] : []
  const steps = r.graph ? r.graph.nodes.filter((n) => n.kind === 'action') : r.steps || []
  const allActions = steps.map((s) => {
    const plugin = hub.pluginOf(hub.instanceOf(s.instance)?.plugin || '')
    const label =
      s.instance === '$source'
        ? actionTitle(s.instance, s.action)
        : `${hub.instanceName(s.instance)} · ${actionTitle(s.instance, s.action)}`
    return { label, icon: iconForTarget(s.instance, plugin) }
  })
  const shown = allActions.slice(0, 3)
  return {
    from,
    conditions: condNodes.length,
    actions: shown,
    extra: Math.max(0, allActions.length - shown.length),
    text: `${from} ${allActions.map((a) => a.label).join(' ')}`,
  }
}

const pipelineByRule = computed(() => {
  const m = new Map<string, PipelineSummary>()
  for (const r of hub.rules) m.set(r.id, pipelineOf(r))
  return m
})

const filteredRules = computed(() => {
  const q = search.value.trim().toLowerCase()
  return hub.rules.filter((r) => {
    if (filter.value === 'enabled' && !r.enabled) return false
    if (filter.value === 'disabled' && r.enabled) return false
    if (filter.value === 'failed' && !r.error && !(r.stats?.failed_24h || 0)) return false
    if (!q) return true
    const p = pipelineByRule.value.get(r.id)
    return `${r.name || '未命名规则'} ${p?.text || ''} ${r.error || ''}`.toLowerCase().includes(q)
  })
})
</script>

<template>
  <div class="flex h-full flex-col">
    <PageHeader title="规则" hint="什么时候、满足什么条件、做什么">
      <button class="btn" title="导入别人导出的规则" @click="importing = true"><FileDown :size="14" />导入</button>
      <button v-if="hub.rules.length" class="btn btn-primary" @click="choosing = true">
        <Plus :size="15" />新建规则
      </button>
    </PageHeader>

    <div class="gutter flex-1 overflow-y-auto pb-8">
      <div v-if="!hub.rules.length" class="mx-auto max-w-3xl pt-2">
        <div class="mb-5">
          <div class="pill pill-ai mb-2.5"><Sparkles :size="12" />开始自动化</div>
          <h2 class="text-xl font-semibold tracking-[-0.02em] text-ink">你想让 Cat 做什么？</h2>
          <p class="mt-1 text-sm text-mute">
            Cat 把各处来的消息和变化接到一起，按你定的规则自动处理。用一句话交给 AI 编写，或者挑一个常见场景开始。
          </p>
        </div>
        <TemplatePicker inline @start="start" />
      </div>

      <template v-else>
        <div class="mb-5 grid grid-cols-2 gap-3 lg:grid-cols-4">
          <div class="card stagger-item flex items-center gap-3 px-4 py-3.5" style="--i: 0">
            <span class="icon-tile icon-tile-accent h-9 w-9">
              <Workflow :size="16" />
            </span>
            <div class="min-w-0">
              <div class="text-[11.5px] text-mute">已启用规则</div>
              <div class="mt-0.5 flex items-baseline gap-1 text-lg leading-tight font-semibold text-ink">
                <AnimatedNumber :value="enabledCount" />
                <span class="text-xs font-normal text-faint">/ {{ hub.rules.length }}</span>
              </div>
            </div>
          </div>

          <div class="card stagger-item flex items-center gap-3 px-4 py-3.5" style="--i: 1">
            <span class="icon-tile icon-tile-ok h-9 w-9">
              <Activity :size="16" />
            </span>
            <div class="min-w-0">
              <div class="text-[11.5px] text-mute">近 24h 运行</div>
              <div class="mt-0.5 flex items-baseline gap-1.5 text-lg leading-tight font-semibold text-ink">
                <AnimatedNumber :value="summary.runs24h" />
                <span v-if="summary.running > 0" class="pill pill-warn !px-1.5 !py-0 !text-[10.5px]">
                  <span class="dot warn !h-1.5 !w-1.5" />{{ summary.running }} 运行中
                </span>
                <span v-else-if="successRate !== null" class="text-[11.5px] font-medium text-ok tabular-nums">
                  {{ successRate }}% 成功
                </span>
              </div>
            </div>
          </div>

          <div
            class="card stagger-item flex items-center gap-3 px-4 py-3.5"
            :class="summary.failed24h > 0 || issueCount > 0 ? '!border-bad/30' : ''"
            style="--i: 2"
          >
            <span
              class="icon-tile h-9 w-9"
              :class="summary.failed24h > 0 || issueCount > 0 ? 'icon-tile-bad' : 'icon-tile-ok'"
            >
              <AlertCircle :size="16" />
            </span>
            <div class="min-w-0">
              <div class="text-[11.5px] text-mute">24h 失败</div>
              <div class="mt-0.5 flex items-baseline gap-1.5 text-lg leading-tight font-semibold">
                <AnimatedNumber :value="summary.failed24h" :class="summary.failed24h > 0 ? 'text-bad' : 'text-ink'" />
                <span v-if="summary.failed24h === 0 && issueCount === 0" class="text-[11.5px] font-normal text-ok">
                  全部正常
                </span>
                <span v-else-if="issueCount > 0" class="text-[11.5px] font-normal text-bad">
                  {{ issueCount }} 条异常
                </span>
              </div>
            </div>
          </div>

          <div
            class="card stagger-item flex items-center gap-3 px-4 py-3.5"
            :title="summary.tokens24h.total > 0 ? tokenBreakdown(summary.tokens24h) : '近 24 小时暂无 Token 消耗'"
            style="--i: 3"
          >
            <span class="icon-tile icon-tile-ai h-9 w-9">
              <Cpu :size="16" />
            </span>
            <div class="min-w-0">
              <div class="text-[11.5px] text-mute">24h Token</div>
              <div class="mt-0.5 text-lg leading-tight font-semibold text-ink">
                <AnimatedNumber
                  v-if="summary.tokens24h.total > 0"
                  :value="summary.tokens24h.total"
                  :format="formatTokens"
                />
                <span v-else class="text-faint">—</span>
              </div>
            </div>
          </div>
        </div>

        <div class="mb-3.5 flex flex-wrap items-center justify-between gap-2.5">
          <SegmentedControl v-model="filter" :options="filterOptions" aria-label="按状态筛选规则" />
          <div class="relative w-full sm:w-64">
            <Search :size="14" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-faint" />
            <input
              v-model="search"
              class="input !py-1.5 !pr-8 !pl-8.5 text-[13px]"
              placeholder="搜索规则、来源或动作…"
            />
            <button
              v-if="search"
              type="button"
              class="absolute top-1/2 right-1.5 inline-flex h-6 w-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-lg text-mute transition-colors hover:bg-[var(--hover)] hover:text-ink"
              aria-label="清空搜索"
              @click="search = ''"
            >
              <X :size="12" />
            </button>
          </div>
        </div>

        <div v-if="!filteredRules.length" class="card empty">
          <div class="empty-icon"><Search :size="20" /></div>
          <p class="font-medium text-ink">没有符合条件的规则</p>
          <p class="text-xs">试试调整筛选状态或更换搜索关键词。</p>
          <button class="btn mt-2" @click="((filter = 'all'), (search = ''))">重置筛选</button>
        </div>

        <TransitionGroup v-else tag="div" name="item" class="list">
          <div v-for="r in filteredRules" :key="r.id" class="row link group relative flex items-center gap-3 pr-4">
            <button
              type="button"
              class="flex min-w-0 flex-1 cursor-pointer items-center gap-3.5 py-3.5 pl-4 text-left !outline-none after:absolute after:inset-0"
              @click="openRule(JSON.parse(JSON.stringify(r)))"
            >
              <span
                class="icon-tile h-9 w-9 transition-transform duration-200 ease-spring group-hover:scale-105"
                :class="
                  r.error
                    ? 'icon-tile-bad'
                    : r.enabled
                      ? r.stats?.running
                        ? 'icon-tile-warn'
                        : 'icon-tile-accent'
                      : 'icon-tile-mute'
                "
              >
                <Workflow :size="16" />
              </span>

              <div class="min-w-0 flex-1 transition-opacity duration-200" :class="{ 'opacity-55': !r.enabled }">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="truncate text-[14px] font-semibold tracking-[-0.01em] text-ink">
                    {{ r.name || '未命名规则' }}
                  </span>
                  <span v-if="!r.enabled" class="pill pill-mute !px-2 !py-0 !text-[10.5px]">已停用</span>
                  <span v-else-if="r.stats?.running" class="pill pill-warn !px-2 !py-0 !text-[10.5px]">
                    <span class="dot warn !h-1.5 !w-1.5" />{{ r.stats.running }} 运行中
                  </span>
                </div>

                <div class="mt-1.5 flex flex-wrap items-center gap-1 text-[11.5px] text-mute">
                  <span class="flow-pill flow-pill-trigger">
                    <Zap :size="11" class="shrink-0" />
                    <span class="max-w-36 truncate">{{ pipelineByRule.get(r.id)?.from }}</span>
                  </span>

                  <template v-if="pipelineByRule.get(r.id)?.conditions">
                    <ArrowRight :size="11" class="shrink-0 text-faint" />
                    <span class="flow-pill flow-pill-cond">
                      <Filter :size="10.5" class="shrink-0" />
                      <span>
                        {{
                          pipelineByRule.get(r.id)!.conditions > 1
                            ? `${pipelineByRule.get(r.id)!.conditions} 个条件`
                            : '条件判断'
                        }}
                      </span>
                    </span>
                  </template>

                  <template v-if="pipelineByRule.get(r.id)?.actions.length">
                    <template v-for="(act, aIdx) in pipelineByRule.get(r.id)!.actions" :key="aIdx">
                      <ArrowRight :size="11" class="shrink-0 text-faint" />
                      <span class="flow-pill">
                        <component :is="act.icon" :size="11" class="shrink-0 text-accent" />
                        <span class="max-w-40 truncate">{{ act.label }}</span>
                      </span>
                    </template>
                    <span v-if="pipelineByRule.get(r.id)!.extra > 0" class="flow-pill !text-faint">
                      +{{ pipelineByRule.get(r.id)!.extra }}
                    </span>
                  </template>
                  <template v-else>
                    <ArrowRight :size="11" class="shrink-0 text-faint" />
                    <span class="flow-pill !border-dashed !text-faint">
                      <Play :size="10.5" class="shrink-0" />还没有动作
                    </span>
                  </template>
                </div>

                <div
                  v-if="r.stats && (r.stats.runs_24h > 0 || r.stats.running > 0 || r.stats.last_run_at)"
                  class="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11.5px] text-mute tabular-nums"
                >
                  <span class="dot !h-1.5 !w-1.5" :class="statsDot(r.stats)" />
                  <span>{{ r.stats.runs_24h > 0 ? `近 24h ${r.stats.runs_24h} 次` : '近 24h 无运行' }}</span>
                  <template v-if="r.stats.failed_24h > 0">
                    <span class="text-faint">·</span>
                    <span class="font-medium text-bad">{{ r.stats.failed_24h }} 次失败</span>
                  </template>
                  <template v-if="r.stats.last_run_at">
                    <span class="text-faint">·</span>
                    <span :title="new Date(r.stats.last_run_at).toLocaleString()">
                      上次 {{ relativeTime(r.stats.last_run_at) }}
                    </span>
                  </template>
                  <template v-if="r.stats.tokens_24h.total > 0">
                    <span class="text-faint">·</span>
                    <span class="chip !py-0 tabular-nums" :title="tokenBreakdown(r.stats.tokens_24h)">
                      {{ formatTokens(r.stats.tokens_24h.total) }} tokens
                    </span>
                  </template>
                </div>
                <div v-else class="mt-1.5 text-[11.5px] text-faint">暂无运行记录</div>

                <div
                  v-if="r.error"
                  class="mt-1.5 inline-flex max-w-full items-center gap-1.5 rounded-lg bg-bad-soft px-2.5 py-1 text-xs text-bad"
                >
                  <AlertCircle :size="12" class="shrink-0" />
                  <span class="truncate">{{ r.error }}</span>
                </div>
              </div>
            </button>

            <input
              type="checkbox"
              class="relative z-1 mr-1"
              :checked="r.enabled"
              :disabled="toggling[r.id]"
              :title="r.enabled ? '已启用' : '已停用'"
              :aria-label="`${r.enabled ? '停用' : '启用'}规则 ${r.name || '未命名规则'}`"
              @change="toggle(r, $event)"
            />
            <ChevronRight
              :size="15"
              class="pointer-events-none shrink-0 text-faint transition-transform duration-200 ease-spring group-hover:translate-x-0.5 group-hover:text-mute"
            />
          </div>
        </TransitionGroup>
      </template>
    </div>

    <Transition name="modal">
      <TemplatePicker v-if="choosing" @start="start" @close="choosing = false" />
    </Transition>
    <Transition name="modal">
      <RuleImport v-if="importing" @start="start" @close="importing = false" />
    </Transition>
    <Transition name="drawer">
      <RuleEditor
        v-if="editing"
        :key="editingKey"
        :rule="editing"
        :open-assist="editingOptions.openAssist"
        :assist-prompt="editingOptions.assistPrompt"
        @close="editing = null"
        @saved="onSaved"
      />
    </Transition>
  </div>
</template>

<style scoped>
.flow-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  border: 1px solid color-mix(in srgb, var(--color-line) 85%, transparent);
  border-radius: 7px;
  background: var(--color-sunken);
  color: var(--color-ink);
  font-size: 11.5px;
  line-height: 1.35;
}
.flow-pill-trigger {
  border-color: color-mix(in srgb, var(--color-warn) 26%, transparent);
  background: var(--color-warn-soft);
  color: var(--color-warn);
}
.flow-pill-cond {
  border-color: color-mix(in srgb, var(--color-ok) 26%, transparent);
  background: var(--color-ok-soft);
  color: var(--color-ok);
}
</style>
