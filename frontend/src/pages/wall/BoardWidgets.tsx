// Household widgets for the wall tablet and home screen: calendar, waste
// collection, shared lists, energy, uptime and Nova.
import { Check, Plus, Trash2, X, Zap } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { del, get, patch, post } from '../../lib/api'
import { greeting } from '../../lib/format'
import { cx, Spinner } from '../../components/ui'
import { NovaEmpty, NovaPic, type NovaPose } from '../../components/Nova'
import { LOC } from '../../lib/i18n'

// ---------- calendar & waste ----------

export type CalEvent = { source: string; title: string; location?: string; start: string; end: string; allDay: boolean; color?: string; waste?: string }
type CalResp = { events: CalEvent[]; problems: { source: string; error: string }[] | null; sources: number; writable?: string[]; names?: Record<string, string> }

export const WASTE: Record<string, { label: string; color: string }> = {
  bio: { label: 'Bio', color: '#8a6a43' }, rest: { label: 'Restmüll', color: '#6b7280' }, papier: { label: 'Papier', color: '#4e9bd6' },
  gelb: { label: 'Gelber Sack', color: '#e0b92e' }, glas: { label: 'Glas', color: '#3f9e6f' }, sperr: { label: 'Sperrmüll', color: '#b5a9eb' },
  schadstoff: { label: 'Schadstoffe', color: '#d9534f' }, other: { label: 'Abholung', color: '#94a3b8' },
}

const dayKey = (d: Date) => `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`
export function dayLabel(d: Date) {
  const today = new Date()
  const diff = Math.round((new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime() - new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime()) / 86400_000)
  if (diff === 0) return 'Heute'
  if (diff === 1) return 'Morgen'
  if (diff === 2) return 'Übermorgen'
  return d.toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'numeric' })
}

export function useCalendar(kind: 'calendar' | 'waste' | '', days: number) {
  const [d, setD] = useState<CalResp | null>(null)
  const [err, setErr] = useState('')
  const [n, setN] = useState(0)
  useEffect(() => {
    const load = () => get<CalResp>(`/calendar/events?days=${days}${kind ? `&kind=${kind}` : ''}`).then((x) => { setD(x); setErr('') }).catch((e) => setErr(e.message))
    load()
    const t = setInterval(load, 15 * 60_000)
    return () => clearInterval(t)
  }, [kind, days, n])
  return { d, err, reload: () => setN((x) => x + 1) }
}

export function CalendarWidget({ days, compact, editing }: { days: number; compact: boolean; editing?: boolean }) {
  const { d, err, reload } = useCalendar('', days)
  const [add, setAdd] = useState(false)
  if (err) return <NovaEmpty pose="worried" title="Kalender nicht erreichbar" small>{err}</NovaEmpty>
  if (!d) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  if (d.sources === 0) return <NovaEmpty pose="point" title="Noch kein Kalender" small>Ein Admin trägt Kalender unter Einstellungen → Kalender & Dienste ein.</NovaEmpty>
  const now = Date.now()
  const evs = d.events.filter((e) => new Date(e.end).getTime() > now)
  const groups: { day: Date; evs: CalEvent[] }[] = []
  for (const e of evs) {
    const s = new Date(Math.max(new Date(e.start).getTime(), now))
    const last = groups[groups.length - 1]
    if (last && dayKey(last.day) === dayKey(s)) last.evs.push(e)
    else groups.push({ day: s, evs: [e] })
  }
  return (
    <div className="scroll-thin relative flex h-full flex-col gap-3 overflow-y-auto p-4">
      {(d.writable?.length ?? 0) > 0 && !editing && <button onClick={() => setAdd(true)} aria-label="Termin eintragen" className="absolute right-3 top-3 grid size-8 place-items-center rounded-full bg-chip text-muted hover:text-[var(--fg)]"><Plus className="size-4" /></button>}
      {add && <AddEvent sources={d.writable!} names={d.names ?? {}} onClose={() => setAdd(false)} onDone={() => { setAdd(false); reload() }} />}
      {groups.length === 0 && <NovaEmpty pose="coffee" title="Nichts geplant" small>Die nächsten {days} Tage sind frei.</NovaEmpty>}
      {groups.map((g) => (
        <div key={dayKey(g.day)}>
          <div className="mb-1 text-xs font-semibold text-muted">{dayLabel(g.day)}</div>
          <div className="space-y-1">
            {g.evs.slice(0, compact ? 3 : 20).map((e, i) => (
              <div key={i} className="flex items-baseline gap-2 text-sm">
                <span className="mt-1 size-2 shrink-0 self-start rounded-full" style={{ background: e.waste ? WASTE[e.waste]?.color : e.color || 'var(--color-accent)' }} />
                <span className="w-11 shrink-0 tabular-nums text-muted">{e.allDay ? 'ganzt.' : new Date(e.start).toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })}</span>
                <span className="min-w-0 flex-1 truncate">{e.title}</span>
              </div>
            ))}
          </div>
        </div>
      ))}
      {d.problems?.map((p) => <div key={p.source} className="text-xs text-amber-500">{p.source}: {p.error}</div>)}
    </div>
  )
}

function Bin({ kind, className }: { kind: string; className?: string }) {
  return <span className={cx('grid shrink-0 place-items-center rounded-xl text-white', className)} style={{ background: WASTE[kind]?.color ?? WASTE.other.color }}><Trash2 className="size-1/2" /></span>
}

export function WasteWidget({ wide }: { wide: boolean }) {
  const { d, err } = useCalendar('waste', 31)
  if (err) return <NovaEmpty pose="worried" title="Abfuhrkalender nicht erreichbar" small>{err}</NovaEmpty>
  if (!d) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  if (d.sources === 0 || (d.events.length === 0 && d.problems?.length)) return <NovaEmpty pose="point" title="Kein Abfuhrkalender" small>Die iCal-Adresse gibt es meist auf der Seite deiner Stadt oder des Entsorgers.</NovaEmpty>
  const today = new Date()
  const upcoming = d.events.filter((e) => dayKey(new Date(e.start)) === dayKey(today) || new Date(e.start) > today)
  if (upcoming.length === 0) return <NovaEmpty pose="coffee" title="Keine Abholung in den nächsten 4 Wochen" small />
  const first = new Date(upcoming[0].start)
  const next = upcoming.filter((e) => dayKey(new Date(e.start)) === dayKey(first))
  const later = upcoming.filter((e) => dayKey(new Date(e.start)) !== dayKey(first)).slice(0, wide ? 4 : 2)
  return (
    <div className={cx('flex h-full gap-4 p-4', wide ? 'items-center' : 'flex-col justify-center')}>
      <div className="flex min-w-0 items-center gap-3">
        <div className="flex -space-x-3">{next.map((e, i) => <Bin key={i} kind={e.waste ?? 'other'} className="size-12 ring-2 ring-[var(--panel)]" />)}</div>
        <div className="min-w-0">
          <div className="text-sm text-muted">{dayLabel(first)}</div>
          <div className="truncate font-display text-2xl leading-tight">{next.map((e) => WASTE[e.waste ?? 'other']?.label ?? e.title).join(' + ')}</div>
        </div>
      </div>
      {later.length > 0 && (
        <div className={cx('min-w-0 space-y-1 text-sm', wide && 'ml-auto')}>
          {later.map((e, i) => (
            <div key={i} className="flex items-center gap-2"><Bin kind={e.waste ?? 'other'} className="size-5 rounded-md" /><span className="truncate">{WASTE[e.waste ?? 'other']?.label}</span><span className="ml-auto pl-2 text-xs text-muted">{dayLabel(new Date(e.start))}</span></div>
          ))}
        </div>
      )}
    </div>
  )
}

function AddEvent({ sources, names, onClose, onDone }: { sources: string[]; names: Record<string, string>; onClose: () => void; onDone: () => void }) {
  const today = new Date()
  const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  const [f, setF] = useState({ source: sources[0], title: '', date: iso(today), time: '18:00', allDay: false, minutes: 60 })
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <form className="absolute inset-0 z-10 flex flex-col gap-2 overflow-y-auto rounded-[inherit] [background:var(--panel)] p-4 text-sm" onSubmit={async (e) => {
      e.preventDefault(); setBusy(true); setErr('')
      const start = f.allDay ? new Date(f.date + 'T00:00') : new Date(`${f.date}T${f.time}`)
      const end = f.allDay ? new Date(start.getTime() + 86400_000) : new Date(start.getTime() + f.minutes * 60000)
      try { await post('/calendar/events', { source: f.source, title: f.title, start: start.toISOString(), end: end.toISOString(), allDay: f.allDay }); onDone() } catch (er) { setErr((er as Error).message) } finally { setBusy(false) }
    }}>
      <div className="font-semibold">Termin eintragen</div>
      <input autoFocus required maxLength={120} value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} placeholder="Was?" className="h-10 rounded-xl border border-line bg-chip px-3" />
      <div className="flex gap-2">
        <input type="date" value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-chip px-2" />
        {!f.allDay && <input type="time" value={f.time} onChange={(e) => setF({ ...f, time: e.target.value })} className="h-10 rounded-xl border border-line bg-chip px-2" />}
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <label className="flex items-center gap-1.5"><input type="checkbox" checked={f.allDay} onChange={(e) => setF({ ...f, allDay: e.target.checked })} />ganztägig</label>
        {!f.allDay && <select value={f.minutes} onChange={(e) => setF({ ...f, minutes: +e.target.value })} className="h-9 rounded-xl border border-line bg-chip px-2">{[30, 60, 90, 120, 180].map((m) => <option key={m} value={m}>{m < 60 ? `${m} min` : `${m / 60} h`}</option>)}</select>}
        {sources.length > 1 && <select value={f.source} onChange={(e) => setF({ ...f, source: e.target.value })} className="h-9 rounded-xl border border-line bg-chip px-2">{sources.map((x) => <option key={x} value={x}>{names[x] ?? x}</option>)}</select>}
      </div>
      {err && <div className="text-xs text-red-500">{err}</div>}
      <div className="mt-auto flex justify-end gap-2"><button type="button" onClick={onClose} className="px-3 py-1.5 text-muted">Abbrechen</button><button disabled={busy || !f.title.trim()} className="rounded-lg bg-[var(--color-accent)] px-3 py-1.5 text-white disabled:opacity-40">Eintragen</button></div>
    </form>
  )
}

// ---------- lists ----------

export type ListItem = { id: string; text: string; done: boolean; by?: string }
export type SharedList = { id: string; name: string; kind: 'shopping' | 'notes'; note?: string; items: ListItem[] }

export function useLists() {
  const [lists, setLists] = useState<SharedList[] | null>(null)
  useEffect(() => {
    get<{ lists: SharedList[] }>('/lists').then((x) => setLists(x.lists)).catch(() => setLists([]))
    const f = (e: Event) => {
      const { list, deleted } = (e as CustomEvent).detail as { list: SharedList; deleted: boolean }
      setLists((cur) => {
        if (!cur) return cur
        if (deleted) return cur.filter((l) => l.id !== list.id)
        return cur.some((l) => l.id === list.id) ? cur.map((l) => (l.id === list.id ? list : l)) : [...cur, list]
      })
    }
    window.addEventListener('aspectra-lists', f)
    return () => window.removeEventListener('aspectra-lists', f)
  }, [])
  return lists
}

export function ListWidget({ id, editing }: { id?: string; editing: boolean }) {
  const lists = useLists()
  const [text, setText] = useState('')
  const [note, setNote] = useState<string | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  if (!lists) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  const l = lists.find((x) => x.id === id) ?? lists[0]
  if (!l) return <NovaEmpty title="Keine Liste" small />
  const base = `/lists/${l.id}`
  if (l.kind === 'notes') {
    return (
      <div className="flex h-full flex-col p-4">
        <div className="mb-2 text-sm font-semibold">{l.name}</div>
        <textarea value={note ?? l.note ?? ''} disabled={editing} placeholder="Notiz für alle …" maxLength={5000}
          onChange={(e) => { const v = e.target.value; setNote(v); clearTimeout(timer.current); timer.current = setTimeout(() => patch(base, { note: v }).catch(() => {}), 600) }}
          onBlur={() => setNote(null)}
          className="scroll-thin min-h-0 flex-1 resize-none bg-transparent text-[15px] leading-relaxed outline-none placeholder:text-muted" />
      </div>
    )
  }
  const open = l.items.filter((x) => !x.done)
  const done = l.items.filter((x) => x.done)
  const add = () => { const t = text.trim(); if (!t) return; setText(''); post(`${base}/items`, { text: t }).catch(() => {}) }
  return (
    <div className="flex h-full flex-col p-4">
      <div className="mb-2 flex items-center justify-between gap-2">
        <span className="text-sm font-semibold">{l.name}</span>
        {done.length > 0 && !editing && <button onClick={() => post(`${base}/clear`)} className="text-xs text-muted hover:text-[var(--fg)]">Erledigte entfernen</button>}
      </div>
      <form onSubmit={(e) => { e.preventDefault(); add() }} className="mb-2 flex gap-2">
        <input value={text} onChange={(e) => setText(e.target.value)} disabled={editing} maxLength={120} placeholder="Hinzufügen …" aria-label="Eintrag hinzufügen"
          className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-chip px-3 text-[15px] outline-none focus:border-[var(--color-accent)]" />
        <button type="submit" disabled={editing || !text.trim()} aria-label="Hinzufügen" className="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--color-accent)] text-white disabled:opacity-40"><Plus className="size-5" /></button>
      </form>
      <div className="scroll-thin min-h-0 flex-1 space-y-0.5 overflow-y-auto">
        {l.items.length === 0 && <div className="pt-4 text-center text-sm text-muted">Die Liste ist leer.</div>}
        {[...open, ...done].map((it) => (
          <div key={it.id} className="group flex items-center gap-2.5 rounded-lg px-1 py-1.5">
            <button disabled={editing} onClick={() => patch(`${base}/items/${it.id}`, { done: !it.done })} aria-label={it.done ? 'Wieder offen' : 'Erledigt'}
              className={cx('grid size-6 shrink-0 place-items-center rounded-full border', it.done ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white' : 'border-line')}>
              {it.done && <Check className="size-3.5" />}
            </button>
            <span className={cx('min-w-0 flex-1 truncate text-[15px]', it.done && 'text-muted line-through')}>{it.text}</span>
            {it.by && !it.done && <span className="hidden text-[11px] text-muted @xs:inline">{it.by}</span>}
            {!editing && <button onClick={() => del(`${base}/items/${it.id}`)} aria-label="Entfernen" className="text-muted opacity-0 group-hover:opacity-100 [@media(hover:none)]:opacity-60"><X className="size-4" /></button>}
          </div>
        ))}
      </div>
    </div>
  )
}

// ---------- energy ----------

type Series = { entity: string; name: string; days: { date: string; kwh: number }[] }
const euro = (n: number) => n.toLocaleString(LOC, { style: 'currency', currency: 'EUR' })
const kwh = (n: number) => `${n.toLocaleString(LOC, { maximumFractionDigits: n < 10 ? 2 : 1 })} kWh`

export function EnergyWidget({ entities, price, tall }: { entities?: string; price?: string; tall: boolean }) {
  const ids = useMemo(() => (entities ?? '').split(',').filter(Boolean), [entities])
  const [s, setS] = useState<Series[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!ids.length) return
    const load = () => get<{ series: Series[] }>(`/home/energy?days=31&${ids.map((i) => `entity=${encodeURIComponent(i)}`).join('&')}`).then((x) => { setS(x.series); setErr('') }).catch((e) => setErr(e.message))
    load()
    const t = setInterval(load, 10 * 60_000)
    return () => clearInterval(t)
  }, [ids])
  if (!ids.length) return <NovaEmpty pose="point" title="Zähler wählen" small>Steckdosen mit Energiemessung aus aspectra Home.</NovaEmpty>
  if (err) return <NovaEmpty pose="worried" title="Keine Verbrauchsdaten" small>{err}</NovaEmpty>
  if (!s) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  const p = parseFloat((price ?? '').replace(',', '.')) || 0
  const days = s[0]?.days.map((d, i) => ({ date: d.date, kwh: s.reduce((a, x) => a + (x.days[i]?.kwh ?? 0), 0) })) ?? []
  const today = days[days.length - 1]?.kwh ?? 0
  const month = new Date().toISOString().slice(0, 7)
  const monthSum = days.filter((d) => d.date.startsWith(month)).reduce((a, d) => a + d.kwh, 0)
  const bars = days.slice(tall ? -31 : -14)
  const max = Math.max(...bars.map((d) => d.kwh), 0.001)
  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <div className="flex items-start gap-4">
        <Zap className="mt-1 size-5 shrink-0 text-[var(--color-accent)]" />
        <div><div className="text-xs text-muted">Heute</div><div className="font-display text-2xl tabular-nums">{kwh(today)}</div>{p > 0 && <div className="text-xs text-muted">{euro(today * p)}</div>}</div>
        <div className="ml-auto text-right"><div className="text-xs text-muted">{new Date().toLocaleDateString(LOC, { month: 'long' })}</div><div className="font-display text-2xl tabular-nums">{kwh(monthSum)}</div>{p > 0 && <div className="text-xs text-muted">{euro(monthSum * p)}</div>}</div>
      </div>
      <div className="flex min-h-12 flex-1 items-end gap-[3px]" aria-label="Verbrauch pro Tag">
        {bars.map((d, i) => (
          <div key={d.date} title={`${new Date(d.date).toLocaleDateString(LOC, { weekday: 'short', day: 'numeric', month: 'numeric' })}: ${kwh(d.kwh)}${p ? ` · ${euro(d.kwh * p)}` : ''}`}
            className={cx('flex-1 rounded-t-[3px]', i === bars.length - 1 ? 'bg-[var(--color-accent)]' : 'bg-[var(--color-accent)]/40')} style={{ height: `${Math.max(3, (d.kwh / max) * 100)}%` }} />
        ))}
      </div>
      {tall && s.length > 1 && (
        <div className="space-y-1 text-xs">
          {s.map((x) => { const m = x.days.filter((d) => d.date.startsWith(month)).reduce((a, d) => a + d.kwh, 0); return (
            <div key={x.entity} className="flex justify-between gap-2"><span className="truncate">{x.name}</span><span className="tabular-nums text-muted">{kwh(m)}{p ? ` · ${euro(m * p)}` : ''}</span></div>
          ) })}
        </div>
      )}
    </div>
  )
}

// ---------- uptime ----------

type Mon = { id: string; name: string; up: boolean; checked: boolean; latency: number; uptime: number; error?: string; bars: number[] }

export function UptimeWidget({ bars }: { bars: boolean }) {
  const [m, setM] = useState<Mon[] | null>(null)
  useEffect(() => {
    const load = () => get<{ monitors: Mon[] }>('/uptime').then((x) => setM(x.monitors)).catch(() => setM([]))
    load()
    const t = setInterval(load, 60_000)
    return () => clearInterval(t)
  }, [])
  if (!m) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  if (m.length === 0) return <NovaEmpty pose="point" title="Keine Dienste" small>Ein Admin trägt sie unter Einstellungen → Kalender & Dienste ein.</NovaEmpty>
  const down = m.filter((x) => x.checked && !x.up)
  return (
    <div className="scroll-thin flex h-full flex-col gap-2 overflow-y-auto p-4">
      <div className="text-sm font-semibold">{down.length ? `${down.length} ${down.length === 1 ? 'Dienst' : 'Dienste'} gestört` : 'Alles erreichbar'}</div>
      {m.map((x) => (
        <div key={x.id} className="min-w-0">
          <div className="flex items-center gap-2 text-sm">
            <span className={cx('size-2 shrink-0 rounded-full', !x.checked ? 'bg-[var(--muted)]' : !x.up ? 'bg-red-500' : x.latency < 0 ? 'bg-amber-500' : 'bg-emerald-500')} />
            <span className="min-w-0 flex-1 truncate">{x.name}</span>
            <span className={cx('shrink-0 text-xs tabular-nums', x.checked && (!x.up || x.latency < 0) ? 'text-amber-500' : 'text-muted')}>{!x.checked ? '…' : x.up && x.latency >= 0 ? `${x.latency} ms · ${x.uptime.toLocaleString(LOC)} %` : x.error}</span>
          </div>
          {bars && <div className="mt-1 flex h-3 gap-px">{x.bars.map((b, i) => <span key={i} className={cx('flex-1 rounded-[1px]', b < 0 ? 'bg-[var(--line)]' : b >= 0.99 ? 'bg-emerald-500/70' : b >= 0.5 ? 'bg-amber-500/80' : 'bg-red-500/80')} />)}</div>}
        </div>
      ))}
    </div>
  )
}

// ---------- Nova ----------

const TIPS = [
  'Halte ein Element im Bearbeiten-Modus gedrückt, um es zu verschieben.',
  'Auf die Einkaufsliste kann jeder schreiben – auch vom Handy.',
  'Unter Einstellungen → Automationen schaltet aspectraOS Dinge von selbst.',
  'Sicherungen laufen nachts. Den Wiederherstellungstest gibt es unter Einstellungen → Sicherungen.',
  'Mit ntfy kommen wichtige Meldungen direkt aufs Handy.',
  'Tippe auf ein Gerät, um Helligkeit, Farbe oder Temperatur zu ändern.',
]

export function NovaWidget({ name, wide }: { name: string; wide: boolean }) {
  const { d } = useCalendar('', 2)
  const [tip, setTip] = useState(() => Math.floor(Math.random() * TIPS.length))
  useEffect(() => { const t = setInterval(() => setTip((x) => (x + 1) % TIPS.length), 60_000); return () => clearInterval(t) }, [])
  const h = new Date().getHours()
  const pose: NovaPose = h < 6 || h >= 23 ? 'sleep' : h < 10 ? 'coffee' : h >= 20 ? 'read' : 'wave'
  const lines: string[] = []
  const tomorrow = new Date(Date.now() + 86400_000)
  const waste = d?.events.filter((e) => e.waste && dayKey(new Date(e.start)) === dayKey(tomorrow)) ?? []
  if (waste.length) lines.push(`Morgen wird abgeholt: ${waste.map((e) => WASTE[e.waste!]?.label).join(' und ')}. Tonne rausstellen nicht vergessen.`)
  const next = d?.events.find((e) => !e.waste && !e.allDay && new Date(e.start).getTime() > Date.now())
  if (next) lines.push(`Als Nächstes: ${next.title} ${dayLabel(new Date(next.start)).toLowerCase()} um ${new Date(next.start).toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })}.`)
  if (!lines.length) lines.push(TIPS[tip])
  return (
    <div className={cx('flex h-full items-center gap-3 p-4', !wide && 'flex-col text-center')}>
      <NovaPic pose={waste.length ? 'point' : pose} className={wide ? 'size-24 shrink-0' : 'size-16'} />
      <div className="min-w-0">
        <div className="font-display text-xl">{h < 6 || h >= 23 ? 'Gute Nacht' : greeting()}, {name}</div>
        {lines.map((l) => <p key={l} className="mt-1 text-sm text-muted">{l}</p>)}
      </div>
    </div>
  )
}

// ---------- settings in the widget dialog ----------

export function ListPick({ value, onChange }: { value?: string; onChange: (v: string) => void }) {
  const lists = useLists()
  const [name, setName] = useState('')
  const [kind, setKind] = useState<'shopping' | 'notes'>('shopping')
  return (
    <div className="space-y-3">
      <label className="block"><span className="mb-1.5 block text-[13px] font-medium text-muted">Liste</span>
        <select value={value ?? lists?.[0]?.id ?? ''} onChange={(e) => onChange(e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
          {lists?.map((l) => <option key={l.id} value={l.id}>{l.name} ({l.kind === 'notes' ? 'Notiz' : 'Liste'})</option>)}
        </select></label>
      <div className="flex gap-2">
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={40} placeholder="Neue Liste, z. B. Baumarkt" className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-chip px-3 text-sm" />
        <select value={kind} onChange={(e) => setKind(e.target.value as 'shopping')} className="h-10 rounded-xl border border-line bg-chip px-2 text-sm"><option value="shopping">Liste</option><option value="notes">Notiz</option></select>
        <button disabled={!name.trim()} onClick={() => post<SharedList>('/lists', { name, kind }).then((l) => { setName(''); onChange(l.id) })} className="rounded-xl bg-chip px-3 text-sm disabled:opacity-40"><Plus className="size-4" /></button>
      </div>
      {value && lists && lists.length > 1 && <button onClick={() => del(`/lists/${value}`).then(() => onChange(''))} className="text-xs text-red-500">Diese Liste für alle löschen</button>}
    </div>
  )
}

export function EnergyPick({ entities, price, onChange }: { entities?: string; price?: string; onChange: (k: 'entities' | 'price', v: string) => void }) {
  const [meters, setMeters] = useState<{ id: string; name: string }[] | null>(null)
  useEffect(() => {
    get<{ devices: { name: string; status: string; entities: { id: string; domain: string; attributes: Record<string, unknown> }[] }[] }>('/home/devices')
      .then((o) => setMeters(o.devices.filter((d) => d.status === 'added').flatMap((d) => d.entities.filter((e) => e.domain === 'sensor' && e.attributes.device_class === 'energy').map((e) => ({ id: e.id, name: d.name })))))
      .catch(() => setMeters([]))
  }, [])
  const sel = (entities ?? '').split(',').filter(Boolean)
  return (
    <div className="space-y-3">
      <div className="text-[13px] font-medium text-muted">Zähler (höchstens 8)</div>
      {meters === null ? <Spinner /> : meters.length === 0 ? <p className="text-sm text-muted">Keine Energiezähler in aspectra Home hinzugefügt.</p> : (
        <div className="flex flex-wrap gap-2">
          {meters.map((m) => { const on = sel.includes(m.id); return (
            <button key={m.id} disabled={!on && sel.length >= 8} onClick={() => onChange('entities', (on ? sel.filter((x) => x !== m.id) : [...sel, m.id]).join(','))}
              className={cx('rounded-full border px-3 py-1.5 text-sm', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{m.name}</button>
          ) })}
        </div>
      )}
      <label className="block"><span className="mb-1.5 block text-[13px] font-medium text-muted">Strompreis in € pro kWh</span>
        <input inputMode="decimal" value={price ?? ''} onChange={(e) => onChange('price', e.target.value.replace(/[^\d.,]/g, '').slice(0, 6))} placeholder="0,32" className="h-11 w-32 rounded-xl border border-line bg-chip px-3 text-[15px]" /></label>
    </div>
  )
}

