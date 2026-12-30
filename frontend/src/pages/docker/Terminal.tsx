// The live output of one or more containers in a single terminal.
import { ArrowDown, Eraser, Maximize2, Minimize2 } from 'lucide-react'
import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { cx } from '../../components/ui'
import { ansi } from './ansi'

type Event = { id: string; stream: string; line: string }
type Line = { n: number; id: string; stream: string; ts: string; text: string }

const MAX = 2000
const COLORS = ['#7dd3fc', '#86efac', '#fcd34d', '#f0abfc', '#fdba74', '#a5b4fc', '#5eead4', '#fda4af']
const STAMP = /^(\d{4}-\d\d-\d\dT\S+) ?/
const clock = (ts: string) => { const d = new Date(ts); return Number.isNaN(+d) ? '' : d.toLocaleTimeString('de-DE') }

const Row = memo(function Row({ l, name, color }: { l: Line; name: string; color: string }) {
  if (l.stream === 'state' || l.stream === 'error') {
    return <div className={cx('py-0.5', l.stream === 'error' ? 'text-red-400' : 'text-sky-300')}>
      {name && <span style={{ color }}>{name} </span>}<span aria-hidden>● </span><span>{l.text}</span>
    </div>
  }
  return (
    <div className="whitespace-pre-wrap break-words" data-no-i18n>
      {l.ts && <span className="mr-2 select-none text-zinc-600">{clock(l.ts)}</span>}
      {name && <span className="mr-2 select-none" style={{ color }}>{name}</span>}
      {ansi(l.text).map((p, i) => p.color || p.bg || p.bold || p.dim || p.italic || p.underline
        ? <span key={i} style={{ color: p.color, background: p.bg, fontWeight: p.bold ? 600 : undefined, opacity: p.dim ? 0.65 : undefined, fontStyle: p.italic ? 'italic' : undefined, textDecoration: p.underline ? 'underline' : undefined }}>{p.text}</span>
        : <span key={i} className={l.stream === 'stderr' ? 'text-amber-200' : undefined}>{p.text}</span>)}
    </div>
  )
})

/** url: the event stream for ids (built by the caller); stack: starts a new screen when it changes. */
export function Terminal({ stack, url, names, className }: { stack: string; url: string; names: { id: string; name: string }[]; className?: string }) {
  const [lines, setLines] = useState<Line[]>([])
  const [only, setOnly] = useState('')
  const [full, setFull] = useState(false)
  const [end, setEnd] = useState(true)
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const seq = useRef(0)
  const seen = useRef(new Map<string, string>()) // newest time stamp per container: a new connection repeats the last lines
  const stick = useRef(true)
  useEffect(() => { setLines([]); setOnly(''); seen.current.clear(); stick.current = true; setEnd(true) }, [stack])
  useEffect(() => {
    const es = new EventSource(url)
    let buf: Line[] = []
    es.onopen = () => setOpen(true)
    es.onerror = () => setOpen(false)
    es.onmessage = (m) => {
      const e = JSON.parse(m.data) as Event
      const ts = STAMP.exec(e.line)
      if (ts && e.stream !== 'state') {
        if (ts[1] <= (seen.current.get(e.id) ?? '')) return
        seen.current.set(e.id, ts[1])
      }
      buf.push({ n: seq.current++, id: e.id, stream: e.stream, ts: ts?.[1] ?? '', text: ts ? e.line.slice(ts[0].length) : e.line })
    }
    const t = setInterval(() => {
      if (!buf.length) return
      const add = buf
      buf = []
      // the first load brings the containers one after the other: sort it by time
      setLines((l) => {
        const all = [...l, ...add]
        if (!l.length || add.length > 60) all.sort((a, b) => (a.ts && b.ts ? (a.ts < b.ts ? -1 : a.ts > b.ts ? 1 : a.n - b.n) : a.n - b.n))
        return all.slice(-MAX)
      })
    }, 200)
    return () => { es.close(); clearInterval(t) }
  }, [url, stack])
  useLayoutEffect(() => { if (stick.current && box.current) box.current.scrollTop = box.current.scrollHeight }, [lines, only, full])
  useEffect(() => {
    if (!full) return
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.stopPropagation(); setFull(false) } }
    window.addEventListener('keydown', k, true)
    return () => window.removeEventListener('keydown', k, true)
  }, [full])

  const many = names.length > 1
  const look = useMemo(() => new Map(names.map((x, i) => [x.id, { name: x.name, color: COLORS[i % COLORS.length] }])), [names])
  const shown = only ? lines.filter((l) => l.id === only) : lines
  const btn = 'grid size-8 shrink-0 place-items-center rounded-lg text-zinc-400 transition hover:bg-white/10 hover:text-white'
  const ui = (
    <div className={cx('flex min-h-0 flex-col overflow-hidden bg-[#0b0d12] text-zinc-200', full ? 'fixed inset-0 z-[90] pb-[env(safe-area-inset-bottom)] pt-[env(safe-area-inset-top)]' : cx('relative rounded-2xl', className))}>
      <div className="flex items-center gap-1 border-b border-white/10 px-2 py-1">
        <span className="flex shrink-0 items-center gap-2 px-1.5 text-xs text-zinc-400"><span className={cx('size-1.5 rounded-full', open ? 'bg-emerald-400' : 'bg-zinc-600')} />{open ? 'Live' : 'Verbinde …'}</span>
        <div className="scroll-thin flex min-w-0 flex-1 gap-1 overflow-x-auto">
          {many && names.map((x) => {
            const on = only === x.id
            return <button key={x.id} aria-pressed={on} onClick={() => setOnly(on ? '' : x.id)} data-no-i18n
              className={cx('h-7 shrink-0 rounded-lg px-2 font-mono text-[11.5px] transition hover:bg-white/10', on && 'bg-white/15', only && !on && 'opacity-45')} style={{ color: look.get(x.id)?.color }}>{x.name}</button>
          })}
        </div>
        <button className={btn} onClick={() => setLines([])} aria-label="Anzeige leeren" title="Anzeige leeren"><Eraser className="size-4" /></button>
        <button className={btn} onClick={() => setFull((v) => !v)} aria-label={full ? 'Vollbild beenden' : 'Vollbild'} title={full ? 'Vollbild beenden' : 'Vollbild'}>{full ? <Minimize2 className="size-4" /> : <Maximize2 className="size-4" />}</button>
      </div>
      <div ref={box} role="log" aria-label="Live-Ausgabe" tabIndex={0}
        onScroll={(e) => { const b = e.currentTarget; const at = b.scrollHeight - b.scrollTop - b.clientHeight < 24; stick.current = at; setEnd(at) }}
        className="scroll-thin min-h-0 flex-1 overflow-auto overscroll-contain p-3 font-mono text-[11.5px] leading-relaxed outline-none">
        {shown.length === 0 ? <span className="text-zinc-500">Noch keine Ausgabe</span>
          : shown.map((l) => <Row key={l.n} l={l} name={many && !only ? look.get(l.id)?.name ?? '' : ''} color={look.get(l.id)?.color ?? '#fff'} />)}
      </div>
      {!end && (
        <button onClick={() => { stick.current = true; setEnd(true); if (box.current) box.current.scrollTop = box.current.scrollHeight }}
          className="absolute bottom-3 right-4 inline-flex h-8 items-center gap-1.5 rounded-full bg-zinc-700 px-3 text-xs text-white shadow-lg hover:bg-zinc-600"><ArrowDown className="size-3.5" />Neueste Zeilen</button>
      )}
    </div>
  )
  return full ? createPortal(ui, document.body) : ui
}
