<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { BrainCircuit, Filter, History, Plus, SquareFunction, Trash2 } from 'lucide-vue-next'
import { useHub, clock, summarize } from '../../hub'
import { post } from '../../api'
import { operators } from '../../condition'
import { useEditor } from '../../editor/context'
import { EXPR, ROWS } from '../../editor/picking'
import { ELSE, JUDGE, conditionOf, onLoop, type ENode } from '../../graph'
import { resolveEventActor } from '../../identities'
import { eventTitle, fieldLabel } from '../../labels'
import { recentActors, recentConversations } from '../../picks'
import type { Schema } from '../../types'
import SchemaForm from '../SchemaForm.vue'
import SegmentedControl from '../SegmentedControl.vue'
import SelectMenu from '../SelectMenu.vue'
import VarPicker, { type VarGroup } from '../VarPicker.vue'
import PanelHead from './PanelHead.vue'
import TrialResult from './TrialResult.vue'

const props = defineProps<{ node: ENode }>()
defineEmits<{ remove: [] }>()
const hub = useHub()
const editor = useEditor()
const {
  doc,
  allListening,
  scopedEvents,
  testEventId,
  typedRows,
  specOf,
  resetParams,
  variablesFor,
  trialStep,
  trialSteps,
} = editor
const fieldHints = computed(() =>
  onLoop(doc, props.node.id) ? [...editor.fieldHints.value, 'loop'] : editor.fieldHints.value,
)
const listeningIds = computed(() => allListening.value.map((i) => i.id))
function rowPickGroups(field: string): VarGroup[] | null {
  const f = field.trim()
  if (f === 'conversation.id') {
    return recentConversations(hub.events, listeningIds.value, hub.labels, hub.instanceName)
  }
  if (f === 'actor.id') {
    return recentActors(hub.events, hub.labels, listeningIds.value, hub.instanceName)
  }
  return null
}
function applyRowPick(row: { op: string; value: string }, val: string) {
  if (row.op === 'in') {
    const list = row.value.split(/[,，\s]+/).filter(Boolean)
    row.value = (list.includes(val) ? list : [...list, val]).join(',')
    return
  }
  row.value = val
}

const OTHER = '__other__'
const typedField = (row: { field: string }) => typedRows.has(row) || !fieldHints.value.includes(row.field)
function chooseField(row: { field: string }, value: string) {
  if (value === OTHER) {
    typedRows.add(row)
    row.field = ''
  } else {
    typedRows.delete(row)
    row.field = value
  }
}
function removeRow(n: ENode, i: number) {
  const [removed] = n.builder.rows.splice(i, 1)
  if (removed) typedRows.delete(removed)
}
function showExpression(n: ENode) {
  if (n.builder.mode !== 'expr') n.expr = conditionOf(n)
  n.builder.mode = 'expr'
  n.ask = false
}
function showBuilder(n: ENode) {
  if (n.choices.length) setChoices(n, false)
  n.builder.mode = 'builder'
  n.ask = false
}

const judgeSchema = computed<Schema | undefined>(() => {
  const params = specOf(props.node)?.params
  if (!params) return undefined
  const { choices: _, ...properties } = params.properties || {}
  return { ...params, properties, 'x-order': params['x-order']?.filter((k) => k !== 'choices') }
})
function showAsk(n: ENode, instance: string) {
  Object.assign(n, { ask: true, action: JUDGE, instance })
  if (!n.params?.prompt) resetParams(n)
}

const way = computed(() => {
  const n = props.node
  if (n.ask) return { icon: BrainCircuit, name: `模型判断 · ${hub.instanceName(n.instance) || '未选择'}` }
  return n.builder.mode === 'expr' ? { icon: SquareFunction, name: '表达式' } : { icon: Filter, name: '按字段判断' }
})
function rework() {
  editor.pickCondition('换一种方式来判断', (pick) => {
    const n = props.node
    if (pick === ROWS) showBuilder(n)
    else if (pick === EXPR) showExpression(n)
    else showAsk(n, pick)
  })
}

function setChoices(n: ENode, on: boolean) {
  if (on === !!n.choices.length) return
  const first = on ? '选项1' : n.choices[0]
  for (const e of doc.edges) {
    if (e.from !== n.id || e.branch === ELSE) continue
    if (on) e.branch = first
    else if (e.branch === first) delete e.branch
  }
  if (!on) doc.edges = doc.edges.filter((e) => e.from !== n.id || !e.branch || e.branch === ELSE)
  n.choices = on ? [first, '选项2'] : []
  if (on && !n.ask) showExpression(n)
}

const resultMode = computed<'bool' | 'choices'>({
  get: () => (props.node.choices.length ? 'choices' : 'bool'),
  set: (v) => setChoices(props.node, v === 'choices'),
})

function renameChoice(n: ENode, i: number, input: HTMLInputElement) {
  const old = n.choices[i]
  const name = input.value.trim()
  if (name === old) return
  if (!name || name === ELSE || n.choices.includes(name)) {
    input.value = old
    return hub.notify(name ? `选项「${name}」不能用：重复了，或者是保留的名字` : '选项不能为空', true)
  }
  for (const e of doc.edges) if (e.from === n.id && e.branch === old) e.branch = name
  n.choices[i] = name
}
function addChoice(n: ENode) {
  let k = n.choices.length + 1
  while (n.choices.includes('选项' + k)) k++
  n.choices.push('选项' + k)
}
function removeChoice(n: ENode, i: number) {
  const [old] = n.choices.splice(i, 1)
  doc.edges = doc.edges.filter((e) => e.from !== n.id || e.branch !== old)
}

const testResult = ref<null | { matched: boolean; error?: string }>(null)
const testing = ref(false)
let testSeq = 0
watch([() => props.node.id, () => conditionOf(props.node), testEventId], () => {
  testSeq++
  testing.value = false
  testResult.value = null
})
async function test(n: ENode) {
  if (testing.value) return
  const id = testEventId.value || scopedEvents.value[0]?.id
  if (!id) return hub.notify('还没有可用于测试的事件', true)
  testEventId.value = id
  const seq = ++testSeq
  testing.value = true
  try {
    const res = (await hub.run(() => post('/rules/test', { condition: conditionOf(n), event_id: id }))) || null
    if (seq === testSeq) testResult.value = res
  } finally {
    if (seq === testSeq) testing.value = false
  }
}
</script>

<template>
  <PanelHead kind="condition" :title="`条件 · ${way.name}`" @remove="$emit('remove')" />
  <button
    class="input mb-3 flex w-full cursor-pointer items-center gap-2.5 text-left"
    title="换一种方式来判断"
    @click="rework"
  >
    <span class="icon-tile icon-tile-ok h-6 w-6 !rounded-md">
      <component :is="way.icon" :size="13" />
    </span>
    <span class="min-w-0 flex-1 truncate font-medium">{{ way.name }}</span>
    <span class="shrink-0 rounded-md bg-sunken px-2 py-0.5 text-[11px] font-medium text-mute">更换</span>
  </button>
  <p class="mb-3.5 text-xs leading-relaxed text-mute">
    <template v-if="node.choices.length">结果是哪个选项，就走哪个选项那一头接出去的节点；都不是就走「其他」。</template>
    <template v-else>成立时走「是」那一头接出去的节点，不成立时走「否」。</template>
    后面可以接动作，也可以再接条件。
  </p>

  <template v-if="node.ask">
    <p v-if="!specOf(node)" class="rounded-xl bg-warn-soft px-3 py-2 text-xs text-warn">
      判断它的接入已经不在了，点上面的「更换」另选一个。
    </p>
    <SchemaForm
      v-else
      :model-value="node.params || {}"
      :schema="judgeSchema"
      :variables="variablesFor(node)"
      :options-from="node.instance ? `/instances/${node.instance}/options?action=judge` : undefined"
      templated
      @update:model-value="node.params = $event"
    />
    <p v-if="specOf(node)" class="mt-2.5 text-xs leading-relaxed text-mute">
      把要判断的内容和标准写清楚。模型只会回答{{
        node.choices.length ? '下面的选项之一' : '是或否'
      }}，它的答案后面的节点可以用
      <code class="chip" v-text="`{{ steps.${node.id}.choice }}`" />
      引用。事件走到这个节点才会去问，每次问一回。
    </p>
  </template>
  <template v-else-if="node.builder.mode === 'builder'">
    <div class="space-y-2">
      <div
        v-for="(row, i) in node.builder.rows"
        :key="i"
        class="flex items-center gap-1.5"
        style="animation: item-in 0.22s var(--ease-glide)"
      >
        <span
          class="flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-sunken text-[11px] font-medium text-mute"
        >
          {{ i === 0 ? '当' : node.builder.join === 'and' ? '且' : '或' }}
        </span>
        <input
          v-if="typedField(row)"
          v-model="row.field"
          class="input min-w-0 flex-1 !py-1.5 font-mono text-xs"
          placeholder="payload.字段名"
        />
        <SelectMenu
          v-else
          size="xs"
          class="min-w-0 flex-1"
          aria-label="字段"
          :model-value="row.field"
          :options="[
            ...fieldHints.map((f) => ({ value: f, label: fieldLabel(f), title: f })),
            { value: OTHER, label: '其他字段…' },
          ]"
          @update:model-value="chooseField(row, $event)"
        />
        <SelectMenu
          v-model="row.op"
          size="xs"
          class="w-28 shrink-0"
          aria-label="比较方式"
          :options="operators.map((o) => ({ value: o.id, label: o.label }))"
        />
        <input
          v-if="!operators.find((o) => o.id === row.op)?.noValue"
          v-model="row.value"
          class="input min-w-0 flex-1 !py-1.5 text-xs"
          :placeholder="row.op === 'in' ? '用逗号分隔' : '值'"
        />
        <VarPicker
          v-if="!operators.find((o) => o.id === row.op)?.noValue && rowPickGroups(row.field)"
          :groups="rowPickGroups(row.field)!"
          :icon="History"
          compact
          title="从最近的里选"
          empty="还没有收到过消息。"
          @pick="applyRowPick(row, $event)"
        />
        <button class="btn btn-ghost btn-icon !h-7 !w-7" aria-label="删除这一行" @click="removeRow(node, i)">
          <Trash2 :size="13.5" />
        </button>
      </div>
    </div>
    <div class="mt-2.5 flex items-center gap-2.5">
      <button class="btn btn-sm" @click="node.builder.rows.push({ field: 'payload.text', op: 'contains', value: '' })">
        <Plus :size="13" />添加一行
      </button>
      <SelectMenu
        v-if="node.builder.rows.length > 1"
        v-model="node.builder.join"
        size="xs"
        class="w-32 shrink-0"
        aria-label="组合方式"
        :options="[
          { value: 'and', label: '全部满足' },
          { value: 'or', label: '满足任一' },
        ]"
      />
      <span v-if="!node.builder.rows.length" class="text-xs text-mute">一行都没有时总是成立。</span>
    </div>
  </template>
  <template v-else>
    <textarea
      v-model="node.expr"
      class="input font-mono text-xs leading-relaxed"
      rows="4"
      placeholder='payload.text contains "deploy" and actor.id in ["123", "456"]'
    />
    <p class="mt-1.5 text-xs leading-relaxed text-mute">
      expr 表达式。可用变量：payload、actor、conversation、type、source、raw，以及前面动作的输出 steps.&lt;标识&gt;。{{
        node.choices.length ? '它算出来的值和哪个选项一样，就走哪个选项。' : '留空表示总是成立。'
      }}
    </p>
  </template>

  <label class="label mt-5">结果分支</label>
  <SegmentedControl
    v-model="resultMode"
    :options="[
      { value: 'bool', label: '是 / 否' },
      { value: 'choices', label: '多个选项' },
    ]"
    compact
  />

  <template v-if="node.choices.length">
    <div class="mt-2.5 space-y-2">
      <div v-for="(c, i) in node.choices" :key="i" class="flex items-center gap-2">
        <input
          class="input min-w-0 flex-1 !py-1.5 text-xs"
          :value="c"
          aria-label="选项"
          @change="renameChoice(node, i, $event.target as HTMLInputElement)"
        />
        <button
          class="btn btn-ghost btn-icon !h-7 !w-7"
          aria-label="删除这个选项"
          :disabled="node.choices.length < 2"
          @click="removeChoice(node, i)"
        >
          <Trash2 :size="13.5" />
        </button>
      </div>
    </div>
    <button class="btn btn-sm mt-2" @click="addChoice(node)"><Plus :size="13" />添加选项</button>
    <p class="mt-1.5 text-xs text-mute">每个选项在节点右边有一个出口，另有一个「其他」。</p>
  </template>

  <TrialResult :step="trialStep(node.id)" :times="trialSteps(node.id).length" />

  <p v-if="node.ask || node.choices.length" class="mt-4 text-xs text-mute">
    用上面的「试运行」拿一个收到过的事件走一遍，看它在这里{{ node.ask ? '被判断成什么' : '走哪个选项' }}。
  </p>
  <div v-else class="mt-5 rounded-xl border border-line bg-sunken/45 p-3">
    <div class="label !mb-2">快速测试条件</div>
    <div class="flex items-center gap-2">
      <SelectMenu
        v-model="testEventId"
        size="xs"
        class="min-w-0 flex-1"
        aria-label="测试事件"
        :options="[
          { value: '', label: '用最近一个事件测试' },
          ...scopedEvents.map((e) => {
            const who = resolveEventActor(e, hub.labels)
            const whoText = who?.named ? `${who.display} · ` : ''
            return {
              value: e.id,
              label: `${clock(e.time)} · ${eventTitle(hub.plugins, e)} · ${whoText}${summarize(e).slice(0, 60)}`,
            }
          }),
        ]"
      />
      <button class="btn btn-sm shrink-0" :disabled="testing" @click="test(node)">
        {{ testing ? '测试中…' : '测试' }}
      </button>
      <Transition name="swap" mode="out-in">
        <span
          v-if="testResult"
          :key="testResult.error ? 'e' : testResult.matched ? 'y' : 'n'"
          class="pill shrink-0"
          :class="testResult.error ? 'pill-bad' : testResult.matched ? 'pill-ok' : 'pill-mute'"
        >
          <span class="dot !h-1.5 !w-1.5" :class="testResult.error ? 'bad' : testResult.matched ? 'ok' : ''" />
          {{ testResult.error ? '出错' : testResult.matched ? '是' : '否' }}
        </span>
      </Transition>
    </div>
    <p v-if="testResult?.error" class="mt-2 rounded-lg bg-bad-soft px-2.5 py-1.5 text-xs text-bad">
      {{ testResult.error }}
    </p>
  </div>
</template>
