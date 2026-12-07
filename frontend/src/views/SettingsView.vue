<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Archive, ArrowUpCircle, ExternalLink, FolderOpen, RefreshCw } from 'lucide-vue-next'
import { UPDATE_CHANNELS, clock, useHub } from '../hub'
import { get, post, put } from '../api'
import PageHeader from '../components/PageHeader.vue'
import Drawer from '../components/Drawer.vue'
import McpPanel from '../components/McpPanel.vue'
import BackupDrawer from '../components/BackupDrawer.vue'

const hub = useHub()
const origin = location.origin
const backupOpen = ref(false)

const autostartReady = ref(false)
const autostartEnabled = ref(false)
const savingAutostart = ref(false)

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
          ? '桌面启动、AI 接入、对外地址、插件市场、备份迁移与版本更新'
          : '把 Cat 接入外部 AI 应用，以及对外地址、插件市场、备份迁移与版本更新'
      "
    />

    <div class="gutter flex-1 space-y-8 overflow-y-auto pb-10">
      <section v-if="hub.desktop">
        <h2 class="mb-3 text-sm font-semibold">桌面应用</h2>
        <div class="list">
          <div v-if="autostartReady" class="row flex items-center gap-4 px-4 py-3">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium">登录时启动</div>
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

          <div class="row flex items-center gap-4 px-4 py-3">
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2 text-sm font-medium">
                在浏览器中打开
                <span class="chip truncate">{{ origin }}</span>
              </div>
              <p class="mt-0.5 text-xs text-mute">使用系统默认浏览器打开当前 Cat 管理界面。</p>
            </div>
            <button class="btn shrink-0" @click="openInBrowser"><ExternalLink :size="14" />在浏览器中打开</button>
          </div>

          <div class="row flex items-center gap-4 px-4 py-3">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium">本地日志目录</div>
              <p class="mt-0.5 text-xs text-mute">在系统文件管理器中打开 Cat 的本地运行日志文件夹，便于排查问题。</p>
            </div>
            <button class="btn shrink-0" @click="openLogs"><FolderOpen :size="14" />打开日志目录</button>
          </div>
        </div>
      </section>

      <McpPanel />

      <section>
        <h2 class="mb-3 text-sm font-semibold">网络与插件市场</h2>
        <div class="list">
          <div class="row flex items-center gap-4 px-4 py-3">
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2 text-sm font-medium">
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

          <div class="row flex items-center gap-4 px-4 py-3">
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2 text-sm font-medium">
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
        <h2 class="mb-3 text-sm font-semibold">数据与备份</h2>
        <div class="list">
          <div class="row flex items-center gap-4 px-4 py-3">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-medium">备份与迁移</div>
              <p class="mt-0.5 text-xs text-mute">
                导出或导入当前工作区的全局设置、全部接入配置与规则，密钥字段会自动脱敏。
              </p>
            </div>
            <button class="btn shrink-0" @click="backupOpen = true"><Archive :size="14" />备份与迁移</button>
          </div>
        </div>
      </section>

      <section v-if="showUpdateSection">
        <h2 class="mb-3 text-sm font-semibold">版本与更新</h2>
        <div class="list">
          <div class="row flex flex-wrap items-center gap-4 px-4 py-3">
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2 text-sm font-medium">
                当前版本
                <span v-if="hub.update.version" class="chip tabular-nums">{{ hub.update.version }}</span>
                <span v-if="hub.update.state === 'ready'" class="chip !font-sans text-accent">
                  有新版本 {{ hub.update.latest }}
                </span>
                <span v-else-if="hub.update.state === 'downloading'" class="chip !font-sans tabular-nums">
                  正在下载 {{ hub.update.latest }}{{ downloaded }}
                </span>
                <span v-else-if="hub.update.state === 'restarting'" class="chip !font-sans">正在重新启动…</span>
                <span v-else-if="hub.update.state === 'manual'" class="chip !font-sans text-accent">
                  有新版本 {{ hub.update.latest }}
                </span>
                <span v-else-if="hub.update.state === 'failed'" class="chip !font-sans text-bad">检查失败</span>
                <span v-else-if="hub.checkingUpdate" class="chip !font-sans">正在检查…</span>
              </div>
              <p
                class="mt-0.5 text-xs"
                :class="!hub.checkingUpdate && hub.update.state === 'failed' ? 'text-bad' : 'text-mute'"
              >
                <template v-if="hub.checkingUpdate && hub.update.state !== 'ready'"> 正在检查更新，请稍候… </template>
                <template v-else-if="hub.update.state === 'ready'">
                  新版本已下载完成，安装时 Cat 会重新启动，正在执行的规则会中断。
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
                <template v-else>Cat 会定期在后台检查更新，也可随时手动检查。</template>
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
            class="row flex flex-wrap items-center gap-4 px-4 py-3"
          >
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2 text-sm font-medium">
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
            <div class="seg shrink-0" role="group" aria-label="更新通道">
              <button
                v-for="ch in UPDATE_CHANNELS"
                :key="ch.id"
                type="button"
                class="disabled:pointer-events-none disabled:opacity-50"
                :class="{ on: hub.update.channel === ch.id }"
                :aria-pressed="hub.update.channel === ch.id"
                :disabled="hub.update.channel_locked || hub.switchingChannel || hub.update.state === 'restarting'"
                @click="hub.selectUpdateChannel(ch.id)"
              >
                {{ ch.label }}
              </button>
            </div>
          </div>
        </div>
      </section>
    </div>

    <Transition name="drawer">
      <Drawer v-if="publicURL !== null" title="对外地址" @close="publicURL = null">
        <p class="mb-4 text-sm text-mute">
          外面的服务访问 Cat 用的地址：反向代理的域名，或内网穿透给的地址。Webhook
          这类接入显示和复制的接收地址会以它开头。
        </p>
        <label class="label">对外地址</label>
        <input
          v-model="publicURL"
          class="input font-mono"
          placeholder="https://cat.example.com"
          @keydown.enter="savePublicURL"
        />
        <p class="mt-2 text-xs text-mute">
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
        <p class="mb-4 text-sm text-mute">
          「添加接入」里显示和安装未捆绑插件时读取的索引地址（<code class="chip">index.json</code>）。
        </p>
        <label class="label">索引地址</label>
        <input
          v-model="marketURL"
          class="input font-mono"
          :placeholder="market.default_url || 'https://example.com/cat-market/index.json'"
          @keydown.enter="saveMarketURL"
        />
        <p class="mt-2 text-xs text-mute">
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
  </div>
</template>
