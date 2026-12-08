<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertCircle,
  ArrowLeft,
  Check,
  ChevronRight,
  Copy,
  Download,
  Globe,
  LoaderCircle,
  Pencil,
  Plug,
  Plus,
  RefreshCw,
  ScrollText,
  Search,
  Sparkles,
  Tag,
  Trash2,
  X,
} from 'lucide-vue-next'
import { useHub, clock, subscribeLog } from '../hub'
import { del, get, post, put } from '../api'
import { confirmAction } from '../confirm'
import { useClipboard } from '../composables/useClipboard'
import { categoryMeta, iconForPlugin, tileForPlugin } from '../pluginMeta'
import type { Instance, LogEntry, Plugin } from '../types'
import PageHeader from '../components/PageHeader.vue'
import Drawer from '../components/Drawer.vue'
import IdentityLabelsDrawer from '../components/IdentityLabelsDrawer.vue'
import SchemaForm from '../components/SchemaForm.vue'
import SetupWizard from '../components/SetupWizard.vue'
import SegmentedControl, { type SegmentOption } from '../components/SegmentedControl.vue'
import { picksFor } from '../picks'

const hub = useHub()
const route = useRoute()
const router = useRouter()
const editing = ref<null | {
  plugin: Plugin
  id?: string
  name: string
  enabled: boolean
  config: Record<string, any>
}>(null)

type Category = Plugin['category']
const order: Category[] = ['channel', 'monitor', 'processor']
const byKind = <T,>(list: T[], kind: (x: T) => Category | undefined) =>
  [...list].sort((a, b) => order.indexOf(kind(a) ?? 'channel') - order.indexOf(kind(b) ?? 'channel'))
const picking = ref<false | 'add' | 'plugins'>(false)

const listCategory = ref<Category | ''>('')
const listQuery = ref('')

const addable = computed(() =>
  byKind(
    hub.plugins.filter((p) => !p.singleton && !p.default_instance),
    (p) => p.category,
  ),
)
const configured = computed(() =>
  byKind(
    hub.instances.filter((i) => !hub.given(i)),
    (i) => hub.pluginOf(i.plugin)?.category,
  ).sort((a, b) => Number(b.status === 'error') - Number(a.status === 'error')),
)
const configuredCounts = computed(() => {
  const c = { channel: 0, monitor: 0, processor: 0 }
  for (const inst of configured.value) {
    const cat = hub.pluginOf(inst.plugin)?.category
    if (cat) c[cat]++
  }
  return c
})
const listCategoryOptions = computed<SegmentOption<Category | ''>[]>(() => [
  { value: '', label: '全部', badge: configured.value.length },
  { value: 'channel', label: '渠道', badge: configuredCounts.value.channel },
  { value: 'monitor', label: '监控', badge: configuredCounts.value.monitor },
  { value: 'processor', label: 'AI', badge: configuredCounts.value.processor },
])
const filteredConfigured = computed(() => {
  const q = listQuery.value.trim().toLowerCase()
  return configured.value.filter((i) => {
    const p = hub.pluginOf(i.plugin)
    if (listCategory.value && p?.category !== listCategory.value) return false
    if (!q) return true
    return `${i.name} ${i.plugin} ${p?.name || ''} ${i.error || ''}`.toLowerCase().includes(q)
  })
})

const offered = computed(() =>
  byKind(
    market.value.plugins.filter((p) => !p.installed_version),
    (p) => p.category,
  ),
)
const query = ref('')
const kind = ref<Category | ''>('')
const kindOptions: SegmentOption<Category | ''>[] = [
  { value: '', label: '全部' },
  { value: 'channel', label: '渠道' },
  { value: 'monitor', label: '监控' },
  { value: 'processor', label: 'AI' },
]
const searchEl = ref<HTMLInputElement | null>(null)
watch(picking, (now, was) => {
  if (now === 'add' && !was) {
    query.value = kind.value = ''
    loadMarket()
  }
  if (now === 'add') nextTick(() => searchEl.value?.focus())
})
function sought(p: { id: string; name: string; description?: string; category: Category }) {
  if (kind.value && p.category !== kind.value) return false
  const q = query.value.trim().toLowerCase()
  return !q || [p.name, p.id, p.description || ''].some((t) => t.toLowerCase().includes(q))
}
const foundAddable = computed(() => addable.value.filter(sought))
const foundOffered = computed(() => offered.value.filter(sought))
const foundReady = computed(() =>
  byKind(
    hub.plugins.filter((p) => p.default_instance),
    (p) => p.category,
  ).filter(sought),
)
function toRule() {
  picking.value = false
  router.push({ path: '/rules', query: { new: '' } })
}

const installed = computed(() => market.value.plugins.filter((p) => p.installed_version && !p.bundled))
const outdated = computed(() => installed.value.filter((p) => p.installed_version !== p.version))

const statusText: Record<string, string> = { running: '运行中', starting: '启动中', stopped: '已停用', error: '出错' }
const statusDot: Record<string, string> = { running: 'ok live', starting: 'warn', stopped: '', error: 'bad' }
const statusPill: Record<string, string> = {
  running: 'pill-ok',
  starting: 'pill-warn',
  stopped: 'pill-mute',
  error: 'pill-bad',
}

function ingressURL(i: Instance) {
  return `${hub.ingressBase}/ingress/${i.id}`
}
const takesCalls = computed(() => configured.value.some((i) => hub.pluginOf(i.plugin)?.ingress))
const localOnly = computed(
  () => !hub.publicURL && /^(localhost|127\.\d+\.\d+\.\d+|\[::1\]|.*\.localhost)$/.test(location.hostname),
)
const { copied, copy } = useClipboard(1400)
const rulesByInstance = computed(() => {
  const m = new Map<string, ReturnType<typeof hub.rulesUsing>>()
  for (const i of configured.value) m.set(i.id, hub.rulesUsing(i.id))
  return m
})
const restarting = ref<Record<string, boolean>>({})
const saving = ref(false)

interface MarketPlugin {
  id: string
  name: string
  version: string
  description?: string
  homepage?: string
  category: Category
  supported: boolean
  installed_version: string
  bundled: boolean
}
const market = ref<{
  configured: boolean
  url?: string
  default_url?: string
  locked?: boolean
  error?: string
  plugins: MarketPlugin[]
}>({ configured: false, plugins: [] })
const installing = ref('')
const progress = computed(() => {
  const d = hub.signals.download as { plugin: string; done: number; total: number } | undefined
  if (!d || d.plugin !== installing.value) return ''
  return d.total > 0 ? `${Math.round((d.done / d.total) * 100)}%` : `${(d.done / 1e6).toFixed(1)} MB`
})
async function loadMarket() {
  market.value = await get('/market').catch(() => market.value)
}
onMounted(() => {
  loadMarket()
})
watch(
  () => hub.signals.plugins,
  () => {
    hub.reloadPlugins()
    loadMarket()
  },
)

watch(
  () => route.query,
  (q) => {
    if ('add' in q) {
      editing.value = null
      logInst.value = null
      picking.value = 'add'
      router.replace({ path: '/connections' })
    } else if (typeof q.edit === 'string') {
      picking.value = false
      logInst.value = null
      const target = hub.instanceOf(q.edit)
      if (target) edit(target)
      router.replace({ path: '/connections' })
    }
  },
  { immediate: true },
)

async function install(p: MarketPlugin) {
  if (installing.value) return false
  const verb = p.installed_version ? '更新' : '安装'
  if (
    !(await confirmAction({
      title: `${verb}插件「${p.name}」`,
      message: `版本 ${p.version}。插件以你的用户身份运行，没有沙箱，能做你能做的任何事。请只安装你信任的插件。`,
      confirmText: `确认${verb}`,
    }))
  )
    return false
  installing.value = p.id
  const ok = await hub.run(() => post(`/market/${p.id}/install`), `已${verb} ${p.name}`)
  installing.value = ''
  await Promise.all([hub.reloadPlugins(), loadMarket()])
  return !!ok
}
async function installAndAdd(p: MarketPlugin) {
  if (!p.supported || installing.value || !(await install(p))) return
  const plugin = hub.pluginOf(p.id)
  if (plugin && !plugin.singleton && !plugin.default_instance) add(plugin)
  else picking.value = false
}
async function uninstall(p: MarketPlugin) {
  if (
    !(await confirmAction({
      title: '卸载插件',
      message: `确定卸载插件「${p.name}」？`,
      confirmText: '卸载',
      danger: true,
    }))
  )
    return
  await hub.run(() => del(`/market/${p.id}`), '已卸载')
  await Promise.all([hub.reloadPlugins(), loadMarket()])
}

const wizard = ref<null | { plugin: Plugin; instanceId?: string }>(null)
const wizardKey = ref(0)
function openWizard(target: { plugin: Plugin; instanceId?: string }) {
  wizardKey.value++
  wizard.value = target
}

function closeWizard() {
  wizard.value = null
  hub.reloadInstances()
}
async function wizardToRule() {
  wizard.value = null
  await hub.reloadInstances()
  router.push({ path: '/rules', query: { new: '' } })
}
function heardByAll(i: Instance) {
  return hub.pluginOf(i.plugin)?.capabilities.includes('source') ? hub.rulesHearingAll.length : 0
}

function add(p: Plugin) {
  picking.value = false
  if (p.setup) openWizard({ plugin: p })
  else editing.value = { plugin: p, name: p.name, enabled: true, config: {} }
}
function rerunSetup() {
  const e = editing.value!
  editing.value = null
  openWizard({ plugin: e.plugin, instanceId: e.id })
}
function edit(i: Instance) {
  const p = hub.pluginOf(i.plugin)
  if (p) editing.value = { plugin: p, id: i.id, name: i.name, enabled: i.enabled, config: { ...i.config } }
}
async function save() {
  if (saving.value || !editing.value) return
  saving.value = true
  try {
    const e = editing.value
    const body = { plugin: e.plugin.id, name: e.name, enabled: e.enabled, config: e.config }
    const ok = await hub.run(() => (e.id ? put(`/instances/${e.id}`, body) : post('/instances', body)), '已保存')
    if (ok) {
      editing.value = null
      hub.reloadInstances()
    }
  } finally {
    saving.value = false
  }
}
const toggling = ref<Record<string, boolean>>({})
async function toggle(i: Instance, e: Event) {
  const input = e.target as HTMLInputElement
  if (toggling.value[i.id]) {
    input.checked = i.enabled
    return
  }
  toggling.value = { ...toggling.value, [i.id]: true }
  try {
    const ok = await hub.run(() => put(`/instances/${i.id}`, { name: i.name, enabled: !i.enabled, config: i.config }))
    if (ok) await hub.reloadInstances()
    else input.checked = i.enabled
  } finally {
    const next = { ...toggling.value }
    delete next[i.id]
    toggling.value = next
  }
}
async function restart(i: Instance) {
  if (restarting.value[i.id]) return
  restarting.value = { ...restarting.value, [i.id]: true }
  try {
    await hub.run(() => post(`/instances/${i.id}/restart`), '已重启')
  } finally {
    const next = { ...restarting.value }
    delete next[i.id]
    restarting.value = next
  }
}
async function remove(i: Instance) {
  const users = hub.rulesUsing(i.id).map((r) => `· ${r.name || '未命名规则'}`)
  const what = users.length
    ? `这些规则用到它，删除后它们的这一部分不再起作用：\n${users.join('\n')}`
    : '没有规则指定用它。'
  if (
    !(await confirmAction({
      title: `删除「${i.name}」`,
      message: what,
      confirmText: '删除接入',
      danger: true,
    }))
  )
    return
  await hub.run(() => del(`/instances/${i.id}`), '已删除')
  hub.reloadInstances()
}

const logInst = ref<Instance | null>(null)
const labelInst = ref<Instance | null>(null)
const labelCounts = computed(() => {
  const m = new Map<string, number>()
  for (const l of hub.labels) m.set(l.source, (m.get(l.source) || 0) + 1)
  return m
})
const logLines = ref<LogEntry[]>([])
const logLevel = ref<'all' | 'error' | 'warn'>('all')
const loadingLogs = ref(false)
let logSeq = 0
const unsubLog = subscribeLog((entry) => {
  if (!logInst.value || entry.instance !== logInst.value.id) return
  logLines.value = [...logLines.value, entry].slice(-200)
})
onBeforeUnmount(() => unsubLog())

const filteredLogs = computed(() => {
  if (logLevel.value === 'all') return logLines.value
  return logLines.value.filter((l) => {
    const lv = (l.level || '').toLowerCase()
    if (logLevel.value === 'error') return lv === 'error'
    return lv === 'warn' || lv === 'warning' || lv === 'error'
  })
})

async function openInstanceLogs(i: Instance) {
  logInst.value = i
  logLevel.value = 'all'
  logLines.value = []
  await reloadLogs()
}
async function reloadLogs() {
  const target = logInst.value
  if (!target) return
  const seq = ++logSeq
  loadingLogs.value = true
  try {
    const lines = (await get<LogEntry[]>(`/instances/${encodeURIComponent(target.id)}/logs`)) || []
    if (seq !== logSeq || logInst.value?.id !== target.id) return
    logLines.value = lines
  } catch (e: any) {
    if (seq === logSeq && logInst.value?.id === target.id) {
      hub.notify(e.message || '加载日志失败', true)
    }
  } finally {
    if (seq === logSeq) loadingLogs.value = false
  }
}
const levelClass = (lvl: string) => {
  const l = (lvl || '').toLowerCase()
  if (l === 'error') return 'text-bad font-semibold'
  if (l === 'warn' || l === 'warning') return 'text-warn font-medium'
  if (l === 'debug') return 'text-faint'
  return 'text-mute'
}
</script>

<template>
  <div class="flex h-full flex-col">
    <PageHeader title="接入" hint="把聊天软件、要盯的东西和 AI 接进来，规则才有东西可用">
      <button class="btn btn-primary" @click="picking = 'add'"><Plus :size="15" />添加接入</button>
    </PageHeader>

    <div class="gutter flex-1 space-y-4 overflow-y-auto pb-10">
      <Transition name="item">
        <div
          v-if="hub.troubled.length"
          class="flex flex-wrap items-center gap-3 rounded-2xl border border-bad/30 bg-bad-soft px-4 py-3 text-xs text-bad"
        >
          <AlertCircle :size="16" class="shrink-0" />
          <span class="min-w-0 flex-1 font-medium">
            有 {{ hub.troubled.length }} 个接入处于异常状态（{{
              hub.troubled.map((i) => i.name).join('、')
            }}），已置顶显示。
          </span>
        </div>
      </Transition>

      <div v-if="!configured.length" class="card empty">
        <div class="empty-icon"><Plug :size="22" /></div>
        <p class="font-semibold text-ink">还没有接入任何平台或 AI</p>
        <p class="max-w-sm text-xs leading-relaxed text-mute">
          接入飞书、Telegram、Discord、邮件、GitHub 或任意 AI 模型，规则就能收发消息并自动执行动作。
        </p>
        <button class="btn btn-primary mt-3" @click="picking = 'add'"><Plus :size="15" />添加第一个接入</button>
      </div>

      <template v-else>
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <SegmentedControl v-model="listCategory" :options="listCategoryOptions" aria-label="按分类筛选接入" />
          <div class="relative w-full sm:w-60">
            <Search :size="14" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-faint" />
            <input
              v-model="listQuery"
              class="input !py-1.5 !pr-8 !pl-8.5 text-[13px]"
              placeholder="搜索接入名称或类型…"
            />
            <button
              v-if="listQuery"
              type="button"
              class="absolute top-1/2 right-1.5 inline-flex h-6 w-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-lg text-mute hover:bg-[var(--hover)] hover:text-ink"
              aria-label="清空搜索"
              @click="listQuery = ''"
            >
              <X :size="12" />
            </button>
          </div>
        </div>

        <div v-if="!filteredConfigured.length" class="card empty">
          <div class="empty-icon"><Search :size="20" /></div>
          <p class="font-medium text-ink">没有符合条件的接入</p>
          <button class="btn mt-2" @click="((listCategory = ''), (listQuery = ''))">重置筛选</button>
        </div>

        <TransitionGroup v-else tag="div" name="item" class="list">
          <div
            v-for="i in filteredConfigured"
            :key="i.id"
            class="row group flex flex-wrap items-center gap-3.5 px-4 py-3.5 sm:flex-nowrap"
          >
            <span
              class="icon-tile h-10 w-10 transition-transform duration-200 ease-spring group-hover:scale-105"
              :class="i.status === 'error' ? 'icon-tile-bad' : tileForPlugin(hub.pluginOf(i.plugin))"
            >
              <component :is="iconForPlugin(hub.pluginOf(i.plugin))" :size="18" />
            </span>

            <div class="min-w-0 flex-1 transition-opacity duration-200" :class="{ 'opacity-55': !i.enabled }">
              <div class="flex flex-wrap items-center gap-2">
                <span class="truncate text-[14px] font-semibold tracking-[-0.01em] text-ink">{{ i.name }}</span>
                <span v-if="(hub.pluginOf(i.plugin)?.name || i.plugin) !== i.name" class="chip !font-sans">
                  {{ hub.pluginOf(i.plugin)?.name || i.plugin }}
                </span>
                <span
                  v-if="hub.pluginOf(i.plugin)?.category"
                  class="pill !px-2 !py-0 !text-[10.5px]"
                  :class="categoryMeta[hub.pluginOf(i.plugin)!.category].pill"
                >
                  {{ categoryMeta[hub.pluginOf(i.plugin)!.category].label }}
                </span>
                <span v-if="i.plugin === 'webhook' && i.config?.sync_response" class="chip !font-sans">同步响应</span>
              </div>

              <div class="mt-1 flex min-w-0 flex-wrap items-center gap-2 text-xs text-mute">
                <span class="pill !px-2 !py-0 !text-[11px]" :class="statusPill[i.status] || 'pill-mute'">
                  <span class="dot !h-1.5 !w-1.5" :class="statusDot[i.status]" />
                  {{ statusText[i.status] || i.status }}
                </span>

                <button
                  v-if="!i.error && hub.pluginOf(i.plugin)?.ingress"
                  class="inline-flex max-w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-lg border border-line bg-sunken/70 px-2 py-0.5 font-mono text-[11px] text-mute transition-colors hover:border-accent/45 hover:text-accent"
                  title="点击复制接收地址"
                  @click="copy(ingressURL(i))"
                >
                  <span class="truncate">{{ ingressURL(i) }}</span>
                  <Check v-if="copied === ingressURL(i)" :size="11.5" class="tick shrink-0 text-ok" />
                  <Copy v-else :size="11.5" class="shrink-0" />
                </button>

                <span class="min-w-0 truncate text-[11.5px] text-mute">
                  <template v-if="rulesByInstance.get(i.id)?.length">
                    用于
                    <template v-for="(r, n) in rulesByInstance.get(i.id)" :key="r.id">
                      <template v-if="n">、</template>
                      <RouterLink
                        :to="{ path: '/rules', query: { rule: r.id } }"
                        class="font-medium text-ink transition-colors hover:text-accent"
                      >
                        {{ r.name || '未命名规则' }}
                      </RouterLink>
                    </template>
                  </template>
                  <RouterLink v-else-if="heardByAll(i)" to="/rules" class="transition-colors hover:text-accent">
                    {{ heardByAll(i) }} 条听所有接入的规则在用
                  </RouterLink>
                  <RouterLink
                    v-else
                    :to="{ path: '/rules', query: { new: '' } }"
                    class="transition-colors hover:text-accent"
                  >
                    暂无规则引用，<span class="text-accent">建一条</span>
                  </RouterLink>
                </span>
              </div>

              <div
                v-if="i.error"
                class="mt-1.5 inline-flex max-w-full items-center gap-1.5 rounded-lg bg-bad-soft px-2.5 py-1 text-xs text-bad"
                :title="i.error"
              >
                <AlertCircle :size="12" class="shrink-0" />
                <span class="truncate">{{ i.error }}</span>
              </div>
            </div>

            <div class="reveal flex shrink-0 items-center gap-0.5">
              <button
                v-if="hub.pluginOf(i.plugin)?.category === 'channel' || labelCounts.get(i.id)"
                class="btn btn-ghost btn-icon"
                :title="labelCounts.get(i.id) ? `备注（${labelCounts.get(i.id)} 项）` : '管理会话与发送者备注'"
                aria-label="管理备注"
                @click="labelInst = i"
              >
                <Tag :size="15" />
              </button>
              <button class="btn btn-ghost btn-icon" title="日志" aria-label="日志" @click="openInstanceLogs(i)">
                <ScrollText :size="15" />
              </button>
              <button class="btn btn-ghost btn-icon" title="编辑" aria-label="编辑" @click="edit(i)">
                <Pencil :size="15" />
              </button>
              <button
                class="btn btn-ghost btn-icon"
                title="重启"
                aria-label="重启"
                :disabled="restarting[i.id]"
                @click="restart(i)"
              >
                <RefreshCw :size="15" :class="{ spin: restarting[i.id] }" />
              </button>
              <button class="btn btn-ghost btn-danger btn-icon" title="删除" aria-label="删除" @click="remove(i)">
                <Trash2 :size="15" />
              </button>
            </div>
            <input
              type="checkbox"
              :checked="i.enabled"
              :disabled="toggling[i.id]"
              :title="i.enabled ? '停用' : '启用'"
              :aria-label="`${i.enabled ? '停用' : '启用'} ${i.name}`"
              @change="toggle(i, $event)"
            />
          </div>
        </TransitionGroup>
      </template>

      <div
        v-if="takesCalls"
        class="flex flex-wrap items-center gap-2.5 rounded-2xl border border-line bg-surface/70 px-4 py-3 text-xs text-mute"
      >
        <Globe :size="14" class="shrink-0 text-accent" />
        <p class="min-w-0 flex-1 leading-relaxed">
          <template v-if="hub.publicURL"
            >接收地址以对外地址 <code class="chip">{{ hub.publicURL }}</code> 开头。</template
          >
          <template v-else-if="localOnly">
            接收地址以
            <code class="chip">{{ hub.ingressBase }}</code> 开头，只有这台电脑上的程序访问得到。要让外面的服务调用，
          </template>
          <template v-else>
            接收地址以打开这个页面的地址 <code class="chip">{{ hub.ingressBase }}</code> 开头。外面访问 Cat
            用的是别的地址时，
          </template>
          <RouterLink to="/settings" class="font-medium whitespace-nowrap text-accent hover:underline">
            {{ hub.publicURL ? '去设置更改' : '去设置对外地址' }}
          </RouterLink>
        </p>
      </div>
    </div>

    <Transition name="drawer">
      <Drawer v-if="picking" :title="picking === 'add' ? '添加接入' : '装上的插件'" @close="picking = false">
        <template v-if="picking === 'add'" #top>
          <div class="flex flex-wrap items-center gap-2.5 border-b border-line bg-sunken/35 px-5 py-3">
            <div class="relative min-w-44 flex-1">
              <Search :size="14" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-faint" />
              <input
                ref="searchEl"
                v-model="query"
                class="input !py-1.5 !pl-8.5 text-[13px]"
                placeholder="搜索名称或用途"
              />
            </div>
            <SegmentedControl v-model="kind" :options="kindOptions" compact aria-label="按插件分类筛选" />
          </div>
        </template>
        <template v-if="picking === 'add'">
          <div v-if="foundAddable.length || foundOffered.length" class="list">
            <button
              v-for="p in foundAddable"
              :key="p.id"
              class="row link group flex w-full cursor-pointer items-center gap-3 px-4 py-3 text-left"
              @click="add(p)"
            >
              <span class="icon-tile h-9 w-9" :class="tileForPlugin(p)">
                <component :is="iconForPlugin(p)" :size="16" />
              </span>
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-2 text-sm font-medium text-ink">
                  <span>{{ p.name }}</span>
                  <span class="pill !px-2 !py-0 !text-[10px]" :class="categoryMeta[p.category].pill">
                    {{ categoryMeta[p.category].label }}
                  </span>
                </div>
                <p class="mt-0.5 truncate text-xs text-mute" :title="p.description">{{ p.description }}</p>
              </div>
              <ChevronRight
                :size="15"
                class="shrink-0 text-faint transition-transform duration-200 ease-spring group-hover:translate-x-0.5 group-hover:text-accent"
              />
            </button>
            <button
              v-for="p in foundOffered"
              :key="p.id"
              class="row flex w-full items-center gap-3 px-4 py-3 text-left"
              :class="p.supported ? 'link cursor-pointer' : 'cursor-default'"
              :disabled="!p.supported || !!installing"
              @click="installAndAdd(p)"
            >
              <span class="icon-tile h-9 w-9" :class="categoryMeta[p.category].tile">
                <component :is="categoryMeta[p.category].icon" :size="16" />
              </span>
              <div class="min-w-0 flex-1" :class="{ 'opacity-55': !p.supported }">
                <div class="flex items-center gap-2 text-sm font-medium text-ink">
                  {{ p.name }}<span class="chip">{{ p.version }}</span>
                </div>
                <p class="mt-0.5 truncate text-xs text-mute" :title="p.description">{{ p.description }}</p>
              </div>
              <span
                v-if="installing === p.id"
                class="flex shrink-0 items-center gap-1.5 text-xs text-mute tabular-nums"
              >
                <LoaderCircle :size="14" class="spin text-accent" />下载中 {{ progress }}
              </span>
              <span v-else-if="!p.supported" class="shrink-0 text-xs text-mute">不支持当前系统</span>
              <span v-else class="pill pill-accent shrink-0"> <Download :size="12" />安装并接入 </span>
            </button>
          </div>
          <p v-else-if="!foundReady.length" class="py-8 text-center text-sm text-mute">
            {{ query.trim() || kind ? '没有找到这样的插件。' : '还没有能接入的插件。' }}
          </p>

          <template v-if="foundReady.length">
            <div class="mt-6 mb-2 flex items-center gap-2">
              <Sparkles :size="13" class="text-ok" />
              <h3 class="section-title">内置即用 · 无需预先接入</h3>
            </div>
            <p class="mb-2.5 text-xs text-mute">这些 Cat 自带，建规则时在触发节点里直接填要盯什么。</p>
            <div class="list">
              <button
                v-for="p in foundReady"
                :key="p.id"
                class="row link group flex w-full cursor-pointer items-center gap-3 px-4 py-3 text-left"
                @click="toRule"
              >
                <span class="icon-tile h-9 w-9" :class="tileForPlugin(p)">
                  <component :is="iconForPlugin(p)" :size="16" />
                </span>
                <div class="min-w-0 flex-1">
                  <div class="text-sm font-medium text-ink">{{ p.name }}</div>
                  <p class="mt-0.5 truncate text-xs text-mute" :title="p.description">{{ p.description }}</p>
                </div>
                <span class="shrink-0 text-xs font-medium text-accent">建一条规则</span>
              </button>
            </div>
          </template>
          <p v-if="market.configured && market.error" class="mt-4 rounded-xl bg-sunken px-3.5 py-2.5 text-xs text-mute">
            这里只有已经装好的插件。插件市场用不了：{{ market.error }}
          </p>
          <button
            v-if="installed.length"
            class="mt-4 cursor-pointer text-xs font-medium text-mute transition-colors hover:text-accent"
            @click="picking = 'plugins'"
          >
            管理装上的插件<template v-if="outdated.length">（{{ outdated.length }} 个可以更新）</template>
          </button>
        </template>
        <template v-else>
          <p class="mb-4 text-xs leading-relaxed text-mute">
            从插件市场装上的插件。插件以你的用户身份运行，没有沙箱；安装前会校验文件的 SHA-256。
          </p>
          <div v-if="installed.length" class="list">
            <div v-for="p in installed" :key="p.id" class="row flex min-h-14 items-center gap-3.5 px-4 py-3">
              <span class="icon-tile h-9 w-9" :class="categoryMeta[p.category].tile">
                <component :is="categoryMeta[p.category].icon" :size="16" />
              </span>
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-2 text-sm font-medium">
                  {{ p.name }}<span class="chip">{{ p.installed_version }}</span>
                  <span v-if="p.installed_version !== p.version" class="pill pill-ok !py-0 !text-[10.5px]">
                    有新版 {{ p.version }}
                  </span>
                </div>
                <p class="truncate text-xs text-mute">{{ p.description }}</p>
              </div>
              <span v-if="installing === p.id" class="flex items-center gap-1.5 text-xs text-mute tabular-nums">
                <LoaderCircle :size="14" class="spin text-accent" />下载中 {{ progress }}
              </span>
              <template v-else>
                <button
                  v-if="p.installed_version !== p.version"
                  class="btn btn-primary btn-sm"
                  :disabled="!!installing"
                  @click="install(p)"
                >
                  更新
                </button>
                <button class="btn btn-ghost btn-danger btn-sm" :disabled="!!installing" @click="uninstall(p)">
                  卸载
                </button>
              </template>
            </div>
          </div>
          <p v-else class="text-sm text-mute">没有从插件市场装上的插件。</p>
        </template>
        <template v-if="picking === 'plugins' || !market.locked" #footer>
          <button v-if="picking === 'plugins'" class="btn mr-auto" @click="picking = 'add'">返回添加</button>
          <RouterLink v-else to="/settings" class="btn btn-ghost mr-auto text-xs text-mute" @click="picking = false">
            市场地址设置{{ hub.marketURL && hub.marketURL !== 'off' ? '（已配置）' : '' }}
          </RouterLink>
        </template>
      </Drawer>
    </Transition>

    <Transition name="drawer">
      <Drawer v-if="editing" :title="(editing.id ? '编辑 ' : '添加 ') + editing.plugin.name" @close="editing = null">
        <template v-if="!editing.id" #header="{ titleId }">
          <header class="flex items-center gap-2.5 border-b border-line bg-surface px-5 py-3.5">
            <button
              type="button"
              class="btn btn-ghost btn-icon"
              title="返回插件列表"
              aria-label="返回插件列表"
              @click="((editing = null), (picking = 'add'))"
            >
              <ArrowLeft :size="16" />
            </button>
            <h2 :id="titleId" class="mr-auto truncate text-[15.5px] font-semibold tracking-[-0.015em]">
              添加 {{ editing.plugin.name }}
            </h2>
            <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="editing = null">
              <X :size="16" />
            </button>
          </header>
        </template>
        <p class="mb-4 text-sm leading-relaxed text-mute">{{ editing.plugin.description }}</p>
        <div class="space-y-3.5">
          <div><label class="label">名称</label><input v-model="editing.name" class="input" autofocus /></div>
          <SchemaForm
            v-model="editing.config"
            :schema="editing.plugin.config_schema"
            :picks="picksFor(hub.events, editing.id || '', hub.labels, hub.instanceName)"
            :source="editing.id"
            :options-from="editing.id ? `/instances/${editing.id}/options?action=` : undefined"
          />
        </div>
        <template #footer>
          <button v-if="editing.id && editing.plugin.setup" class="btn mr-auto" @click="rerunSetup">
            重新运行接入向导
          </button>
          <button class="btn" @click="editing = null">取消</button>
          <button class="btn btn-primary" :disabled="saving" @click="save">{{ saving ? '保存中…' : '保存' }}</button>
        </template>
      </Drawer>
    </Transition>

    <Transition name="drawer">
      <IdentityLabelsDrawer v-if="labelInst" :source="labelInst.id" @close="labelInst = null" />
    </Transition>

    <Transition name="drawer">
      <Drawer v-if="logInst" :title="`日志 · ${logInst.name}`" wide @close="logInst = null">
        <template #actions>
          <button class="btn btn-sm" :disabled="loadingLogs" @click="reloadLogs">
            <RefreshCw :size="13" :class="{ spin: loadingLogs }" />刷新
          </button>
        </template>
        <template #top>
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-sunken/35 px-5 py-2.5">
            <SegmentedControl
              v-model="logLevel"
              compact
              :options="[
                { value: 'all', label: '全部', badge: logLines.length },
                { value: 'warn', label: '警告及以上' },
                { value: 'error', label: '仅错误' },
              ]"
            />
            <span class="text-xs text-mute">最多保留最近 200 条 · 实时追加</span>
          </div>
        </template>
        <div v-if="!filteredLogs.length && !loadingLogs" class="card empty">
          <div class="empty-icon"><ScrollText :size="20" /></div>
          <p>{{ logLines.length ? '当前级别下没有日志。' : '还没有日志输出。' }}</p>
        </div>
        <div
          v-else
          class="divide-y divide-line/70 overflow-hidden rounded-2xl border border-line bg-sunken/55 font-mono text-xs"
        >
          <div
            v-for="(entry, idx) in filteredLogs"
            :key="`${entry.time}-${idx}`"
            class="flex items-start gap-3 px-3.5 py-2 transition-colors hover:bg-surface/60"
          >
            <span class="shrink-0 whitespace-nowrap text-faint tabular-nums">{{ clock(entry.time) }}</span>
            <span class="w-12 shrink-0 uppercase" :class="levelClass(entry.level)">{{ entry.level || 'info' }}</span>
            <span class="min-w-0 flex-1 break-all whitespace-pre-wrap text-ink">{{ entry.message }}</span>
          </div>
        </div>
      </Drawer>
    </Transition>

    <Transition name="modal">
      <SetupWizard
        v-if="wizard"
        :key="wizardKey"
        :plugin="wizard.plugin"
        :instance-id="wizard.instanceId"
        @close="closeWizard"
        @rule="wizardToRule"
      />
    </Transition>
  </div>
</template>
