<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  Download,
  FileUp,
  KeyRound,
  LoaderCircle,
  RefreshCw,
} from 'lucide-vue-next'
import { get, post } from '../api'
import { confirmAction } from '../confirm'
import { useClipboard } from '../composables/useClipboard'
import { useHub } from '../hub'
import type { BackupImportResult, WorkspaceBackup } from '../types'
import Drawer from './Drawer.vue'
import SegmentedControl from './SegmentedControl.vue'

const emit = defineEmits<{ close: [] }>()
const hub = useHub()

const tab = ref<'export' | 'import'>('export')

const backup = ref<WorkspaceBackup | null>(null)
const loadingExport = ref(false)
const { copied, copy: copyText } = useClipboard(1500)

const exportedText = computed(() => (backup.value ? JSON.stringify(backup.value, null, 2) : ''))
const maskedInstances = computed(() =>
  (backup.value?.instances || []).filter((i) => (i.masked_secrets?.length || 0) > 0),
)

async function loadBackup() {
  loadingExport.value = true
  try {
    backup.value = await get<WorkspaceBackup>('/backup')
  } catch (e: any) {
    hub.notify(e.message || '加载备份失败', true)
  } finally {
    loadingExport.value = false
  }
}

onMounted(loadBackup)

const copyBackup = () => copyText(exportedText.value, 'backup')

function downloadBackup() {
  if (!exportedText.value) return
  const day = new Date().toISOString().slice(0, 10)
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([exportedText.value], { type: 'application/json' }))
  a.download = `cat-workspace-${day}.cat-backup.json`
  a.click()
  URL.revokeObjectURL(a.href)
}

const importText = ref('')
const importMode = ref<'merge' | 'replace'>('merge')
const importing = ref(false)
const dragging = ref(false)
const importError = ref('')
const importResult = ref<BackupImportResult | null>(null)

const parsedPreview = computed(() => {
  const raw = importText.value.trim()
  if (!raw) return null
  try {
    const obj = JSON.parse(raw) as Partial<WorkspaceBackup>
    if (obj.format !== 'cat-backup' || obj.version !== 1) {
      return { valid: false as const, error: '不是有效的 Cat 工作区备份（需要 format: "cat-backup" 且 version: 1）' }
    }
    return {
      valid: true as const,
      backup: obj as WorkspaceBackup,
      instances: Array.isArray(obj.instances) ? obj.instances.length : 0,
      rules: Array.isArray(obj.rules) ? obj.rules.length : 0,
      labels: Array.isArray(obj.labels) ? obj.labels.length : 0,
      exportedAt: obj.exported_at ? new Date(obj.exported_at).toLocaleString('zh-CN') : '',
    }
  } catch {
    return { valid: false as const, error: 'JSON 格式有误，请检查粘贴的内容' }
  }
})

async function loadFile(file?: File) {
  if (!file) return
  importText.value = await file.text()
  importError.value = ''
  importResult.value = null
}

async function pickFile(e: Event) {
  const input = e.target as HTMLInputElement
  await loadFile(input.files?.[0])
  input.value = ''
}

async function onDrop(e: DragEvent) {
  dragging.value = false
  await loadFile(e.dataTransfer?.files?.[0])
}

async function runImport() {
  importError.value = ''
  importResult.value = null
  const preview = parsedPreview.value
  if (!preview || !preview.valid) {
    importError.value = preview?.error || '请先选择备份文件或粘贴 JSON'
    return
  }
  if (
    importMode.value === 'replace' &&
    !(await confirmAction({
      title: '覆盖现有工作区？',
      message: '覆盖模式会清除当前已有的非内置接入和全部规则，并按备份重建（同 ID 接入仍会保留本机已存密钥）。',
      confirmText: '覆盖并导入',
      danger: true,
    }))
  ) {
    return
  }
  importing.value = true
  try {
    const res = await post<BackupImportResult>('/backup/import', {
      backup: preview.backup,
      mode: importMode.value,
    })
    importResult.value = res
    await hub.reload()
    await loadBackup()
    hub.notify(`导入完成：接入 +${res.instances_imported}，规则 +${res.rules_imported}`)
  } catch (e: any) {
    importError.value = e.message || '导入失败'
  } finally {
    importing.value = false
  }
}
</script>

<template>
  <Drawer title="备份与迁移" wide @close="emit('close')">
    <template #top>
      <div class="flex items-center justify-between gap-3 border-b border-line bg-sunken/35 px-5 py-3">
        <SegmentedControl
          v-model="tab"
          :options="[
            { value: 'export', label: '导出工作区配置' },
            { value: 'import', label: '导入工作区配置' },
          ]"
        />
        <button v-if="tab === 'export'" class="btn btn-ghost btn-sm" :disabled="loadingExport" @click="loadBackup">
          <RefreshCw :size="13" :class="{ spin: loadingExport }" />刷新快照
        </button>
      </div>
    </template>

    <Transition name="swap" mode="out-in">
      <div v-if="tab === 'export'" key="export" class="flex h-full flex-col gap-4">
        <p class="text-sm leading-relaxed text-mute">
          一次性打包当前工作区的全局设置、全部接入配置与规则，用于备份或迁移到新机器。所有密码与令牌字段会自动脱敏，不会包含明文密钥。
        </p>

        <div v-if="backup" class="grid grid-cols-3 gap-3">
          <div class="card px-4 py-3">
            <div class="text-xs text-mute">接入数量</div>
            <div class="mt-0.5 text-xl font-semibold tabular-nums text-ink">{{ backup.instances.length }}</div>
          </div>
          <div class="card px-4 py-3">
            <div class="text-xs text-mute">规则数量</div>
            <div class="mt-0.5 text-xl font-semibold tabular-nums text-ink">{{ backup.rules.length }}</div>
          </div>
          <div class="card px-4 py-3">
            <div class="text-xs text-mute">对外地址</div>
            <div class="mt-1.5 truncate font-mono text-xs text-ink" :title="backup.settings.public_url || '未设置'">
              {{ backup.settings.public_url || '未设置' }}
            </div>
          </div>
        </div>

        <div
          v-if="maskedInstances.length"
          class="flex items-start gap-2.5 rounded-2xl border border-warn/30 bg-warn-soft px-4 py-3 text-xs text-warn"
        >
          <KeyRound :size="15" class="mt-0.5 shrink-0" />
          <div class="min-w-0 space-y-1.5">
            <p class="font-medium">
              以下接入包含已脱敏密钥（<code class="font-mono">••••••••</code>），迁移到新机器后需重新填写：
            </p>
            <div class="flex flex-wrap gap-1.5">
              <span v-for="inst in maskedInstances" :key="inst.id" class="chip !bg-surface !font-sans !text-ink">
                {{ inst.name }}
                <span class="ml-1 font-mono text-[10px] text-mute">({{ inst.masked_secrets?.join(', ') }})</span>
              </span>
            </div>
          </div>
        </div>

        <div class="flex min-h-0 flex-1 flex-col">
          <div class="mb-1.5 flex items-center justify-between">
            <span class="label !mb-0">备份 JSON 预览</span>
            <span v-if="backup?.exported_at" class="text-[11px] text-faint tabular-nums">
              版本 v{{ backup.version }} ·
              {{ new Date(backup.exported_at).toLocaleTimeString('zh-CN', { hour12: false }) }}
            </span>
          </div>
          <textarea
            class="input min-h-64 flex-1 resize-none font-mono text-xs leading-relaxed"
            readonly
            :value="loadingExport && !exportedText ? '正在生成工作区快照…' : exportedText"
          />
        </div>
      </div>

      <div
        v-else
        key="import"
        class="space-y-4"
        @dragover.prevent="dragging = true"
        @dragleave.self="dragging = false"
        @drop.prevent="onDrop"
      >
        <p class="text-sm leading-relaxed text-mute">
          上传、拖入 <code class="chip">.cat-backup.json</code> 文件或粘贴备份 JSON。导入时会保留原接入 ID 与规则
          ID，确保规则引用关系完整不断裂。
        </p>

        <div>
          <label class="label">导入模式</label>
          <div class="grid grid-cols-2 gap-3" role="radiogroup" aria-label="导入模式">
            <button
              type="button"
              role="radio"
              :aria-checked="importMode === 'merge'"
              class="card card-link px-4 py-3 text-left"
              :class="importMode === 'merge' ? '!border-accent bg-accent-soft/45' : ''"
              @click="importMode = 'merge'"
            >
              <div class="flex items-center justify-between text-sm font-semibold text-ink">
                <span>合并（保留已有）</span>
                <span class="pill pill-accent !py-0 !text-[10.5px]">推荐</span>
              </div>
              <p class="mt-1 text-xs leading-relaxed text-mute">
                跳过本机已存在的同 ID 接入与规则，只补充缺失项，不覆盖已有密钥。
              </p>
            </button>
            <button
              type="button"
              role="radio"
              :aria-checked="importMode === 'replace'"
              class="card card-link px-4 py-3 text-left"
              :class="importMode === 'replace' ? '!border-bad/60 bg-bad-soft/60' : ''"
              @click="importMode = 'replace'"
            >
              <div class="flex items-center justify-between text-sm font-semibold text-ink">
                <span>覆盖</span>
                <span class="pill pill-bad !py-0 !text-[10.5px]">替换现有</span>
              </div>
              <p class="mt-1 text-xs leading-relaxed text-mute">
                清除当前非内置接入和全部规则，按备份重建（同机同 ID 仍保留密钥）。
              </p>
            </button>
          </div>
        </div>

        <div>
          <div class="mb-1.5 flex items-center justify-between">
            <label class="label !mb-0">备份内容</label>
            <label class="btn btn-sm relative cursor-pointer">
              <FileUp :size="13" />选择备份文件
              <input type="file" accept=".json,.cat-backup.json,application/json" class="sr-only" @change="pickFile" />
            </label>
          </div>
          <div
            class="rounded-xl transition-all"
            :class="dragging ? 'ring-2 ring-accent ring-offset-2 ring-offset-surface' : ''"
          >
            <textarea
              v-model="importText"
              class="input min-h-44 font-mono text-xs leading-relaxed"
              placeholder='{ "format": "cat-backup", "version": 1, ... }'
              spellcheck="false"
            />
          </div>
          <div v-if="parsedPreview" class="mt-2 text-xs">
            <span v-if="parsedPreview.valid" class="inline-flex items-center gap-1.5 font-medium text-ok">
              <CheckCircle2 :size="14" />
              已识别备份：{{ parsedPreview.instances }} 个接入、{{ parsedPreview.rules }} 条规则
              <template v-if="parsedPreview.labels">、{{ parsedPreview.labels }} 条备注</template>
              <template v-if="parsedPreview.exportedAt">（导出于 {{ parsedPreview.exportedAt }}）</template>
            </span>
            <span v-else class="inline-flex items-center gap-1.5 text-bad">
              <AlertTriangle :size="14" />{{ parsedPreview.error }}
            </span>
          </div>
        </div>

        <div v-if="importError" class="rounded-xl border border-bad/30 bg-bad-soft px-4 py-3 text-sm text-bad">
          {{ importError }}
        </div>

        <div v-if="importResult" class="card space-y-3 p-4">
          <div class="flex items-center gap-2 text-sm font-semibold text-ok">
            <CheckCircle2 :size="16" class="tick" />工作区导入完成
            <span v-if="importResult.settings_updated" class="pill pill-accent !py-0 !text-[10.5px]"
              >全局设置已更新</span
            >
            <span v-if="importResult.labels_imported" class="pill pill-ok !py-0 !text-[10.5px]"
              >导入 {{ importResult.labels_imported }} 条备注</span
            >
          </div>
          <div class="grid grid-cols-4 gap-2 text-center">
            <div class="rounded-xl bg-sunken/70 px-2.5 py-2.5">
              <div class="text-[11px] text-mute">导入接入</div>
              <div class="mt-0.5 text-base font-semibold text-ok tabular-nums">
                {{ importResult.instances_imported }}
              </div>
            </div>
            <div class="rounded-xl bg-sunken/70 px-2.5 py-2.5">
              <div class="text-[11px] text-mute">跳过接入</div>
              <div class="mt-0.5 text-base font-semibold text-mute tabular-nums">
                {{ importResult.instances_skipped }}
              </div>
            </div>
            <div class="rounded-xl bg-sunken/70 px-2.5 py-2.5">
              <div class="text-[11px] text-mute">导入规则</div>
              <div class="mt-0.5 text-base font-semibold text-ok tabular-nums">{{ importResult.rules_imported }}</div>
            </div>
            <div class="rounded-xl bg-sunken/70 px-2.5 py-2.5">
              <div class="text-[11px] text-mute">跳过规则</div>
              <div class="mt-0.5 text-base font-semibold text-mute tabular-nums">{{ importResult.rules_skipped }}</div>
            </div>
          </div>

          <div
            v-if="importResult.needs_secrets.length"
            class="rounded-xl border border-warn/30 bg-warn-soft px-3.5 py-2.5 text-xs text-warn"
          >
            <div class="flex items-center gap-1.5 font-medium">
              <KeyRound :size="14" />以下接入需要重新填写密钥（备份中已脱敏）：
            </div>
            <ul class="mt-1.5 list-disc space-y-0.5 pl-5 text-ink">
              <li v-for="name in importResult.needs_secrets" :key="name" class="font-medium">{{ name }}</li>
            </ul>
            <p class="mt-1.5 text-[11px] text-mute">请在「接入」列表点击对应接入的「编辑」按钮补填密钥并保存。</p>
          </div>

          <div
            v-if="importResult.warnings.length"
            class="rounded-xl border border-line bg-sunken/50 px-3.5 py-2.5 text-xs text-mute"
          >
            <div class="flex items-center gap-1.5 font-medium text-ink">
              <AlertTriangle :size="14" class="text-warn" />注意事项（{{ importResult.warnings.length }}）
            </div>
            <ul class="mt-1.5 list-disc space-y-0.5 pl-5">
              <li v-for="(w, idx) in importResult.warnings" :key="idx">{{ w }}</li>
            </ul>
          </div>
        </div>
      </div>
    </Transition>

    <template #footer>
      <template v-if="tab === 'export'">
        <button class="btn" :disabled="!exportedText" @click="copyBackup">
          <Check v-if="copied" :size="14" class="tick text-ok" />
          <Copy v-else :size="14" />
          {{ copied ? '已复制' : '复制 JSON' }}
        </button>
        <button class="btn btn-primary" :disabled="!exportedText" @click="downloadBackup">
          <Download :size="14" />导出工作区配置
        </button>
      </template>
      <template v-else>
        <button class="btn" @click="emit('close')">关闭</button>
        <button class="btn btn-primary" :disabled="importing || !parsedPreview?.valid" @click="runImport">
          <LoaderCircle v-if="importing" :size="14" class="spin" />
          {{ importing ? '导入中…' : '导入工作区配置' }}
        </button>
      </template>
    </template>
  </Drawer>
</template>
