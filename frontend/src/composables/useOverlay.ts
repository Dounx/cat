import { nextTick, onBeforeUnmount, onMounted, watch, type Ref } from 'vue'

interface OverlayEntry {
  el: Ref<HTMLElement | null | undefined>
  onEscape: () => void
  trapFocus: boolean
  autoFocus: boolean
  restoreFocus: boolean
  prevFocus: HTMLElement | null
}

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), summary, [contenteditable]:not([contenteditable="false"]), [tabindex]:not([tabindex="-1"])'

const stack: OverlayEntry[] = []
let listening = false

function isHiddenInDetails(el: HTMLElement): boolean {
  let details = el.closest('details:not([open])')
  while (details) {
    const isDirectSummary =
      el.tagName === 'SUMMARY' && el.parentElement === details && details.querySelector(':scope > summary') === el
    if (!isDirectSummary) return true
    details = details.parentElement?.closest('details:not([open])') ?? null
  }
  return false
}

function visibleFocusables(root: HTMLElement): HTMLElement[] {
  return [...root.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => {
    if (isHiddenInDetails(el)) return false
    if (el.offsetParent === null && el !== document.activeElement) return false
    const style = getComputedStyle(el)
    return style.visibility !== 'hidden' && style.display !== 'none'
  })
}

function isInteractiveOverlay(entry: OverlayEntry): boolean {
  const el = entry.el.value
  if (!el || !el.isConnected) return false
  return getComputedStyle(el).pointerEvents !== 'none'
}

function topOverlay(): OverlayEntry | undefined {
  for (let i = stack.length - 1; i >= 0; i--) {
    if (isInteractiveOverlay(stack[i])) return stack[i]
  }
  return undefined
}

function topTrappedOverlay(): OverlayEntry | undefined {
  for (let i = stack.length - 1; i >= 0; i--) {
    if (stack[i].trapFocus && isInteractiveOverlay(stack[i])) return stack[i]
  }
  return undefined
}

export function hasBlockingOverlay(): boolean {
  return !!topTrappedOverlay()
}

function onGlobalKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  const top = topOverlay()
  if (!top) return
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopImmediatePropagation()
    top.onEscape()
    return
  }
  if (e.key !== 'Tab') return
  const trapped = topTrappedOverlay()
  if (!trapped) return
  const root = trapped.el.value
  if (!root) return
  const list = visibleFocusables(root)
  if (!list.length) {
    e.preventDefault()
    root.focus()
    return
  }
  const active = document.activeElement as HTMLElement | null
  const first = list[0]
  const last = list[list.length - 1]
  if (!active || !root.contains(active)) {
    e.preventDefault()
    ;(e.shiftKey ? last : first).focus()
  } else if (e.shiftKey && active === first) {
    e.preventDefault()
    last.focus()
  } else if (!e.shiftKey && active === last) {
    e.preventDefault()
    first.focus()
  }
}

function syncListener() {
  if (stack.length && !listening) {
    window.addEventListener('keydown', onGlobalKeydown, true)
    listening = true
  } else if (!stack.length && listening) {
    window.removeEventListener('keydown', onGlobalKeydown, true)
    listening = false
  }
}

export interface OverlayOptions {
  active?: Ref<boolean>
  trapFocus?: boolean
  autoFocus?: boolean
  restoreFocus?: boolean
}

export function useOverlay(el: Ref<HTMLElement | null | undefined>, onEscape: () => void, opts: OverlayOptions = {}) {
  const trapFocus = opts.trapFocus ?? true
  const autoFocus = opts.autoFocus ?? true
  const restoreFocus = opts.restoreFocus ?? true
  let entry: OverlayEntry | null = null

  function push() {
    if (entry) return
    const prevFocus = document.activeElement as HTMLElement | null
    entry = { el, onEscape, trapFocus, autoFocus, restoreFocus, prevFocus }
    stack.push(entry)
    syncListener()
    if (autoFocus) {
      void nextTick(() => {
        if (!entry) return
        const root = el.value
        if (!root) return
        if (document.activeElement && root.contains(document.activeElement)) return
        const target = root.querySelector<HTMLElement>('[autofocus]') || visibleFocusables(root)[0] || root
        target.focus({ preventScroll: true })
      })
    }
  }

  function pop() {
    if (!entry) return
    const removed = entry
    entry = null
    const i = stack.indexOf(removed)
    if (i >= 0) stack.splice(i, 1)
    syncListener()
    if (removed.restoreFocus && removed.prevFocus?.isConnected) {
      const target = removed.prevFocus
      void nextTick(() => {
        const current = topOverlay()
        if (!current || current.el.value?.contains(target)) {
          target.focus?.({ preventScroll: true })
        }
      })
    }
  }

  if (opts.active) {
    watch(
      opts.active,
      (on) => {
        if (on) push()
        else pop()
      },
      { immediate: true },
    )
  } else {
    onMounted(push)
  }
  onBeforeUnmount(pop)
}
