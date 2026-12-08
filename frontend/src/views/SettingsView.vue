<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
  Archive,
  ArrowUpCircle,
  Check,
  ExternalLink,
  FolderOpen,
  Globe,
  Laptop,
  Monitor,
  Moon,
  Palette,
  RefreshCw,
  Sparkles,
  Sun,
  Tag,
} from 'lucide-vue-next'
import { UPDATE_CHANNELS, clock, useHub } from '../hub'
import { get, post, put } from '../api'
import { useTheme, type ThemeMode } from '../composables/useTheme'
import type { UpdateChannel } from '../types'
import PageHeader from '../components/PageHeader.vue'
import Drawer from '../components/Drawer.vue'
import McpPanel from '../components/McpPanel.vue'
import BackupDrawer from '../components/BackupDrawer.vue'
import IdentityLabelsDrawer from '../components/IdentityLabelsDrawer.vue'
import SegmentedControl from '../components/SegmentedControl.vue'

const hub = useHub()
const { themeMode, motionMode, setTheme, setMotion } = useTheme()
const origin = location.origin
const backupOpen = ref(false)
const labelsOpen = ref(false)

const themeCards: { id: ThemeMode; label: string; desc: string; icon: typeof Sun }[] = [
  { id: 'system', label: '跟随系统', desc: '自动匹配系统浅色或深色', icon: Monitor },
  { id: 'light', label: '浅色外观', desc: '温暖石膏灰与高亮白卡片', icon: Sun },
  { id: 'dark', label: '深色外观', desc: '曜石黑画布与柔和边缘光', icon: Moon },
]

const autostartReady = ref(false)
const autostartEnabled = ref(false)
const savingAutostart = ref(false)
const savingAutoCheck = ref(false)
const savingAutoRestart = ref(false)

const publicURL = ref<string | null>(null)
const marketURL = ref<string | null>(null)
const savingPublic = ref(false)
const savingMarket = ref(false)
const market = ref<{
  configured: boolean
  url?: string
  default_url?: string
  locked?: boolean
}>({ configured: false })

const showUpdateSection = computed(
  () => hub.update.state !== 'off' || (!!hub.update.version && hub.update.version !== 'dev'),
)
const downloaded = computed(() => {
  const { done = 0, total = 0 } = hub.update
  return total > 0 ? ` ${Math.floor((done / total) * 100)}%` : ''
})
const onMainBuild = computed(() => hub.update.version.includes('-main.'))
const activeChannel = computed(() => UPDATE_CHANNELS.find((c) => c.id === hub.update.channel))
const channelModel = computed<UpdateChannel>({
  get: () => hub.update.channel || 'latest',
  set: (v) => void hub.selectUpdateChannel(v),
})
const channelOptions = computed(() =>
  UPDATE_CHANNELS.map((c) => ({
    value: c.id,
    label: c.label,
    disabled: hub.update.channel_locked || hub.switchingChannel || hub.update.state === 'restarting',
  })),
)

async function loadAutostart() {
  if (!hub.desktop) return
  const res = await get<{ enabled: boolean }>('/autostart').catch(() => null)
  if (!res) return
  autostartEnabled.value = !!res.enabled
  autostartReady.value = true
}

async function toggleAutostart(e: Event) {
  const input = e.target as HTMLInputElement
  const next = input.checked
  if (savingAutostart.value) {
    input.checked = autostartEnabled.value
    return
  }
  savingAutostart.value = true
  try {
    const res = await hub.run(() => put<{ enabled: boolean }>('/autostart', { enabled: next }))
    if (res) {
      autostartEnabled.value = res.enabled
      input.checked = res.enabled
      hub.notify(res.enabled ? '已开启登录时启动' : '已关闭登录时启动')
    } else {
      input.checked = autostartEnabled.value
    }
  } finally {
    savingAutostart.value = false
  }
}

async function toggleAutoCheck(e: Event) {
  const input = e.target as HTMLInputElement
  const next = input.checked
  if (savingAutoCheck.value) {
    input.checked = !!hub.update.auto_check
    return
  }
  savingAutoCheck.value = true
  try {
    const res = await hub.setUpdateSettings({ auto_check: next })
    if (res) {
      input.checked = !!res.auto_check
      hub.notify(res.auto_check ? '已开启自动检查更新' : '已关闭自动检查更新')
    } else {
      input.checked = !!hub.update.auto_check
    }
  } finally {
    savingAutoCheck.value = false
  }
}

async function toggleAutoRestart(e: Event) {
  const input = e.target as HTMLInputElement
  const next = input.checked
  if (savingAutoRestart.value) {
    input.checked = !!hub.update.auto_restart
    return
  }
  savingAutoRestart.value = true
  try {
    const res = await hub.setUpdateSettings({ auto_restart: next })
    if (res) {
      input.checked = !!res.auto_restart
      hub.notify(res.auto_restart ? '已开启自动重启' : '已关闭自动重启')
    } else {
      input.checked = !!hub.update.auto_restart
    }
  } finally {
    savingAutoRestart.value = false
  }
}

async function openInBrowser() {
  await hub.run(() => post('/open-url', { url: origin }))
}

async function openLogs() {
  await hub.run(() => post('/open-logs'))
}

async function loadMarketInfo() {
  const m = await get<{ configured: boolean; url?: string; default_url?: string; locked?: boolean }>('/market').catch(
    () => null,
  )
  if (m) market.value = m
}

function onEnterSave(e: KeyboardEvent, fn: () => void) {
  if (e.isComposing || e.keyCode === 229) return
  fn()
}

async function savePublicURL() {
  if (savingPublic.value) return
  savingPublic.value = true
  try {
    const saved = await hub.run(
      () => put<{ public_url: string }>('/settings', { public_url: publicURL.value }),
      '已保存',
    )
    if (!saved) return
    hub.publicURL = saved.public_url
    publicURL.value = null
  } finally {
    savingPublic.value = false
  }
}

async function saveMarketURL() {
  if (savingMarket.value) return
  savingMarket.value = true
  try {
    const saved = await hub.run(
      () => put<{ market_url: string }>('/settings', { market_url: marketURL.value }),
      '已保存',
    )
    if (!saved) return
    hub.marketURL = saved.market_url
    marketURL.value = null
    await loadMarketInfo()
  } finally {
    savingMarket.value = false
  }
}

watch(
  () => hub.desktop,
  (isDesktop) => {
    if (isDesktop) void loadAutostart()
    else autostartReady.value = false
  },
  { immediate: true },
)

onMounted(() => {
  void loadMarketInfo()
})
</script>

<template>
  <div class="flex h-full flex-col">
    <PageHeader
      title="设置"
      :hint="
        hub.desktop
          ? '外观偏好、桌面启动、AI 接入、对外地址、插件市场、备份迁移与版本更新'
          : '外观偏好、外部 AI 接入、对外地址、插件市场、备份迁移与版本更新'
      "
    />

    <div class="gutter flex-1 space-y-7 overflow-y-auto pb-12">
      <section>
        <div class="mb-3 flex items-center gap-2">
          <span class="icon-tile icon-tile-accent h-6 w-6 !rounded-lg"><Palette :size="13" /></span>
          <h2 class="text-sm font-semibold text-ink">外观与体验</h2>
        </div>

        <div class="grid gap-3 sm:grid-cols-3" role="radiogroup" aria-label="界面外观">
          <button
            v-for="t in themeCards"
            :key="t.id"
            type="button"
            role="radio"
            :aria-checked="themeMode === t.id"
            class="card card-link relative overflow-hidden p-3.5 text-left"
            :class="themeMode === t.id ? '!border-accent ring-2 ring-accent/20' : ''"
            @click="setTheme(t.id)"
          >
            <div class="theme-preview mb-3" :class="t.id">
              <div class="tp-rail">
                <span class="tp-dot" />
                <span class="tp-bar active" />
                <span class="tp-bar" />
                <span class="tp-bar short" />
              </div>
              <div class="tp-body">
                <div class="tp-card" />
                <div class="tp-card short" />
              </div>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="flex items-center gap-1.5 text-sm font-semibold text-ink">
                <component :is="t.icon" :size="14" class="text-mute" />{{ t.label }}
              </span>
              <span
                v-if="themeMode === t.id"
                class="flex h-5 w-5 items-center justify-center rounded-full bg-accent text-accent-fg"
              >
                <Check :size="11" :stroke-width="3" class="tick" />
              </span>
            </div>
            <p class="mt-0.5 text-xs text-mute">{{ t.desc }}</p>
          </button>
        </div>

        <div class="list mt-3">
          <div class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium text-ink">减弱动态效果</div>
              <p class="mt-0.5 text-xs text-mute">
                减少页面切换、弹层与画布连线的过渡动效；开启系统「减弱动态效果」时会自动生效。
              </p>
            </div>
            <input
              type="checkbox"
              :checked="motionMode === 'reduced'"
              aria-label="减弱动态效果"
              @change="setMotion(($event.target as HTMLInputElement).checked ? 'reduced' : 'full')"
            />
          </div>
        </div>
      </section>

      <section v-if="hub.desktop">
        <div class="mb-3 flex items-center gap-2">
          <span class="icon-tile icon-tile-mute h-6 w-6 !rounded-lg"><Laptop :size="13" /></span>
          <h2 class="text-sm font-semibold text-ink">桌面应用</h2>
        </div>
        <div class="list">
          <div v-if="autostartReady" class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium text-ink">登录时启动</div>
              <p class="mt-0.5 text-xs text-mute">系统登录时自动在后台托盘启动 Cat，保持规则持续运行。</p>
            </div>
            <input
              type="checkbox"
              :checked="autostartEnabled"
              :disabled="savingAutostart"
              aria-label="登录时启动"
              @change="toggleAutostart"
            />
          </div>

          <div class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2 text-sm font-medium text-ink">
                在浏览器中打开
                <span class="chip truncate">{{ origin }}</span>
              </div>
              <p class="mt-0.5 text-xs text-mute">使用系统默认浏览器打开当前 Cat 管理界面。</p>
            </div>
            <button class="btn shrink-0" @click="openInBrowser"><ExternalLink :size="14" />在浏览器中打开</button>
          </div>

          <div class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium text-ink">本地日志目录</div>
              <p class="mt-0.5 text-xs text-mute">在系统文件管理器中打开 Cat 的本地运行日志文件夹，便于排查问题。</p>
            </div>
            <button class="btn shrink-0" @click="openLogs"><FolderOpen :size="14" />打开日志目录</button>
          </div>
        </div>
      </section>

      <McpPanel />

      <section>
        <div class="mb-3 flex items-center gap-2">
          <span class="icon-tile icon-tile-ok h-6 w-6 !rounded-lg"><Globe :size="13" /></span>
          <h2 class="text-sm font-semibold text-ink">网络与插件市场</h2>
        </div>
        <div class="list">
          <div class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2 text-sm font-medium text-ink">
                对外地址
                <span v-if="hub.publicURL" class="chip truncate">{{ hub.publicURL }}</span>
                <span v-else class="chip !font-sans">默认</span>
              </div>
              <p class="mt-0.5 truncate text-xs text-mute">
                <template v-if="hub.publicURL">
                  Webhook 等接入显示和复制的接收地址会以 {{ hub.publicURL }} 开头。
                </template>
                <template v-else>
                  未设置，当前以打开页面的地址（{{ origin }}）开头；使用反向代理或内网穿透时可在此指定。
                </template>
              </p>
            </div>
            <button class="btn shrink-0" @click="publicURL = hub.publicURL">
              {{ hub.publicURL ? '更改' : '设置' }}
            </button>
          </div>

          <div class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2 text-sm font-medium text-ink">
                插件市场地址
                <span v-if="market.locked" class="chip !font-sans">已由启动参数锁定</span>
                <span v-else-if="hub.marketURL === 'off'" class="chip !font-sans">已停用</span>
                <span v-else-if="hub.marketURL" class="chip truncate">{{ hub.marketURL }}</span>
                <span v-else class="chip !font-sans">默认</span>
              </div>
              <p class="mt-0.5 truncate text-xs text-mute">
                「添加接入」里浏览和安装扩展插件时读取的索引地址（<code class="font-mono">index.json</code>）。
              </p>
            </div>
            <button v-if="!market.locked" class="btn shrink-0" @click="marketURL = hub.marketURL">
              {{ hub.marketURL ? '更改' : '设置' }}
            </button>
          </div>
        </div>
      </section>

      <section>
        <div class="mb-3 flex items-center gap-2">
          <span class="icon-tile icon-tile-warn h-6 w-6 !rounded-lg"><Archive :size="13" /></span>
          <h2 class="text-sm font-semibold text-ink">数据与备份</h2>
        </div>
        <div class="list">
          <div class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2 text-sm font-medium text-ink">
                会话与发送者备注
                <span v-if="hub.labels.length" class="chip tabular-nums">{{ hub.labels.length }} 项</span>
              </div>
              <p class="mt-0.5 text-xs text-mute">管理为 QQ、飞书、企业微信等会话与发送者设置的自定义备注名。</p>
            </div>
            <button class="btn shrink-0" @click="labelsOpen = true"><Tag :size="14" />管理备注</button>
          </div>
          <div class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium text-ink">备份与迁移</div>
              <p class="mt-0.5 text-xs text-mute">
                导出或导入当前工作区的全局设置、全部接入配置、规则与备注，密钥字段会自动脱敏。
              </p>
            </div>
            <button class="btn shrink-0" @click="backupOpen = true"><Archive :size="14" />备份与迁移</button>
          </div>
        </div>
      </section>

      <section v-if="showUpdateSection">
        <div class="mb-3 flex items-center gap-2">
          <span class="icon-tile icon-tile-ai h-6 w-6 !rounded-lg"><Sparkles :size="13" /></span>
          <h2 class="text-sm font-semibold text-ink">版本与更新</h2>
        </div>
        <div class="list">
          <div class="row flex flex-wrap items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2 text-sm font-medium text-ink">
                当前版本
                <span v-if="hub.update.version" class="chip tabular-nums">{{ hub.update.version }}</span>
                <span v-if="hub.update.state === 'ready'" class="pill pill-accent !py-0 !text-[11px]">
                  有新版本 {{ hub.update.latest }}
                </span>
                <span
                  v-else-if="hub.update.state === 'downloading'"
                  class="pill pill-accent !py-0 !text-[11px] tabular-nums"
                >
                  正在下载 {{ hub.update.latest }}{{ downloaded }}
                </span>
                <span v-else-if="hub.update.state === 'restarting'" class="pill pill-warn !py-0 !text-[11px]">
                  正在重新启动…
                </span>
                <span v-else-if="hub.update.state === 'manual'" class="pill pill-accent !py-0 !text-[11px]">
                  有新版本 {{ hub.update.latest }}
                </span>
                <span v-else-if="hub.update.state === 'failed'" class="pill pill-bad !py-0 !text-[11px]">检查失败</span>
                <span v-else-if="hub.checkingUpdate" class="pill pill-mute !py-0 !text-[11px]">正在检查…</span>
              </div>
              <p
                class="mt-1 text-xs"
                :class="!hub.checkingUpdate && hub.update.state === 'failed' ? 'text-bad' : 'text-mute'"
              >
                <template v-if="hub.checkingUpdate && hub.update.state !== 'ready'">正在检查更新，请稍候…</template>
                <template v-else-if="hub.update.state === 'ready'">
                  <template v-if="hub.update.auto_restart">
                    新版本已下载完成，将在当前执行中的规则结束后自动安装并重启，也可立即手动更新。
                  </template>
                  <template v-else> 新版本已下载完成，安装时 Cat 会重新启动，正在执行的规则会中断。 </template>
                </template>
                <template v-else-if="hub.update.state === 'downloading'">
                  正在后台下载并校验更新包，完成后即可一键安装。
                </template>
                <template v-else-if="hub.update.state === 'restarting'">正在安装更新并重新启动 Cat，请稍候。</template>
                <template v-else-if="hub.update.state === 'manual'">
                  {{ hub.update.reason || '当前安装方式不支持自动替换' }}，请前往发布页手动下载安装。
                </template>
                <template v-else-if="hub.update.state === 'failed'">
                  {{ hub.update.reason || '检查更新失败，请稍后重试。' }}
                </template>
                <template v-else-if="hub.update.state === 'off'">当前构建已关闭自动更新。</template>
                <template v-else-if="hub.update.checked_at">
                  已是最新版本 · 上次检查 {{ clock(hub.update.checked_at) }}
                </template>
                <template v-else-if="hub.update.auto_check">Cat 会定期在后台检查更新，也可随时手动检查。</template>
                <template v-else>已关闭自动检查更新，可随时手动检查。</template>
              </p>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <button
                v-if="hub.update.state === 'ready'"
                class="btn btn-primary shrink-0"
                :disabled="hub.applyingUpdate"
                @click="hub.applyUpdate()"
              >
                <ArrowUpCircle :size="14" />更新到 {{ hub.update.latest }}
              </button>
              <a
                v-else-if="hub.update.state === 'manual' && hub.update.notes"
                class="btn btn-primary shrink-0"
                :href="hub.update.notes"
                target="_blank"
                rel="noopener noreferrer"
              >
                <ArrowUpCircle :size="14" />前往下载
              </a>
              <button
                v-if="hub.update.state !== 'off'"
                class="btn shrink-0"
                :disabled="
                  hub.checkingUpdate || hub.update.state === 'downloading' || hub.update.state === 'restarting'
                "
                @click="hub.checkUpdate()"
              >
                <RefreshCw :size="14" :class="{ spin: hub.checkingUpdate }" />
                {{ hub.checkingUpdate ? '检查中…' : '检查更新' }}
              </button>
            </div>
          </div>

          <div
            v-if="hub.update.state !== 'off' && hub.update.channel"
            class="row flex flex-wrap items-center gap-4 px-4 py-3.5"
          >
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2 text-sm font-medium text-ink">
                更新通道
                <span v-if="hub.update.channel_locked" class="chip !font-sans">已由启动参数固定</span>
              </div>
              <p class="mt-0.5 text-xs text-mute">
                {{ activeChannel?.desc || '' }}
                <template v-if="hub.update.channel === 'stable' && onMainBuild">
                  ；切回稳定版不会降级，将等待下一个更高版本的正式标签发布后更新。
                </template>
              </p>
            </div>
            <SegmentedControl v-model="channelModel" :options="channelOptions" compact aria-label="更新通道" />
          </div>

          <div v-if="hub.update.state !== 'off'" class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium text-ink">自动检查更新</div>
              <p class="mt-0.5 text-xs text-mute">
                启动后及每 6 小时在后台自动检查并下载新版本；关闭后仍可随时手动检查。
              </p>
            </div>
            <input
              type="checkbox"
              :checked="!!hub.update.auto_check"
              :disabled="savingAutoCheck || hub.update.state === 'restarting'"
              aria-label="自动检查更新"
              @change="toggleAutoCheck"
            />
          </div>

          <div v-if="hub.update.state !== 'off'" class="row flex items-center gap-4 px-4 py-3.5">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium text-ink">自动重启</div>
              <p class="mt-0.5 text-xs text-mute">
                新版本下载完成后，等待正在执行的规则结束即自动安装并重启 Cat；关闭时需手动点击更新。
              </p>
            </div>
            <input
              type="checkbox"
              :checked="!!hub.update.auto_restart"
              :disabled="savingAutoRestart || hub.update.state === 'restarting'"
              aria-label="自动重启"
              @change="toggleAutoRestart"
            />
          </div>
        </div>
      </section>
    </div>

    <Transition name="drawer">
      <Drawer v-if="publicURL !== null" title="对外地址" @close="publicURL = null">
        <p class="mb-4 text-sm leading-relaxed text-mute">
          外面的服务访问 Cat 用的地址：反向代理的域名，或内网穿透给的地址。Webhook
          这类接入显示和复制的接收地址会以它开头。
        </p>
        <label class="label">对外地址</label>
        <input
          v-model="publicURL"
          autofocus
          class="input font-mono"
          placeholder="https://cat.example.com"
          @keydown.enter="onEnterSave($event, savePublicURL)"
        />
        <p class="mt-2 text-xs leading-relaxed text-mute">
          这里只改显示的地址，Cat 监听在哪、谁能访问到它不会变。留空就用打开这个页面的地址（{{ origin }}）。
        </p>
        <template #footer>
          <button class="btn" @click="publicURL = null">取消</button>
          <button class="btn btn-primary" :disabled="savingPublic" @click="savePublicURL">
            {{ savingPublic ? '保存中…' : '保存' }}
          </button>
        </template>
      </Drawer>
    </Transition>

    <Transition name="drawer">
      <Drawer v-if="marketURL !== null" title="插件市场地址" @close="marketURL = null">
        <p class="mb-4 text-sm leading-relaxed text-mute">
          「添加接入」里显示和安装未捆绑插件时读取的索引地址（<code class="chip">index.json</code>）。
        </p>
        <label class="label">索引地址</label>
        <input
          v-model="marketURL"
          autofocus
          class="input font-mono"
          :placeholder="market.default_url || 'https://example.com/cat-market/index.json'"
          @keydown.enter="onEnterSave($event, saveMarketURL)"
        />
        <p class="mt-2 text-xs leading-relaxed text-mute">
          官方插件已随安装包内置；留空或填
          <code class="chip">off</code> 不使用插件市场，填入第三方或自建市场的地址即可在线安装扩展插件。
        </p>
        <template #footer>
          <button class="btn" @click="marketURL = null">取消</button>
          <button class="btn btn-primary" :disabled="savingMarket" @click="saveMarketURL">
            {{ savingMarket ? '保存中…' : '保存' }}
          </button>
        </template>
      </Drawer>
    </Transition>

    <Transition name="drawer">
      <BackupDrawer v-if="backupOpen" @close="backupOpen = false" />
    </Transition>
    <Transition name="drawer">
      <IdentityLabelsDrawer v-if="labelsOpen" @close="labelsOpen = false" />
    </Transition>
  </div>
</template>

<style scoped>
.theme-preview {
  display: flex;
  height: 58px;
  overflow: hidden;
  border: 1px solid var(--color-line);
  border-radius: 10px;
}
.theme-preview.light {
  background: #f6f6f3;
}
.theme-preview.dark {
  background: #111216;
}
.theme-preview.system {
  background: linear-gradient(125deg, #f6f6f3 50%, #111216 50.5%);
}
.tp-rail {
  display: flex;
  width: 28%;
  flex-direction: column;
  gap: 5px;
  padding: 7px 6px;
  border-right: 1px solid rgba(128, 128, 145, 0.18);
  background: rgba(128, 128, 145, 0.08);
}
.tp-dot {
  width: 8px;
  height: 8px;
  border-radius: 3px;
  background: #4f46e5;
}
.tp-bar {
  height: 4px;
  width: 85%;
  border-radius: 99px;
  background: rgba(128, 128, 145, 0.25);
}
.tp-bar.active {
  background: #4f46e5;
  opacity: 0.75;
}
.tp-bar.short {
  width: 55%;
}
.tp-body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 5px;
  padding: 8px;
}
.tp-card {
  height: 18px;
  border-radius: 5px;
  background: rgba(255, 255, 255, 0.85);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08);
}
.theme-preview.dark .tp-card {
  background: #1e2029;
  box-shadow: inset 0 0.5px 0 rgba(255, 255, 255, 0.08);
}
.theme-preview.system .tp-card {
  background: rgba(255, 255, 255, 0.5);
  backdrop-filter: blur(2px);
}
.tp-card.short {
  height: 13px;
  width: 72%;
  opacity: 0.72;
}
</style>
