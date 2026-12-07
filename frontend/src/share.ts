import type { GraphNode, Instance, Plugin, Rule } from './types'

export const SHARE_FORMAT = 'cat-rule'
const SOURCE = '$source'

export interface Shared {
  format: typeof SHARE_FORMAT
  version: 1
  name: string
  graph: NonNullable<Rule['graph']>
  uses: Record<string, { plugin: string; name: string }>
}

const namedBy = (n: GraphNode) => [...(n.sources || []), n.instance].filter((id) => id && id !== SOURCE)

export function exportRule(rule: Rule, instances: Instance[]): Shared {
  if (!rule.graph) throw new Error('这条规则还是旧的写法，先在编辑器里打开并保存一次')
  const uses: Shared['uses'] = {}
  for (const n of rule.graph.nodes)
    for (const id of namedBy(n)) {
      const inst = instances.find((i) => i.id === id)
      if (inst) uses[id] = { plugin: inst.plugin, name: inst.name }
    }
  return { format: SHARE_FORMAT, version: 1, name: rule.name, graph: rule.graph, uses }
}

export function parseShared(text: string): Shared {
  let data: any
  try {
    data = JSON.parse(text)
  } catch {
    throw new Error('这不是一段 JSON，要粘贴导出的规则的全部内容')
  }
  if (data?.format !== SHARE_FORMAT || !Array.isArray(data.graph?.nodes) || !Array.isArray(data.graph?.edges))
    throw new Error('这不是 Cat 导出的规则')
  if (data.version !== 1) throw new Error('这条规则是更新版本的 Cat 导出的，这一版读不了')
  return { ...data, name: String(data.name || ''), uses: data.uses || {} }
}

export interface Need {
  id: string
  plugin: string
  name: string
  fits: Instance[]
  installed?: Plugin
}

export function needsOf(shared: Shared, instances: Instance[], plugins: Plugin[]): Need[] {
  const given = (id: string, plugin: string) => {
    const p = plugins.find((p) => p.id === plugin)
    return id === plugin && !!p && (!!p.singleton || !!p.default_instance) && instances.some((i) => i.id === id)
  }
  return Object.entries(shared.uses)
    .filter(([id, u]) => !given(id, u.plugin))
    .map(([id, u]) => ({
      id,
      plugin: u.plugin,
      name: u.name,
      fits: instances.filter((i) => i.plugin === u.plugin),
      installed: plugins.find((p) => p.id === u.plugin),
    }))
}

export function suggest(needs: Need[]): Record<string, string> {
  const chosen: Record<string, string> = {}
  for (const n of needs)
    chosen[n.id] = (n.fits.find((i) => i.id === n.id) || (n.fits.length === 1 ? n.fits[0] : undefined))?.id || ''
  return chosen
}

export function importRule(shared: Shared, chosen: Record<string, string>): Rule {
  const swap = (id: string) => chosen[id] || id
  const nodes = shared.graph.nodes.map((n) => ({
    ...n,
    instance: n.instance ? swap(n.instance) : n.instance,
    ...(n.sources ? { sources: n.sources.map(swap) } : {}),
  }))
  return {
    id: '',
    name: shared.name,
    enabled: true,
    sources: [],
    types: [],
    condition: '',
    steps: [],
    graph: { nodes, edges: shared.graph.edges },
  }
}

export const fileName = (name: string) =>
  (name.replace(/[\\/:*?"<>|\s]+/g, '-').replace(/^-+|-+$/g, '') || 'rule') + '.cat-rule.json'
