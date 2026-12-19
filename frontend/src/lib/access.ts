// Which apps the signed-in user may open (set by administrators under
// Settings → Apps & Freigaben). The server enforces it; this only tidies the UI.
import { useEffect, useSyncExternalStore } from 'react'
import { get } from './api'

export type Access = { apps: Record<string, boolean>; photosMode: 'shared' | 'personal'; ready?: Record<string, boolean> }
let current: Access | null = null
const subs = new Set<() => void>()

export function loadAccess() {
  return get<Access>('/access/me').then((a) => { current = a; subs.forEach((s) => s()) }).catch(() => {})
}

export function useAccess(): Access | null {
  const a = useSyncExternalStore((l) => { subs.add(l); return () => subs.delete(l) }, () => current)
  useEffect(() => { if (!current) loadAccess() }, [])
  return a
}

/** Dock paths of the apps with access rules. */
export const APP_OF_PATH: Record<string, string> = { '/photos': 'photos', '/files': 'files', '/printing': 'printing', '/smarthome': 'smarthome' }

/** Set up for this user (Photos, Files, Printing, Home): the task bar shows the others only once they are. */
export const isReady = (a: Access | null, path: string) => !APP_OF_PATH[path] || !a?.ready || a.ready[APP_OF_PATH[path]] !== false

export const canOpen = (a: Access | null, path: string) => !APP_OF_PATH[path] || !a || a.apps[APP_OF_PATH[path]] !== false
