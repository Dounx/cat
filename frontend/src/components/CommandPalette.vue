<script setup lang="ts">
import { computed, nextTick, ref, useId, watch, type Component } from 'vue'
import { useRouter } from 'vue-router'
import {
  Activity,
  CornerDownLeft,
  Monitor,
  Moon,
  Plug,
  Plus,
  RefreshCw,
  Search,
  Settings,
  Sun,
  Workflow,
  X,
} from 'lucide-vue-next'
import { useHub } from '../hub'
import { useTheme } from '../composables/useTheme'
import { useOverlay } from '../composables/useOverlay'
import { iconForPlugin, tileForPlugin } from '../pluginMeta'

const emit = defineEmits<{ close: [] }>()
const hub = useHub()
const router = useRouter()
const { themeMode, setTheme } = useTheme()

const panelEl = ref<HTMLElement | null>(null)
const listEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLInputElement | null>(null)
const titleId = useId()
useOverlay(panelEl, () => emit('close'))

const query = ref('')
const activeIdx = ref(0)

interface CommandItem {
  id: string
  group: string
  title: string
  subtitle?: string
  badge?: string
  badgeClass?: string
  icon: Component
  tileClass?: string
  keywords?: string
  run: () => void
}

const allItems = computed<CommandItem[]>(() => {
  const list: CommandItem[] = [
    {
      id: 'act:new-rule',
      group: '快捷操作',
      title: '新建规则',
      subtitle: '从模板、AI 编写或空白画布开始',
      icon: Plus,
      tileClass: 'icon-tile-accent',
      keywords: 'create rule new xinjian guize',
      run: () => void router.push({ path: '/rules', query: { new: '' } }),
    },
    {
      id: 'act:add-conn',
      group: '快捷操作',
      title: '添加接入',
      subtitle: '接入聊天渠道、监控源或 AI 插件',
      icon: Plug,
      tileClass: 'icon-tile-ok',
      keywords: 'add connection plugin jieru',
      run: () => void router.push({ path: '/connections', query: { add: '1' } }),
    },
    {
      id: 'nav:rules',
      group: '前往页面',
      title: '规则',
      subtitle: `${hub.rules.length} 条规则`,
      icon: Workflow,
      tileClass: 'icon-tile-mute',
      keywords: 'rules workflow guize',
      run: () => void router.push('/rules'),
    },
    {
      id: 'nav:connections',
      group: '前往页面',
      title: '接入',
      subtitle: `${hub.instances.filter((i) => !hub.given(i)).length} 个已配置接入`,
      icon: Plug,
      tileClass: 'icon-tile-mute',
      keywords: 'connections plugins jieru',
      run: () => void router.push('/connections'),
    },
    {
      id: 'nav:activity',
      group: '前往页面',
      title: '记录',
      subtitle: hub.pendingApprovals.length ? `${hub.pendingApprovals.length} 条待人工确认` : '事件与执行历史',
      icon: Activity,
      tileClass: 'icon-tile-mute',
      keywords: 'activity events runs logs jilu',
      run: () => void router.push('/activity'),
    },
    {
      id: 'nav:settings',
      group: '前往页面',
      title: '设置',
      subtitle: '外观、MCP、网络与备份迁移',
      icon: Settings,
      tileClass: 'icon-tile-mute',
      keywords: 'settings mcp backup theme shezhi',
      run: () => void router.push('/settings'),
    },
  ]

  for (const r of hub.rules) {
    list.push({
      id: `rule:${r.id}`,
      group: '规则',
      title: r.name || '未命名规则',
      subtitle: r.enabled ? '已启用' : '已停用',
      badge: r.error ? '异常' : r.enabled ? '运行中' : '已停用',
      badgeClass: r.error ? 'pill-bad' : r.enabled ? 'pill-ok' : 'pill-mute',
      icon: Workflow,
      tileClass: r.enabled ? 'icon-tile-accent' : 'icon-tile-mute',
      keywords: `${r.id} ${r.name}`,
      run: () => void router.push({ path: '/rules', query: { rule: r.id } }),
    })
  }

  for (const inst of hub.instances.filter((i) => !hub.given(i))) {
    const p = hub.pluginOf(inst.plugin)
    list.push({
      id: `inst:${inst.id}`,
      group: '已接入',
      title: inst.name,
      subtitle: p?.name || inst.plugin,
      badge: inst.status === 'error' ? '出错' : inst.status === 'running' ? '运行中' : '已停用',
      badgeClass: inst.status === 'error' ? 'pill-bad' : inst.status === 'running' ? 'pill-ok' : 'pill-mute',
      icon: iconForPlugin(p),
      tileClass: tileForPlugin(p),
      keywords: `${inst.id} ${inst.name} ${inst.plugin} ${p?.name || ''}`,
      run: () => void router.push({ path: '/connections', query: { edit: inst.id } }),
    })
  }

  const themes: { id: 'light' | 'dark' | 'system'; label: string; icon: Component }[] = [
    { id: 'light', label: '浅色外观', icon: Sun },
    { id: 'dark', label: '深色外观', icon: Moon },
    { id: 'system', label: '跟随系统外观', icon: Monitor },
  ]
  for (const t of themes) {
    list.push({
      id: `theme:${t.id}`,
      group: '外观与系统',
      title: `切换为${t.label}`,
      badge: themeMode.value === t.id ? '当前' : undefined,
      badgeClass: 'pill-accent',
      icon: t.icon,
      tileClass: 'icon-tile-mute',
      keywords: `theme dark light system waiguan zhuti ${t.id}`,
      run: () => setTheme(t.id),
    })
  }

  if (hub.update.state !== 'off') {
    list.push({
      id: 'sys:update',
      group: '外观与系统',
      title: '检查更新',
      subtitle: hub.update.version ? `当前版本 ${hub.update.version}` : undefined,
      icon: RefreshCw,
      tileClass: 'icon-tile-mute',
      keywords: 'update version gengxin',
      run: () => void hub.checkUpdate(),
    })
  }

  return list
})

const grouped = computed(() => {
  const q = query.value.trim().toLowerCase()
  const matched = q
    ? allItems.value.filter((item) =>
        `${item.title} ${item.subtitle || ''} ${item.group} ${item.keywords || ''}`.toLowerCase().includes(q),
      )
    : allItems.value
  const map = new Map<string, CommandItem[]>()
  for (const item of matched) {
    const arr = map.get(item.group) || []
    arr.push(item)
    map.set(item.group, arr)
  }
  return [...map.entries()].map(([title, items]) => ({ title, items }))
})

const flat = computed(() => grouped.value.flatMap((g) => g.items))
const indexById = computed(() => new Map(flat.value.map((item, i) => [item.id, i])))

watch(query, () => {
  activeIdx.value = 0
})
watch(flat, (list) => {
  if (activeIdx.value >= list.length) activeIdx.value = 0
})

function indexOfItem(id: string) {
  return indexById.value.get(id) ?? -1
}

function clearQuery() {
  query.value = ''
  inputEl.value?.focus()
}

function execute(item: CommandItem) {
  emit('close')
  item.run()
}

function onKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  const n = flat.value.length
  if (!n) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    activeIdx.value = (activeIdx.value + (e.key === 'ArrowDown' ? 1 : n - 1)) % n
    void nextTick(() => {
      listEl.value?.querySelector<HTMLElement>('[data-active="true"]')?.scrollIntoView({ block: 'nearest' })
    })
  } else if (e.key === 'Enter' && (e.target as HTMLElement | null)?.tagName !== 'BUTTON') {
    e.preventDefault()
    const item = flat.value[activeIdx.value]
    if (item) execute(item)
  }
}
</script>

<template>
  <div class="scrim fixed inset-0 z-[55] flex items-start justify-center p-4 pt-[11vh]" @click.self="emit('close')">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
      class="pop flex max-h-[72vh] w-full max-w-xl flex-col overflow-hidden outline-none"
      @keydown="onKeydown"
    >
      <header class="flex items-center gap-2.5 border-b border-line px-4 py-3">
        <Search :size="16" class="shrink-0 text-mute" />
        <span :id="titleId" class="sr-only">快速命令面板</span>
        <input
          ref="inputEl"
          v-model="query"
          autofocus
          class="min-w-0 flex-1 bg-transparent text-sm text-ink !outline-none placeholder:text-faint"
          placeholder="搜索规则、接入、页面或执行操作…"
        />
        <button
          v-if="query"
          type="button"
          class="btn btn-ghost btn-icon !h-6 !w-6"
          aria-label="清空"
          @click="clearQuery"
        >
          <X :size="13" />
        </button>
        <kbd class="kbd">Esc</kbd>
      </header>

      <div ref="listEl" class="flex-1 overflow-y-auto p-2">
        <template v-for="g in grouped" :key="g.title">
          <div class="section-title px-3 pt-2.5 pb-1">{{ g.title }}</div>
          <button
            v-for="item in g.items"
            :key="item.id"
            type="button"
            class="cmd-row"
            :class="{ active: indexOfItem(item.id) === activeIdx }"
            :data-active="indexOfItem(item.id) === activeIdx"
            @mouseenter="activeIdx = indexOfItem(item.id)"
            @focus="activeIdx = indexOfItem(item.id)"
            @click="execute(item)"
          >
            <span class="icon-tile h-8 w-8" :class="item.tileClass || 'icon-tile-mute'">
              <component :is="item.icon" :size="15" />
            </span>
            <span class="min-w-0 flex-1">
              <span class="block truncate text-[13.5px] font-medium text-ink">{{ item.title }}</span>
              <span v-if="item.subtitle" class="block truncate text-xs text-mute">{{ item.subtitle }}</span>
            </span>
            <span v-if="item.badge" class="pill shrink-0 !py-0 !text-[11px]" :class="item.badgeClass">
              {{ item.badge }}
            </span>
            <CornerDownLeft
              v-if="indexOfItem(item.id) === activeIdx"
              :size="13"
              class="shrink-0 text-mute"
              aria-hidden="true"
            />
          </button>
        </template>
        <div v-if="!grouped.length" class="px-4 py-10 text-center text-sm text-mute">没有匹配「{{ query }}」的结果</div>
      </div>

      <footer
        class="flex items-center justify-between border-t border-line bg-sunken/45 px-4 py-2 text-[11px] text-mute"
      >
        <div class="flex items-center gap-3">
          <span class="inline-flex items-center gap-1"><kbd class="kbd">↑</kbd><kbd class="kbd">↓</kbd> 选择</span>
          <span class="inline-flex items-center gap-1"><kbd class="kbd">↵</kbd> 执行</span>
        </div>
        <span>Cat 快速跳转</span>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.cmd-row {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 11px;
  padding: 7px 10px;
  border-radius: 11px;
  text-align: left;
  cursor: pointer;
  outline: none;
  transition: background-color 0.12s var(--ease-smooth);
}
.cmd-row.active,
.cmd-row:hover {
  background: var(--hover);
}
.cmd-row:focus-visible {
  background: var(--hover);
  box-shadow: inset 0 0 0 1.5px var(--color-accent);
}
</style>
