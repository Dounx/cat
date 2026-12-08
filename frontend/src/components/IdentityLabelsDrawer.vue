<script setup lang="ts">
import { computed, ref } from 'vue'
import { MessageSquare, Search, Tag, Trash2, User, X } from 'lucide-vue-next'
import { useHub } from '../hub'
import { resolveActor, resolveConversation } from '../identities'
import type { IdentityLabel } from '../types'
import Drawer from './Drawer.vue'
import IdentityInlineEdit from './IdentityInlineEdit.vue'

const props = defineProps<{ source?: string }>()
const emit = defineEmits<{ close: [] }>()
const hub = useHub()

const query = ref('')
const deleting = ref<Record<string, boolean>>({})

const keyOf = (l: IdentityLabel) => `${l.source}\0${l.kind}\0${l.id}`

const title = computed(() =>
  props.source ? `会话与发送者备注 · ${hub.instanceName(props.source)}` : '会话与发送者备注',
)

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  return hub.labels.filter((l) => {
    if (props.source && l.source !== props.source) return false
    if (!q) return true
    const srcName = hub.instanceName(l.source)
    return [l.name, l.id, srcName, l.kind === 'conversation' ? '会话' : '发送者'].some((t) =>
      t.toLowerCase().includes(q),
    )
  })
})

const grouped = computed(() => {
  const bySource = new Map<string, IdentityLabel[]>()
  for (const l of filtered.value) {
    const list = bySource.get(l.source) || []
    list.push(l)
    bySource.set(l.source, list)
  }
  return [...bySource.entries()].map(([source, items]) => ({
    source,
    sourceName: hub.instanceName(source),
    items: items.map((l) => ({
      label: l,
      info:
        l.kind === 'conversation'
          ? resolveConversation(l.source, l.id, hub.labels, hub.events)
          : resolveActor(l.source, l.id, hub.labels, hub.events),
    })),
  }))
})

async function remove(l: IdentityLabel) {
  const k = keyOf(l)
  if (deleting.value[k]) return
  deleting.value = { ...deleting.value, [k]: true }
  try {
    await hub.deleteLabel(l.source, l.kind, l.id)
  } finally {
    const next = { ...deleting.value }
    delete next[k]
    deleting.value = next
  }
}
</script>

<template>
  <Drawer :title="title" @close="emit('close')">
    <p class="mb-4 text-xs leading-relaxed text-mute">
      为
      QQ、飞书、企业微信等只返回编号的会话和发送者设置好记的名字。备注会自动显示在「从最近的里选」、规则画布、事件记录以及
      AI 助手里。
    </p>

    <div v-if="hub.labels.length" class="relative mb-4">
      <Search :size="14" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-faint" />
      <input v-model="query" class="input !py-1.5 !pr-8 !pl-8.5 text-[13px]" placeholder="搜索备注名、ID 或接入…" />
      <button
        v-if="query"
        type="button"
        class="absolute top-1/2 right-1.5 inline-flex h-6 w-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-lg text-mute hover:bg-[var(--hover)] hover:text-ink"
        aria-label="清空搜索"
        @click="query = ''"
      >
        <X :size="12" />
      </button>
    </div>

    <div v-if="!grouped.length" class="card empty">
      <div class="empty-icon"><Tag :size="20" /></div>
      <p class="font-medium text-ink">{{ query.trim() ? '没有匹配的备注' : '还没有设置任何备注' }}</p>
      <p class="max-w-xs text-xs leading-relaxed text-mute">
        {{
          query.trim()
            ? '换个关键词试试。'
            : '在规则编辑器的「从最近的里选」、动作参数下方，或「记录」详情里，都可以直接给会话和发送者起名字。'
        }}
      </p>
    </div>

    <div v-else class="space-y-4">
      <section v-for="g in grouped" :key="g.source">
        <div v-if="!props.source" class="section-title mb-2 px-1">{{ g.sourceName }}</div>
        <div class="list">
          <div v-for="{ label: l, info } in g.items" :key="keyOf(l)" class="row flex items-center gap-3 px-3.5 py-2.5">
            <span class="icon-tile icon-tile-mute h-8 w-8 shrink-0 !rounded-lg">
              <MessageSquare v-if="l.kind === 'conversation'" :size="14" />
              <User v-else :size="14" />
            </span>
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-1.5">
                <span class="truncate text-sm font-medium text-ink">{{ l.name }}</span>
                <span class="chip !font-sans !text-[10.5px]">{{
                  info.kindText || (l.kind === 'conversation' ? '会话' : '发送者')
                }}</span>
              </div>
              <div class="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px] text-mute">
                <span class="truncate font-mono" :title="l.id">{{ info.shortId }}</span>
                <span v-if="info.lastText" class="truncate">· {{ info.lastText }}</span>
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-0.5">
              <IdentityInlineEdit
                :source="l.source"
                :kind="l.kind"
                :id="l.id"
                :current="l.name"
                :placeholder="info.shortId"
                button-text="编辑"
              />
              <button
                type="button"
                class="btn btn-ghost btn-danger btn-icon !h-7 !w-7"
                title="删除备注"
                aria-label="删除备注"
                :disabled="deleting[keyOf(l)]"
                @click="remove(l)"
              >
                <Trash2 :size="13.5" />
              </button>
            </div>
          </div>
        </div>
      </section>
    </div>
  </Drawer>
</template>
