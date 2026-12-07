<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { AlertTriangle, X } from 'lucide-vue-next'
import { activeConfirm, resolveConfirm } from '../confirm'
import { useOverlay } from '../composables/useOverlay'

const titleId = useId()
const descId = useId()
const panelEl = ref<HTMLElement | null>(null)
const cancelEl = ref<HTMLButtonElement | null>(null)
const confirmEl = ref<HTMLButtonElement | null>(null)
const active = computed(() => !!activeConfirm.value)

useOverlay(panelEl, () => resolveConfirm(false), { active, autoFocus: false })

watch(activeConfirm, async (next) => {
  if (!next) return
  await nextTick()
  if (next.danger) cancelEl.value?.focus()
  else confirmEl.value?.focus()
})
</script>

<template>
  <Teleport to="body">
    <Transition name="modal">
      <div
        v-if="activeConfirm"
        class="scrim fixed inset-0 z-[60] flex items-center justify-center p-4"
        @click.self="resolveConfirm(false)"
      >
        <section
          ref="panelEl"
          role="alertdialog"
          aria-modal="true"
          :aria-labelledby="titleId"
          :aria-describedby="activeConfirm.message ? descId : undefined"
          class="pop flex w-full max-w-sm flex-col overflow-hidden"
        >
          <header class="flex items-start justify-between gap-3 px-5 pt-4 pb-2">
            <div class="flex items-center gap-2.5">
              <span
                v-if="activeConfirm.danger"
                class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-bad/12 text-bad"
              >
                <AlertTriangle :size="15" />
              </span>
              <h2 :id="titleId" class="text-[15px] font-semibold text-ink">{{ activeConfirm.title }}</h2>
            </div>
            <button
              type="button"
              class="btn btn-ghost -mt-1 -mr-1.5 px-1.5"
              aria-label="关闭"
              @click="resolveConfirm(false)"
            >
              <X :size="15" />
            </button>
          </header>
          <p
            v-if="activeConfirm.message"
            :id="descId"
            class="px-5 pb-4 text-sm leading-relaxed whitespace-pre-line text-mute"
          >
            {{ activeConfirm.message }}
          </p>
          <footer class="flex justify-end gap-2 border-t border-line px-5 py-3">
            <button ref="cancelEl" type="button" class="btn" @click="resolveConfirm(false)">
              {{ activeConfirm.cancelText || '取消' }}
            </button>
            <button
              ref="confirmEl"
              type="button"
              class="btn"
              :class="activeConfirm.danger ? 'btn-danger-solid' : 'btn-primary'"
              @click="resolveConfirm(true)"
            >
              {{ activeConfirm.confirmText || '确定' }}
            </button>
          </footer>
        </section>
      </div>
    </Transition>
  </Teleport>
</template>
