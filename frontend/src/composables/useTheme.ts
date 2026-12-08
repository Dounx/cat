import { computed, ref } from 'vue'

export type ThemeMode = 'system' | 'light' | 'dark'
export type MotionMode = 'full' | 'reduced'

const THEME_KEY = 'cat.theme'
const MOTION_KEY = 'cat.motion'

function readTheme(): ThemeMode {
  try {
    const v = localStorage.getItem(THEME_KEY)
    if (v === 'light' || v === 'dark' || v === 'system') return v
  } catch {}
  return 'system'
}

function readMotion(): MotionMode {
  try {
    if (localStorage.getItem(MOTION_KEY) === 'reduced') return 'reduced'
  } catch {}
  return 'full'
}

const themeMode = ref<ThemeMode>(readTheme())
const motionMode = ref<MotionMode>(readMotion())
const systemDark = ref(
  typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia('(prefers-color-scheme: dark)').matches
    : false,
)

let initialized = false

function applyTheme(mode: ThemeMode) {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  if (mode === 'system') delete root.dataset.theme
  else root.dataset.theme = mode
}

function applyMotion(mode: MotionMode) {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  if (mode === 'reduced') root.dataset.motion = 'reduced'
  else delete root.dataset.motion
}

function ensureInit() {
  if (initialized) return
  initialized = true
  applyTheme(themeMode.value)
  applyMotion(motionMode.value)
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    systemDark.value = mq.matches
    mq.addEventListener('change', (e) => {
      systemDark.value = e.matches
    })
  }
}

export function useTheme() {
  ensureInit()

  const resolvedTheme = computed<'light' | 'dark'>(() =>
    themeMode.value === 'system' ? (systemDark.value ? 'dark' : 'light') : themeMode.value,
  )

  function setTheme(mode: ThemeMode) {
    themeMode.value = mode
    applyTheme(mode)
    try {
      if (mode === 'system') localStorage.removeItem(THEME_KEY)
      else localStorage.setItem(THEME_KEY, mode)
    } catch {}
  }

  function cycleTheme() {
    const order: ThemeMode[] = ['system', 'light', 'dark']
    const next = order[(order.indexOf(themeMode.value) + 1) % order.length]
    setTheme(next)
  }

  function setMotion(mode: MotionMode) {
    motionMode.value = mode
    applyMotion(mode)
    try {
      if (mode === 'full') localStorage.removeItem(MOTION_KEY)
      else localStorage.setItem(MOTION_KEY, mode)
    } catch {}
  }

  return {
    themeMode,
    resolvedTheme,
    motionMode,
    setTheme,
    cycleTheme,
    setMotion,
  }
}
