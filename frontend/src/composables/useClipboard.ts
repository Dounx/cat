import { onBeforeUnmount, ref } from 'vue'
import { useHub } from '../hub'

export function useClipboard(resetMs = 1500) {
  const hub = useHub()
  const copied = ref('')
  let timer: ReturnType<typeof setTimeout> | undefined

  async function copy(text: string, key = text): Promise<boolean> {
    if (!text) return false
    try {
      await navigator.clipboard.writeText(text)
      copied.value = key
      clearTimeout(timer)
      timer = setTimeout(() => {
        if (copied.value === key) copied.value = ''
      }, resetMs)
      return true
    } catch {
      hub.notify('复制失败，请手动选择复制', true)
      return false
    }
  }

  onBeforeUnmount(() => clearTimeout(timer))

  return { copied, copy }
}
