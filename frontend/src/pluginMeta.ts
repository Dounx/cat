import type { Component } from 'vue'
import {
  Bell,
  Bot,
  Cable,
  Cat,
  Clock,
  Database,
  Globe,
  Layers,
  MessageSquare,
  Play,
  Radar,
  Reply,
  ShieldCheck,
  Terminal,
  Timer,
  Webhook,
  Wrench,
} from 'lucide-vue-next'
import type { Plugin } from './types'

export const pluginIconMap: Record<string, Component> = {
  bell: Bell,
  cable: Cable,
  cat: Cat,
  clock: Clock,
  database: Database,
  globe: Globe,
  layers: Layers,
  'shield-check': ShieldCheck,
  terminal: Terminal,
  timer: Timer,
  webhook: Webhook,
}

export const categoryMeta: Record<Plugin['category'], { label: string; icon: Component; tile: string; pill: string }> =
  {
    channel: { label: '渠道', icon: MessageSquare, tile: 'icon-tile-accent', pill: 'pill-accent' },
    monitor: { label: '监控', icon: Radar, tile: 'icon-tile-warn', pill: 'pill-warn' },
    processor: { label: 'AI', icon: Bot, tile: 'icon-tile-ai', pill: 'pill-ai' },
  }

export function iconForPlugin(p?: Plugin): Component {
  if (!p) return Play
  if (p.icon && pluginIconMap[p.icon]) return pluginIconMap[p.icon]
  if (p.singleton) return Wrench
  return categoryMeta[p.category]?.icon || Play
}

export function tileForPlugin(p?: Plugin): string {
  if (!p) return 'icon-tile-mute'
  if (p.singleton) return 'icon-tile-mute'
  return categoryMeta[p.category]?.tile || 'icon-tile-accent'
}

export function iconForTarget(instance: string, plugin?: Plugin): Component {
  if (instance === '$source') return Reply
  return iconForPlugin(plugin)
}
