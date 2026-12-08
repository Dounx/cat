<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  AlertCircle,
  ArrowUpCircle,
  Check,
  CheckCircle2,
  ChevronUp,
  KeyRound,
  Monitor,
  Moon,
  PauseCircle,
  Play,
  Plug,
  RefreshCw,
  Search,
  Settings,
  Sun,
  Workflow,
  X,
} from 'lucide-vue-next'
import { UPDATE_CHANNELS, clock, useHub } from './hub'
import { post } from './api'
import { useTheme } from './composables/useTheme'
import { hasBlockingOverlay, useOverlay } from './composables/useOverlay'
import ConfirmDialog from './components/ConfirmDialog.vue'
import CommandPalette from './components/CommandPalette.vue'

const hub = useHub()
const { themeMode, cycleTheme } = useTheme()
const token = ref('')
const loginError = ref('')
const route = useRoute()
const router = useRouter()

const mod = /Mac|iP(hone|ad)/.test(navigator.platform) ? '⌘' : 'Ctrl+'
const commandOpen = ref(false)
const authPanelEl = ref<HTMLElement | null>(null)
useOverlay(authPanelEl, () => {}, { active: computed(() => hub.needAuth) })

const railNavEl = ref<HTMLElement | null>(null)
const railThumb = ref({ y: 0, h: 0, moving: false })
const mobileNavEl = ref<HTMLElement | null>(null)
const mobileThumb = ref({ x: 0, w: 0, moving: false })

function placeIndicators(animate = true) {
  const railActive = railNavEl.value?.querySelector<HTMLElement>('a.rail-link.on')
  if (railActive) {
    const placed = railThumb.value.h > 0
    railThumb.value = { y: railActive.offsetTop, h: railActive.offsetHeight, moving: animate && placed }
  } else {
    railThumb.value = { y: railThumb.value.y, h: 0, moving: false }
  }

  const mobActive = mobileNavEl.value?.querySelector<HTMLElement>('a.on')
  if (mobActive) {
    const placed = mobileThumb.value.w > 0
    mobileThumb.value = { x: mobActive.offsetLeft, w: mobActive.offsetWidth, moving: animate && placed }
  } else {
    mobileThumb.value = { x: mobileThumb.value.x, w: 0, moving: false }
  }
}

watch(
  () => route.path,
  () => {
    updateMenuOpen.value = false
    void nextTick(() => placeIndicators(true))
  },
)
watch(commandOpen, (on) => {
  if (on) updateMenuOpen.value = false
})
watch(
  () => hub.needAuth,
  (need) => {
    if (need) {
      commandOpen.value = false
      updateMenuOpen.value = false
    }
  },
)
watch(
  () => [hub.troubled.length, hub.pendingApprovals.length, hub.rules.length, hub.instances.length, hub.paused],
  () => void nextTick(() => placeIndicators(false)),
)

const activeRulesCount = computed(() => hub.rules.filter((r) => r.enabled).length)
const configuredCount = computed(() => hub.instances.filter((i) => !hub.given(i)).length)

const nav = [
  { to: '/rules', label: '规则', icon: Workflow },
  { to: '/connections', label: '接入', icon: Plug },
  { to: '/activity', label: '记录', icon: Activity },
  { to: '/settings', label: '设置', icon: Settings },
]

const themeIcon = computed(() => (themeMode.value === 'dark' ? Moon : themeMode.value === 'light' ? Sun : Monitor))
const themeTitle = computed(() =>
  themeMode.value === 'dark'
    ? '外观：深色（点击切换）'
    : themeMode.value === 'light'
      ? '外观：浅色（点击切换）'
      : '外观：跟随系统（点击切换）',
)

const updateMenuOpen = ref(false)
const updateMenuEl = ref<HTMLElement | null>(null)
const downloaded = computed(() => {
  const { done = 0, total = 0 } = hub.update
  return total > 0 ? ` ${Math.floor((done / total) * 100)}%` : ''
})
const downloadPct = computed(() => {
  const { done = 0, total = 0 } = hub.update
  return total > 0 ? Math.min(100, Math.round((done / total) * 100)) : -1
})
const channelLabel = computed(() => (hub.update.channel === 'stable' ? '稳定版' : '最新版'))
const onMainBuild = computed(() => hub.update.version.includes('-main.'))

function onOutsidePointer(e: PointerEvent) {
  if (!updateMenuOpen.value) return
  if (updateMenuEl.value && !updateMenuEl.value.contains(e.target as Node)) {
    updateMenuOpen.value = false
  }
}

function onGlobalKey(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    if (hub.needAuth || !hub.loaded) return
    if (!commandOpen.value && hasBlockingOverlay()) return
    e.preventDefault()
    commandOpen.value = !commandOpen.value
    return
  }
  if (e.key === 'Escape' && updateMenuOpen.value) {
    updateMenuOpen.value = false
  }
}

function onDesktopLinkClick(e: MouseEvent) {
  if (!hub.desktop) return
  const link = (e.target as HTMLElement | null)?.closest?.('a[target="_blank"]') as HTMLAnchorElement | null
  if (!link) return
  e.preventDefault()
  post('/open-url', { url: link.href }).catch((err) => hub.notify(err.message, true))
}

function onResize() {
  placeIndicators(false)
}

async function applyUpdate() {
  updateMenuOpen.value = false
  await hub.applyUpdate()
}

async function login() {
  loginError.value = ''
  try {
    await post('/login', { token: token.value })
    location.reload()
  } catch (e: any) {
    loginError.value = e.message
  }
}

onMounted(() => {
  void hub.init()
  window.addEventListener('resize', onResize)
  document.addEventListener('pointerdown', onOutsidePointer)
  document.addEventListener('keydown', onGlobalKey)
  document.addEventListener('click', onDesktopLinkClick)
  router.isReady().then(() => nextTick(() => placeIndicators(false)))
  document.fonts?.ready.then(() => placeIndicators(false))
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  document.removeEventListener('pointerdown', onOutsidePointer)
  document.removeEventListener('keydown', onGlobalKey)
  document.removeEventListener('click', onDesktopLinkClick)
})
</script>

<template>
  <div class="flex h-full flex-col md:flex-row">
    <aside class="hidden w-[236px] shrink-0 flex-col border-r border-line bg-rail md:flex">
      <div class="flex items-center justify-between gap-2 px-4 pt-4 pb-3">
        <RouterLink to="/rules" class="group flex min-w-0 items-center gap-2.5">
          <img
            src="/cat.svg"
            class="h-7 w-7 shrink-0 rounded-lg shadow-xs transition-transform duration-300 ease-spring group-hover:-rotate-8 group-hover:scale-105"
            alt=""
          />
          <div class="min-w-0">
            <div class="truncate text-[15px] leading-tight font-semibold tracking-[-0.02em] text-ink">Cat</div>
            <div class="truncate text-[11px] leading-tight text-mute">事件中心</div>
          </div>
        </RouterLink>
        <button
          type="button"
          class="btn btn-ghost btn-icon !h-7 !w-7 text-mute hover:text-ink"
          :title="themeTitle"
          :aria-label="themeTitle"
          @click="cycleTheme"
        >
          <component :is="themeIcon" :size="14" />
        </button>
      </div>

      <div class="px-3 pb-3">
        <button
          type="button"
          class="search-trigger"
          :disabled="!hub.loaded || hub.needAuth"
          @click="commandOpen = true"
        >
          <Search :size="13.5" class="shrink-0 text-faint" />
          <span class="min-w-0 flex-1 truncate text-left">快速搜索…</span>
          <kbd class="kbd">{{ mod }}K</kbd>
        </button>
      </div>

      <div class="px-4 pb-1.5">
        <span class="section-title text-[10.5px]">工作台</span>
      </div>

      <nav ref="railNavEl" class="relative flex-1 space-y-1 px-3">
        <span
          v-if="railThumb.h > 0"
          class="rail-indicator"
          :class="{ moving: railThumb.moving }"
          :style="{ height: railThumb.h + 'px', transform: `translateY(${railThumb.y}px)` }"
        />
        <RouterLink v-for="n in nav" :key="n.to" :to="n.to" active-class="on" class="rail-link">
          <component :is="n.icon" :size="16" class="rail-icon shrink-0" />
          <span class="min-w-0 flex-1 truncate">{{ n.label }}</span>
          <span
            v-if="n.to === '/rules' && activeRulesCount > 0"
            class="rail-count tabular-nums"
            :title="`${activeRulesCount} 条规则启用中`"
          >
            {{ activeRulesCount }}
          </span>
          <span
            v-else-if="n.to === '/connections' && hub.troubled.length"
            class="inline-flex h-4.5 min-w-4.5 items-center justify-center rounded-full bg-bad px-1.5 text-[10px] leading-none font-semibold text-bad-fg tabular-nums"
            :title="`${hub.troubled.length} 个接入出错了`"
          >
            {{ hub.troubled.length }}
          </span>
          <span
            v-else-if="n.to === '/connections' && configuredCount > 0"
            class="rail-count tabular-nums"
            :title="`${configuredCount} 个已配置接入`"
          >
            {{ configuredCount }}
          </span>
          <span
            v-else-if="n.to === '/activity' && hub.pendingApprovals.length"
            class="inline-flex h-4.5 min-w-4.5 items-center justify-center rounded-full bg-warn px-1.5 text-[10px] leading-none font-semibold text-warn-fg tabular-nums"
            :title="`${hub.pendingApprovals.length} 条待人工确认`"
          >
            {{ hub.pendingApprovals.length }}
          </span>
        </RouterLink>
      </nav>

      <div class="space-y-2 p-3">
        <Transition name="item">
          <div v-if="hub.paused" class="rounded-xl border border-warn/30 bg-warn-soft/75 p-2.5 text-xs">
            <div class="flex items-center gap-1.5 font-medium text-ink">
              <PauseCircle :size="13.5" class="shrink-0 text-warn" />
              <span class="truncate">已暂停规则执行</span>
            </div>
            <p class="mt-1 text-[11px] leading-relaxed text-mute">接入保持在线，新事件不会自动触发规则。</p>
            <button
              type="button"
              class="btn btn-sm mt-2 w-full"
              :disabled="hub.togglingPause"
              @click="hub.setPaused(false)"
            >
              <Play :size="12" />恢复执行
            </button>
          </div>
        </Transition>

        <Transition name="item">
          <div
            v-if="
              hub.update.state === 'ready' ||
              hub.update.state === 'downloading' ||
              hub.update.state === 'manual' ||
              hub.update.state === 'restarting'
            "
            class="rounded-xl border border-accent/25 bg-accent-soft/55 p-2.5 text-xs"
          >
            <template v-if="hub.update.state === 'ready'">
              <div class="flex items-center justify-between gap-2 font-medium text-ink">
                <span class="truncate">新版本 {{ hub.update.latest }} 已就绪</span>
              </div>
              <button
                type="button"
                class="btn btn-primary btn-sm mt-2 w-full"
                :disabled="hub.applyingUpdate"
                @click="applyUpdate"
              >
                <ArrowUpCircle :size="13" />立即更新并重启
              </button>
            </template>
            <template v-else-if="hub.update.state === 'downloading'">
              <div class="flex items-center justify-between text-ink">
                <span class="truncate font-medium">正在下载 {{ hub.update.latest }}</span>
                <span class="font-mono text-[11px] text-accent tabular-nums">{{ downloaded.trim() }}</span>
              </div>
              <div class="mt-2 h-1.5 overflow-hidden rounded-full bg-surface/80">
                <div
                  v-if="downloadPct >= 0"
                  class="h-full rounded-full bg-accent transition-[width] duration-300 ease-glide"
                  :style="{ width: downloadPct + '%' }"
                />
                <div v-else class="bar-sweep h-full w-1/3 rounded-full bg-accent" />
              </div>
            </template>
            <template v-else-if="hub.update.state === 'restarting'">
              <div class="flex items-center gap-2 text-ink">
                <RefreshCw :size="13" class="spin text-accent" />正在重新启动…
              </div>
            </template>
            <a
              v-else-if="hub.update.state === 'manual'"
              class="flex items-center gap-1.5 font-medium text-accent hover:underline"
              :href="hub.update.notes"
              target="_blank"
              rel="noopener noreferrer"
            >
              <ArrowUpCircle :size="14" class="shrink-0" />
              <span class="truncate">发现新版本 {{ hub.update.latest }}</span>
            </a>
          </div>
        </Transition>

        <div class="rounded-xl border border-line/80 bg-surface/75 p-2.5 shadow-2xs">
          <div class="flex items-center justify-between gap-2 text-xs">
            <span
              class="flex min-w-0 items-center gap-2 text-ink"
              :title="
                !hub.connected
                  ? '正在尝试重新连接'
                  : hub.paused
                    ? '已暂停规则执行，接入仍在线并照常记录事件'
                    : '收到的事件和规则的执行结果会实时出现'
              "
            >
              <span class="dot" :class="!hub.connected ? 'bad live' : hub.paused ? 'warn' : 'ok live'" />
              <span class="truncate font-medium">
                {{ !hub.connected ? '连接已断开' : hub.paused ? '已暂停' : '实时连接中' }}
              </span>
            </span>

            <div v-if="hub.update.state !== 'off'" ref="updateMenuEl" class="relative shrink-0">
              <button
                type="button"
                class="flex cursor-pointer items-center gap-0.5 rounded-md px-1.5 py-0.5 font-mono text-[11px] text-mute tabular-nums transition-colors hover:bg-[var(--hover)] hover:text-ink"
                :title="`当前版本 ${hub.update.version}${hub.update.channel ? `（${channelLabel}）` : ''}，点击管理更新`"
                :aria-expanded="updateMenuOpen"
                aria-haspopup="menu"
                @click="updateMenuOpen = !updateMenuOpen"
              >
                <span class="max-w-22 truncate">{{ hub.checkingUpdate ? '检查中…' : hub.update.version }}</span>
                <ChevronUp
                  :size="11"
                  class="shrink-0 opacity-70 transition-transform duration-200 ease-glide"
                  :class="{ 'rotate-180': !updateMenuOpen }"
                />
              </button>

              <Transition name="popover">
                <div v-if="updateMenuOpen" class="pop absolute bottom-full left-0 z-50 mb-2.5 w-72 p-3.5 text-xs">
                  <div class="flex items-center justify-between gap-2 pb-3">
                    <div class="min-w-0">
                      <div class="text-[11px] text-mute">当前版本</div>
                      <div class="truncate font-mono text-xs font-medium text-ink" :title="hub.update.version">
                        {{ hub.update.version }}
                      </div>
                    </div>
                    <button
                      type="button"
                      class="btn btn-sm"
                      :disabled="
                        hub.checkingUpdate || hub.update.state === 'downloading' || hub.update.state === 'restarting'
                      "
                      @click="hub.checkUpdate()"
                    >
                      <RefreshCw :size="12" :class="{ spin: hub.checkingUpdate }" />
                      {{ hub.checkingUpdate ? '检查中' : '检查更新' }}
                    </button>
                  </div>

                  <div v-if="hub.update.channel" class="border-t border-line pt-2.5">
                    <div class="mb-1.5 flex items-center justify-between">
                      <span class="text-[11px] font-medium text-mute">更新通道</span>
                      <span v-if="hub.update.channel_locked" class="text-[11px] text-faint">已由启动参数固定</span>
                    </div>
                    <div class="space-y-1">
                      <button
                        v-for="ch in UPDATE_CHANNELS"
                        :key="ch.id"
                        type="button"
                        class="flex w-full cursor-pointer items-start justify-between gap-2 rounded-xl px-2.5 py-2 text-left transition-colors hover:bg-[var(--hover)] disabled:cursor-default disabled:opacity-60"
                        :class="hub.update.channel === ch.id ? 'bg-accent-soft/75 text-ink' : 'text-ink'"
                        :disabled="
                          hub.update.channel_locked || hub.switchingChannel || hub.update.state === 'restarting'
                        "
                        @click="hub.selectUpdateChannel(ch.id)"
                      >
                        <div class="min-w-0">
                          <div class="font-medium">{{ ch.label }}</div>
                          <div class="text-[11px] text-mute">{{ ch.desc }}</div>
                        </div>
                        <Check v-if="hub.update.channel === ch.id" :size="14" class="mt-0.5 shrink-0 text-accent" />
                      </button>
                    </div>
                    <p v-if="hub.update.channel === 'stable' && onMainBuild" class="mt-2 text-[11px] text-mute">
                      切回稳定版不会降级，将等待下一个更高版本的正式标签发布后更新。
                    </p>
                  </div>

                  <div
                    v-if="
                      hub.checkingUpdate ||
                      hub.update.state === 'ready' ||
                      hub.update.state === 'downloading' ||
                      hub.update.state === 'restarting' ||
                      hub.update.state === 'failed' ||
                      hub.update.state === 'manual' ||
                      (hub.update.state === 'current' && hub.update.checked_at)
                    "
                    class="mt-2.5 border-t border-line pt-2.5"
                  >
                    <p v-if="hub.checkingUpdate && hub.update.state !== 'ready'" class="text-[11px] text-mute">
                      正在检查更新…
                    </p>
                    <button
                      v-else-if="hub.update.state === 'ready'"
                      type="button"
                      class="btn btn-primary btn-sm w-full"
                      :disabled="hub.applyingUpdate"
                      @click="applyUpdate"
                    >
                      <ArrowUpCircle :size="13" />更新到 {{ hub.update.latest }}
                    </button>
                    <p v-else-if="hub.update.state === 'downloading'" class="text-[11px] text-mute">
                      正在下载 {{ hub.update.latest }}{{ downloaded }}
                    </p>
                    <p v-else-if="hub.update.state === 'restarting'" class="text-[11px] text-mute">正在重新启动…</p>
                    <a
                      v-else-if="hub.update.state === 'manual'"
                      class="flex items-center gap-1 text-accent hover:underline"
                      :href="hub.update.notes"
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      <ArrowUpCircle :size="13" />有新版本 {{ hub.update.latest }}，点击前往下载
                    </a>
                    <p v-else-if="hub.update.state === 'failed'" class="text-[11px] text-bad">
                      {{ hub.update.reason || '检查更新失败' }}
                    </p>
                    <p
                      v-else-if="hub.update.state === 'current' && hub.update.checked_at"
                      class="text-[11px] text-mute"
                    >
                      已是最新版本 · 上次检查 {{ clock(hub.update.checked_at) }}
                    </p>
                    <p v-if="hub.checkingUpdate && hub.update.state === 'ready'" class="mt-1.5 text-[11px] text-mute">
                      正在检查更新…
                    </p>
                  </div>
                </div>
              </Transition>
            </div>
            <span
              v-else-if="hub.update.version && hub.update.version !== 'dev'"
              class="font-mono text-[11px] text-mute tabular-nums"
            >
              {{ hub.update.version }}
            </span>
          </div>
        </div>
      </div>
    </aside>

    <header class="flex h-14 shrink-0 items-center justify-between gap-2 border-b border-line bg-rail px-3 md:hidden">
      <RouterLink to="/rules" class="flex shrink-0 items-center gap-2">
        <img src="/cat.svg" class="h-6 w-6 rounded-md" alt="" />
        <span class="hidden text-[15px] font-semibold tracking-tight sm:inline">Cat</span>
      </RouterLink>

      <nav ref="mobileNavEl" class="seg">
        <span
          v-if="mobileThumb.w > 0"
          class="thumb"
          :class="{ moving: mobileThumb.moving }"
          :style="{ width: mobileThumb.w + 'px', transform: `translateX(${mobileThumb.x}px)` }"
        />
        <RouterLink v-for="n in nav" :key="n.to" :to="n.to" active-class="on" class="!px-2.5 sm:!px-3">
          <component :is="n.icon" :size="14" />
          <span class="text-xs sm:text-[13px]">{{ n.label }}</span>
          <span v-if="n.to === '/connections' && hub.troubled.length" class="dot bad !h-1.5 !w-1.5" />
          <span
            v-if="n.to === '/activity' && hub.pendingApprovals.length"
            class="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-warn px-1 text-[10px] leading-none font-semibold text-warn-fg tabular-nums"
          >
            {{ hub.pendingApprovals.length }}
          </span>
        </RouterLink>
      </nav>

      <div class="flex shrink-0 items-center gap-1">
        <button
          v-if="hub.paused"
          type="button"
          class="pill pill-warn cursor-pointer border border-warn/25 !py-1 !text-[11px] font-medium transition-opacity hover:opacity-85 disabled:opacity-60"
          :disabled="hub.togglingPause"
          title="已暂停规则执行，点击恢复"
          @click="hub.setPaused(false)"
        >
          <Play :size="11" />已暂停
        </button>
        <button
          v-if="hub.update.state === 'ready'"
          type="button"
          class="btn btn-primary btn-sm !px-2 !text-[11px]"
          :disabled="hub.applyingUpdate"
          :title="`更新到 ${hub.update.latest}`"
          @click="applyUpdate"
        >
          <ArrowUpCircle :size="13" />更新
        </button>
        <a
          v-else-if="hub.update.state === 'manual'"
          class="btn btn-ghost btn-icon text-accent"
          :href="hub.update.notes"
          target="_blank"
          rel="noopener noreferrer"
          :title="`发现新版本 ${hub.update.latest}`"
          :aria-label="`发现新版本 ${hub.update.latest}`"
        >
          <ArrowUpCircle :size="15" />
        </a>
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          :disabled="!hub.loaded || hub.needAuth"
          title="快速搜索"
          aria-label="快速搜索"
          @click="commandOpen = true"
        >
          <Search :size="15" />
        </button>
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          :title="themeTitle"
          :aria-label="themeTitle"
          @click="cycleTheme"
        >
          <component :is="themeIcon" :size="15" />
        </button>
        <span
          class="ml-1 flex items-center"
          :title="!hub.connected ? '连接已断开' : hub.paused ? '已暂停规则执行' : '实时连接中'"
        >
          <span class="dot" :class="!hub.connected ? 'bad' : hub.paused ? 'warn' : 'ok live'" />
        </span>
      </div>
    </header>

    <main class="relative min-h-0 min-w-0 flex-1 overflow-hidden bg-bg">
      <RouterView v-if="hub.loaded" v-slot="{ Component }">
        <Transition name="view" mode="out-in">
          <component :is="Component" />
        </Transition>
      </RouterView>

      <div v-else-if="hub.loadError" class="flex h-full items-center justify-center p-6">
        <div class="card flex max-w-sm flex-col items-center gap-3 px-7 py-8 text-center">
          <span class="icon-tile icon-tile-bad h-12 w-12">
            <AlertCircle :size="22" />
          </span>
          <p class="text-base font-semibold text-ink">无法连接到 Cat 服务</p>
          <p class="text-xs leading-relaxed text-mute">{{ hub.loadError }}</p>
          <button class="btn btn-primary mt-1" :disabled="hub.loading" @click="hub.reload()">
            <RefreshCw :size="14" :class="{ spin: hub.loading }" />重新加载
          </button>
        </div>
      </div>

      <div v-else-if="!hub.needAuth" class="flex h-full flex-col items-center justify-center gap-3 text-sm text-mute">
        <img src="/cat.svg" class="h-10 w-10 animate-pulse rounded-xl opacity-85" alt="" />
        <span class="text-xs tracking-wide text-mute">正在连接事件中心…</span>
      </div>
    </main>

    <Teleport to="body">
      <Transition name="toast" mode="out-in">
        <div
          v-if="hub.toast"
          :key="hub.toast.id"
          :role="hub.toast.bad ? 'alert' : 'status'"
          :aria-live="hub.toast.bad ? 'assertive' : 'polite'"
          class="pop glass fixed bottom-6 left-1/2 z-[80] flex max-w-[min(34rem,calc(100vw-2rem))] -translate-x-1/2 items-center gap-2.5 overflow-hidden rounded-2xl px-4 py-2.5 text-[13.5px]"
          @mouseenter="hub.pauseToast()"
          @mouseleave="hub.resumeToast()"
        >
          <AlertCircle v-if="hub.toast.bad" :size="16" class="tick shrink-0 text-bad" />
          <CheckCircle2 v-else :size="16" class="tick shrink-0 text-ok" />
          <span class="min-w-0 break-words text-ink">{{ hub.toast.text }}</span>
          <button
            type="button"
            class="-mr-1 inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-lg text-mute transition-colors hover:bg-[var(--hover)] hover:text-ink"
            aria-label="关闭提示"
            @click="hub.dismissToast()"
          >
            <X :size="13" />
          </button>
          <span
            class="toast-bar"
            :class="hub.toast.bad ? 'bg-bad/60' : 'bg-ok/60'"
            :style="{
              animationDuration: hub.toast.duration + 'ms',
              animationPlayState: hub.toast.paused ? 'paused' : 'running',
            }"
          />
        </div>
      </Transition>

      <Transition name="modal">
        <CommandPalette v-if="commandOpen" @close="commandOpen = false" />
      </Transition>

      <Transition name="modal">
        <div v-if="hub.needAuth" class="scrim fixed inset-0 z-[75] flex items-center justify-center p-4">
          <form
            ref="authPanelEl"
            role="dialog"
            aria-modal="true"
            aria-label="需要访问令牌"
            tabindex="-1"
            class="pop w-full max-w-sm overflow-hidden outline-none"
            @submit.prevent="login"
          >
            <div class="p-6">
              <div class="mb-4 flex items-center gap-3">
                <span class="icon-tile icon-tile-accent h-10 w-10">
                  <KeyRound :size="18" />
                </span>
                <div>
                  <h2 class="text-base font-semibold tracking-tight text-ink">需要访问令牌</h2>
                  <p class="text-xs text-mute">填写启动 catd 时设置的 --token</p>
                </div>
              </div>
              <input v-model="token" type="password" class="input" placeholder="输入访问令牌…" autofocus />
              <p v-if="loginError" class="mt-2 rounded-lg bg-bad-soft px-3 py-1.5 text-xs text-bad">{{ loginError }}</p>
              <button class="btn btn-primary mt-4 w-full py-2">验证并进入</button>
            </div>
          </form>
        </div>
      </Transition>
    </Teleport>

    <ConfirmDialog />
  </div>
</template>

<style scoped>
.search-trigger {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 8px;
  padding: 6.5px 9px 6.5px 10px;
  border: 1px solid var(--color-line);
  border-radius: 11px;
  background: var(--color-surface);
  box-shadow: var(--card-edge);
  font-size: 12.5px;
  color: var(--color-mute);
  cursor: pointer;
  transition:
    border-color 0.16s var(--ease-smooth),
    color 0.16s var(--ease-smooth),
    box-shadow 0.16s var(--ease-smooth),
    transform 0.14s var(--ease-spring);
}
.search-trigger:hover:not(:disabled) {
  border-color: var(--color-line-strong);
  color: var(--color-ink);
}
.search-trigger:active:not(:disabled) {
  transform: scale(0.985);
}
.search-trigger:disabled {
  opacity: 0.5;
  cursor: default;
}

.rail-indicator {
  position: absolute;
  top: 0;
  right: 12px;
  left: 12px;
  z-index: 0;
  border-radius: 11px;
  background: var(--color-surface);
  box-shadow: var(--seg-edge);
  pointer-events: none;
}
.rail-indicator.moving {
  transition:
    transform 0.34s var(--ease-spring),
    height 0.28s var(--ease-glide);
}

.rail-link {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8.5px 11px;
  border-radius: 11px;
  font-size: 13.5px;
  font-weight: 450;
  color: var(--color-mute);
  transition:
    color 0.16s var(--ease-smooth),
    background-color 0.16s var(--ease-smooth),
    transform 0.14s var(--ease-spring);
}
.rail-link:hover:not(.on) {
  background: var(--hover);
  color: var(--color-ink);
}
.rail-link:active {
  transform: scale(0.985);
}
.rail-link.on {
  font-weight: 550;
  color: var(--color-ink);
}
.rail-link.on .rail-icon {
  color: var(--color-accent);
}
.rail-count {
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--seg-track);
  font-size: 11px;
  font-weight: 500;
  color: var(--color-mute);
}
.rail-link.on .rail-count {
  background: var(--color-accent-soft);
  color: var(--color-accent);
}

.toast-bar {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  height: 2px;
  transform-origin: left center;
  animation: toast-drain linear forwards;
}
</style>
