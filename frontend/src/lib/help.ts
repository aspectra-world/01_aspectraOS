// Help state, kept apart from the panel so the panel (and its articles) load
// only when somebody opens the help for the first time.
import { useSyncExternalStore } from 'react'
import type { Article } from '../help/articles'

export type HelpState = { open: boolean; topic: string; used: boolean }
let state: HelpState = { open: false, topic: '', used: false }
const subs = new Set<() => void>()
const emit = (s: HelpState) => { state = s; subs.forEach((f) => f()) }
export const openHelp = (topic = '') => emit({ open: true, topic, used: true })
export const closeHelp = () => emit({ ...state, open: false })
export const useHelp = () => useSyncExternalStore((l) => { subs.add(l); return () => subs.delete(l) }, () => state)

let cache: Article[] | null = null
export const cachedArticles = () => cache
export const loadArticles = () => (cache ? Promise.resolve(cache) : import('../help/articles').then((m) => (cache = m.ARTICLES)))
