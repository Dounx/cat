<script setup lang="ts">
import { computed } from 'vue'
import { useHub } from '../../hub'
import { useEditor } from '../../editor/context'
import type { ENode } from '../../graph'
import { picksFor } from '../../picks'
import SchemaForm from '../SchemaForm.vue'
import SelectMenu from '../SelectMenu.vue'
import PanelHead from './PanelHead.vue'
import TrialResult from './TrialResult.vue'

const props = defineProps<{ node: ENode }>()
defineEmits<{ remove: [] }>()
const hub = useHub()
const {
  actionsFor,
  specOf,
  targetName,
  actionTitle,
  targetIcon,
  resetParams,
  variablesFor,
  trialStep,
  trialSteps,
  pickAction,
} = useEditor()

const clamp = (typed: string, max: number) => Math.min(max, Math.max(0, Math.floor(Number(typed) || 0))) || undefined

const canStreamReply = computed(() => {
  const plugin = hub.pluginOf(hub.instanceOf(props.node.instance)?.plugin || '')
  return plugin?.category === 'processor' || props.node.action === 'chat'
})

function retarget() {
  pickAction('换一个来执行', (instance) => {
    const n = props.node
    n.instance = instance
    const list = actionsFor(n)
    if (!list.some((a) => a.name === n.action)) n.action = list[0]?.name || ''
    resetParams(n)
  })
}
</script>

<template>
  <PanelHead kind="action" :title="`${targetName(node)} · ${actionTitle(node)}`" @remove="$emit('remove')" />
  <div class="mb-3 flex items-center gap-2">
    <button
      class="input flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-left"
      title="换一个来执行"
      @click="retarget"
    >
      <span class="icon-tile icon-tile-accent h-6 w-6 !rounded-md">
        <component :is="targetIcon(node.instance)" :size="13" />
      </span>
      <span class="min-w-0 flex-1 truncate font-medium">{{ targetName(node) }}</span>
      <span class="shrink-0 rounded-md bg-sunken px-1.5 py-0.5 text-[11px] font-medium text-mute">更换</span>
    </button>
    <SelectMenu
      v-model="node.action"
      class="min-w-0 flex-1"
      aria-label="选择动作"
      :options="actionsFor(node).map((a) => ({ value: a.name, label: a.title }))"
      @change="resetParams(node)"
    />
  </div>
  <p v-if="specOf(node)?.description" class="mb-3.5 text-xs leading-relaxed text-mute">
    {{ specOf(node)!.description }}
  </p>
  <SchemaForm
    :model-value="node.params || {}"
    :schema="specOf(node)?.params"
    :variables="variablesFor(node)"
    :picks="picksFor(hub.events, node.instance, hub.labels, hub.instanceName)"
    :source="node.instance"
    :options-from="
      node.instance && node.action ? `/instances/${node.instance}/options?action=${node.action}` : undefined
    "
    templated
    @update:model-value="node.params = $event"
  />
  <div v-if="canStreamReply" class="mt-3.5 rounded-xl border border-line bg-sunken/45 px-3.5 py-3">
    <label class="flex cursor-pointer items-start gap-2.5 text-xs">
      <input v-model="node.stream_reply" type="checkbox" class="mt-0.5 shrink-0" />
      <span>
        <span class="font-medium text-ink">边生成边更新回复消息</span>
        <span class="mt-0.5 block leading-relaxed text-mute">
          当来源渠道支持消息编辑（Telegram、Discord、飞书等）时，收到首段即先发送并原地持续更新，无需等待整段生成完成。
        </span>
      </span>
    </label>
  </div>
  <details class="disclosure mt-3.5">
    <summary>高级选项（重试、错误处理、节点标识）</summary>
    <div class="mt-3 space-y-2.5 text-xs text-mute">
      <label class="flex cursor-pointer items-center gap-2 text-ink">
        <input v-model="node.continue_on_error" type="checkbox" />
        失败后仍然执行它后面的节点
      </label>
      <div class="flex flex-wrap items-center gap-1.5">
        失败后再试
        <input
          class="input w-16 !px-2 !py-1 text-xs"
          type="number"
          min="0"
          max="10"
          placeholder="0"
          :value="node.retries || ''"
          @input="node.retries = clamp(($event.target as HTMLInputElement).value, 10)"
        />
        次<template v-if="node.retries"
          >，先等
          <input
            class="input w-16 !px-2 !py-1 text-xs"
            type="number"
            min="1"
            placeholder="5"
            :value="node.retry_wait_seconds || ''"
            @input="node.retry_wait_seconds = clamp(($event.target as HTMLInputElement).value, 3600)"
          />
          秒，之后每次加倍</template
        >
      </div>
      <p class="leading-relaxed">
        节点标识 <code class="chip">{{ node.id }}</code
        >，后面的节点用 <code class="chip" v-text="`{{ steps.${node.id}.… }}`" /> 引用它的输出。
      </p>
    </div>
  </details>
  <p class="mt-3 text-[11.5px] text-faint">用「插入变量」把事件的内容、前面动作的结果放进参数里。</p>
  <TrialResult :step="trialStep(node.id)" :times="trialSteps(node.id).length" />
</template>
