<script setup lang="ts">
import { Filter, Play, Trash2, X, Zap } from 'lucide-vue-next'
import { useEditor } from '../../editor/context'

withDefaults(defineProps<{ title: string; kind?: 'trigger' | 'condition' | 'action'; removable?: boolean }>(), {
  removable: true,
})
defineEmits<{ remove: [] }>()
const { sel } = useEditor()

const kindBadge = {
  trigger: { icon: Zap, cls: 'icon-tile-warn' },
  condition: { icon: Filter, cls: 'icon-tile-ok' },
  action: { icon: Play, cls: 'icon-tile-accent' },
}
</script>

<template>
  <div class="mb-4 flex items-center gap-2 border-b border-line pb-3">
    <span v-if="kind" class="icon-tile h-7 w-7 !rounded-lg" :class="kindBadge[kind].cls">
      <component :is="kindBadge[kind].icon" :size="14" />
    </span>
    <h3 class="mr-auto truncate text-[14.5px] font-semibold tracking-[-0.015em] text-ink">{{ title }}</h3>
    <slot />
    <button
      v-if="removable"
      class="btn btn-ghost btn-danger btn-icon !h-7 !w-7"
      title="删除节点（Del）"
      aria-label="删除节点"
      @click="$emit('remove')"
    >
      <Trash2 :size="14" />
    </button>
    <button class="btn btn-ghost btn-icon !h-7 !w-7" title="收起（Esc）" aria-label="收起" @click="sel = null">
      <X :size="14" />
    </button>
  </div>
</template>
