<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { AlertTriangle, HelpCircle, X } from 'lucide-vue-next'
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
        class="scrim fixed inset-0 z-[70] flex items-center justify-center p-4"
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
          <header class="flex items-start justify-between gap-3 px-5 pt-5 pb-2.5">
            <div class="flex items-center gap-3">
              <span class="icon-tile h-9 w-9" :class="activeConfirm.danger ? 'icon-tile-bad' : 'icon-tile-accent'">
                <AlertTriangle v-if="activeConfirm.danger" :size="17" />
                <HelpCircle v-else :size="17" />
              </span>
              <h2 :id="titleId" class="text-[15.5px] font-semibold tracking-[-0.015em] text-ink">
                {{ activeConfirm.title }}
              </h2>
            </div>
            <button
              type="button"
              class="btn btn-ghost btn-icon -mt-1 -mr-1.5"
              aria-label="关闭"
              @click="resolveConfirm(false)"
            >
              <X :size="15" />
            </button>
          </header>
          <p
            v-if="activeConfirm.message"
            :id="descId"
            class="px-5 pb-5 text-[13.5px] leading-relaxed whitespace-pre-line text-mute"
          >
            {{ activeConfirm.message }}
          </p>
          <footer class="flex justify-end gap-2 border-t border-line bg-sunken/40 px-5 py-3">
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
