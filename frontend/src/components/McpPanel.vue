<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Bot, Check, Copy, Download, LoaderCircle, Trash2 } from 'lucide-vue-next'
import { useHub } from '../hub'
import { del, get, post } from '../api'
import { confirmAction } from '../confirm'
import { useClipboard } from '../composables/useClipboard'

interface Harness {
  id: string
  name: string
  about: string
  found: boolean
  installed: boolean
  url?: string
  stale?: boolean
}
interface State {
  url: string
  harnesses: Harness[]
}
interface ActionFailure {
  id: string
  name: string
  error: string
}
interface BatchResponse extends State {
  changed: string[]
  failed: ActionFailure[]
}

const hub = useHub()
const state = ref<State | null>(null)
const busy = ref('')
const { copied, copy: copyText } = useClipboard(1200)

onMounted(async () => (state.value = await get<State>('/mcp/harnesses').catch(() => null)))

const foundHarnesses = computed(() => (state.value?.harnesses || []).filter((h) => h.found))
const installedHarnesses = computed(() => (state.value?.harnesses || []).filter((h) => h.installed))
const installableHarnesses = computed(() => foundHarnesses.value.filter((h) => !h.installed || h.stale))
const onlyStale = computed(
  () => installableHarnesses.value.length > 0 && installableHarnesses.value.every((h) => h.stale),
)

function isRowBusy(h: Harness) {
  if (busy.value === h.id) return true
  if (busy.value === 'install-all' && h.found && (!h.installed || h.stale)) return true
  if (busy.value === 'uninstall-all' && h.installed) return true
  return false
}

async function set(h: Harness, on: boolean) {
  if (busy.value) return
  busy.value = h.id
  const next = await hub.run(
    () => (on ? post<State>(`/mcp/harnesses/${h.id}`) : del<State>(`/mcp/harnesses/${h.id}`)),
    on ? `已装进 ${h.name}，重开它后生效` : `已从 ${h.name} 卸载`,
  )
  if (next) state.value = next
  busy.value = ''
}

async function installAll() {
  if (busy.value || !installableHarnesses.value.length) return
  busy.value = 'install-all'
  const res = await hub.run(() => post<BatchResponse>('/mcp/harnesses/install-all'))
  if (res) {
    state.value = { url: res.url, harnesses: res.harnesses }
    if (res.failed.length) {
      const failText = res.failed.map((f) => `${f.name}（${f.error}）`).join('；')
      const prefix = res.changed.length ? `已安装 ${res.changed.length} 个，` : ''
      hub.notify(`${prefix}失败 ${res.failed.length} 个：${failText}`, true)
    } else if (res.changed.length) {
      hub.notify(`已一键安装到 ${res.changed.join('、')}，重开对应应用后生效`)
    } else {
      hub.notify('已检测到的应用均已安装')
    }
  }
  busy.value = ''
}

async function uninstallAll() {
  if (busy.value || !installedHarnesses.value.length) return
  if (
    !(await confirmAction({
      title: '一键卸载 Cat MCP',
      message: `确定从全部 ${installedHarnesses.value.length} 个已安装的 AI 应用中卸载 Cat MCP？`,
      confirmText: '全部卸载',
      danger: true,
    }))
  )
    return
  busy.value = 'uninstall-all'
  const res = await hub.run(() => post<BatchResponse>('/mcp/harnesses/uninstall-all'))
  if (res) {
    state.value = { url: res.url, harnesses: res.harnesses }
    if (res.failed.length) {
      const failText = res.failed.map((f) => `${f.name}（${f.error}）`).join('；')
      const prefix = res.changed.length ? `已卸载 ${res.changed.length} 个，` : ''
      hub.notify(`${prefix}失败 ${res.failed.length} 个：${failText}`, true)
    } else if (res.changed.length) {
      hub.notify(`已从 ${res.changed.join('、')} 一键卸载`)
    } else {
      hub.notify('没有需要卸载的应用')
    }
  }
  busy.value = ''
}

const copy = () => copyText(state.value!.url, 'mcp')

function descriptionOf(h: Harness): string {
  if (h.stale) return `它那里的 Cat 指向 ${h.url}，不是这一个。重新安装会改成这一个。`
  if (!h.found && h.installed) return '未检测到该应用，但配置文件中仍残留 Cat MCP 条目，可直接卸载清理。'
  if (!h.found) return '这台电脑上没有找到它'
  return h.about
}
</script>

<template>
  <section v-if="state">
    <div class="mb-3 flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0 flex-1">
        <div class="flex flex-wrap items-center gap-2">
          <span class="icon-tile icon-tile-ai h-6 w-6 !rounded-lg"><Bot :size="13.5" /></span>
          <h2 class="text-sm font-semibold text-ink">让 AI 用 Cat（MCP）</h2>
          <span class="pill pill-mute !py-0 !text-[11px] tabular-nums">
            已检测 {{ foundHarnesses.length }} · 已安装 {{ installedHarnesses.length }}
          </span>
        </div>
        <p class="mt-1.5 text-xs leading-relaxed text-mute">
          把 Cat 作为 MCP 服务装进 AI 应用后，那里的 AI
          就能自己往渠道发消息、查收到的事件、新建和修改规则。在那边说一句「每天 9 点把 RSS
          汇总发到群里」，它会替你把规则建好。
        </p>
      </div>
      <div class="flex shrink-0 items-center gap-2">
        <button
          class="btn btn-primary btn-sm"
          :disabled="!!busy || !installableHarnesses.length"
          :title="
            installableHarnesses.length
              ? `将 Cat MCP 一键安装到 ${installableHarnesses.length} 个已检测到的应用`
              : foundHarnesses.length
                ? '已检测到的 AI 应用均已安装'
                : '这台电脑上没有找到支持的 AI 应用'
          "
          @click="installAll"
        >
          <LoaderCircle v-if="busy === 'install-all'" :size="13" class="spin" />
          <Download v-else :size="13" />
          {{ busy === 'install-all' ? '正在安装…' : onlyStale ? '一键更新' : '一键安装' }}
        </button>
        <button
          class="btn btn-danger btn-sm"
          :disabled="!!busy || !installedHarnesses.length"
          :title="
            installedHarnesses.length
              ? `从全部 ${installedHarnesses.length} 个已安装的应用中卸载 Cat MCP`
              : '还没有安装到任何 AI 应用'
          "
          @click="uninstallAll"
        >
          <LoaderCircle v-if="busy === 'uninstall-all'" :size="13" class="spin" />
          <Trash2 v-else :size="13" />
          {{ busy === 'uninstall-all' ? '正在卸载…' : '一键卸载' }}
        </button>
      </div>
    </div>

    <div class="list">
      <div v-for="h in state.harnesses" :key="h.id" class="row flex items-center gap-3.5 px-4 py-3.5">
        <span
          class="icon-tile h-9 w-9"
          :class="h.installed && !h.stale ? 'icon-tile-ok' : h.stale ? 'icon-tile-warn' : 'icon-tile-mute'"
        >
          <Bot :size="16" />
        </span>
        <div class="min-w-0 flex-1" :class="{ 'opacity-50': !h.found && !h.installed }">
          <div class="flex flex-wrap items-center gap-2 text-sm font-medium text-ink">
            {{ h.name }}
            <span v-if="h.installed && !h.stale" class="pill pill-ok !py-0 !text-[10.5px]">已安装</span>
            <span v-else-if="h.stale" class="pill pill-warn !py-0 !text-[10.5px]">装的是另一个地址</span>
          </div>
          <div class="mt-0.5 truncate text-xs text-mute" :title="descriptionOf(h)">
            {{ descriptionOf(h) }}
          </div>
        </div>
        <LoaderCircle v-if="isRowBusy(h)" :size="15" class="spin text-accent" />
        <div v-else-if="h.found || h.installed" class="flex shrink-0 items-center gap-2">
          <button
            v-if="h.found && (!h.installed || h.stale)"
            class="btn btn-sm"
            :disabled="!!busy"
            @click="set(h, true)"
          >
            {{ h.stale ? '重新安装' : '安装' }}
          </button>
          <button v-if="h.installed" class="btn btn-danger btn-sm" :disabled="!!busy" @click="set(h, false)">
            卸载
          </button>
        </div>
      </div>
    </div>

    <div
      class="mt-3 flex flex-wrap items-center gap-2 rounded-xl border border-line bg-surface/70 px-3.5 py-2.5 text-xs text-mute"
    >
      <span>其他 MCP 客户端地址（Streamable HTTP）：</span>
      <code class="chip">{{ state.url }}</code>
      <button class="btn btn-ghost btn-icon !h-6 !w-6" title="复制" aria-label="复制" @click="copy">
        <Check v-if="copied" :size="13" class="tick text-ok" />
        <Copy v-else :size="13" />
      </button>
    </div>
    <p class="mt-2 text-xs leading-relaxed text-mute">
      装上后那里的 AI 能做你在 Cat 里能做的事，包括用「运行脚本」执行命令。由聊天消息触发的 AI
      默认用不了这些工具，除非你在它的「允许的工具」里放行。
    </p>
  </section>
</template>
