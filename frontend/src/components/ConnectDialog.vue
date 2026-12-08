<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { X } from 'lucide-vue-next'
import { useHub } from '../hub'
import { post } from '../api'
import type { Instance, Plugin } from '../types'
import { useOverlay } from '../composables/useOverlay'
import { iconForPlugin, tileForPlugin } from '../pluginMeta'
import SchemaForm, { type Picks } from './SchemaForm.vue'
import SetupWizard from './SetupWizard.vue'

const props = defineProps<{ plugin: Plugin; okText?: string; picks?: Picks }>()
const emit = defineEmits<{ done: [instanceId: string]; close: [] }>()
const hub = useHub()

const panelEl = ref<HTMLElement | null>(null)
const titleId = useId()
const isForm = computed(() => !props.plugin.setup)
useOverlay(panelEl, () => emit('close'), { active: isForm })

const name = ref(props.plugin.name)
const config = ref<Record<string, any>>({})
const before = hub.instances.map((i) => i.id)
const submitting = ref(false)

async function create() {
  if (submitting.value) return
  submitting.value = true
  try {
    const made = await hub.run(
      () =>
        post<Instance>('/instances', {
          plugin: props.plugin.id,
          name: name.value,
          enabled: true,
          config: config.value,
        }),
      `已接入 ${name.value}`,
    )
    if (!made) return
    await hub.reloadInstances()
    emit('done', made.id)
  } finally {
    submitting.value = false
  }
}
async function wizardClosed() {
  await hub.reloadInstances()
  const id = hub.instances.find((i) => i.plugin === props.plugin.id && !before.includes(i.id))?.id
  if (id) emit('done', id)
  else emit('close')
}
</script>

<template>
  <SetupWizard v-if="plugin.setup" :plugin="plugin" @close="wizardClosed" />
  <div v-else class="scrim fixed inset-0 z-50 flex items-center justify-center p-4" @click.self="emit('close')">
    <section
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
      class="pop flex max-h-[88vh] w-full max-w-md flex-col overflow-hidden outline-none"
    >
      <header class="flex items-center justify-between border-b border-line px-5 py-3.5">
        <div class="flex items-center gap-2.5">
          <span class="icon-tile h-7 w-7 !rounded-lg" :class="tileForPlugin(plugin)">
            <component :is="iconForPlugin(plugin)" :size="14" />
          </span>
          <h2 :id="titleId" class="text-[15.5px] font-semibold tracking-[-0.015em]">接入 {{ plugin.name }}</h2>
        </div>
        <button class="btn btn-ghost btn-icon" aria-label="关闭" @click="emit('close')"><X :size="16" /></button>
      </header>
      <div class="flex-1 space-y-3.5 overflow-y-auto p-5">
        <p v-if="plugin.description" class="text-sm leading-relaxed text-mute">{{ plugin.description }}</p>
        <div><label class="label">名称</label><input v-model="name" class="input" autofocus /></div>
        <SchemaForm v-model="config" :schema="plugin.config_schema" :picks="picks" />
      </div>
      <footer class="flex justify-end gap-2 border-t border-line bg-sunken/35 px-5 py-3">
        <button class="btn" @click="emit('close')">取消</button>
        <button class="btn btn-primary" :disabled="submitting" @click="create">
          {{ submitting ? '接入中…' : okText || '接入' }}
        </button>
      </footer>
    </section>
  </div>
</template>
