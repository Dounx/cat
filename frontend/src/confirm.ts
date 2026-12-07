import { ref } from 'vue'

export interface ConfirmOptions {
  title: string
  message?: string
  confirmText?: string
  cancelText?: string
  danger?: boolean
}

export interface ActiveConfirm extends ConfirmOptions {
  resolve: (ok: boolean) => void
}

export const activeConfirm = ref<ActiveConfirm | null>(null)

export function confirmAction(opts: ConfirmOptions): Promise<boolean> {
  if (activeConfirm.value) {
    activeConfirm.value.resolve(false)
  }
  return new Promise<boolean>((resolve) => {
    activeConfirm.value = { ...opts, resolve }
  })
}

export function resolveConfirm(ok: boolean) {
  const current = activeConfirm.value
  if (!current) return
  activeConfirm.value = null
  current.resolve(ok)
}
