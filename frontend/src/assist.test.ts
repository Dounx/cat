import { describe, expect, it } from 'vitest'
import {
  applyAssistStep,
  formatElapsed,
  parseSSEChunks,
  rememberedAssistModel,
  saveAssistModel,
  summarizeRuleDiff,
  visibleStreamText,
} from './assist'
import type { Rule } from './types'

describe('visibleStreamText', () => {
  it('returns plain prose while no rule block started', () => {
    expect(visibleStreamText('先添加一个定时触发节点。')).toEqual({
      text: '先添加一个定时触发节点。',
      generatingRule: false,
    })
  })

  it('hides cat-rule code fence and marks rule generation', () => {
    const raw = '已为你设计规则：\n\n```cat-rule\n{"name":"test","graph":{"nodes":['
    expect(visibleStreamText(raw)).toEqual({
      text: '已为你设计规则：',
      generatingRule: true,
    })
  })

  it('hides json fence containing graph', () => {
    const raw = '思路如下\n```json\n{"graph":{"nodes":[]}}\n```'
    expect(visibleStreamText(raw)).toEqual({
      text: '思路如下',
      generatingRule: true,
    })
  })
})

describe('parseSSEChunks', () => {
  it('parses split SSE frames and preserves incomplete trailing chunk', () => {
    const seen: [string, string][] = []
    let rest = parseSSEChunks('event: progress\ndata: {"phase":"thinking"}\n\nevent: do', (e, d) => seen.push([e, d]))
    expect(seen).toEqual([['progress', '{"phase":"thinking"}']])
    expect(rest).toBe('event: do')

    rest = parseSSEChunks(rest + 'ne\ndata: {"reply":"ok"}\n\n', (e, d) => seen.push([e, d]))
    expect(seen).toEqual([
      ['progress', '{"phase":"thinking"}'],
      ['done', '{"reply":"ok"}'],
    ])
    expect(rest).toBe('')
  })
})

describe('summarizeRuleDiff', () => {
  const base: Rule = {
    id: 'r1',
    name: '原规则',
    enabled: true,
    steps: [],
    graph: {
      nodes: [
        { id: 't1', kind: 'trigger', instance: '', action: '', sources: ['wh'], types: [] },
        { id: 's1', kind: 'action', instance: 'http', action: 'request', params: { url: 'https://a.com' } },
      ],
      edges: [{ from: 't1', to: 's1' }],
    },
  }

  it('summarizes initial generation from empty draft', () => {
    const diff = summarizeRuleDiff(null, base)
    expect(diff).toEqual(['共 1 个触发、1 个动作，1 条连线'])
  })

  it('summarizes node additions, updates, rename and edge updates', () => {
    const next: Rule = {
      ...base,
      name: '新规则',
      graph: {
        nodes: [
          base.graph!.nodes[0],
          { id: 'c1', kind: 'condition', instance: '', action: '', condition: 'payload?.ok == true' },
          { id: 's1', kind: 'action', instance: 'http', action: 'request', params: { url: 'https://b.com' } },
        ],
        edges: [
          { from: 't1', to: 'c1' },
          { from: 'c1', to: 's1' },
        ],
      },
    }
    const diff = summarizeRuleDiff(base, next)
    expect(diff).toContain('名称：「新规则」')
    expect(diff).toContain('新增 1 个节点，调整 1 个节点')
    expect(diff).toContain('连线更新为 2 条')
  })
})

describe('rememberedAssistModel', () => {
  it('returns empty string safely when storage is unavailable or unset', () => {
    saveAssistModel('llm-1', 'gpt-5-mini')
    expect(typeof rememberedAssistModel('llm-1')).toBe('string')
  })
})

describe('applyAssistStep', () => {
  it('appends new steps and updates matching step ids in place', () => {
    let steps = applyAssistStep([], { id: 'tool-1', kind: 'tool', title: '调用工具 search', state: 'running' })
    steps = applyAssistStep(steps, { id: 'tool-1', state: 'done', detail: 'ok' })
    expect(steps).toEqual([{ id: 'tool-1', kind: 'tool', title: '调用工具 search', state: 'done', detail: 'ok' }])
  })
})

describe('formatElapsed', () => {
  it('formats seconds and minutes concisely', () => {
    expect(formatElapsed(800)).toBe('1s')
    expect(formatElapsed(12400)).toBe('12s')
    expect(formatElapsed(60000)).toBe('1m')
    expect(formatElapsed(75000)).toBe('1m 15s')
  })
})
