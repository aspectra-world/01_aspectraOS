// Personalization: wallpaper, accent colour, wallpaper blur/dim, dock size.
// Stored per user on the server (/api/profile/prefs) and cached in
// localStorage, so the login screen and the first paint already look right.
import { useSyncExternalStore } from 'react'
import { api, csrf, get, put, upload } from './api'

export type Prefs = {
  wallpaper: string
  accent: string
  blur: number
  dim: number
  dockSize: 'sm' | 'md' | 'lg'
  motion: 'auto' | 'off'
  customWallpaper: number
  /** task bar: where, how it looks, what is in it */
  dockPosition: 'bottom' | 'left' | 'right'
  dockStyle: 'tile' | 'raised' | 'glass' | 'flat'
  dockAutoHide: boolean
  dockLabels: boolean
  dockHidden: string[]
  /** home screen: servers with resource cards ("local" = this one) and how container tiles look */
  servers: string[]
  containerTiles: 'full' | 'buttons'
  /** home screen sections in order, and the ones switched off */
  sections: string[]
  hiddenSections: string[]
  /** apps opened as full screen instead of a sheet */
  fullscreen: string[]
  clock: boolean
}

export const defaultPrefs: Prefs = {
  wallpaper: 'starfield', accent: 'bluebell', blur: 0, dim: 0, dockSize: 'md', motion: 'auto', customWallpaper: 0,
  dockPosition: 'bottom', dockStyle: 'tile', dockAutoHide: false, dockLabels: false, dockHidden: [], servers: ['local'], containerTiles: 'full',
  sections: ['servers', 'home', 'containers', 'apps'], hiddenSections: [], fullscreen: [], clock: true,
}

export type WallpaperKind = 'gradient' | 'scene' | 'animated' | 'custom'
export type WallpaperDef = { id: string; label: string; kind: WallpaperKind; tone: 'dark' | 'light' }

/** Built-in wallpapers. Scenes are the vector pictures from the earlier aspectraOS, drawn over a still starfield. */
export const wallpapers: WallpaperDef[] = [
  { id: 'aurora', label: 'Aurora', kind: 'gradient', tone: 'dark' },
  { id: 'dawn', label: 'Morgenrot', kind: 'gradient', tone: 'dark' },
  { id: 'ocean', label: 'Ozean', kind: 'gradient', tone: 'dark' },
  { id: 'graphite', label: 'Graphit', kind: 'gradient', tone: 'dark' },
  { id: 'paper', label: 'Papier', kind: 'gradient', tone: 'light' },
  { id: 'saturn', label: 'Saturnaufgang', kind: 'scene', tone: 'dark' },
  { id: 'orbits', label: 'Umlaufbahnen', kind: 'scene', tone: 'dark' },
  { id: 'rings', label: 'Ringe', kind: 'scene', tone: 'dark' },
  { id: 'horizon', label: 'Horizont', kind: 'scene', tone: 'dark' },
  { id: 'cassini', label: 'Cassini', kind: 'scene', tone: 'dark' },
  { id: 'chart', label: 'Sternkarte', kind: 'scene', tone: 'dark' },
  { id: 'chart-light', label: 'Sternkarte hell', kind: 'scene', tone: 'light' },
  { id: 'starfield', label: 'Sternenhimmel', kind: 'animated', tone: 'dark' },
  { id: 'aurora-flow', label: 'Polarlicht', kind: 'animated', tone: 'dark' },
  { id: 'waves', label: 'Wellen', kind: 'animated', tone: 'dark' },
  { id: 'constellation', label: 'Sternbilder', kind: 'animated', tone: 'dark' },
]

export const accents: { id: string; label: string; color: string }[] = [
  { id: 'bluebell', label: 'Blue-Bell', color: '#4e9bd6' },
  { id: 'wisteria', label: 'Wisteria', color: '#b5a9eb' },
  { id: 'aqua', label: 'Türkis', color: '#7cc6b4' },
  { id: 'sand', label: 'Sand', color: '#e3b37a' },
  { id: 'violet', label: 'Violett', color: '#8b7cf6' },
  { id: 'blue', label: 'Blau', color: '#3b82f6' },
  { id: 'sky', label: 'Himmel', color: '#0ea5e9' },
  { id: 'teal', label: 'Petrol', color: '#14b8a6' },
  { id: 'green', label: 'Grün', color: '#22c55e' },
  { id: 'amber', label: 'Bernstein', color: '#f59e0b' },
  { id: 'orange', label: 'Orange', color: '#f97316' },
  { id: 'rose', label: 'Rosé', color: '#f43f5e' },
  { id: 'pink', label: 'Pink', color: '#ec4899' },
  { id: 'graphite', label: 'Graphit', color: '#64748b' },
]

export function accentColor(a: string): string {
  if (/^#[0-9a-f]{6}$/i.test(a)) return a
  return accents.find((x) => x.id === a)?.color ?? accents[0].color
}

const CACHE = 'aspectra-prefs'

function readCache(): Prefs {
  try {
    const p = { ...defaultPrefs, ...JSON.parse(localStorage.getItem(CACHE) ?? '{}') }
    // the own picture needs a session; before login the default is shown instead
    return p
  } catch {
    return defaultPrefs
  }
}

let current: Prefs = readCache()
const listeners = new Set<() => void>()

function publish(p: Prefs) {
  current = p
  localStorage.setItem(CACHE, JSON.stringify(p))
  applyPrefs(p)
  listeners.forEach((l) => l())
}

export function usePrefs(): Prefs {
  return useSyncExternalStore((l) => { listeners.add(l); return () => listeners.delete(l) }, () => current)
}

export function getPrefs() {
  return current
}

/** Writes accent and dock size to the document; the wallpaper component reads the rest. */
export function applyPrefs(p: Prefs) {
  const root = document.documentElement
  const c = accentColor(p.accent)
  root.style.setProperty('--color-accent', c)
  root.style.setProperty('--color-accent-2', `color-mix(in oklab, ${c} 50%, #b5a9eb)`)
  root.dataset.dock = p.dockSize
  root.dataset.dockPos = p.dockPosition
}

export async function loadPrefs() {
  try {
    publish({ ...defaultPrefs, ...(await get<Prefs>('/profile/prefs')) })
  } catch {
    /* keep the cached look */
  }
}

let saveTimer: ReturnType<typeof setTimeout> | undefined
let pending = false
let saveError: ((msg: string) => void) | undefined

/** Changes take effect at once; the server write is debounced (sliders). */
export function updatePrefs(patch: Partial<Prefs>, onError?: (msg: string) => void) {
  const next = { ...current, ...patch }
  publish(next)
  saveError = onError
  clearTimeout(saveTimer)
  pending = true
  saveTimer = setTimeout(async () => {
    pending = false
    try {
      publish({ ...current, ...(await put<Prefs>('/profile/prefs', { ...current, customWallpaper: undefined })) })
    } catch (e) {
      saveError?.((e as Error).message)
    }
  }, 400)
}

export async function uploadWallpaper(file: Blob) {
  publish({ ...defaultPrefs, ...(await upload<Prefs>('/profile/wallpaper', file, file.type || 'image/jpeg', 'PUT')) })
}

export async function removeWallpaper() {
  publish({ ...defaultPrefs, ...(await api<Prefs>('/profile/wallpaper', { method: 'DELETE' })) })
}

/** Respect the OS setting and the user's own switch for animated wallpapers. */
export function motionAllowed(p: Prefs) {
  return p.motion !== 'off' && !window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

applyPrefs(current)

// A change made right before closing or reloading the page must not be lost to the debounce.
window.addEventListener('pagehide', () => {
  if (!pending) return
  clearTimeout(saveTimer)
  pending = false
  fetch('/api/profile/prefs', {
    method: 'PUT', keepalive: true, credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() },
    body: JSON.stringify({ ...current, customWallpaper: undefined }),
  }).catch(() => {})
})
