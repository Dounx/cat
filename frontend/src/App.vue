<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Activity, ArrowUpCircle, Check, ChevronDown, Plug, RefreshCw, Settings, Workflow, X } from 'lucide-vue-next'
import { useHub } from './hub'
import { post, put } from './api'
import ConfirmDialog from './components/ConfirmDialog.vue'
import type { Update, UpdateChannel } from './types'

const hub = useHub()
const token = ref('')
const loginError = ref('')
const route = useRoute()
const router = useRouter()

const navEl = ref<HTMLElement | null>(null)
const thumb = ref({ x: 0, w: 0, moving: false })
function placeThumb() {
  const on = navEl.value?.querySelector<HTMLElement>('a.on')
  if (!on) {
    thumb.value = { x: thumb.value.x, w: 0, moving: false }
    return
  }
  const placed = thumb.value.w > 0
  thumb.value = { x: on.offsetLeft, w: on.offsetWidth, moving: placed }
}
watch(
  () => route.path,
  () => nextTick(placeThumb),
)
watch(
  () => [hub.troubled.length > 0, hub.pendingApprovals.length],
  () => nextTick(placeThumb),
)
function onDesktopLinkClick(e: MouseEvent) {
  if (!hub.desktop) return
  const link = (e.target as HTMLElement | null)?.closest?.('a[target="_blank"]') as HTMLAnchorElement | null
  if (!link) return
  e.preventDefault()
  post('/open-url', { url: link.href }).catch((err) => hub.notify(err.message, true))
}
onBeforeUnmount(() => {
  window.removeEventListener('resize', placeThumb)
  document.removeEventListener('pointerdown', onOutsidePointer)
  document.removeEventListener('keydown', onEscape)
  document.removeEventListener('click', onDesktopLinkClick)
})

const nav = [
  { to: '/rules', label: '规则', icon: Workflow },
  { to: '/connections', label: '接入', icon: Plug },
  { to: '/activity', label: '记录', icon: Activity },
  { to: '/settings', label: '设置', icon: Settings },
]

const checking = ref(false)
const switchingChannel = ref(false)
const updateMenuOpen = ref(false)
const updateMenuEl = ref<HTMLElement | null>(null)
const channels: { id: UpdateChannel; label: string; desc: string }[] = [
  { id: 'latest', label: '最新版', desc: '跟随 main 分支最新提交' },
  { id: 'stable', label: '稳定版', desc: '仅跟随正式发布标签（tag）' },
]
const downloaded = computed(() => {
  const { done = 0, total = 0 } = hub.update
  return total > 0 ? ` ${Math.floor((done / total) * 100)}%` : ''
})
const channelLabel = computed(() => (hub.update.channel === 'stable' ? '稳定版' : '最新版'))
const onMainBuild = computed(() => hub.update.version.includes('-main.'))
function onOutsidePointer(e: PointerEvent) {
  if (!updateMenuOpen.value) return
  if (updateMenuEl.value && !updateMenuEl.value.contains(e.target as Node)) {
    updateMenuOpen.value = false
  }
}
function onEscape(e: KeyboardEvent) {
  if (e.key === 'Escape' && updateMenuOpen.value) updateMenuOpen.value = false
}
async function checkUpdate() {
  const startChannel = hub.update.channel
  checking.value = true
  const u = await hub.run(() => post<Update>('/update/check'))
  checking.value = false
  if (!u) return
  if (startChannel && u.channel && u.channel !== startChannel) return
  hub.update = u
  if (u.state === 'current') hub.notify(`当前已是最新版本 ${u.version}`)
  else if (u.state === 'failed') hub.notify(u.reason || '检查更新失败', true)
}
async function selectChannel(channel: UpdateChannel) {
  if (switchingChannel.value || hub.update.channel_locked || hub.update.channel === channel) return
  switchingChannel.value = true
  const label = channel === 'stable' ? '稳定版' : '最新版'
  const u = await hub.run(() => put<Update>('/update/channel', { channel }), `已切换到${label}，正在检查更新`)
  switchingChannel.value = false
  if (u && (!hub.connected || hub.update.channel !== u.channel)) hub.update = u
}
async function applyUpdate() {
  updateMenuOpen.value = false
  const u = await hub.run(() => post<Update>('/update/apply'))
  if (u) hub.update = u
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
  window.addEventListener('resize', placeThumb)
  document.addEventListener('pointerdown', onOutsidePointer)
  document.addEventListener('keydown', onEscape)
  document.addEventListener('click', onDesktopLinkClick)
  router.isReady().then(() => nextTick(placeThumb))
  document.fonts?.ready.then(placeThumb)
})
</script>

<template>
  <div class="flex h-full flex-col">
    <header
      class="gutter grid h-13 shrink-0 grid-cols-[auto_1fr_auto] items-center gap-2 sm:grid-cols-[1fr_auto_1fr] sm:gap-4"
    >
      <div class="flex min-w-0 items-center gap-2 justify-self-start">
        <RouterLink to="/rules" class="flex shrink-0 items-center gap-2">
          <img src="/cat.svg" class="h-6 w-6 transition-transform duration-300 ease-glide hover:-rotate-8" alt="" />
          <span class="hidden text-[15px] font-semibold tracking-tight sm:inline">Cat</span>
        </RouterLink>
        <div v-if="hub.update.state !== 'off'" ref="updateMenuEl" class="relative">
          <button
            class="flex cursor-pointer items-center gap-1 pt-0.5 text-xs text-mute tabular-nums hover:text-accent"
            :title="`当前版本 ${hub.update.version}${hub.update.channel ? `（${channelLabel}）` : ''}，点击管理更新`"
            :aria-expanded="updateMenuOpen"
            aria-haspopup="menu"
            @click="updateMenuOpen = !updateMenuOpen"
          >
            <span class="max-w-44 truncate">{{ checking ? '正在检查…' : hub.update.version }}</span>
            <ChevronDown
              :size="12"
              class="shrink-0 opacity-70 transition-transform duration-150"
              :class="{ 'rotate-180': updateMenuOpen }"
            />
          </button>
          <Transition name="popover">
            <div v-if="updateMenuOpen" class="pop absolute top-full left-0 z-50 mt-2 w-68 p-3 text-xs">
              <div class="flex items-center justify-between gap-2 pb-2.5">
                <div class="min-w-0">
                  <div class="text-[11px] text-mute">当前版本</div>
                  <div class="truncate font-mono text-xs font-medium text-ink" :title="hub.update.version">
                    {{ hub.update.version }}
                  </div>
                </div>
                <button
                  class="btn !px-2 !py-1 !text-xs"
                  :disabled="checking || hub.update.state === 'downloading' || hub.update.state === 'restarting'"
                  @click="checkUpdate"
                >
                  <RefreshCw :size="12" :class="{ spin: checking }" />{{ checking ? '检查中' : '检查更新' }}
                </button>
              </div>
              <div v-if="hub.update.channel" class="border-t border-line pt-2.5">
                <div class="mb-1.5 flex items-center justify-between">
                  <span class="text-[11px] text-mute">更新通道</span>
                  <span v-if="hub.update.channel_locked" class="text-[11px] text-mute">已由启动参数固定</span>
                </div>
                <div class="space-y-1">
                  <button
                    v-for="ch in channels"
                    :key="ch.id"
                    class="flex w-full cursor-pointer items-start justify-between gap-2 rounded-lg px-2 py-1.5 text-left transition-colors hover:bg-[var(--hover)] disabled:cursor-default disabled:opacity-60"
                    :class="hub.update.channel === ch.id ? 'bg-accent-soft/70 text-ink' : 'text-ink'"
                    :disabled="hub.update.channel_locked || switchingChannel || hub.update.state === 'restarting'"
                    @click="selectChannel(ch.id)"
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
                  hub.update.state === 'ready' ||
                  hub.update.state === 'downloading' ||
                  hub.update.state === 'restarting' ||
                  hub.update.state === 'failed' ||
                  hub.update.state === 'manual'
                "
                class="mt-2.5 border-t border-line pt-2.5"
              >
                <button
                  v-if="hub.update.state === 'ready'"
                  class="btn btn-primary w-full !py-1.5 !text-xs"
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
                >
                  <ArrowUpCircle :size="13" />有新版本 {{ hub.update.latest }}，点击前往下载
                </a>
                <p v-else-if="hub.update.state === 'failed'" class="text-[11px] text-bad">
                  {{ hub.update.reason || '检查更新失败' }}
                </p>
              </div>
            </div>
          </Transition>
        </div>
        <span
          v-else-if="hub.update.version && hub.update.version !== 'dev'"
          class="pt-0.5 text-xs text-mute tabular-nums"
        >
          {{ hub.update.version }}
        </span>
      </div>
      <nav ref="navEl" class="seg justify-self-center">
        <span
          class="thumb"
          :class="{ moving: thumb.moving }"
          :style="{ width: thumb.w + 'px', transform: `translateX(${thumb.x}px)` }"
        />
        <RouterLink v-for="n in nav" :key="n.to" :to="n.to" active-class="on" class="!px-2 sm:!px-3">
          <component :is="n.icon" :size="14" />{{ n.label }}
          <span
            v-if="n.to === '/connections' && hub.troubled.length"
            class="dot bad !h-1.5 !w-1.5"
            :title="`${hub.troubled.length} 个接入出错了`"
          />
          <span
            v-if="n.to === '/activity' && hub.pendingApprovals.length"
            class="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-warn px-1 text-[10px] leading-none font-semibold text-warn-fg tabular-nums"
            :title="`${hub.pendingApprovals.length} 条待人工确认`"
            >{{ hub.pendingApprovals.length }}</span
          >
        </RouterLink>
      </nav>
      <div class="flex shrink-0 items-center gap-3 justify-self-end text-xs whitespace-nowrap text-mute">
        <button
          v-if="hub.update.state === 'ready'"
          class="btn btn-primary !rounded-full !px-2.5 !py-1 !text-xs"
          :title="`新版本已经下载好。安装时 Cat 会重新启动，正在执行的规则会中断`"
          @click="applyUpdate"
        >
          <ArrowUpCircle :size="13" /><span class="hidden sm:inline">更新到 {{ hub.update.latest }}</span>
        </button>
        <a
          v-else-if="hub.update.state === 'manual'"
          class="flex items-center gap-1 text-accent hover:underline"
          :href="hub.update.notes"
          target="_blank"
          :title="`${hub.update.reason}，需要手动下载安装`"
        >
          <ArrowUpCircle :size="13" /><span class="hidden sm:inline">有新版本 {{ hub.update.latest }}</span>
        </a>
        <span v-else-if="hub.update.state === 'downloading'" class="hidden sm:inline"
          >正在下载 {{ hub.update.latest }}{{ downloaded }}</span
        >
        <span v-else-if="hub.update.state === 'restarting'" class="hidden sm:inline">正在重新启动…</span>
        <span
          class="flex items-center gap-2 whitespace-nowrap"
          :title="hub.connected ? '收到的事件和规则的执行结果会实时出现' : '正在尝试重新连接'"
        >
          <span class="dot" :class="hub.connected ? 'ok live' : 'bad'" />
          <span class="hidden md:inline">{{ hub.connected ? '实时连接中' : '连接已断开' }}</span>
          <span class="sr-only md:hidden">{{ hub.connected ? '实时连接中' : '连接已断开' }}</span>
        </span>
      </div>
    </header>

    <main class="min-h-0 min-w-0 flex-1 overflow-hidden">
      <RouterView v-if="hub.loaded" v-slot="{ Component }">
        <Transition name="view" mode="out-in">
          <component :is="Component" />
        </Transition>
      </RouterView>
      <div v-else-if="hub.loadError" class="flex h-full items-center justify-center p-6">
        <div class="card flex max-w-sm flex-col items-center gap-3 px-6 py-7 text-center">
          <p class="text-sm font-medium text-ink">加载失败</p>
          <p class="text-xs text-mute">{{ hub.loadError }}</p>
          <button class="btn btn-primary mt-1" :disabled="hub.loading" @click="hub.reload()">
            <RefreshCw :size="14" :class="{ spin: hub.loading }" />重新加载
          </button>
        </div>
      </div>
      <div v-else-if="!hub.needAuth" class="flex h-full items-center justify-center gap-2 text-sm text-mute">
        <RefreshCw :size="15" class="spin text-faint" />正在加载…
      </div>
    </main>

    <Transition name="toast">
      <div
        v-if="hub.toast"
        :role="hub.toast.bad ? 'alert' : 'status'"
        :aria-live="hub.toast.bad ? 'assertive' : 'polite'"
        class="pop fixed bottom-6 left-1/2 z-50 flex max-w-[min(32rem,calc(100vw-2rem))] -translate-x-1/2 items-center gap-2 rounded-xl px-3.5 py-2 text-sm"
        @mouseenter="hub.pauseToast()"
        @mouseleave="hub.resumeToast()"
      >
        <span class="dot shrink-0" :class="hub.toast.bad ? 'bad' : 'ok'" />
        <span class="min-w-0 break-words">{{ hub.toast.text }}</span>
        <button
          type="button"
          class="-mr-1 inline-flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center rounded-md text-mute transition-colors hover:bg-[var(--hover)] hover:text-ink"
          aria-label="关闭提示"
          @click="hub.dismissToast()"
        >
          <X :size="13" />
        </button>
      </div>
    </Transition>

    <Transition name="modal">
      <div v-if="hub.needAuth" class="scrim fixed inset-0 z-50 flex items-center justify-center">
        <form role="dialog" aria-modal="true" aria-label="需要访问令牌" class="pop w-80 p-5" @submit.prevent="login">
          <h2 class="mb-1 text-base font-semibold">需要访问令牌</h2>
          <p class="mb-3 text-xs text-mute">填写启动 catd 时设置的 --token。</p>
          <input v-model="token" type="password" class="input" autofocus />
          <p v-if="loginError" class="mt-2 text-xs text-bad">{{ loginError }}</p>
          <button class="btn btn-primary mt-3 w-full">进入</button>
        </form>
      </div>
    </Transition>

    <ConfirmDialog />
  </div>
</template>
