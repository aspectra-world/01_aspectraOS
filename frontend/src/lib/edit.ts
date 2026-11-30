// Home screen edit mode: the buttons to arrange and choose things only show
// while it is on. It switches itself off after two idle minutes.
import { useSyncExternalStore } from 'react'

let on = false
let timer: ReturnType<typeof setTimeout> | undefined
const subs = new Set<() => void>()
const IDLE = 2 * 60_000

function bump() {
  clearTimeout(timer)
  if (on) timer = setTimeout(() => setEditMode(false), IDLE)
}

export function setEditMode(v: boolean) {
  if (on === v) return
  on = v
  if (v) {
    for (const e of ['pointerdown', 'keydown', 'wheel'] as const) window.addEventListener(e, bump, { passive: true })
  } else {
    for (const e of ['pointerdown', 'keydown', 'wheel'] as const) window.removeEventListener(e, bump)
  }
  bump()
  subs.forEach((s) => s())
}

export function useEditMode() {
  return useSyncExternalStore((l) => { subs.add(l); return () => subs.delete(l) }, () => on)
}
