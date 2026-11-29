// Minimal pathname router (history API) – enough for a handful of top-level views.
// The design preview (VITE_DEMO) runs from file://, so it routes via the URL hash instead.
import { useSyncExternalStore } from 'react'

const HASH = import.meta.env.VITE_DEMO === '1'
const current = () => (HASH ? location.hash.slice(1) || '/' : location.pathname + location.search)

const subs = new Set<() => void>()
const notify = () => subs.forEach((s) => s())
window.addEventListener('popstate', notify)
if (HASH) window.addEventListener('hashchange', notify)

export function navigate(path: string, replace = false) {
  if (path === current()) return
  const url = HASH ? '#' + path : path
  if (replace) history.replaceState(null, '', url)
  else history.pushState(null, '', url)
  notify()
}

export function usePath(): string {
  return useSyncExternalStore(
    (l) => {
      subs.add(l)
      return () => subs.delete(l)
    },
    () => (HASH ? current().split('?')[0] : location.pathname),
  )
}
