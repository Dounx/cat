import { describe, expect, it } from 'vitest'
import { ingressActive, ingressURL, isLocalHostname } from './ingress'
import type { Plugin } from './types'

const makePlugin = (overrides: Partial<Plugin> = {}): Plugin => ({
  id: 'demo',
  name: 'Demo',
  version: '0.1.0',
  category: 'channel',
  capabilities: ['source'],
  builtin: false,
  ...overrides,
})

describe('ingressActive', () => {
  it('returns false when plugin is missing or has no ingress', () => {
    expect(ingressActive(undefined, {})).toBe(false)
    expect(ingressActive(makePlugin({ ingress: false }), {})).toBe(false)
    expect(ingressActive(makePlugin(), {})).toBe(false)
  })

  it('returns true for unconditional ingress plugins', () => {
    const p = makePlugin({ ingress: true })
    expect(ingressActive(p)).toBe(true)
    expect(ingressActive(p, {})).toBe(true)
  })

  it('requires non-empty value for ingress_when string fields', () => {
    const p = makePlugin({ ingress: true, ingress_when: 'webhook_secret' })
    expect(ingressActive(p)).toBe(false)
    expect(ingressActive(p, {})).toBe(false)
    expect(ingressActive(p, { webhook_secret: '' })).toBe(false)
    expect(ingressActive(p, { webhook_secret: '   ' })).toBe(false)
    expect(ingressActive(p, { webhook_secret: '••••••••' })).toBe(true)
    expect(ingressActive(p, { webhook_secret: 'my-secret' })).toBe(true)
  })

  it('handles boolean ingress_when fields', () => {
    const p = makePlugin({ ingress: true, ingress_when: 'enable_webhook' })
    expect(ingressActive(p, { enable_webhook: false })).toBe(false)
    expect(ingressActive(p, { enable_webhook: true })).toBe(true)
  })
})

describe('isLocalHostname', () => {
  it('detects loopback hostnames', () => {
    expect(isLocalHostname('127.0.0.1')).toBe(true)
    expect(isLocalHostname('127.0.1.1')).toBe(true)
    expect(isLocalHostname('localhost')).toBe(true)
    expect(isLocalHostname('app.localhost')).toBe(true)
    expect(isLocalHostname('[::1]')).toBe(true)
    expect(isLocalHostname('::1')).toBe(true)
  })

  it('does not treat public or LAN hosts as loopback', () => {
    expect(isLocalHostname('cat.example.com')).toBe(false)
    expect(isLocalHostname('192.168.1.10')).toBe(false)
  })
})

describe('ingressURL', () => {
  it('joins base and instance id', () => {
    expect(ingressURL('https://cat.example.com', 'wh-1')).toBe('https://cat.example.com/ingress/wh-1')
  })
})
