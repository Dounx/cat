import type { Plugin } from './types'

export function ingressActive(plugin: Plugin | undefined, config?: Record<string, unknown>): boolean {
  if (!plugin?.ingress) return false
  if (!plugin.ingress_when) return true
  const value = config?.[plugin.ingress_when]
  if (typeof value === 'string') return value.trim().length > 0
  if (typeof value === 'boolean') return value
  return value !== undefined && value !== null
}

export function isLocalHostname(hostname: string): boolean {
  return /^(localhost|127\.\d+\.\d+\.\d+|\[::1\]|::1|.*\.localhost)$/i.test(hostname)
}

export function ingressURL(base: string, instanceId: string): string {
  return `${base}/ingress/${instanceId}`
}
