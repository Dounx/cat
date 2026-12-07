import type { Run } from './types'

export const runStatusText: Record<string, string> = {
  ok: '成功',
  error: '失败',
  running: '运行中',
  interrupted: '被打断',
  cancelled: '已停止',
}

export const runStatusDot: Record<string, string> = {
  ok: 'ok',
  error: 'bad',
  running: 'warn',
  interrupted: 'bad',
  cancelled: '',
}

export function resumedLabel(r: Run): string {
  const first = r.steps?.[0]
  if (first?.instance === 'delay') return '延时后接着运行'
  if (first?.instance === 'approval') return '人工确认后接着运行'
  if (first?.instance === 'collect') return '攒够后接着运行'
  return '恢复后接着运行'
}

export function runDuration(r: Run): string {
  if (!r.finished_at) return ''
  const ms = new Date(r.finished_at).getTime() - new Date(r.started_at).getTime()
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1048576) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1048576).toFixed(1)} MB`
}

export function blobURL(rel: string): string {
  return `/api/blobs/${String(rel).split('/').map(encodeURIComponent).join('/')}`
}
