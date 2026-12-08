<script setup lang="ts">
import { computed, reactive, ref, useId } from 'vue'
import { AlertCircle, ArrowLeft, ArrowRight, Check, FileUp, Plus, X } from 'lucide-vue-next'
import { useHub } from '../hub'
import { importRule, needsOf, parseShared, suggest, type Need, type Shared } from '../share'
import type { Rule } from '../types'
import { useOverlay } from '../composables/useOverlay'
import ConnectDialog from './ConnectDialog.vue'
import SelectMenu from './SelectMenu.vue'

const emit = defineEmits<{ start: [rule: Rule]; close: [] }>()
const hub = useHub()
const panelEl = ref<HTMLElement | null>(null)
const titleId = useId()
useOverlay(panelEl, () => emit('close'))

const text = ref('')
const error = ref('')
const dragging = ref(false)
const shared = ref<Shared | null>(null)
const chosen = reactive<Record<string, string>>({})
const connecting = ref<Need | null>(null)

const needs = computed(() => (shared.value ? needsOf(shared.value, hub.instances, hub.plugins) : []))
const missing = computed(() => needs.value.filter((n) => !hub.instanceOf(chosen[n.id])))

function read() {
  error.value = ''
  try {
    shared.value = parseShared(text.value)
  } catch (e: any) {
    error.value = e.message
    return
  }
  for (const k of Object.keys(chosen)) delete chosen[k]
  Object.assign(chosen, suggest(needs.value))
  if (!needs.value.length) start()
}
async function loadFile(file?: File) {
  if (!file) return
  text.value = await file.text()
  read()
}
async function pick(e: Event) {
  const input = e.target as HTMLInputElement
  await loadFile(input.files?.[0])
  input.value = ''
}
async function onDrop(e: DragEvent) {
  dragging.value = false
  await loadFile(e.dataTransfer?.files?.[0])
}
function connected(id: string) {
  chosen[connecting.value!.id] = id
  connecting.value = null
}
function start() {
  emit('start', importRule(shared.value!, chosen))
}
</script>

<template>
  <div class="scrim fixed inset-0 z-40 flex items-start justify-center p-4 pt-[9vh]" @click.self="emit('close')">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
      class="pop flex max-h-[80vh] w-full max-w-xl flex-col overflow-hidden outline-none"
    >
      <header class="flex items-center gap-2.5 border-b border-line px-5 py-3.5">
        <button v-if="shared" class="btn btn-ghost btn-icon" aria-label="返回" @click="shared = null">
          <ArrowLeft :size="16" />
        </button>
        <h2 :id="titleId" class="mr-auto truncate text-[15.5px] font-semibold tracking-[-0.015em]">
          {{ shared ? `导入「${shared.name || '未命名规则'}」` : '导入规则' }}
        </h2>
        <button class="btn btn-ghost btn-icon" aria-label="关闭" @click="emit('close')"><X :size="16" /></button>
      </header>

      <Transition name="swap" mode="out-in">
        <div
          v-if="!shared"
          key="paste"
          class="flex min-h-0 flex-1 flex-col gap-3.5 p-5"
          @dragover.prevent="dragging = true"
          @dragleave.self="dragging = false"
          @drop.prevent="onDrop"
        >
          <p class="text-sm text-mute">
            粘贴别人导出的规则 JSON，或把 <code class="chip">.cat-rule.json</code> 拖进来。
          </p>
          <div
            class="relative flex min-h-0 flex-1 flex-col rounded-xl transition-all"
            :class="dragging ? 'ring-2 ring-accent ring-offset-2 ring-offset-surface' : ''"
          >
            <textarea
              v-model="text"
              autofocus
              class="input min-h-44 flex-1 font-mono text-xs leading-relaxed"
              placeholder='{ "format": "cat-rule", … }'
              spellcheck="false"
            />
          </div>
          <p v-if="error" class="flex items-center gap-2 rounded-xl bg-bad-soft px-3.5 py-2.5 text-sm text-bad">
            <AlertCircle :size="15" class="shrink-0" />{{ error }}
          </p>
          <div class="flex justify-end gap-2">
            <label class="btn relative cursor-pointer">
              <FileUp :size="14" />选文件
              <input type="file" accept=".json,application/json" class="sr-only" @change="pick" />
            </label>
            <button class="btn btn-primary" :disabled="!text.trim()" @click="read">
              下一步<ArrowRight :size="14" />
            </button>
          </div>
        </div>

        <div v-else key="map" class="flex-1 space-y-4 overflow-y-auto p-5">
          <p class="text-sm text-mute">这条规则用到下面这些接入。选本机的一个来顶替，没有的可以当场接入。</p>
          <div class="space-y-3">
            <div
              v-for="n in needs"
              :key="n.id"
              class="card p-3.5"
              :class="hub.instanceOf(chosen[n.id]) ? '!border-ok/35' : ''"
            >
              <label class="label !mb-2 flex items-center gap-2 text-ink">
                <span
                  class="flex h-5 w-5 items-center justify-center rounded-full"
                  :class="hub.instanceOf(chosen[n.id]) ? 'bg-ok text-ok-fg' : 'bg-sunken text-mute'"
                >
                  <Check v-if="hub.instanceOf(chosen[n.id])" :size="11" :stroke-width="3" class="tick" />
                </span>
                <span class="text-[13.5px] font-medium">{{ n.name }}</span>
                <span class="chip !font-sans">{{ n.installed?.name || n.plugin }}</span>
              </label>
              <div class="flex items-center gap-2">
                <SelectMenu
                  v-if="n.fits.length"
                  v-model="chosen[n.id]"
                  class="min-w-0 flex-1"
                  :aria-label="n.name"
                  :options="[
                    { value: '', label: '先不选' },
                    ...n.fits.map((inst) => ({ value: inst.id, label: inst.name })),
                  ]"
                />
                <span v-else-if="n.installed" class="min-w-0 flex-1 text-xs text-mute">
                  这里还没有接入 {{ n.installed.name }}
                </span>
                <span v-else class="min-w-0 flex-1 text-xs text-warn">
                  这里没有装「{{ n.plugin }}」这个插件。到「接入」页点「添加」装上它，或导入后换成别的。
                </span>
                <button v-if="n.installed && !n.installed.singleton" class="btn shrink-0" @click="connecting = n">
                  <Plus :size="14" />{{ n.fits.length ? '接入别的' : '现在接入' }}
                </button>
              </div>
            </div>
          </div>
          <p v-if="missing.length" class="rounded-xl bg-sunken px-3.5 py-2.5 text-xs text-mute">
            还有 {{ missing.length }} 个没选。可以先导入，用到它们的节点会标红，到编辑器里再换。
          </p>
          <div class="flex justify-end pt-1">
            <button class="btn btn-primary" @click="start">下一步：打开规则画布<ArrowRight :size="14" /></button>
          </div>
        </div>
      </Transition>
    </section>

    <Teleport to="body">
      <Transition name="modal">
        <ConnectDialog
          v-if="connecting?.installed"
          :key="connecting.installed.id"
          :plugin="connecting.installed"
          ok-text="接入并选用"
          @done="connected"
          @close="connecting = null"
        />
      </Transition>
    </Teleport>
  </div>
</template>
