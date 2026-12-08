<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch, type Component } from 'vue'
import { AlertCircle, Check, Map as MapIcon, Maximize, Minus, Plus, Trash2 } from 'lucide-vue-next'
import { ELSE, NODE_H as H, NODE_W as W, edgeKey } from '../graph'
import type { GraphEdge } from '../types'

export interface CanvasNode {
  id: string
  kind: 'trigger' | 'condition' | 'action'
  x: number
  y: number
  icon: Component
  label: string
  title: string
  sub?: string
  outs?: { branch: string; label?: string }[]
  bad?: boolean
  state?: 'ok' | 'bad' | 'dry'
  badge?: string
  dim?: boolean
}
export interface Point {
  x: number
  y: number
}

const props = defineProps<{
  nodes: CanvasNode[]
  edges: GraphEdge[]
  selected: string | null
  padRight?: number
  lit?: Set<string>
  readonly?: boolean
}>()
const emit = defineEmits<{
  select: [id: string | null]
  move: [id: string, x: number, y: number]
  connect: [from: string, branch: string, to: string]
  spawn: [from: string, branch: string, at: Point, e: PointerEvent]
  menu: [target: { node?: string; edge?: string } | null, at: Point, e: MouseEvent]
  removeEdge: [key: string]
}>()

const root = ref<HTMLElement>()
const markerId = `wire-tip-${useId()}`
const markerLitId = `wire-tip-lit-${useId()}`
const view = reactive({ x: 0, y: 0, k: 1 })
const MIN = 0.3
const MAX = 2
const gliding = ref(false)
const showMini = ref(false)
const canvasSize = reactive({ w: 800, h: 600 })
let glideTimer: number | undefined
let ro: ResizeObserver | null = null

const visualPos = reactive<Record<string, Point>>({})
let tweenRaf = 0
let tweenSeq = 0

function reducedMotion() {
  if (typeof window === 'undefined') return true
  if (document.documentElement.dataset.motion === 'reduced') return true
  return window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false
}

function posOf(n: CanvasNode): Point {
  return visualPos[n.id] || { x: n.x, y: n.y }
}

function stopTween() {
  tweenSeq++
  if (tweenRaf) {
    cancelAnimationFrame(tweenRaf)
    tweenRaf = 0
  }
  for (const k of Object.keys(visualPos)) delete visualPos[k]
}

function animateFrom(snapshot: Record<string, Point>) {
  stopTween()
  if (reducedMotion()) return
  const seq = tweenSeq
  for (const [id, pt] of Object.entries(snapshot)) {
    visualPos[id] = { x: pt.x, y: pt.y }
  }
  void nextTick(() => {
    if (seq !== tweenSeq) return
    const targets = props.nodes.map((n) => ({
      id: n.id,
      from: snapshot[n.id] || { x: n.x, y: n.y },
      to: { x: n.x, y: n.y },
    }))
    const movedAny = targets.some((t) => Math.abs(t.from.x - t.to.x) > 0.5 || Math.abs(t.from.y - t.to.y) > 0.5)
    if (!movedAny) {
      for (const k of Object.keys(visualPos)) delete visualPos[k]
      return
    }
    const duration = 300
    const started = performance.now()
    const step = (now: number) => {
      if (seq !== tweenSeq) return
      const p = Math.min(1, (now - started) / duration)
      const eased = 1 - Math.pow(1 - p, 3)
      for (const t of targets) {
        visualPos[t.id] = {
          x: t.from.x + (t.to.x - t.from.x) * eased,
          y: t.from.y + (t.to.y - t.from.y) * eased,
        }
      }
      if (p < 1) {
        tweenRaf = requestAnimationFrame(step)
      } else {
        tweenRaf = 0
        for (const k of Object.keys(visualPos)) delete visualPos[k]
      }
    }
    tweenRaf = requestAnimationFrame(step)
  })
}

function startGlide() {
  gliding.value = true
  clearTimeout(glideTimer)
  glideTimer = window.setTimeout(() => {
    gliding.value = false
  }, 260)
}
function stopGlide() {
  if (!gliding.value) return
  clearTimeout(glideTimer)
  gliding.value = false
}

const outsOf = (n: CanvasNode) => (n.outs?.length ? n.outs : [{ branch: '' }])
const heightOf = (n: CanvasNode) => Math.max(H, outsOf(n).length * 22 + 18)
function ports(n: CanvasNode): { branch: string; y: number; label?: string }[] {
  const outs = outsOf(n)
  const gap = outs.length === 2 ? 26 : 22
  return outs.map((o, i) => ({ ...o, y: heightOf(n) / 2 + (i - (outs.length - 1) / 2) * gap }))
}
const byId = computed(() => new Map(props.nodes.map((n) => [n.id, n])))

function curve(a: Point, b: Point): string {
  const bend = Math.max(40, Math.abs(b.x - a.x) / 2)
  return `M ${a.x} ${a.y} C ${a.x + bend} ${a.y}, ${b.x - bend} ${b.y}, ${b.x} ${b.y}`
}
function around(a: Point, b: Point, under: number): string {
  const r = 44
  return (
    `M ${a.x} ${a.y} C ${a.x + r} ${a.y}, ${a.x + r} ${under}, ${a.x} ${under} ` +
    `L ${b.x} ${under} C ${b.x - r} ${under}, ${b.x - r} ${b.y}, ${b.x} ${b.y}`
  )
}
const wires = computed(() =>
  props.edges.flatMap((e) => {
    const from = byId.value.get(e.from)
    const to = byId.value.get(e.to)
    if (!from || !to) return []
    const fp = posOf(from)
    const tp = posOf(to)
    const port = ports(from).find((p) => p.branch === (e.branch || '')) || ports(from)[0]
    const a = { x: fp.x + W, y: fp.y + port.y }
    const b = { x: tp.x - 3, y: tp.y + heightOf(to) / 2 }
    const under = Math.max(fp.y + heightOf(from), tp.y + heightOf(to)) + 32
    const loopback = b.x < a.x + 24
    const mid = loopback ? { x: (a.x + b.x) / 2, y: under } : { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
    return [
      {
        key: edgeKey(e),
        d: loopback ? around(a, b, under) : curve(a, b),
        no: e.branch === ELSE,
        loopback,
        mid,
      },
    ]
  }),
)

const selectedWire = computed(() =>
  !props.readonly && props.selected ? wires.value.find((w) => w.key === props.selected) || null : null,
)

function point(e: { clientX: number; clientY: number }): Point {
  const r = root.value!.getBoundingClientRect()
  return { x: (e.clientX - r.left - view.x) / view.k, y: (e.clientY - r.top - view.y) / view.k }
}

const pulling = ref<null | { from: string; branch: string; a: Point; b: Point }>(null)
const hoverTarget = ref('')
const dragging = ref('')
const busy = ref(false)
let gesture: null | { move: (e: PointerEvent) => void; up: (e: PointerEvent, moved: boolean) => void } = null
let start = { x: 0, y: 0 }
let moved = false

function clearPointerListeners() {
  window.removeEventListener('pointermove', onMove)
  window.removeEventListener('pointerup', onUp)
  window.removeEventListener('pointercancel', onCancel)
  window.removeEventListener('blur', onCancel)
}
function begin(e: PointerEvent, g: NonNullable<typeof gesture>) {
  if (e.button !== 0) return
  stopGlide()
  stopTween()
  gesture = g
  busy.value = true
  start = { x: e.clientX, y: e.clientY }
  moved = false
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onCancel)
  window.addEventListener('blur', onCancel)
}
function onMove(e: PointerEvent) {
  if (!moved && Math.hypot(e.clientX - start.x, e.clientY - start.y) < 4) return
  moved = true
  gesture?.move(e)
}
function onUp(e: PointerEvent) {
  clearPointerListeners()
  const g = gesture
  gesture = null
  busy.value = false
  g?.up(e, moved)
}
function onCancel() {
  clearPointerListeners()
  gesture = null
  busy.value = false
  dragging.value = ''
  pulling.value = null
  hoverTarget.value = ''
}

function downNode(e: PointerEvent, n: CanvasNode) {
  if (props.readonly)
    return begin(e, {
      move() {},
      up(_, wasMoved) {
        if (!wasMoved) emit('select', n.id)
      },
    })
  const grab = point(e)
  const off = { x: grab.x - n.x, y: grab.y - n.y }
  begin(e, {
    move(ev) {
      dragging.value = n.id
      const p = point(ev)
      emit('move', n.id, Math.round(p.x - off.x), Math.round(p.y - off.y))
    },
    up(_, wasMoved) {
      dragging.value = ''
      if (!wasMoved) emit('select', n.id)
    },
  })
}
function downPort(e: PointerEvent, n: CanvasNode, port: { branch: string; y: number }) {
  const np = posOf(n)
  const a = { x: np.x + W, y: np.y + port.y }
  begin(e, {
    move(ev) {
      const over = document.elementFromPoint(ev.clientX, ev.clientY)?.closest<HTMLElement>('[data-node]')
      const to = over?.dataset.node
      const target = to && to !== n.id ? byId.value.get(to) : undefined
      hoverTarget.value = target ? target.id : ''
      const tp = target ? posOf(target) : null
      const b = target && tp ? { x: tp.x - 3, y: tp.y + heightOf(target) / 2 } : point(ev)
      pulling.value = { from: n.id, branch: port.branch, a, b }
    },
    up(ev, wasMoved) {
      pulling.value = null
      hoverTarget.value = ''
      if (!wasMoved) return emit('spawn', n.id, port.branch, { x: n.x + W + 88, y: n.y + port.y - H / 2 }, ev)
      const over = document.elementFromPoint(ev.clientX, ev.clientY)?.closest<HTMLElement>('[data-node]')
      const to = over?.dataset.node
      const p = point(ev)
      if (to && to !== n.id) emit('connect', n.id, port.branch, to)
      else if (!over && !document.elementFromPoint(ev.clientX, ev.clientY)?.closest('.node'))
        emit('spawn', n.id, port.branch, { x: p.x, y: p.y - H / 2 }, ev)
    },
  })
}
function downBlank(e: PointerEvent) {
  const from = { x: view.x, y: view.y }
  begin(e, {
    move(ev) {
      view.x = from.x + ev.clientX - start.x
      view.y = from.y + ev.clientY - start.y
    },
    up(_, wasMoved) {
      if (!wasMoved) emit('select', null)
    },
  })
}

function zoomAt(k: number, cx: number, cy: number) {
  k = Math.min(MAX, Math.max(MIN, k))
  view.x = cx - ((cx - view.x) / view.k) * k
  view.y = cy - ((cy - view.y) / view.k) * k
  view.k = k
}
function onWheel(e: WheelEvent) {
  stopGlide()
  const r = root.value!.getBoundingClientRect()
  if (e.ctrlKey || e.metaKey) {
    let dy = e.deltaY
    if (e.deltaMode === 1) dy *= 16
    else if (e.deltaMode === 2) dy *= 100
    const clamped = Math.max(-40, Math.min(40, dy))
    zoomAt(view.k * Math.exp(-clamped * 0.006), e.clientX - r.left, e.clientY - r.top)
  } else {
    view.x -= e.deltaX
    view.y -= e.deltaY
  }
}
function usableWidth(total: number): number {
  return Math.max(120, total - (props.padRight || 0))
}
function zoom(factor: number) {
  const el = root.value!
  startGlide()
  zoomAt(view.k * factor, usableWidth(el.clientWidth) / 2, el.clientHeight / 2)
}
function fit(animate = true) {
  const el = root.value
  if (!el || !props.nodes.length) return
  if (animate) startGlide()
  const pad = 64
  const w = Math.max(200, el.clientWidth - (props.padRight || 0))
  const h = el.clientHeight
  const x0 = Math.min(...props.nodes.map((n) => n.x))
  const y0 = Math.min(...props.nodes.map((n) => n.y))
  const x1 = Math.max(...props.nodes.map((n) => n.x + W))
  const y1 = Math.max(...props.nodes.map((n) => n.y + heightOf(n)))
  const k = Math.min(1, Math.max(MIN, Math.min((w - pad * 2) / (x1 - x0), (h - pad * 2) / (y1 - y0))))
  view.k = k
  view.x = (w - (x1 - x0) * k) / 2 - x0 * k
  view.y = (h - (y1 - y0) * k) / 2 - y0 * k
}
function center(): Point {
  const el = root.value!
  return {
    x: (usableWidth(el.clientWidth) / 2 - view.x) / view.k,
    y: (el.clientHeight / 2 - view.y) / view.k,
  }
}

const mini = computed(() => {
  if (!props.nodes.length) return null
  const pad = 120
  const x0 = Math.min(...props.nodes.map((n) => n.x)) - pad
  const y0 = Math.min(...props.nodes.map((n) => n.y)) - pad
  const x1 = Math.max(...props.nodes.map((n) => n.x + W)) + pad
  const y1 = Math.max(...props.nodes.map((n) => n.y + heightOf(n))) + pad
  const mw = 168
  const mh = 104
  const bw = Math.max(300, x1 - x0)
  const bh = Math.max(200, y1 - y0)
  const scale = Math.min(mw / bw, mh / bh)
  const ox = (mw - bw * scale) / 2 - x0 * scale
  const oy = (mh - bh * scale) / 2 - y0 * scale
  const rawX = (-view.x / view.k) * scale + ox
  const rawY = (-view.y / view.k) * scale + oy
  const rawW = (usableWidth(canvasSize.w) / view.k) * scale
  const rawH = (canvasSize.h / view.k) * scale
  const x = Math.max(0, Math.min(mw - 8, rawX))
  const y = Math.max(0, Math.min(mh - 8, rawY))
  const x2 = Math.max(x + 8, Math.min(mw, rawX + rawW))
  const y2 = Math.max(y + 8, Math.min(mh, rawY + rawH))
  return { mw, mh, scale, ox, oy, vp: { x, y, w: x2 - x, h: y2 - y } }
})

function panMini(clientX: number, clientY: number, rect: DOMRect, glide: boolean) {
  const m = mini.value
  if (!m) return
  const mx = Math.max(0, Math.min(m.mw, clientX - rect.left))
  const my = Math.max(0, Math.min(m.mh, clientY - rect.top))
  const wx = (mx - m.ox) / m.scale
  const wy = (my - m.oy) / m.scale
  if (glide) startGlide()
  else stopGlide()
  view.x = usableWidth(canvasSize.w) / 2 - wx * view.k
  view.y = canvasSize.h / 2 - wy * view.k
}

function onMiniDown(e: PointerEvent) {
  if (e.button !== 0) return
  const svg = e.currentTarget as SVGSVGElement
  const rect = svg.getBoundingClientRect()
  begin(e, {
    move(ev) {
      panMini(ev.clientX, ev.clientY, rect, false)
    },
    up() {},
  })
  panMini(e.clientX, e.clientY, rect, true)
}

watch(
  () => [props.selected, props.padRight],
  () => {
    const n = props.selected && byId.value.get(props.selected)
    const el = root.value
    if (!n || !el) return
    const gap = 28
    const right = el.clientWidth - (props.padRight || 0) - gap
    const x0 = n.x * view.k + view.x
    const y0 = n.y * view.k + view.y
    let dx = 0
    let dy = 0
    if (x0 + W * view.k > right) dx = -(x0 + W * view.k - right)
    else if (x0 < gap) dx = gap - x0
    const h = heightOf(n) * view.k
    if (y0 + h > el.clientHeight - gap) dy = -(y0 + h - (el.clientHeight - gap))
    else if (y0 < gap) dy = gap - y0
    if (dx || dy) {
      startGlide()
      view.x += dx
      view.y += dy
    }
  },
  { flush: 'post' },
)

onMounted(() => {
  if (root.value) {
    canvasSize.w = root.value.clientWidth
    canvasSize.h = root.value.clientHeight
    if (typeof ResizeObserver !== 'undefined') {
      ro = new ResizeObserver((entries) => {
        const rect = entries[0]?.contentRect
        if (rect) {
          canvasSize.w = rect.width
          canvasSize.h = rect.height
        }
      })
      ro.observe(root.value)
    }
  }
  fit(false)
})

onBeforeUnmount(() => {
  clearPointerListeners()
  clearTimeout(glideTimer)
  stopTween()
  ro?.disconnect()
})

defineExpose({ fit, zoom, center, animateFrom })
</script>

<template>
  <div
    ref="root"
    class="canvas relative isolate overflow-hidden"
    :class="{ panning: busy, traced: !!lit?.size }"
    :style="{
      backgroundPosition: `${view.x}px ${view.y}px`,
      backgroundSize: `${20 * view.k}px ${20 * view.k}px`,
    }"
    @pointerdown="downBlank"
    @wheel.prevent="onWheel"
    @contextmenu.prevent="readonly || emit('menu', null, point($event), $event)"
  >
    <div
      class="absolute top-0 left-0 origin-top-left"
      :class="{ gliding }"
      :style="{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.k})` }"
    >
      <svg class="pointer-events-none absolute overflow-visible" width="1" height="1">
        <defs>
          <marker :id="markerId" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
            <path
              d="M 1 1.2 L 7 4 L 1 6.8"
              fill="none"
              stroke="context-stroke"
              stroke-width="1.5"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </marker>
          <marker
            :id="markerLitId"
            viewBox="0 0 8 8"
            refX="7"
            refY="4"
            markerWidth="7.5"
            markerHeight="7.5"
            orient="auto"
          >
            <path
              d="M 1 1.2 L 7 4 L 1 6.8"
              fill="none"
              stroke="context-stroke"
              stroke-width="1.7"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </marker>
        </defs>
        <g
          v-for="w in wires"
          :key="w.key"
          class="wire"
          :class="{ on: selected === w.key, no: w.no, lit: lit?.has(w.key), loopback: w.loopback }"
        >
          <path
            class="line"
            :d="w.d"
            :marker-end="lit?.has(w.key) || selected === w.key ? `url(#${markerLitId})` : `url(#${markerId})`"
          />
          <path v-if="lit?.has(w.key)" class="flow-pulse" :d="w.d" />
          <path
            v-if="!readonly"
            class="hit"
            :d="w.d"
            @pointerdown.stop
            @click.stop="emit('select', w.key)"
            @contextmenu.prevent.stop="emit('menu', { edge: w.key }, point($event), $event)"
          />
        </g>
        <path v-if="pulling" class="pull" :d="curve(pulling.a, pulling.b)" />
        <circle v-if="pulling" :cx="pulling.b.x" :cy="pulling.b.y" r="4" class="pull-tip" />
      </svg>

      <Transition name="popover">
        <div
          v-if="selectedWire"
          class="edge-pill pop glass"
          :style="{
            left: selectedWire.mid.x + 'px',
            top: selectedWire.mid.y + 'px',
            '--pill-scale': String(Math.min(1.8, Math.max(0.9, 1 / view.k))),
          }"
          @pointerdown.stop
        >
          <button
            type="button"
            class="edge-btn"
            title="在这条连线上插入节点"
            @click.stop="emit('menu', { edge: selectedWire.key }, selectedWire.mid, $event)"
          >
            <Plus :size="12" />插入
          </button>
          <span class="h-3 w-px bg-line" />
          <button
            type="button"
            class="edge-btn danger"
            title="删除连线（Del）"
            aria-label="删除连线"
            @click.stop="emit('removeEdge', selectedWire.key)"
          >
            <Trash2 :size="12" />
          </button>
        </div>
      </Transition>

      <div
        v-for="n in nodes"
        :key="n.id"
        class="node"
        :class="[
          n.kind,
          {
            on: selected === n.id,
            target: hoverTarget === n.id,
            bad: n.bad,
            dim: n.dim,
            drag: dragging === n.id,
            named: !!n.outs?.[0]?.branch,
          },
        ]"
        :data-node="n.kind === 'trigger' ? undefined : n.id"
        :style="{ left: posOf(n).x + 'px', top: posOf(n).y + 'px', width: W + 'px', height: heightOf(n) + 'px' }"
        :title="n.title"
        @pointerdown.stop="downNode($event, n)"
        @contextmenu.prevent.stop="readonly || emit('menu', { node: n.id }, point($event), $event)"
      >
        <span class="accent-bar" :class="n.bad ? 'bad' : n.kind" />
        <span v-if="n.kind !== 'trigger'" class="inlet" />
        <span v-if="n.badge" class="badge" :class="n.state">{{ n.badge }}</span>
        <span v-else-if="n.state" class="ran" :class="n.state">
          <Check v-if="n.state === 'ok'" :size="9" :stroke-width="3.2" />
          <AlertCircle v-else-if="n.state === 'bad'" :size="10" :stroke-width="2.6" />
        </span>
        <span class="glyph" :class="n.bad ? 'bad' : n.kind">
          <component :is="n.icon" :size="15" />
        </span>
        <span class="min-w-0 flex-1">
          <span class="block truncate text-[10.5px] leading-tight font-medium text-mute">{{ n.label }}</span>
          <span class="block truncate text-[13px] leading-snug font-semibold tracking-[-0.01em] text-ink">{{
            n.title
          }}</span>
          <span v-if="n.sub" class="block truncate text-[11px] leading-tight text-mute">{{ n.sub }}</span>
        </span>
        <template v-for="p in ports(n)" :key="p.branch">
          <span
            v-if="p.label"
            class="outcome"
            :class="{ no: p.branch === ELSE }"
            :style="{ top: p.y + 'px' }"
            :title="p.label"
            >{{ p.label }}</span
          >
          <button
            v-if="!readonly"
            type="button"
            class="port"
            :class="{ no: p.branch === ELSE }"
            :style="{ top: p.y + 'px' }"
            title="拖到另一个节点上连线，或点一下添加下一步"
            aria-label="添加下一步"
            @pointerdown.stop="downPort($event, n, p)"
          >
            <Plus :size="9" :stroke-width="3" />
          </button>
        </template>
      </div>
    </div>

    <div class="absolute bottom-3.5 left-3.5 z-10 flex flex-col items-start gap-2" @pointerdown.stop>
      <Transition name="popover">
        <div v-if="showMini && mini && nodes.length > 1" class="pop glass overflow-hidden !rounded-xl p-2">
          <svg
            :width="mini.mw"
            :height="mini.mh"
            class="block cursor-crosshair rounded-lg bg-bg/70"
            @pointerdown="onMiniDown"
          >
            <rect
              v-for="n in nodes"
              :key="n.id"
              :x="posOf(n).x * mini.scale + mini.ox"
              :y="posOf(n).y * mini.scale + mini.oy"
              :width="Math.max(4, W * mini.scale)"
              :height="Math.max(3, heightOf(n) * mini.scale)"
              rx="2"
              :class="['mini-node', n.kind, { on: selected === n.id, bad: n.bad, dim: n.dim }]"
            />
            <rect
              :x="mini.vp.x"
              :y="mini.vp.y"
              :width="Math.max(8, mini.vp.w)"
              :height="Math.max(8, mini.vp.h)"
              rx="3"
              class="mini-vp"
            />
          </svg>
        </div>
      </Transition>

      <div class="pop glass flex items-center gap-0.5 !rounded-xl p-1">
        <button class="btn btn-ghost btn-icon !h-7 !w-7" title="缩小" aria-label="缩小" @click="zoom(1 / 1.2)">
          <Minus :size="14" />
        </button>
        <button
          class="btn btn-ghost !h-7 w-12 !rounded-lg !px-0 font-mono text-[11.5px] tabular-nums"
          title="恢复 100%"
          @click="zoom(1 / view.k)"
        >
          {{ Math.round(view.k * 100) }}%
        </button>
        <button class="btn btn-ghost btn-icon !h-7 !w-7" title="放大" aria-label="放大" @click="zoom(1.2)">
          <Plus :size="14" />
        </button>
        <span class="mx-0.5 h-3.5 w-px bg-line" />
        <button class="btn btn-ghost btn-icon !h-7 !w-7" title="适应窗口" aria-label="适应窗口" @click="fit()">
          <Maximize :size="13.5" />
        </button>
        <button
          v-if="nodes.length > 1"
          class="btn btn-ghost btn-icon !h-7 !w-7"
          :class="{ '!bg-accent-soft !text-accent': showMini }"
          :aria-pressed="showMini"
          title="切换缩略图"
          aria-label="切换缩略图"
          @click="showMini = !showMini"
        >
          <MapIcon :size="13.5" />
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.canvas {
  background-color: var(--color-bg);
  background-image: radial-gradient(var(--canvas-dot) 1.15px, transparent 1.15px);
  cursor: grab;
  touch-action: none;
  user-select: none;
}
.canvas.panning {
  cursor: grabbing;
}
.gliding {
  transition: transform 0.26s var(--ease-glide);
}

.wire .line {
  fill: none;
  stroke: var(--color-line-strong);
  stroke-width: 1.75;
  stroke-linecap: round;
  transition:
    stroke 0.16s var(--ease-smooth),
    stroke-width 0.16s var(--ease-smooth),
    opacity 0.2s var(--ease-smooth);
}
.wire.no .line,
.wire.loopback .line {
  stroke-dasharray: 5 4;
}
.wire .flow-pulse {
  fill: none;
  stroke: color-mix(in srgb, #ffffff 78%, var(--color-accent));
  stroke-width: 2.2;
  stroke-linecap: round;
  stroke-dasharray: 6 26;
  animation: wire-flow 1.1s linear infinite;
  pointer-events: none;
}
.wire .hit {
  fill: none;
  stroke: transparent;
  stroke-width: 16;
  pointer-events: stroke;
  cursor: pointer;
}
.wire:hover .line {
  stroke: var(--color-mute);
  stroke-width: 2.2;
}
.wire.on .line {
  stroke: var(--color-accent);
  stroke-width: 2.4;
}
.wire.lit .line {
  stroke: var(--color-accent);
  stroke-width: 2.4;
  filter: drop-shadow(0 0 4px color-mix(in srgb, var(--color-accent) 32%, transparent));
}
.traced .wire:not(.lit, .on) .line {
  opacity: 0.36;
}
.pull {
  fill: none;
  stroke: var(--color-accent);
  stroke-width: 2;
  stroke-dasharray: 6 4;
  stroke-linecap: round;
  animation: wire-flow 0.65s linear infinite;
}
.pull-tip {
  fill: var(--color-accent);
}

.edge-pill {
  position: absolute;
  z-index: 4;
  display: flex;
  align-items: center;
  gap: 2px;
  padding: 2px 4px;
  border-radius: 999px;
  translate: -50% -50%;
  scale: var(--pill-scale, 1);
}
.edge-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2.5px 6px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 500;
  color: var(--color-ink);
  cursor: pointer;
  transition:
    background-color 0.14s,
    color 0.14s;
}
.edge-btn:hover {
  background: var(--hover);
  color: var(--color-accent);
}
.edge-btn.danger:hover {
  background: var(--color-bad-soft);
  color: var(--color-bad);
}

.node {
  position: absolute;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 0 14px 0 15px;
  border: 1px solid var(--color-line);
  border-radius: 14px;
  background: var(--color-surface);
  box-shadow: var(--node-shadow);
  cursor: pointer;
  transition:
    border-color 0.16s var(--ease-smooth),
    box-shadow 0.22s var(--ease-glide),
    transform 0.2s var(--ease-spring),
    opacity 0.2s var(--ease-smooth);
}
.node:hover:not(.drag) {
  border-color: color-mix(in srgb, var(--color-accent) 46%, var(--color-line));
  box-shadow: var(--card-hover-shadow);
}
.node.on {
  border-color: var(--color-accent);
  box-shadow:
    0 0 0 3.5px color-mix(in srgb, var(--color-accent) 20%, transparent),
    var(--node-shadow);
}
.node.bad {
  border-color: color-mix(in srgb, var(--color-bad) 52%, var(--color-line));
}
.node.target {
  border-color: var(--color-accent);
  box-shadow: 0 0 0 4.5px color-mix(in srgb, var(--color-accent) 28%, transparent);
  transform: scale(1.015);
}
.node.target .inlet {
  border-color: var(--color-accent);
  background: var(--color-accent);
  transform: translateY(-50%) scale(1.45);
}
.node.dim:not(.on) {
  opacity: 0.42;
}
.node.drag {
  z-index: 5;
  border-color: var(--color-accent);
  box-shadow: var(--node-drag-shadow);
  transform: scale(1.025);
  cursor: grabbing;
}

.accent-bar {
  position: absolute;
  top: 10px;
  bottom: 10px;
  left: 4px;
  width: 3px;
  border-radius: 999px;
  background: var(--color-accent);
  opacity: 0.85;
}
.accent-bar.trigger {
  background: var(--color-warn);
}
.accent-bar.condition {
  background: var(--color-ok);
}
.accent-bar.bad {
  background: var(--color-bad);
}

.glyph {
  display: flex;
  width: 30px;
  height: 30px;
  flex: none;
  align-items: center;
  justify-content: center;
  border-radius: 9px;
  background: var(--color-accent-soft);
  color: var(--color-accent);
}
.glyph.trigger {
  background: var(--color-warn-soft);
  color: var(--color-warn);
}
.glyph.condition {
  background: var(--color-ok-soft);
  color: var(--color-ok);
}
.glyph.bad {
  background: var(--color-bad-soft);
  color: var(--color-bad);
}

.ran {
  position: absolute;
  top: -7px;
  right: -7px;
  display: flex;
  width: 18px;
  height: 18px;
  align-items: center;
  justify-content: center;
  border: 2px solid var(--color-surface);
  border-radius: 50%;
  background: var(--color-ok);
  color: var(--color-ok-fg);
  box-shadow: 0 2px 6px rgba(0, 0, 0, 0.16);
  animation: tick-pop 0.36s var(--ease-spring);
}
.ran.dry {
  background: var(--color-accent);
  color: var(--color-accent-fg);
}
.ran.bad {
  background: var(--color-bad);
  color: var(--color-bad-fg);
}

.badge {
  position: absolute;
  top: -10px;
  right: 8px;
  padding: 1px 7px;
  border: 1px solid color-mix(in srgb, var(--color-accent) 32%, transparent);
  border-radius: 999px;
  background: var(--color-accent-soft);
  font-size: 10px;
  font-weight: 600;
  line-height: 1.45;
  color: var(--color-accent);
  box-shadow: 0 2px 6px rgba(0, 0, 0, 0.08);
  pointer-events: none;
}

.inlet {
  position: absolute;
  top: 50%;
  left: -5.5px;
  width: 10px;
  height: 10px;
  border: 2px solid var(--color-line-strong);
  border-radius: 50%;
  background: var(--color-surface);
  transform: translateY(-50%);
  transition:
    transform 0.18s var(--ease-spring),
    border-color 0.14s,
    background-color 0.14s;
}
.port {
  position: absolute;
  right: -9px;
  display: flex;
  width: 18px;
  height: 18px;
  align-items: center;
  justify-content: center;
  border: 1.5px solid var(--color-line-strong);
  border-radius: 50%;
  background: var(--color-surface);
  color: var(--color-mute);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.08);
  cursor: crosshair;
  transform: translateY(-50%);
  transition:
    transform 0.18s var(--ease-spring),
    border-color 0.14s,
    color 0.14s,
    background-color 0.14s,
    box-shadow 0.16s;
}
.port:hover {
  border-color: var(--color-accent);
  background: var(--color-accent);
  color: var(--color-accent-fg);
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--color-accent) 22%, transparent);
  transform: translateY(-50%) scale(1.22);
}

.outcome {
  position: absolute;
  right: 14px;
  padding: 1px 5px;
  border-radius: 5px;
  background: var(--color-ok-soft);
  font-size: 10px;
  font-weight: 600;
  line-height: 1.3;
  color: var(--color-ok);
  transform: translateY(-50%);
  pointer-events: none;
}
.node.named {
  padding-right: 78px;
}
.node.named .outcome {
  max-width: 60px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.outcome.no {
  background: var(--color-sunken);
  color: var(--color-mute);
}

.mini-node {
  fill: color-mix(in srgb, var(--color-accent) 55%, var(--color-surface));
  opacity: 0.85;
}
.mini-node.trigger {
  fill: var(--color-warn);
}
.mini-node.condition {
  fill: var(--color-ok);
}
.mini-node.bad {
  fill: var(--color-bad);
}
.mini-node.on {
  stroke: var(--color-ink);
  stroke-width: 1.2;
}
.mini-node.dim {
  opacity: 0.3;
}
.mini-vp {
  fill: color-mix(in srgb, var(--color-accent) 12%, transparent);
  stroke: var(--color-accent);
  stroke-width: 1.2;
}
@media (prefers-reduced-motion: reduce) {
  .wire .flow-pulse {
    display: none;
  }
}
:global(:root[data-motion='reduced']) .wire .flow-pulse {
  display: none;
}
</style>
