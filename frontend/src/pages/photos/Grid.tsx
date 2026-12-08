// Photo grids: tiles, justified rows, the month-bucket timeline and search lists.
import { Heart, ImageOff, Loader2, Play } from 'lucide-react'
import { createContext, memo, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { cx, ErrorNote, Spinner } from '../../components/ui'
import {
  type Bucket, dayLabel, fmtDuration, hashURL, type Item, justify, loadBucket, loadBuckets, media, monthLabel,
  search, type SearchQuery, type TimelineFilter, ZOOM,
} from './lib'
import { LOC } from '../../lib/i18n'

const GAP = 4

/** Shared state of the photo library: scroll root, zoom, favourite overrides, opening the viewer. */
export type LibraryCtx = {
  scroller: HTMLElement | null
  zoom: number
  favs: Record<string, boolean>
  open: (items: Item[], index: number, more?: () => Promise<Item[] | null>) => void
}
export const Library = createContext<LibraryCtx>({ scroller: null, zoom: 1, favs: {}, open: () => {} })

/** Width of an element; a callback ref, so it also works for elements that mount later. */
export function useWidth<T extends HTMLElement>() {
  const [el, setEl] = useState<T | null>(null)
  const [w, setW] = useState(0)
  useEffect(() => {
    if (!el) return
    setW(Math.floor(el.getBoundingClientRect().width))
    const ro = new ResizeObserver(([e]) => setW(Math.floor(e.contentRect.width)))
    ro.observe(el)
    return () => ro.disconnect()
  }, [el])
  return [setEl, w] as const
}

// ---------- tile ----------

export const Tile = memo(function Tile({ item, width, height, onClick }: { item: Item; width: number; height: number; onClick: () => void }) {
  const { favs } = useContext(Library)
  const [state, setState] = useState<'loading' | 'ok' | 'error'>('loading')
  const fav = favs[item.id] ?? item.favorite
  const bg = hashURL(item.thumbhash)
  return (
    <button onClick={onClick} style={{ width, height, backgroundImage: bg ? `url(${bg})` : undefined }}
      className="group relative shrink-0 overflow-hidden bg-chip bg-cover bg-center outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-accent)]"
      aria-label={`${item.video ? 'Video' : 'Foto'} vom ${dayLabel(item.takenAt)}`}>
      {state !== 'error' && (
        <img src={media('thumbnail', item.id)} alt="" loading="lazy" decoding="async" draggable={false}
          onLoad={() => setState('ok')} onError={() => setState('error')}
          className={cx('size-full object-cover transition-[opacity,transform] duration-300 group-hover:scale-[1.03]', state === 'ok' ? 'opacity-100' : 'opacity-0')} />
      )}
      {state === 'error' && (
        <span className="absolute inset-0 grid place-items-center bg-black/20 text-white/80" title="Vorschau wird in Immich noch erstellt">
          <ImageOff className="size-5" />
        </span>
      )}
      <span className="pointer-events-none absolute inset-0 bg-gradient-to-b from-black/25 via-transparent to-black/30 opacity-0 transition group-hover:opacity-100" />
      {item.video && (
        <span className="absolute right-1.5 top-1.5 flex items-center gap-1 rounded-full bg-black/45 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur">
          <Play className="size-2.5 fill-white" />{fmtDuration(item.duration)}
        </span>
      )}
      {!item.video && item.liveVideoId && (
        <span className="absolute right-1.5 top-1.5 rounded-full bg-black/45 px-1.5 py-0.5 text-[9px] font-semibold tracking-wide text-white backdrop-blur">LIVE</span>
      )}
      {fav && <Heart className="absolute bottom-1.5 left-1.5 size-3.5 fill-white text-white drop-shadow" />}
    </button>
  )
})

/** Items laid out as justified rows; `offset` is the index of items[0] in the viewer list. */
export function Rows({ items, width, offset, onOpen }: { items: Item[]; width: number; offset: number; onOpen: (index: number) => void }) {
  const { zoom } = useContext(Library)
  const rows = useMemo(() => justify(items, width, ZOOM[zoom], GAP, offset), [items, width, zoom, offset])
  return (
    <div className="flex flex-col" style={{ gap: GAP }}>
      {rows.map((r, i) => (
        <div key={i} className="flex" style={{ gap: GAP, height: r.height }}>
          {r.items.map((c) => <Tile key={c.item.id} item={c.item} width={c.width} height={r.height} onClick={() => onOpen(c.index)} />)}
        </div>
      ))}
    </div>
  )
}

// ---------- timeline (month buckets) ----------

/** Estimated height of an unloaded month, so the scrollbar and the time rail are right from the start. */
const estimate = (count: number, width: number, zoom: number) => {
  if (!width) return 400
  const perRow = Math.max(1, Math.floor(width / (ZOOM[zoom] * 1.33)))
  return Math.ceil(count / perRow) * (ZOOM[zoom] + GAP)
}

function Month({ bucket, items, width, offset, onVisible, onOpen }: {
  bucket: Bucket; items: Item[] | undefined; width: number; offset: number; onVisible: () => void; onOpen: (i: number) => void
}) {
  const { scroller, zoom } = useContext(Library)
  const ref = useRef<HTMLElement>(null)
  useEffect(() => {
    if (items || !ref.current) return
    const io = new IntersectionObserver((e) => { if (e[0].isIntersecting) onVisible() }, { root: scroller, rootMargin: '1200px 0px' })
    io.observe(ref.current)
    return () => io.disconnect()
  }, [items, scroller, onVisible])
  return (
    <section ref={ref} id={`m-${bucket.timeBucket}`} data-bucket={bucket.timeBucket} className="scroll-mt-2">
      <h3 className="sticky top-0 z-10 -mx-1 mb-2 bg-[var(--glass-strong)] px-1 py-1.5 text-[17px] font-semibold tracking-tight backdrop-blur">
        {monthLabel(bucket.timeBucket)} <span className="ml-1 text-sm font-normal text-muted">{bucket.count}</span>
      </h3>
      {items ? <Rows items={items} width={width} offset={offset} onOpen={onOpen} />
        : <div className="rounded-lg bg-chip/60" style={{ height: estimate(bucket.count, width, zoom) }} />}
    </section>
  )
}

export function Timeline({ filter, empty }: { filter: TimelineFilter; empty: React.ReactNode }) {
  const ctx = useContext(Library)
  const [buckets, setBuckets] = useState<Bucket[] | null>(null)
  const [loaded, setLoaded] = useState<Record<string, Item[]>>({})
  const [err, setErr] = useState('')
  const pending = useRef(new Set<string>())
  const [ref, width] = useWidth<HTMLDivElement>()
  const fkey = JSON.stringify(filter)

  useEffect(() => {
    setBuckets(null); setLoaded({}); setErr(''); pending.current.clear()
    loadBuckets(JSON.parse(fkey)).then(setBuckets).catch((e) => setErr(e.message))
  }, [fkey])

  const load = useCallback(async (b: string) => {
    if (pending.current.has(b)) return null
    pending.current.add(b)
    try {
      const items = await loadBucket(JSON.parse(fkey), b)
      setLoaded((l) => ({ ...l, [b]: items }))
      return items
    } catch (e) {
      pending.current.delete(b)
      setErr((e as Error).message)
      return null
    }
  }, [fkey])

  // index of each month's first item in the flat list of loaded items
  const { flat, offsets } = useMemo(() => {
    const flat: Item[] = []
    const offsets: Record<string, number> = {}
    for (const b of buckets ?? []) {
      offsets[b.timeBucket] = flat.length
      if (loaded[b.timeBucket]) flat.push(...loaded[b.timeBucket])
    }
    return { flat, offsets }
  }, [buckets, loaded])

  // the viewer can ask for the next month when it reaches the end of what is loaded
  const flatRef = useRef(flat)
  flatRef.current = flat
  const more = useCallback(async () => {
    const next = buckets?.find((b) => !loaded[b.timeBucket] && !pending.current.has(b.timeBucket))
    if (!next) return null
    const items = await load(next.timeBucket)
    return items ? [...flatRef.current, ...items] : null
  }, [buckets, loaded, load])

  if (err && !buckets) return <ErrorNote>{err}</ErrorNote>
  if (!buckets) return <div className="grid h-60 place-items-center"><Spinner /></div>
  if (buckets.length === 0) return <>{empty}</>
  return (
    <div className="flex gap-3">
      <div ref={ref} className="min-w-0 flex-1 space-y-6">
        {err && <ErrorNote>{err}</ErrorNote>}
        {width > 0 && buckets.map((b) => (
          <Month key={b.timeBucket} bucket={b} items={loaded[b.timeBucket]} width={width} offset={offsets[b.timeBucket]}
            onVisible={() => load(b.timeBucket)} onOpen={(i) => ctx.open(flatRef.current, i, more)} />
        ))}
      </div>
      <TimeRail buckets={buckets} />
    </div>
  )
}

/** Year/month jump bar on the right edge. */
function TimeRail({ buckets }: { buckets: Bucket[] }) {
  const { scroller } = useContext(Library)
  const [active, setActive] = useState<string | undefined>(buckets[0]?.timeBucket)
  useEffect(() => {
    if (!scroller) return
    const on = () => {
      const top = scroller.getBoundingClientRect().top + 40
      let cur: string | undefined = buckets[0]?.timeBucket
      for (const el of scroller.querySelectorAll<HTMLElement>('[data-bucket]')) {
        if (el.getBoundingClientRect().top <= top) cur = el.dataset.bucket
        else break
      }
      setActive(cur)
    }
    scroller.addEventListener('scroll', on, { passive: true })
    return () => scroller.removeEventListener('scroll', on)
  }, [scroller, buckets])
  if (buckets.length < 3) return null
  const years: { year: string; months: Bucket[] }[] = []
  for (const b of buckets) {
    const y = b.timeBucket.slice(0, 4)
    if (!years.length || years[years.length - 1].year !== y) years.push({ year: y, months: [] })
    years[years.length - 1].months.push(b)
  }
  const jump = (b: string) => document.getElementById(`m-${b}`)?.scrollIntoView({ block: 'start' })
  return (
    <nav aria-label="Zeitleiste" className="sticky top-0 hidden max-h-[calc(100vh-12rem)] w-12 shrink-0 overflow-y-auto py-1 text-right scroll-thin md:block">
      {years.map((y) => (
        <div key={y.year} className="mb-2">
          <button onClick={() => jump(y.months[0].timeBucket)} className="block w-full text-xs font-semibold hover:text-[var(--color-accent)]">{y.year}</button>
          {y.months.map((m) => (
            <button key={m.timeBucket} onClick={() => jump(m.timeBucket)}
              className={cx('block w-full text-[11px] leading-5 transition hover:text-[var(--fg)]', active === m.timeBucket ? 'font-semibold text-[var(--color-accent)]' : 'text-muted')}>
              {new Date(+m.timeBucket.slice(0, 4), +m.timeBucket.slice(5, 7) - 1, 1).toLocaleDateString(LOC, { month: 'short' }).replace('.', '')}
            </button>
          ))}
        </div>
      ))}
    </nav>
  )
}

// ---------- search-based lists (photos only, videos only, places, search) ----------

export function Stream({ query, grouped = true, empty }: { query: SearchQuery; grouped?: boolean; empty: React.ReactNode }) {
  const ctx = useContext(Library)
  const [items, setItems] = useState<Item[]>([])
  const [page, setPage] = useState(0)
  const [more, setMore] = useState(true)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')
  const [ref, width] = useWidth<HTMLDivElement>()
  const sentinel = useRef<HTMLDivElement>(null)
  const qs = JSON.stringify(query)
  const busy = useRef(false)

  const loadPage = useCallback(async (p: number) => {
    if (busy.current) return null
    busy.current = true
    setLoading(true)
    try {
      const r = await search(JSON.parse(qs), p)
      setItems((a) => (p === 1 ? r.items : [...a, ...r.items]))
      setMore(r.more)
      setPage(p)
      return r
    } catch (e) {
      setErr((e as Error).message)
      setMore(false)
      return null
    } finally {
      busy.current = false
      setLoading(false)
    }
  }, [qs])
  useEffect(() => { setItems([]); setErr(''); setMore(true); loadPage(1) }, [loadPage])
  useEffect(() => {
    const el = sentinel.current
    if (!el || !more) return
    const io = new IntersectionObserver((e) => { if (e[0].isIntersecting && !busy.current) loadPage(page + 1) }, { root: ctx.scroller, rootMargin: '1000px 0px' })
    io.observe(el)
    return () => io.disconnect()
  }, [more, page, loadPage, ctx.scroller])

  const itemsRef = useRef(items)
  itemsRef.current = items
  const loadMore = useCallback(async () => {
    if (!more) return null
    const r = await loadPage(page + 1)
    return r ? [...itemsRef.current, ...r.items] : null
  }, [more, page, loadPage])
  const open = (i: number) => ctx.open(itemsRef.current, i, loadMore)

  const months = useMemo(() => {
    if (!grouped) return [{ key: 'all', label: '', items, offset: 0 }]
    const out: { key: string; label: string; items: Item[]; offset: number }[] = []
    items.forEach((it, i) => {
      const k = it.takenAt.slice(0, 7)
      if (!out.length || out[out.length - 1].key !== k) out.push({ key: k, label: monthLabel(it.takenAt), items: [], offset: i })
      out[out.length - 1].items.push(it)
    })
    return out
  }, [items, grouped])

  if (err && items.length === 0) return <ErrorNote>{err}</ErrorNote>
  if (!loading && items.length === 0 && !more) return <>{empty}</>
  return (
    <div ref={ref} className="space-y-6">
      {width > 0 && months.map((m) => (
        <section key={m.key}>
          {m.label && <h3 className="sticky top-0 z-10 -mx-1 mb-2 bg-[var(--glass-strong)] px-1 py-1.5 text-[17px] font-semibold tracking-tight backdrop-blur">{m.label}</h3>}
          <Rows items={m.items} width={width} offset={m.offset} onOpen={open} />
        </section>
      ))}
      <div ref={sentinel} className="grid h-16 place-items-center text-muted">{loading && <Loader2 className="size-5 animate-spin" />}</div>
    </div>
  )
}

