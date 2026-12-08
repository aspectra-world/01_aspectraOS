// More household widgets (who is home, chores, meal plan, departures, power
// price), the doorbell pop-up and the photo frame for the idle wall tablet.
import { AnimatePresence, motion } from 'framer-motion'
import { Bell, Check, Home as HomeIcon, Search, Undo2, X, Zap } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { apiSrc, get, post, put } from '../../lib/api'
import { cx, Spinner } from '../../components/ui'
import { NovaEmpty } from '../../components/Nova'
import { cameraSrc } from '../home/lib'
import { LOC } from '../../lib/i18n'

const useHouseholdReload = (kind: string, reload: () => void) => {
  useEffect(() => {
    const f = (e: Event) => { if ((e as CustomEvent).detail?.kind === kind) reload() }
    window.addEventListener('aspectra-household', f)
    return () => window.removeEventListener('aspectra-household', f)
  }, [kind, reload])
}

// ---------- who is home ----------

type Person = { id: string; name: string; state: string; home: boolean; since: string }
const ago = (iso: string) => {
  const m = Math.round((Date.now() - new Date(iso).getTime()) / 60000)
  if (!iso || Number.isNaN(m)) return ''
  if (m < 60) return `seit ${Math.max(1, m)} min`
  if (m < 24 * 60) return `seit ${Math.round(m / 60)} h`
  return `seit ${Math.round(m / 1440)} Tagen`
}

export function PeopleWidget() {
  const [p, setP] = useState<Person[] | null>(null)
  useEffect(() => {
    const load = () => get<{ people: Person[] }>('/home/people').then((x) => setP(x.people)).catch(() => setP([]))
    load()
    const t = setInterval(load, 30_000)
    return () => clearInterval(t)
  }, [])
  if (!p) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (p.length === 0) return <NovaEmpty pose="think" title="Keine Personen" small>In Home Assistant unter Einstellungen → Personen anlegen (z. B. mit der Companion-App).</NovaEmpty>
  const home = p.filter((x) => x.home).length
  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <div className="flex items-center gap-2 text-sm font-semibold"><HomeIcon className="size-4 text-[var(--color-accent)]" />{home === 0 ? 'Niemand zu Hause' : home === p.length ? 'Alle zu Hause' : `${home} von ${p.length} zu Hause`}</div>
      <div className="flex flex-wrap gap-3">
        {p.map((x) => (
          <div key={x.id} className="flex items-center gap-2" title={`${x.name}: ${x.home ? 'zu Hause' : x.state === 'not_home' ? 'unterwegs' : x.state} ${ago(x.since)}`}>
            <span className={cx('grid size-10 place-items-center rounded-full text-sm font-semibold', x.home ? 'bg-[var(--color-accent)] text-white' : 'bg-chip text-muted')}>{x.name.slice(0, 1).toUpperCase()}</span>
            <span className="text-sm leading-tight"><span className="block">{x.name}</span><span className="block text-xs text-muted">{x.home ? 'zu Hause' : x.state === 'not_home' ? 'unterwegs' : x.state}</span></span>
          </div>
        ))}
      </div>
    </div>
  )
}

// ---------- chores ----------

type Chore = { id: string; title: string; every: number; days: number[]; assignee: string; points: number; lastDone: number; lastBy: string; due: boolean; overdue: number; doneToday: boolean }

export function ChoresWidget({ editing, me }: { editing: boolean; me: string }) {
  const [d, setD] = useState<{ chores: Chore[]; scores: Record<string, number> } | null>(null)
  const [ask, setAsk] = useState<Chore | null>(null)
  const load = useMemo(() => () => get<{ chores: Chore[]; scores: Record<string, number> }>('/chores').then(setD).catch(() => setD({ chores: [], scores: {} })), [])
  useEffect(() => { load() }, [load])
  useHouseholdReload('chores', load)
  if (!d) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (d.chores.length === 0) return <NovaEmpty pose="coffee" title="Noch kein Putzplan" small>Aufgaben legst du in den Einstellungen des Widgets an.</NovaEmpty>
  const names = [...new Set([...d.chores.map((c) => c.assignee).filter(Boolean), ...Object.keys(d.scores), me].filter(Boolean))]
  const shown = d.chores.filter((c) => c.due || c.doneToday)
  const done = (c: Chore, by: string, undo = false) => post<typeof d>(`/chores/${c.id}/done`, { by, undo }).then(setD).catch(() => {})
  const board = Object.entries(d.scores).sort((a, b) => b[1] - a[1])
  return (
    <div className="relative flex h-full flex-col gap-2 p-4">
      <div className="flex items-center justify-between text-sm font-semibold"><span>Heute zu tun</span>
        {board.length > 0 && <span className="truncate pl-2 text-xs font-normal text-muted">Diese Woche: {board.slice(0, 3).map(([n, p]) => `${n} ${p}`).join(' · ')}</span>}</div>
      <div className="scroll-thin min-h-0 flex-1 space-y-1 overflow-y-auto">
        {shown.length === 0 && <div className="pt-3 text-center text-sm text-muted">Alles erledigt.</div>}
        {shown.map((c) => (
          <div key={c.id} className="flex items-center gap-2.5 py-1">
            <button disabled={editing} aria-label={c.doneToday ? 'Rückgängig' : 'Erledigt'} onClick={() => (c.doneToday ? done(c, '', true) : names.length > 1 ? setAsk(c) : done(c, names[0] ?? ''))}
              className={cx('grid size-7 shrink-0 place-items-center rounded-full border', c.doneToday ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white' : 'border-line')}>
              {c.doneToday ? <Check className="size-4" /> : null}
            </button>
            <span className={cx('min-w-0 flex-1 truncate text-[15px]', c.doneToday && 'text-muted line-through')}>{c.title}</span>
            <span className="shrink-0 text-xs text-muted">{c.doneToday ? c.lastBy : c.overdue > 0 ? `${c.overdue} T überfällig` : c.assignee}</span>
          </div>
        ))}
      </div>
      {ask && (
        <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 rounded-[inherit] [background:var(--panel)] p-4">
          <div className="text-sm">Wer hat „{ask.title}“ erledigt?</div>
          <div className="flex flex-wrap justify-center gap-2">{names.map((n) => <button key={n} onClick={() => { done(ask, n); setAsk(null) }} className="rounded-full bg-chip px-4 py-2 text-sm">{n}</button>)}</div>
          <button onClick={() => setAsk(null)} className="text-xs text-muted"><Undo2 className="mr-1 inline size-3" />Abbrechen</button>
        </div>
      )}
    </div>
  )
}

export function ChoresEditor() {
  const [list, setList] = useState<Chore[] | null>(null)
  const [saved, setSaved] = useState('')
  useEffect(() => { get<{ chores: Chore[] }>('/chores').then((x) => { setList(x.chores); setSaved(JSON.stringify(x.chores)) }).catch(() => setList([])) }, [])
  if (!list) return <Spinner />
  const set = (i: number, p: Partial<Chore>) => setList(list.map((x, j) => (j === i ? { ...x, ...p } : x)))
  const DAYS = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa']
  return (
    <div className="space-y-2 text-sm">
      <div className="text-[13px] font-medium text-muted">Aufgaben (für alle Wandtablets gleich)</div>
      {list.map((c, i) => (
        <div key={c.id || i} className="space-y-2 rounded-xl bg-chip p-2.5">
          <div className="flex gap-2">
            <input value={c.title} maxLength={60} onChange={(e) => set(i, { title: e.target.value })} placeholder="z. B. Müll rausbringen" className="h-9 min-w-0 flex-1 rounded-lg border border-line bg-[var(--glass)] px-2" />
            <input value={c.assignee} maxLength={30} onChange={(e) => set(i, { assignee: e.target.value })} placeholder="Wer" className="h-9 w-20 rounded-lg border border-line bg-[var(--glass)] px-2" />
            <button aria-label="Entfernen" onClick={() => setList(list.filter((_, j) => j !== i))} className="text-muted"><X className="size-4" /></button>
          </div>
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            {DAYS.map((d, k) => { const on = c.days.includes(k); return <button key={d} onClick={() => set(i, { days: on ? c.days.filter((x) => x !== k) : [...c.days, k] })} className={cx('size-7 rounded-full', on ? 'bg-[var(--color-accent)] text-white' : 'bg-[var(--glass)]')}>{d}</button> })}
            {c.days.length === 0 && <>alle <input inputMode="numeric" value={String(c.every)} onChange={(e) => set(i, { every: +e.target.value.replace(/\D/g, '') || 1 })} className="h-7 w-10 rounded-lg border border-line bg-[var(--glass)] text-center" /> Tage</>}
            <span className="ml-auto">Punkte <input inputMode="numeric" value={String(c.points)} onChange={(e) => set(i, { points: +e.target.value.replace(/\D/g, '') })} className="h-7 w-9 rounded-lg border border-line bg-[var(--glass)] text-center" /></span>
          </div>
        </div>
      ))}
      <div className="flex justify-between gap-2">
        <button className="text-[var(--color-accent)]" onClick={() => setList([...list, { id: '', title: '', every: 7, days: [], assignee: '', points: 1, lastDone: 0, lastBy: '', due: false, overdue: 0, doneToday: false }])}>+ Aufgabe</button>
        <button disabled={JSON.stringify(list) === saved} className="rounded-lg bg-[var(--color-accent)] px-3 py-1.5 text-white disabled:opacity-40"
          onClick={() => put<{ chores: Chore[] }>('/chores', list.filter((c) => c.title.trim())).then((x) => { setList(x.chores); setSaved(JSON.stringify(x.chores)) })}>Speichern</button>
      </div>
    </div>
  )
}

// ---------- meal plan ----------

type Meal = { date: string; lunch: string; dinner: string }

export function MealsWidget({ editing, days }: { editing: boolean; days: number }) {
  const [m, setM] = useState<Meal[] | null>(null)
  const [edit, setEdit] = useState<Meal | null>(null)
  const load = useMemo(() => () => get<{ days: Meal[] }>(`/meals?days=${days}`).then((x) => setM(x.days)).catch(() => setM([])), [days])
  useEffect(() => { load() }, [load])
  useHouseholdReload('meals', load)
  if (!m) return <div className="grid h-full place-items-center"><Spinner /></div>
  const label = (d: string, i: number) => (i === 0 ? 'Heute' : i === 1 ? 'Morgen' : new Date(d + 'T12:00').toLocaleDateString(LOC, { weekday: 'short', day: 'numeric', month: 'numeric' }))
  return (
    <div className="relative flex h-full flex-col p-4">
      <div className="mb-2 text-sm font-semibold">Essensplan</div>
      <div className="scroll-thin min-h-0 flex-1 space-y-1.5 overflow-y-auto">
        {m.map((x, i) => (
          <button key={x.date} disabled={editing} onClick={() => setEdit(x)} className="flex w-full items-baseline gap-3 rounded-lg px-1 py-1 text-left hover:bg-chip">
            <span className="w-20 shrink-0 text-xs text-muted">{label(x.date, i)}</span>
            <span className="min-w-0 flex-1 truncate text-[15px]">{[x.lunch, x.dinner].filter(Boolean).join(' · ') || <span className="text-muted">–</span>}</span>
          </button>
        ))}
      </div>
      {edit && (
        <form className="absolute inset-0 z-10 flex flex-col justify-center gap-2 rounded-[inherit] [background:var(--panel)] p-4" onSubmit={(e) => { e.preventDefault(); put('/meals', edit).then(() => { setEdit(null); load() }) }}>
          <div className="text-sm font-semibold">{new Date(edit.date + 'T12:00').toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long' })}</div>
          <input autoFocus value={edit.lunch} maxLength={80} onChange={(e) => setEdit({ ...edit, lunch: e.target.value })} placeholder="Mittag" className="h-10 rounded-xl border border-line bg-chip px-3" />
          <input value={edit.dinner} maxLength={80} onChange={(e) => setEdit({ ...edit, dinner: e.target.value })} placeholder="Abend" className="h-10 rounded-xl border border-line bg-chip px-3" />
          <div className="flex justify-end gap-2"><button type="button" onClick={() => setEdit(null)} className="px-3 py-1.5 text-sm text-muted">Abbrechen</button><button className="rounded-lg bg-[var(--color-accent)] px-3 py-1.5 text-sm text-white">Speichern</button></div>
        </form>
      )}
    </div>
  )
}

// ---------- departures ----------

type Dep = { line: string; product: string; direction: string; when: string; planned: string; delay: number; platform?: string; cancelled: boolean }
export const PRODUCTS: Record<string, string> = { bus: 'Bus', tram: 'Tram', subway: 'U-Bahn', suburban: 'S-Bahn', regional: 'Regionalbahn', regionalExpress: 'RE', national: 'IC/EC', nationalExpress: 'ICE', ferry: 'Fähre' }

export function DeparturesWidget({ stop, name, products, walk, tall }: { stop?: string; name?: string; products?: string; walk?: string; tall: boolean }) {
  const [d, setD] = useState<Dep[] | null>(null)
  const [err, setErr] = useState('')
  const [, tick] = useState(0)
  useEffect(() => {
    if (!stop) return
    const load = () => get<{ departures: Dep[] }>(`/transit/departures?stop=${stop}`).then((x) => { setD(x.departures); setErr('') }).catch((e) => setErr(e.message))
    load()
    const t = setInterval(load, 60_000)
    const u = setInterval(() => tick((x) => x + 1), 20_000)
    return () => { clearInterval(t); clearInterval(u) }
  }, [stop])
  if (!stop) return <NovaEmpty pose="point" title="Haltestelle wählen" small>In den Einstellungen des Widgets.</NovaEmpty>
  if (err && !d) return <NovaEmpty pose="worried" title="Fahrplan nicht erreichbar" small>{err}</NovaEmpty>
  if (!d) return <div className="grid h-full place-items-center"><Spinner /></div>
  const allowed = (products ?? '').split(',').filter(Boolean)
  const walkMs = (Number(walk) || 0) * 60000
  const list = d.filter((x) => (!allowed.length || allowed.includes(x.product)) && new Date(x.when).getTime() - Date.now() >= walkMs).slice(0, tall ? 10 : 4)
  const mins = (x: Dep) => Math.max(0, Math.round((new Date(x.when).getTime() - Date.now()) / 60000))
  return (
    <div className="flex h-full flex-col p-4">
      <div className="mb-2 truncate text-sm font-semibold">{name ?? 'Abfahrten'}</div>
      <div className="scroll-thin min-h-0 flex-1 space-y-1.5 overflow-y-auto">
        {list.length === 0 && <div className="pt-3 text-center text-sm text-muted">In der nächsten Stunde nichts.</div>}
        {list.map((x, i) => (
          <div key={i} className={cx('flex items-center gap-3 text-[15px]', x.cancelled && 'opacity-50')}>
            <span className="w-14 shrink-0 rounded-md bg-chip px-1.5 py-0.5 text-center text-xs font-semibold">{x.line}</span>
            <span className={cx('min-w-0 flex-1 truncate', x.cancelled && 'line-through')}>{x.direction}</span>
            {x.platform && <span className="hidden text-xs text-muted @xs:inline">Gl. {x.platform}</span>}
            <span className="w-16 shrink-0 text-right tabular-nums">
              {x.cancelled ? <span className="text-xs text-red-500">fällt aus</span> : <>{mins(x) === 0 ? 'jetzt' : `${mins(x)} min`}{x.delay >= 60 && <span className="block text-[11px] text-amber-500">+{Math.round(x.delay / 60)}</span>}</>}
            </span>
          </div>
        ))}
      </div>
    </div>
  )
}

export function StopPick({ cfg, set }: { cfg: Record<string, string>; set: (k: string, v: string) => void }) {
  const [q, setQ] = useState(cfg.name ?? '')
  const [res, setRes] = useState<{ id: string; name: string }[]>([])
  const [busy, setBusy] = useState(false)
  const sel = (cfg.products ?? '').split(',').filter(Boolean)
  return (
    <div className="space-y-3 text-sm">
      <form className="flex gap-2" onSubmit={async (e) => { e.preventDefault(); setBusy(true); try { setRes((await get<{ stops: { id: string; name: string }[] }>(`/transit/stops?q=${encodeURIComponent(q)}`)).stops) } finally { setBusy(false) } }}>
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Haltestelle suchen, z. B. Köln Neumarkt" className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-chip px-3" />
        <button className="grid size-10 place-items-center rounded-xl bg-chip" aria-label="Suchen">{busy ? <Spinner className="size-4" /> : <Search className="size-4" />}</button>
      </form>
      {res.length > 0 && <div className="space-y-1">{res.map((s) => <button key={s.id} onClick={() => { set('stop', s.id); set('name', s.name); setRes([]); setQ(s.name) }} className={cx('block w-full rounded-lg px-2 py-1.5 text-left hover:bg-chip', cfg.stop === s.id && 'bg-chip')}>{s.name}</button>)}</div>}
      {cfg.stop && <div className="text-xs text-muted">Gewählt: {cfg.name}</div>}
      <div className="space-y-1.5"><div className="text-[13px] font-medium text-muted">Nur diese Verkehrsmittel</div>
        <div className="flex flex-wrap gap-1.5">{Object.entries(PRODUCTS).map(([k, l]) => { const on = sel.includes(k); return <button key={k} onClick={() => set('products', (on ? sel.filter((x) => x !== k) : [...sel, k]).join(','))} className={cx('rounded-full border px-2.5 py-1 text-xs', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{l}</button> })}</div></div>
      <label className="flex items-center gap-2">Fußweg zur Haltestelle <input inputMode="numeric" value={cfg.walk ?? ''} onChange={(e) => set('walk', e.target.value.replace(/\D/g, '').slice(0, 2))} placeholder="0" className="h-9 w-14 rounded-lg border border-line bg-chip text-center" /> Minuten</label>
      <p className="text-xs text-muted">Der Fahrplan-Dienst wird unter Einstellungen → Zuhause eingestellt. Übertragen wird nur die Haltestelle.</p>
    </div>
  )
}

// ---------- electricity price ----------

type PSlot = { start: string; end: string; ct: number }
type PView = { provider: string; now: PSlot | null; slots: PSlot[]; cheapest: PSlot | null; average: number; error?: string }

export function PowerPriceWidget({ tall }: { tall: boolean }) {
  const [v, setV] = useState<PView | null>(null)
  useEffect(() => {
    const load = () => get<PView>('/power/price').then(setV).catch(() => {})
    load()
    const t = setInterval(load, 5 * 60_000)
    return () => clearInterval(t)
  }, [])
  if (!v) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (v.provider === 'off') return <NovaEmpty pose="point" title="Kein Stromtarif" small>Ein Admin trägt ihn unter Einstellungen → Zuhause ein (aWATTar oder Tibber).</NovaEmpty>
  if (!v.now) return <NovaEmpty pose="worried" title="Keine Strompreise" small>{v.error}</NovaEmpty>
  const today = new Date().toDateString()
  const bars = v.slots.filter((s) => tall || new Date(s.start).toDateString() === today)
  const max = Math.max(...bars.map((s) => s.ct), 1)
  const t = (iso: string) => new Date(iso).toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })
  const cheap = v.now.ct <= v.average * 0.9
  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <div className="flex items-start gap-3">
        <Zap className={cx('mt-1 size-5 shrink-0', cheap ? 'text-emerald-500' : 'text-[var(--color-accent)]')} />
        <div><div className="text-xs text-muted">Jetzt</div><div className="font-display text-2xl tabular-nums">{v.now.ct.toLocaleString(LOC, { maximumFractionDigits: 1 })} ct</div><div className="text-xs text-muted">Schnitt heute {v.average.toLocaleString(LOC, { maximumFractionDigits: 1 })} ct</div></div>
        {v.cheapest && <div className="ml-auto text-right"><div className="text-xs text-muted">Am günstigsten</div><div className="font-display text-lg tabular-nums">{t(v.cheapest.start)}–{t(v.cheapest.end)}</div><div className="text-xs text-muted">{v.cheapest.ct.toLocaleString(LOC, { maximumFractionDigits: 1 })} ct/kWh</div></div>}
      </div>
      <div className="flex min-h-10 flex-1 items-end gap-[2px]" aria-label="Preis pro Stunde">
        {bars.map((s) => {
          const nowBar = Date.now() >= new Date(s.start).getTime() && Date.now() < new Date(s.end).getTime()
          return <div key={s.start} title={`${t(s.start)}: ${s.ct.toLocaleString(LOC)} ct/kWh`} className={cx('flex-1 rounded-t-[3px]', nowBar ? 'bg-[var(--color-accent)]' : v.cheapest?.start === s.start ? 'bg-emerald-500/70' : 'bg-[var(--color-accent)]/35')} style={{ height: `${Math.max(4, (s.ct / max) * 100)}%` }} />
        })}
      </div>
    </div>
  )
}

// ---------- doorbell pop-up ----------

function chime() {
  try {
    const ctx = new AudioContext()
    ;[[880, 0], [660, 0.35]].forEach(([f, at]) => {
      const o = ctx.createOscillator(), g = ctx.createGain()
      o.frequency.value = f
      g.gain.setValueAtTime(0.0001, ctx.currentTime + at)
      g.gain.exponentialRampToValueAtTime(0.25, ctx.currentTime + at + 0.02)
      g.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + at + 0.9)
      o.connect(g).connect(ctx.destination)
      o.start(ctx.currentTime + at)
      o.stop(ctx.currentTime + at + 1)
    })
  } catch { /* no audio */ }
}

/** Shows who rang (camera live) on every screen; mounted once per shell. */
export function DoorbellPopup() {
  const [ring, setRing] = useState<{ camera: string; name: string; seconds: number; at: number } | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => {
    const f = (e: Event) => {
      const d = (e as CustomEvent).detail
      setRing(d)
      chime()
      clearTimeout(timer.current)
      timer.current = setTimeout(() => setRing(null), (d.seconds || 60) * 1000)
    }
    window.addEventListener('aspectra-doorbell', f)
    return () => { window.removeEventListener('aspectra-doorbell', f); clearTimeout(timer.current) }
  }, [])
  return (
    <AnimatePresence>
      {ring && (
        <motion.div className="fixed inset-0 z-[90] grid place-items-center bg-black/70 p-4" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onClick={() => setRing(null)}>
          <motion.div initial={{ scale: 0.96 }} animate={{ scale: 1 }} className="w-full max-w-3xl overflow-hidden rounded-3xl [background:var(--panel)] shadow-2xl" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Es klingelt">
            <div className="flex items-center gap-3 px-5 py-3.5">
              <Bell className="size-5 text-[var(--color-accent)]" />
              <span className="flex-1 font-display text-lg">Es klingelt – {ring.name}</span>
              <button onClick={() => setRing(null)} aria-label="Schließen" className="grid size-9 place-items-center rounded-full bg-chip"><X className="size-4" /></button>
            </div>
            {ring.camera ? <img src={cameraSrc(ring.camera, 'stream')} alt="Kamera an der Tür" className="aspect-video w-full bg-black object-contain" />
              : <div className="grid aspect-video place-items-center bg-black text-sm text-white/60">Keine Kamera gewählt</div>}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  )
}

// ---------- photo frame ----------

type Asset = { id: string }

async function photoIds(source: string, album?: string): Promise<string[]> {
  type R = { assets?: { items?: Asset[] } } | Asset[]
  const ids = (r: R) => (Array.isArray(r) ? r : r.assets?.items ?? []).map((a) => a.id)
  if (source === 'favorites') return ids(await post<R>('/photos/search', { favorite: true, type: 'IMAGE', size: 250, page: 1 }))
  if (source === 'album' && album) return ids(await post<R>('/photos/search', { albumIds: [album], type: 'IMAGE', size: 250, page: 1 }))
  if (source === 'memories') {
    const now = new Date()
    const out: string[] = []
    for (let y = 1; y <= 15 && out.length < 60; y++) {
      const d = new Date(now.getFullYear() - y, now.getMonth(), now.getDate())
      const next = new Date(d.getTime() + 86400_000)
      out.push(...ids(await post<R>('/photos/search', { takenAfter: d.toISOString(), takenBefore: next.toISOString(), type: 'IMAGE', size: 40, page: 1 }).catch(() => ({} as R))))
    }
    if (out.length) return out
  }
  return ids(await post<R>('/photos/random', {}))
}

/** Full-screen slideshow while the wall tablet is idle; a small clock stays. */
export function PhotoFrame({ source, album, seconds, onWake }: { source?: string; album?: string; seconds?: number; onWake: () => void }) {
  const [list, setList] = useState<string[] | null>(null)
  const [i, setI] = useState(0)
  const [now, setNow] = useState(new Date())
  useEffect(() => { photoIds(source ?? 'random', album).then((l) => setList(l.sort(() => Math.random() - 0.5))).catch(() => setList([])) }, [source, album])
  useEffect(() => {
    const t = setInterval(() => setI((x) => x + 1), Math.max(5, seconds || 15) * 1000)
    const c = setInterval(() => setNow(new Date()), 15_000)
    return () => { clearInterval(t); clearInterval(c) }
  }, [seconds])
  const cur = list && list.length ? list[i % list.length] : null
  return (
    <div className="fixed inset-0 z-40 bg-black" onPointerDown={onWake}>
      <AnimatePresence>
        {cur && <motion.img key={cur} src={apiSrc(`/photos/media/preview/${cur}`)} alt="" className="absolute inset-0 size-full object-contain" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 1.5 }} />}
      </AnimatePresence>
      {list && list.length === 0 && <div className="grid h-full place-items-center text-sm text-white/60">Keine Fotos – ist aspectra Photos mit Immich verbunden?</div>}
      <div className="absolute bottom-6 right-8 text-right text-white drop-shadow-[0_1px_6px_rgba(0,0,0,.7)]">
        <div className="font-display text-5xl tabular-nums">{now.toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })}</div>
        <div className="text-sm opacity-80">{now.toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long' })}</div>
      </div>
    </div>
  )
}
