import { nextTick, onScopeDispose, reactive, watch } from 'vue'

const KEPT = 200
const SETTLE_MS = 250

export function useHistory(doc: object, restored: () => void = () => {}) {
  let last = JSON.stringify(doc)
  const saved = last
  const past: string[] = []
  const future: string[] = []
  const state = reactive({ undo: false, redo: false, dirty: false })
  let restoring = false
  let timer: ReturnType<typeof setTimeout> | undefined

  function settle() {
    clearTimeout(timer)
    const now = JSON.stringify(doc)
    if (now !== last) {
      past.push(last)
      if (past.length > KEPT) past.shift()
      future.length = 0
      last = now
    }
    Object.assign(state, { undo: past.length > 0, redo: future.length > 0, dirty: last !== saved })
  }
  watch(
    doc,
    () => {
      if (restoring) return
      clearTimeout(timer)
      timer = setTimeout(settle, SETTLE_MS)
    },
    { deep: true },
  )
  function restore(snapshot: string) {
    restoring = true
    Object.assign(doc, JSON.parse(snapshot))
    last = snapshot
    restored()
    nextTick(() => {
      restoring = false
      settle()
    })
  }
  function undo() {
    settle()
    if (!past.length) return
    future.push(last)
    restore(past.pop()!)
  }
  function redo() {
    settle()
    if (!future.length) return
    past.push(last)
    restore(future.pop()!)
  }
  onScopeDispose(() => clearTimeout(timer))

  return { state, settle, undo, redo }
}
