<script setup lang="ts">
import { computed, reactive, ref, useId } from 'vue'
import { ArrowLeft, ArrowRight, Check, ChevronRight, Plus, Sparkles, X } from 'lucide-vue-next'
import { useHub } from '../hub'
import type { Plugin, Rule } from '../types'
import { templates, type Need, type Template } from '../templates'
import { useOverlay } from '../composables/useOverlay'
import { iconForPlugin, tileForPlugin } from '../pluginMeta'
import ConnectDialog from './ConnectDialog.vue'
import SelectMenu from './SelectMenu.vue'

const props = defineProps<{ inline?: boolean }>()
const emit = defineEmits<{
  start: [rule: Rule, options?: { openAssist?: boolean; assistPrompt?: string }]
  close: []
}>()
const hub = useHub()
const panelEl = ref<HTMLElement | null>(null)
const titleId = useId()
const isModal = computed(() => !props.inline)
useOverlay(panelEl, () => emit('close'), { active: isModal })

const picked = ref<Template | null>(null)
const chosen = reactive<Record<string, string>>({})
const connecting = ref<null | { need: Need; plugin: Plugin }>(null)
const adding = ref('')
const aiPrompt = ref('')

const aiStarters = [
  '每天 9 点把最新 RSS 汇总后发到聊天里',
  '收到消息被 @ 时交给 AI 回答并原路回复',
  '网页内容有变动时立刻发通知提醒我',
]

const templateMeta: Record<string, { tile: string; steps: string[] }> = {
  'chat-ai': { tile: 'icon-tile-ai', steps: ['聊天消息', '条件筛选', 'AI 对话', '原路回复'] },
  notify: { tile: 'icon-tile-warn', steps: ['内容变动', '发送通知'] },
  'schedule-ai': { tile: 'icon-tile-accent', steps: ['定时触发', 'AI 处理', '发送结果'] },
  digest: { tile: 'icon-tile-ok', steps: ['收集内容', '攒一批', 'AI 汇总', '定时发送'] },
  failure: { tile: 'icon-tile-bad', steps: ['规则失败', '告警通知'] },
  webhook: { tile: 'icon-tile-accent', steps: ['Webhook', 'HTTP 请求'] },
  blank: { tile: 'icon-tile-mute', steps: ['触发节点', '自由搭建'] },
}

function startWithAI(promptText?: string) {
  const prompt = (promptText ?? aiPrompt.value).trim()
  aiPrompt.value = ''
  emit(
    'start',
    { id: '', name: '', enabled: true, sources: [], types: [], condition: '', steps: [] },
    { openAssist: true, assistPrompt: prompt || undefined },
  )
}

const fitting = (n: Need) =>
  hub.instances
    .filter((i) => {
      const p = hub.pluginOf(i.plugin)
      return !!p && n.fits(p)
    })
    .sort((a, b) => Number(hub.given(a)) - Number(hub.given(b)))
const connectable = (n: Need) => hub.plugins.filter((p) => !p.singleton && !p.default_instance && n.fits(p))
const ready = computed(() => !!picked.value?.needs.every((n) => hub.instanceOf(chosen[n.key])))
const readyCount = computed(() => picked.value?.needs.filter((n) => hub.instanceOf(chosen[n.key])).length || 0)

function pick(t: Template) {
  if (!t.needs.length) return emit('start', t.build({}, hub.plugins))
  for (const k of Object.keys(chosen)) delete chosen[k]
  for (const n of t.needs) chosen[n.key] = fitting(n)[0]?.id || ''
  adding.value = ''
  picked.value = t
}
function connect(need: Need, plugin: Plugin) {
  adding.value = ''
  connecting.value = { need, plugin }
}
function connected(id: string) {
  chosen[connecting.value!.need.key] = id
  connecting.value = null
}
function start() {
  const t = picked.value!
  const got = Object.fromEntries(t.needs.map((n) => [n.key, hub.instanceOf(chosen[n.key])!]))
  emit('start', t.build(got, hub.plugins))
}
</script>

<template>
  <div
    :class="inline ? '' : 'scrim fixed inset-0 z-40 flex items-start justify-center p-4 pt-[7vh]'"
    @click.self="!inline && emit('close')"
  >
    <section
      ref="panelEl"
      :role="inline ? undefined : 'dialog'"
      :aria-modal="inline ? undefined : 'true'"
      :aria-labelledby="inline ? undefined : titleId"
      :tabindex="inline ? undefined : -1"
      :class="inline ? '' : 'pop flex max-h-[84vh] w-full max-w-2xl flex-col overflow-hidden outline-none'"
    >
      <header
        v-if="!inline || picked"
        class="flex items-center gap-2.5"
        :class="inline ? 'mb-4' : 'border-b border-line px-5 py-3.5'"
      >
        <button v-if="picked" class="btn btn-ghost btn-icon" aria-label="返回" @click="picked = null">
          <ArrowLeft :size="16" />
        </button>
        <div class="mr-auto min-w-0">
          <h2 :id="titleId" class="truncate text-[15.5px] font-semibold tracking-[-0.015em]">
            {{ picked ? picked.title : '新建规则' }}
          </h2>
          <p v-if="!picked && !inline" class="text-xs text-mute">用 AI 直接起草，或从场景模板快速开始</p>
        </div>
        <span v-if="picked" class="pill pill-accent tabular-nums">
          已配齐 {{ readyCount }} / {{ picked.needs.length }}
        </span>
        <button v-if="!inline" class="btn btn-ghost btn-icon" aria-label="关闭" @click="emit('close')">
          <X :size="16" />
        </button>
      </header>

      <div :class="inline ? '' : 'flex-1 overflow-y-auto p-4'">
        <Transition name="swap" mode="out-in">
          <div v-if="!picked" key="grid" class="space-y-4">
            <div class="ai-aura rounded-2xl p-3.5">
              <form class="flex items-center gap-2.5" @submit.prevent="startWithAI()">
                <span class="icon-tile icon-tile-ai h-9 w-9">
                  <Sparkles :size="16" />
                </span>
                <input
                  v-model="aiPrompt"
                  class="min-w-0 flex-1 bg-transparent text-sm text-ink outline-none placeholder:text-mute/75"
                  placeholder="用一句话描述你想做什么，让 AI 帮你搭好规则…"
                  aria-label="描述你想创建的规则"
                />
                <button type="submit" class="btn btn-ai shrink-0"><Sparkles :size="13.5" />AI 编写</button>
              </form>
              <div class="mt-2.5 flex flex-wrap items-center gap-1.5 pl-11.5">
                <button v-for="s in aiStarters" :key="s" type="button" class="starter-chip" @click="startWithAI(s)">
                  {{ s }}
                </button>
              </div>
            </div>

            <div>
              <div class="section-title mb-2.5 px-1">从场景模板开始</div>
              <div class="grid gap-2.5 sm:grid-cols-2">
                <button
                  v-for="(t, idx) in templates"
                  :key="t.id"
                  class="card card-link stagger-item group flex flex-col gap-2.5 p-4 text-left"
                  :class="{ 'sm:col-span-2': templates.length % 2 === 1 && idx === templates.length - 1 }"
                  :style="{ '--i': idx }"
                  @click="pick(t)"
                >
                  <div class="flex items-start gap-3">
                    <span
                      class="icon-tile h-9 w-9 transition-transform duration-200 ease-spring group-hover:scale-105"
                      :class="templateMeta[t.id]?.tile || 'icon-tile-accent'"
                    >
                      <component :is="t.icon" :size="17" />
                    </span>
                    <div class="min-w-0 flex-1">
                      <div class="flex items-center justify-between gap-2">
                        <span class="text-[14px] font-semibold text-ink">{{ t.title }}</span>
                        <ChevronRight
                          :size="15"
                          class="shrink-0 text-faint transition-transform duration-200 ease-spring group-hover:translate-x-0.5 group-hover:text-accent"
                        />
                      </div>
                      <p class="mt-0.5 text-xs leading-relaxed text-mute">{{ t.about }}</p>
                    </div>
                  </div>

                  <div v-if="templateMeta[t.id]?.steps.length" class="flex flex-wrap items-center gap-y-1 pl-12">
                    <span
                      v-for="(stepLabel, sIdx) in templateMeta[t.id].steps"
                      :key="stepLabel"
                      class="inline-flex items-center gap-1 whitespace-nowrap"
                      :class="sIdx > 0 ? 'ml-1' : ''"
                    >
                      <ArrowRight v-if="sIdx > 0" :size="10" class="shrink-0 text-faint" />
                      <span class="rounded-md bg-sunken px-1.5 py-0.5 text-[10.5px] font-medium text-mute">
                        {{ stepLabel }}
                      </span>
                    </span>
                  </div>
                </button>
              </div>
            </div>
          </div>

          <div v-else key="needs" class="space-y-4" :class="inline ? '' : 'p-1'">
            <p class="text-sm leading-relaxed text-mute">
              {{ picked.about }}。先配齐下面这几样接入，没有的可以当场接入。
            </p>
            <div class="space-y-3">
              <div
                v-for="(n, i) in picked.needs"
                :key="n.key"
                class="card p-4 transition-colors"
                :class="hub.instanceOf(chosen[n.key]) ? '!border-ok/35' : ''"
              >
                <label class="label !mb-2 flex items-center gap-2 text-ink">
                  <span
                    class="flex h-5 w-5 items-center justify-center rounded-full text-[11px] font-semibold tabular-nums transition-colors"
                    :class="hub.instanceOf(chosen[n.key]) ? 'bg-ok text-ok-fg' : 'bg-sunken text-mute'"
                  >
                    <Check v-if="hub.instanceOf(chosen[n.key])" :size="11" :stroke-width="3" class="tick" />
                    <template v-else>{{ i + 1 }}</template>
                  </span>
                  <span class="text-[13.5px] font-medium">{{ n.title }}</span>
                </label>

                <div class="flex items-center gap-2">
                  <SelectMenu
                    v-if="fitting(n).length"
                    v-model="chosen[n.key]"
                    class="min-w-0 flex-1"
                    :aria-label="n.title"
                    :options="
                      fitting(n).map((inst) => ({
                        value: inst.id,
                        label:
                          inst.name +
                          (hub.pluginOf(inst.plugin)?.name !== inst.name
                            ? `（${hub.pluginOf(inst.plugin)?.name}）`
                            : ''),
                      }))
                    "
                  />
                  <span
                    v-else
                    class="min-w-0 flex-1 rounded-xl border border-dashed border-line bg-sunken/50 px-3 py-2 text-xs text-mute"
                  >
                    还没有合适的接入
                  </span>
                  <button class="btn shrink-0" @click="adding = adding === n.key ? '' : n.key">
                    <Plus :size="14" />{{ fitting(n).length ? '接入别的' : '现在接入' }}
                  </button>
                </div>

                <Transition name="item">
                  <div v-if="adding === n.key" class="list mt-3">
                    <button
                      v-for="p in connectable(n)"
                      :key="p.id"
                      class="row link flex w-full cursor-pointer items-center gap-3 px-3.5 py-2.5 text-left"
                      @click="connect(n, p)"
                    >
                      <span class="icon-tile h-8 w-8" :class="tileForPlugin(p)">
                        <component :is="iconForPlugin(p)" :size="15" />
                      </span>
                      <span class="min-w-0 flex-1">
                        <span class="block text-sm font-medium text-ink">{{ p.name }}</span>
                        <span class="block truncate text-xs text-mute">{{ p.description }}</span>
                      </span>
                      <ChevronRight :size="15" class="shrink-0 text-faint" />
                    </button>
                    <p v-if="!connectable(n).length" class="px-3.5 py-3 text-xs text-mute">
                      没有能用的插件，可以到「接入」页点「添加」，从插件市场装一个。
                    </p>
                  </div>
                </Transition>
              </div>
            </div>

            <div class="flex justify-end pt-1">
              <button class="btn btn-primary" :disabled="!ready" @click="start">
                下一步：打开规则画布
                <ArrowRight :size="14" />
              </button>
            </div>
          </div>
        </Transition>
      </div>
    </section>

    <Teleport to="body">
      <Transition name="modal">
        <ConnectDialog
          v-if="connecting"
          :key="connecting.plugin.id"
          :plugin="connecting.plugin"
          ok-text="接入并选用"
          @done="connected"
          @close="connecting = null"
        />
      </Transition>
    </Teleport>
  </div>
</template>

<style scoped>
.starter-chip {
  padding: 3px 9px;
  border: 1px solid color-mix(in srgb, var(--color-ai) 18%, var(--color-line));
  border-radius: 999px;
  background: color-mix(in srgb, var(--color-surface) 80%, transparent);
  font-size: 11.5px;
  color: var(--color-mute);
  cursor: pointer;
  transition:
    border-color 0.15s var(--ease-smooth),
    color 0.15s var(--ease-smooth),
    background-color 0.15s var(--ease-smooth),
    transform 0.14s var(--ease-spring);
}
.starter-chip:hover {
  border-color: color-mix(in srgb, var(--color-ai) 50%, var(--color-line));
  background: var(--color-surface);
  color: var(--color-ink);
}
.starter-chip:active {
  transform: scale(0.97);
}
</style>
