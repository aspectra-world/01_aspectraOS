// The help panel: searchable articles about every part of aspectraOS. Opens from
// the "?" at the top, from "?" buttons next to settings and from Spotlight.
// The articles are loaded only when the panel opens.
import { AnimatePresence, motion } from 'framer-motion'
import { ArrowLeft, ArrowRight, CircleHelp, Search, X } from 'lucide-react'
import { Fragment, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { LANG } from '../lib/i18n'
import { navigate } from '../lib/router'
import type { Article } from '../help/articles'
import { cx, Spinner } from './ui'

let state: { open: boolean; topic: string } = { open: false, topic: '' }
const subs = new Set<() => void>()
const emit = (s: typeof state) => { state = s; subs.forEach((f) => f()) }
export const openHelp = (topic = '') => emit({ open: true, topic })
const close = () => emit({ ...state, open: false })

let cache: Article[] | null = null
export const loadArticles = () => (cache ? Promise.resolve(cache) : import('../help/articles').then((m) => (cache = m.ARTICLES)))

const T = LANG === 'en'
  ? { title: 'Help', search: 'Search help', none: 'Nothing found.', open: 'Open', back: 'All topics', closeL: 'Close help' }
  : { title: 'Hilfe', search: 'Hilfe durchsuchen', none: 'Nichts gefunden.', open: 'Öffnen', back: 'Alle Themen', closeL: 'Hilfe schließen' }

/** Small "?" that opens the help at an article. */
export function HelpButton({ topic, className }: { topic: string; className?: string }) {
  return (
    <button type="button" onClick={(e) => { e.stopPropagation(); openHelp(topic) }} aria-label={T.title} title={T.title}
      className={cx('inline-grid size-7 shrink-0 place-items-center rounded-full text-muted transition hover:bg-chip hover:text-[var(--fg)]', className)}>
      <CircleHelp className="size-4" />
    </button>
  )
}

function inline(s: string): ReactNode[] {
  return s.split(/(\*\*[^*]+\*\*)/g).map((p, i) => (p.startsWith('**') && p.endsWith('**') ? <b key={i} className="font-semibold text-[var(--fg)]">{p.slice(2, -2)}</b> : <Fragment key={i}>{p}</Fragment>))
}

function Body({ text }: { text: string }) {
  const blocks = text.split(/\n\s*\n/)
  return (
    <div className="space-y-3 text-[14.5px] leading-relaxed text-muted">
      {blocks.map((b, i) => {
        const lines = b.split('\n').filter(Boolean)
        if (lines.every((l) => l.startsWith('- '))) return <ul key={i} className="space-y-1.5">{lines.map((l, j) => <li key={j} className="relative pl-4 before:absolute before:left-0 before:top-[0.6em] before:size-1.5 before:rounded-full before:bg-[var(--color-accent)]/70">{inline(l.slice(2))}</li>)}</ul>
        if (lines.every((l) => /^\d+\. /.test(l))) return <ol key={i} className="space-y-1.5">{lines.map((l, j) => <li key={j} className="flex gap-2.5"><span className="mt-[1px] grid size-5 shrink-0 place-items-center rounded-full bg-chip font-mono text-[11px] text-[var(--fg)]">{j + 1}</span><span>{inline(l.replace(/^\d+\. /, ''))}</span></li>)}</ol>
        return <p key={i}>{inline(lines.join(' '))}</p>
      })}
    </div>
  )
}

export function HelpPanel({ admin }: { admin: boolean }) {
  const s = useSyncExternalStore((l) => { subs.add(l); return () => subs.delete(l) }, () => state)
  const [arts, setArts] = useState<Article[] | null>(cache)
  const [q, setQ] = useState('')
  const [cur, setCur] = useState('')
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (!s.open) return
    loadArticles().then(setArts)
    setCur(s.topic); setQ('')
    if (!s.topic && matchMedia('(pointer: fine)').matches) setTimeout(() => input.current?.focus(), 60)
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.stopPropagation(); close() } }
    window.addEventListener('keydown', k, true)
    return () => window.removeEventListener('keydown', k, true)
  }, [s])
  const list = useMemo(() => {
    const all = (arts ?? []).filter((a) => admin || !a.admin)
    const t = q.trim().toLowerCase()
    if (!t) return all
    return all.filter((a) => (a.title.de + ' ' + a.title.en + ' ' + a.keywords + ' ' + a[LANG]).toLowerCase().includes(t))
  }, [arts, q, admin])
  const art = arts?.find((a) => a.id === cur)
  const groups = [...new Set(list.map((a) => a.group[LANG]))]
  return (
    <AnimatePresence>
      {s.open && (
        <motion.div className="fixed inset-0 z-[70]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} data-no-i18n>
          <div className="absolute inset-0 bg-black/30" onClick={close} />
          <motion.aside role="dialog" aria-label={T.title} initial={{ x: 40, opacity: 0 }} animate={{ x: 0, opacity: 1 }} exit={{ x: 40, opacity: 0 }} transition={{ type: 'spring', stiffness: 420, damping: 38 }}
            className="absolute inset-y-0 right-0 flex w-full flex-col border-l border-line [background:var(--panel)] shadow-2xl sm:w-[440px]" style={{ paddingTop: 'env(safe-area-inset-top)', paddingBottom: 'env(safe-area-inset-bottom)' }}>
            <div className="flex items-center gap-2 px-4 pb-2 pt-4">
              {art ? <button onClick={() => setCur('')} className="flex items-center gap-1.5 rounded-full px-2 py-1 text-sm text-muted hover:bg-chip hover:text-[var(--fg)]"><ArrowLeft className="size-4" />{T.back}</button>
                : <h2 className="flex items-center gap-2 font-display text-lg"><CircleHelp className="size-5 text-[var(--color-accent)]" />{T.title}</h2>}
              <button onClick={close} aria-label={T.closeL} className="ml-auto grid size-9 place-items-center rounded-full text-muted hover:bg-chip hover:text-[var(--fg)]"><X className="size-5" /></button>
            </div>
            {!arts ? <div className="grid flex-1 place-items-center"><Spinner /></div> : art ? (
              <div className="scroll-thin flex-1 overflow-y-auto px-5 pb-8">
                <div className="mb-1 text-xs text-muted">{art.group[LANG]}</div>
                <h3 className="mb-4 font-display text-2xl tracking-tight">{art.title[LANG]}</h3>
                <Body text={art[LANG]} />
                {art.path && <button onClick={() => { close(); navigate(art.path!) }} className="mt-6 inline-flex items-center gap-2 rounded-full border border-line px-4 py-2 text-sm transition hover:border-[var(--color-accent)]">{T.open}<ArrowRight className="size-4" /></button>}
              </div>
            ) : (
              <>
                <div className="px-4 pb-3">
                  <label className="flex h-11 items-center gap-2 rounded-xl border border-line bg-chip px-3">
                    <Search className="size-4 text-muted" />
                    <input ref={input} value={q} onChange={(e) => setQ(e.target.value)} placeholder={T.search} aria-label={T.search} className="min-w-0 flex-1 bg-transparent text-[15px] outline-none" />
                  </label>
                </div>
                <div className="scroll-thin flex-1 overflow-y-auto px-2 pb-6">
                  {list.length === 0 && <p className="px-3 py-6 text-sm text-muted">{T.none}</p>}
                  {groups.map((g) => (
                    <div key={g} className="mb-3">
                      <div className="px-3 pb-1 pt-2 text-xs text-muted">{g}</div>
                      {list.filter((a) => a.group[LANG] === g).map((a) => (
                        <button key={a.id} onClick={() => setCur(a.id)} className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left transition hover:bg-chip">
                          <span className="min-w-0 flex-1"><span className="block text-[15px]">{a.title[LANG]}</span><span className="block truncate text-xs text-muted">{a[LANG].split('\n')[0].replace(/\*\*/g, '')}</span></span>
                          <ArrowRight className="size-4 shrink-0 text-muted" />
                        </button>
                      ))}
                    </div>
                  ))}
                </div>
              </>
            )}
          </motion.aside>
        </motion.div>
      )}
    </AnimatePresence>
  )
}
