// aspectra Home → Grundriss: the home in 3D. Everyone can look and tap devices;
// administrators draw rooms, place furniture from the library and put devices
// where they really are. Loaded lazily – three.js stays out of the start bundle.
import { Box as BoxIcon, Copy, Eye, Layers, Lightbulb, Pencil, Plus, RotateCcw, RotateCw, Save, Sofa, SquareDashed, Trash2, Undo2, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { get, put } from '../../../lib/api'
import { toast } from '../../../lib/live'
import { Button, cx, ErrorNote, Spinner } from '../../../components/ui'
import { ask } from '../../../components/Ask'
import { NovaEmpty } from '../../../components/Nova'
import { type Device, type Overview, isOn, lampColor, unavailable } from '../lib'
import { KIND_LABEL } from '../Tiles'
import { FURNITURE, FURNITURE_BY_KIND, type Kind } from './furniture'
import { type DeviceLook, Plan3D } from './Plan3D'
import { FLOORS, type Floorplan, type FPItem, type FPRoom, newId, type Sel, snap } from './types'

const EMPTY: Floorplan = { levels: ['Erdgeschoss'], wallHeight: 2.5, rooms: [], items: [], devices: [], updated: 0 }
const WALL_COLORS = ['#e8e4dc', '#f4f2ee', '#d9dde3', '#cfd8cc', '#e6d5c3', '#c9c3d9', '#3a3d44']
const ITEM_COLORS = ['#6f7682', '#2b2d31', '#d9d4cb', '#a47551', '#c8b392', '#4e9bd6', '#b5a9eb', '#4f7a4a', '#d9734e', '#f4f4f4']

export function useFloorplan() {
  const [plan, setPlan] = useState<Floorplan | null>(null)
  const [err, setErr] = useState('')
  const load = useCallback(() => get<Floorplan>('/home/floorplan').then((x) => { setPlan(x); setErr('') }).catch((e) => { setErr(e.message); setPlan((p) => p ?? EMPTY) }), [])
  useEffect(() => {
    load()
    window.addEventListener('aspectra-floorplan', load)
    return () => window.removeEventListener('aspectra-floorplan', load)
  }, [load])
  return { plan, err, reload: load }
}

/** How a device looks in the plan: its main entity's state. */
export function useLook(home: Overview | null) {
  return useMemo(() => {
    const by = new Map<string, Device>()
    for (const d of home?.devices ?? []) for (const e of d.entities) by.set(e.id, d)
    return {
      device: (entity: string) => by.get(entity),
      look: (entity: string): DeviceLook | null => {
        const d = by.get(entity)
        if (!d) return null
        const e = d.entities.find((x) => x.id === entity) ?? d.entities[0]
        const on = isOn(e) && e.domain !== 'sensor'
        return { name: d.name, on, off: unavailable(e), glow: e.domain === 'light', color: e.domain === 'light' ? lampColor(e).replace(/^hsl\((\S+) (\S+)% (\S+)%\)$/, 'hsl($1, $2%, $3%)') : '#4e9bd6' }
      },
    }
  }, [home])
}

const deviceHeight = (d: Device, wall: number) => {
  switch (d.entities[0]?.domain) {
    case 'light': return +(wall - 0.2).toFixed(2)
    case 'camera': return +(wall - 0.3).toFixed(2)
    case 'cover': return 2.0
    case 'climate': return 0.4
    case 'switch': return 0.3
    case 'sensor': case 'binary_sensor': return 1.4
    default: return 1
  }
}

export default function FloorplanPage({ admin, home, onDevice }: { admin: boolean; home: Overview | null; onDevice: (d: Device) => void }) {
  const { plan: saved, err: loadErr } = useFloorplan()
  const [draft, setDraft] = useState<Floorplan | null>(null)
  const [history, setHistory] = useState<Floorplan[]>([])
  const [level, setLevel] = useState(0)
  const [sel, setSel] = useState<Sel>(null)
  const [view, setView] = useState<'3d' | 'top'>('3d')
  const [viewKey, setViewKey] = useState(0)
  const [walls, setWalls] = useState<'high' | 'low'>('low')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const editing = draft !== null
  const plan = draft ?? saved
  const { look, device } = useLook(home)

  const change = useCallback((f: (p: Floorplan) => Floorplan) => {
    setDraft((d) => {
      if (!d) return d
      setHistory((h) => [...h.slice(-60), d])
      return f(d)
    })
  }, [])
  const undo = () => setHistory((h) => { if (!h.length) return h; setDraft(h[h.length - 1]); return h.slice(0, -1) })

  useEffect(() => { if (plan && level >= plan.levels.length) setLevel(0) }, [plan, level])

  const remove = useCallback((s: NonNullable<Sel>) => {
    change((p) => s.type === 'room' ? { ...p, rooms: p.rooms.filter((r) => r.id !== s.id) }
      : s.type === 'item' ? { ...p, items: p.items.filter((i) => i.id !== s.id) }
      : { ...p, devices: p.devices.filter((d) => d.entity !== s.id) })
    setSel(null)
  }, [change])

  const rotate = useCallback((id: string, by: number) => change((p) => ({ ...p, items: p.items.map((i) => (i.id === id ? { ...i, rot: (((i.rot + by) % 360) + 360) % 360 } : i)) })), [change])

  // keyboard: Entf removes, R turns, Strg/⌘+Z undoes
  useEffect(() => {
    if (!editing) return
    const k = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT') return
      if ((e.key === 'Delete' || e.key === 'Backspace') && sel) { e.preventDefault(); remove(sel) }
      else if ((e.key === 'r' || e.key === 'R') && sel?.type === 'item') rotate(sel.id, e.shiftKey ? -15 : 90)
      else if (e.key === 'z' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); undo() }
      else if (e.key === 'Escape') setSel(null)
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [editing, sel, remove, rotate])

  if (!plan) return loadErr ? <ErrorNote>{loadErr}</ErrorNote> : <div className="grid h-60 place-items-center"><Spinner /></div>

  const roomsHere = plan.rooms.filter((r) => r.level === level)
  const empty = !plan.rooms.length && !plan.items.length
  const centre = () => {
    const r = sel?.type === 'room' ? plan.rooms.find((x) => x.id === sel.id) : undefined
    if (r) return { x: r.x + r.w / 2, z: r.z + r.d / 2 }
    if (!roomsHere.length) return { x: 0, z: 0 }
    const xs = roomsHere.flatMap((x) => [x.x, x.x + x.w]), zs = roomsHere.flatMap((x) => [x.z, x.z + x.d])
    return { x: snap((Math.min(...xs) + Math.max(...xs)) / 2), z: snap((Math.min(...zs) + Math.max(...zs)) / 2) }
  }

  const addRoom = () => {
    const right = roomsHere.length ? Math.max(...roomsHere.map((r) => r.x + r.w)) : -2
    const top = roomsHere.length ? Math.min(...roomsHere.map((r) => r.z)) : -1.5
    const r: FPRoom = { id: newId(), name: `Raum ${roomsHere.length + 1}`, level, x: snap(right, 0.1), z: snap(top, 0.1), w: 4, d: 3, floor: 'wood', color: '#e8e4dc', area: '' }
    change((p) => ({ ...p, rooms: [...p.rooms, r] }))
    setSel({ type: 'room', id: r.id })
  }
  const addItem = (kind: Kind) => {
    const f = FURNITURE_BY_KIND[kind]
    const c = centre()
    const it: FPItem = { id: newId(), kind, level, x: c.x, z: c.z, rot: 0, w: f.w, d: f.d, h: f.h, color: f.color }
    change((p) => ({ ...p, items: [...p.items, it] }))
    setSel({ type: 'item', id: it.id })
  }
  const placeDevice = (d: Device) => {
    const room = roomsHere.find((r) => r.area && (r.area === d.area)) ?? roomsHere.find((r) => r.name.toLowerCase() === (home?.areas.find((a) => a.id === d.area)?.name ?? '').toLowerCase())
    const c = room ? { x: room.x + room.w / 2, z: room.z + room.d / 2 } : centre()
    const n = plan.devices.filter((x) => Math.abs(x.x - c.x) < 0.3 && Math.abs(x.z - c.z) < 0.3).length
    const ent = d.entities[0].id
    change((p) => ({ ...p, devices: [...p.devices, { entity: ent, level, x: c.x + n * 0.35, y: deviceHeight(d, p.wallHeight), z: c.z }] }))
    setSel({ type: 'device', id: ent })
  }
  const loadSample = () => {
    const room = (name: string, x: number, z: number, w: number, d: number, floor = 'wood', color = '#e8e4dc'): FPRoom => ({ id: newId(), name, level, x, z, w, d, floor, color, area: '' })
    const item = (kind: Kind, x: number, z: number, rot = 0): FPItem => { const f = FURNITURE_BY_KIND[kind]; return { id: newId(), kind, level, x, z, rot, w: f.w, d: f.d, h: f.h, color: f.color } }
    change((p) => ({
      ...p,
      rooms: [...p.rooms, room('Wohnzimmer', 0, 0, 5.5, 4.5), room('Küche', 5.5, 0, 3.5, 3), room('Bad', 5.5, 3, 3.5, 1.5, 'tiles', '#d9dde3'), room('Schlafzimmer', 0, 4.5, 4.2, 3.5, 'carpet', '#c9c3d9'), room('Flur', 4.2, 4.5, 4.8, 3.5, 'stone')],
      items: [...p.items, item('sofa', 2.2, 3.8, 180), item('rug', 2.2, 2.6), item('table', 2.2, 2.6), item('tv-board', 2.2, 0.35), item('tv', 2.2, 0.25), item('armchair', 4.4, 2.6, 270), item('plant', 0.45, 0.45), item('lamp-floor', 0.4, 4.0),
        item('kitchen', 7.25, 0.42), item('dining', 7.25, 2.0), item('chair', 6.7, 2.6, 180), item('chair', 7.8, 2.6, 180), item('chair', 6.7, 1.4), item('chair', 7.8, 1.4),
        item('bath', 6.5, 4.05), item('toilet', 8.4, 3.45), item('sink', 7.6, 3.4),
        item('bed', 2.1, 6.95, 180), item('wardrobe', 3.35, 4.9), item('shelf', 0.3, 5.4, 90),
        item('door', 4.2, 6.0, 90), item('door', 5.0, 4.5), item('window', 2.75, 0.05), item('washer', 8.55, 7.6, 180)],
    }))
  }

  const save = async () => {
    if (!draft) return
    setBusy(true); setErr('')
    try {
      await put('/home/floorplan', draft)
      setDraft(null); setHistory([]); setSel(null)
      toast('success', 'Grundriss gespeichert')
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const cancel = async () => {
    if (history.length && !(await ask({ title: 'Änderungen verwerfen?', body: 'Alles seit dem letzten Speichern geht verloren.', action: 'Verwerfen' }))) return
    setDraft(null); setHistory([]); setSel(null)
  }

  const selRoom = sel?.type === 'room' ? plan.rooms.find((r) => r.id === sel.id) : undefined
  const selItem = sel?.type === 'item' ? plan.items.find((r) => r.id === sel.id) : undefined
  const selDev = sel?.type === 'device' ? plan.devices.find((r) => r.entity === sel.id) : undefined
  const placed = new Set(plan.devices.map((d) => d.entity))
  const unplaced = (home?.devices ?? []).filter((d) => d.status === 'added' && d.entities.length && !d.entities.some((e) => placed.has(e.id)) && d.kind !== 'scene' && d.kind !== 'script')

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        {(plan.levels.length > 1 || editing) && (
          <div className="flex items-center gap-1 rounded-full bg-chip p-1 text-sm" role="tablist" aria-label="Stockwerk">
            {plan.levels.map((l, i) => (
              <button key={i} role="tab" aria-selected={level === i} onClick={() => { setLevel(i); setSel(null) }}
                onDoubleClick={() => editing && renameLevel(i)}
                className={cx('rounded-full px-3 py-1 transition', level === i ? 'bg-[var(--fg)] text-[var(--bg)]' : 'text-muted hover:text-[var(--fg)]')}>{l}</button>
            ))}
            {editing && plan.levels.length < 6 && <button onClick={() => { const n = plan.levels.length; change((p) => ({ ...p, levels: [...p.levels, n === 1 ? 'Obergeschoss' : `Etage ${n}`] })); setLevel(n) }} aria-label="Stockwerk hinzufügen" title="Stockwerk hinzufügen" className="grid size-7 place-items-center rounded-full text-muted hover:text-[var(--fg)]"><Plus className="size-4" /></button>}
          </div>
        )}
        <div className="flex items-center gap-1 rounded-full bg-chip p-1 text-sm">
          {(['3d', 'top'] as const).map((v) => <button key={v} aria-pressed={view === v} onClick={() => { setView(v); setViewKey((k) => k + 1) }} className={cx('rounded-full px-3 py-1 transition', view === v ? 'bg-[var(--fg)] text-[var(--bg)]' : 'text-muted hover:text-[var(--fg)]')}>{v === '3d' ? '3D' : 'Von oben'}</button>)}
        </div>
        <button onClick={() => setWalls(walls === 'high' ? 'low' : 'high')} aria-pressed={walls === 'low'} title="Wände niedrig zeigen, um hineinzusehen"
          className={cx('flex items-center gap-1.5 rounded-full px-3 py-1.5 text-sm transition', walls === 'low' ? 'bg-[var(--color-accent)]/15 text-[var(--color-accent)]' : 'bg-chip text-muted hover:text-[var(--fg)]')}>
          <Layers className="size-4" />Wände {walls === 'low' ? 'niedrig' : 'hoch'}
        </button>
        <div className="ml-auto flex items-center gap-2">
          {admin && !editing && <Button size="sm" onClick={() => { setDraft(structuredClone(plan)); setHistory([]) }}><Pencil className="size-4" />Bearbeiten</Button>}
          {editing && <>
            <Button size="sm" variant="ghost" disabled={!history.length} onClick={undo} title="Rückgängig (Strg/⌘+Z)" aria-label="Rückgängig"><Undo2 className="size-4" /></Button>
            <Button size="sm" variant="ghost" onClick={cancel}><X className="size-4" />Abbrechen</Button>
            <Button size="sm" variant="primary" loading={busy} onClick={save}><Save className="size-4" />Speichern</Button>
          </>}
        </div>
      </div>
      <ErrorNote>{err}</ErrorNote>

      <div className={cx('gap-4', editing && 'lg:flex')}>
        <div className="relative h-[min(62vh,620px)] min-h-[340px] flex-1 overflow-hidden rounded-3xl border border-line [background:var(--panel)]">
          <Plan3D plan={plan} level={level} editing={editing} sel={sel} onSelect={setSel} walls={walls} view={view} viewKey={viewKey}
            look={look}
            onDevice={(ent) => { const d = device(ent); if (d) onDevice(d) }}
            onMove={(s, x, z) => change((p) => s.type === 'room' ? { ...p, rooms: p.rooms.map((r) => (r.id === s.id ? { ...r, x, z } : r)) }
              : s.type === 'item' ? { ...p, items: p.items.map((r) => (r.id === s.id ? { ...r, x, z } : r)) }
              : { ...p, devices: p.devices.map((r) => (r.entity === s.id ? { ...r, x, z } : r)) })} />
          {empty && !editing && (
            <div className="absolute inset-0 grid place-items-center p-6">
              <NovaEmpty pose="think" title="Noch kein Grundriss">{admin ? 'Tippe auf „Bearbeiten“, zeichne deine Räume und stell Möbel und Geräte hinein.' : 'Ein Administrator kann hier die Wohnung in 3D einrichten.'}</NovaEmpty>
            </div>
          )}
          <p className="pointer-events-none absolute bottom-3 left-4 right-4 text-xs text-muted">
            {editing ? 'Ziehen verschiebt · einen Raum erst antippen, dann ziehen · zwei Finger zoomen' : 'Ein Finger dreht · zwei Finger zoomen und verschieben · Gerät antippen zum Steuern'}
          </p>
        </div>

        {editing && (
          <aside className="mt-4 space-y-5 rounded-3xl border border-line p-4 [background:var(--panel)] lg:mt-0 lg:w-80 lg:shrink-0 lg:overflow-y-auto lg:h-[min(62vh,620px)] scroll-thin">
            {selRoom && <RoomInspector r={selRoom} home={home} onChange={(patch) => change((p) => ({ ...p, rooms: p.rooms.map((x) => (x.id === selRoom.id ? { ...x, ...patch } : x)) }))} onRemove={() => remove(sel!)} onClose={() => setSel(null)} />}
            {selItem && <ItemInspector it={selItem} onChange={(patch) => change((p) => ({ ...p, items: p.items.map((x) => (x.id === selItem.id ? { ...x, ...patch } : x)) }))}
              onRotate={(by) => rotate(selItem.id, by)} onRemove={() => remove(sel!)} onClose={() => setSel(null)}
              onDuplicate={() => { const n = { ...selItem, id: newId(), x: selItem.x + 0.3, z: selItem.z + 0.3 }; change((p) => ({ ...p, items: [...p.items, n] })); setSel({ type: 'item', id: n.id }) }} />}
            {selDev && <DeviceInspector name={device(selDev.entity)?.name ?? selDev.entity} y={selDev.y} wall={plan.wallHeight}
              onY={(y) => change((p) => ({ ...p, devices: p.devices.map((x) => (x.entity === selDev.entity ? { ...x, y } : x)) }))} onRemove={() => remove(sel!)} onClose={() => setSel(null)} />}
            {!sel && <>
              <div>
                <h3 className="mb-2 font-display text-[15px]">Räume</h3>
                <div className="flex flex-wrap gap-2">
                  <Button size="sm" onClick={addRoom}><SquareDashed className="size-4" />Raum hinzufügen</Button>
                  {empty && <Button size="sm" variant="ghost" onClick={loadSample}>Beispielwohnung</Button>}
                </div>
                {roomsHere.length > 0 && <div className="mt-2 flex flex-wrap gap-1.5">{roomsHere.map((r) => <button key={r.id} onClick={() => setSel({ type: 'room', id: r.id })} className="rounded-full bg-chip px-2.5 py-1 text-xs hover:bg-[var(--line)]">{r.name || 'Raum'}</button>)}</div>}
              </div>
              <div>
                <h3 className="mb-2 flex items-center gap-2 font-display text-[15px]"><Sofa className="size-4 text-[var(--color-accent)]" />Möbel</h3>
                {[...new Set(FURNITURE.map((f) => f.group))].map((g) => (
                  <div key={g} className="mb-2.5">
                    <div className="mb-1 text-xs text-muted">{g}</div>
                    <div className="grid grid-cols-3 gap-1.5">
                      {FURNITURE.filter((f) => f.group === g).map((f) => (
                        <button key={f.kind} onClick={() => addItem(f.kind)} className="flex flex-col items-center gap-1 rounded-xl border border-line px-1 py-2 text-[11.5px] leading-tight transition hover:border-[var(--color-accent)]">
                          <span className="size-3.5 rounded-[4px]" style={{ background: f.color, boxShadow: 'inset 0 0 0 1px rgba(0,0,0,0.15)' }} />{f.label}
                        </button>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
              <div>
                <h3 className="mb-2 flex items-center gap-2 font-display text-[15px]"><Lightbulb className="size-4 text-[var(--color-accent)]" />Geräte platzieren</h3>
                {!home ? <Spinner /> : unplaced.length === 0
                  ? <p className="text-xs text-muted">{home.devices.some((d) => d.status === 'added') ? 'Alle Geräte stehen schon im Plan.' : 'Noch keine Geräte in aspectra Home übernommen.'}</p>
                  : <div className="space-y-1">{unplaced.slice(0, 60).map((d) => (
                    <button key={d.id} onClick={() => placeDevice(d)} className="flex w-full items-center gap-2 rounded-xl px-2 py-1.5 text-left text-sm hover:bg-chip">
                      <Plus className="size-3.5 text-muted" /><span className="min-w-0 flex-1 truncate">{d.name}</span><span className="text-xs text-muted">{KIND_LABEL[d.kind] ?? d.kind}</span>
                    </button>))}</div>}
              </div>
              <label className="block text-sm">
                <span className="mb-1.5 block text-[13px] font-medium text-muted">Raumhöhe</span>
                <NumberField value={plan.wallHeight} min={2} max={5} step={0.05} unit="m" onChange={(v) => change((p) => ({ ...p, wallHeight: v }))} />
              </label>
              {plan.levels.length > 1 && <div className="flex gap-2">
                <Button size="sm" variant="ghost" onClick={() => renameLevel(level)}>Stockwerk umbenennen</Button>
                <Button size="sm" variant="ghost" className="text-red-500" onClick={() => removeLevel(level)}>Stockwerk löschen</Button>
              </div>}
              {plan.levels.length === 1 && <Button size="sm" variant="ghost" onClick={() => renameLevel(0)}>Stockwerk umbenennen</Button>}
            </>}
          </aside>
        )}
      </div>
    </div>
  )

  function renameLevel(i: number) {
    const n = window.prompt('Name des Stockwerks', plan!.levels[i])?.trim()
    if (n) change((p) => ({ ...p, levels: p.levels.map((l, k) => (k === i ? n.slice(0, 30) : l)) }))
  }
  async function removeLevel(i: number) {
    if (!(await ask({ title: `${plan!.levels[i]} löschen?`, body: 'Räume, Möbel und Geräte auf diesem Stockwerk werden aus dem Plan entfernt.', action: 'Löschen' }))) return
    const shift = <T extends { level: number }>(xs: T[]) => xs.filter((x) => x.level !== i).map((x) => (x.level > i ? { ...x, level: x.level - 1 } : x))
    change((p) => ({ ...p, levels: p.levels.filter((_, k) => k !== i), rooms: shift(p.rooms), items: shift(p.items), devices: shift(p.devices) }))
    setLevel(0)
  }
}

function NumberField({ value, onChange, min, max, step = 0.05, unit }: { value: number; onChange: (v: number) => void; min: number; max: number; step?: number; unit?: string }) {
  const [text, setText] = useState(String(value).replace('.', ','))
  const last = useRef(value)
  useEffect(() => { if (value !== last.current) { setText(String(value).replace('.', ',')); last.current = value } }, [value])
  const commit = (t: string) => {
    const v = parseFloat(t.replace(',', '.'))
    if (!Number.isFinite(v)) { setText(String(value).replace('.', ',')); return }
    const c = Math.min(max, Math.max(min, Math.round(v / step) * step))
    last.current = +c.toFixed(3)
    setText(String(+c.toFixed(3)).replace('.', ','))
    if (c !== value) onChange(+c.toFixed(3))
  }
  return (
    <div className="flex h-10 items-center rounded-xl border border-line bg-chip pr-3">
      <input value={text} inputMode="decimal" onChange={(e) => setText(e.target.value)} onBlur={(e) => commit(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && commit((e.target as HTMLInputElement).value)}
        className="min-w-0 flex-1 bg-transparent px-3 text-[15px] tabular-nums outline-none" />
      {unit && <span className="text-xs text-muted">{unit}</span>}
    </div>
  )
}

function Head({ icon, title, sub, onClose }: { icon: React.ReactNode; title: string; sub?: string; onClose: () => void }) {
  return (
    <div className="flex items-center gap-2">
      <span className="grid size-9 place-items-center rounded-xl bg-chip text-[var(--color-accent)]">{icon}</span>
      <div className="min-w-0 flex-1"><div className="truncate font-display text-[15px]">{title}</div>{sub && <div className="truncate text-xs text-muted">{sub}</div>}</div>
      <button onClick={onClose} className="text-xs text-muted hover:text-[var(--fg)]">Fertig</button>
    </div>
  )
}

function Swatches({ colors, value, onChange }: { colors: string[]; value: string; onChange: (c: string) => void }) {
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {colors.map((c) => <button key={c} onClick={() => onChange(c)} aria-label={`Farbe ${c}`} aria-pressed={value === c}
        className={cx('size-7 rounded-full transition', value === c ? 'ring-2 ring-[var(--color-accent)] ring-offset-2 ring-offset-[var(--bg)]' : 'ring-1 ring-black/10')} style={{ background: c }} />)}
      <label className="relative grid size-7 cursor-pointer place-items-center rounded-full border border-dashed border-line text-muted" title="Eigene Farbe">
        <Plus className="size-3.5" />
        <input type="color" value={value} onChange={(e) => onChange(e.target.value)} className="absolute inset-0 cursor-pointer opacity-0" aria-label="Eigene Farbe" />
      </label>
    </div>
  )
}

function RoomInspector({ r, home, onChange, onRemove, onClose }: { r: FPRoom; home: Overview | null; onChange: (p: Partial<FPRoom>) => void; onRemove: () => void; onClose: () => void }) {
  return (
    <div className="space-y-4">
      <Head icon={<SquareDashed className="size-[18px]" />} title={r.name || 'Raum'} sub={`${String(r.w).replace('.', ',')} × ${String(r.d).replace('.', ',')} m · ${(r.w * r.d).toFixed(1).replace('.', ',')} m²`} onClose={onClose} />
      <label className="block text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Name</span>
        <input value={r.name} maxLength={40} onChange={(e) => onChange({ name: e.target.value })} className="h-10 w-full rounded-xl border border-line bg-chip px-3 text-[15px]" /></label>
      <div className="grid grid-cols-2 gap-2">
        <label className="text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Breite</span><NumberField value={r.w} min={0.5} max={60} step={0.05} unit="m" onChange={(w) => onChange({ w })} /></label>
        <label className="text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Tiefe</span><NumberField value={r.d} min={0.5} max={60} step={0.05} unit="m" onChange={(d) => onChange({ d })} /></label>
      </div>
      <div>
        <span className="mb-1.5 block text-[13px] font-medium text-muted">Boden</span>
        <div className="flex flex-wrap gap-1.5">{Object.entries(FLOORS).map(([k, f]) => (
          <button key={k} onClick={() => onChange({ floor: k })} aria-pressed={r.floor === k}
            className={cx('flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs', r.floor === k ? 'border-[var(--color-accent)] text-[var(--color-accent)]' : 'border-line')}>
            <span className="size-3 rounded-full" style={{ background: f.color }} />{f.label}</button>))}
        </div>
      </div>
      <div><span className="mb-1.5 block text-[13px] font-medium text-muted">Wandfarbe</span><Swatches colors={WALL_COLORS} value={r.color} onChange={(color) => onChange({ color })} /></div>
      {home && home.areas.length > 0 && (
        <label className="block text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Raum in Home Assistant</span>
          <select value={r.area} onChange={(e) => onChange({ area: e.target.value, name: r.name.startsWith('Raum ') && e.target.value ? home.areas.find((a) => a.id === e.target.value)?.name ?? r.name : r.name })}
            className="h-10 w-full rounded-xl border border-line bg-chip px-3">
            <option value="">Keiner</option>{home.areas.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </select>
          <span className="mt-1 block text-xs text-muted">Neue Geräte aus diesem Raum landen beim Platzieren hier.</span>
        </label>
      )}
      <Button size="sm" variant="ghost" className="text-red-500" onClick={onRemove}><Trash2 className="size-4" />Raum entfernen</Button>
    </div>
  )
}

function ItemInspector({ it, onChange, onRotate, onDuplicate, onRemove, onClose }: { it: FPItem; onChange: (p: Partial<FPItem>) => void; onRotate: (by: number) => void; onDuplicate: () => void; onRemove: () => void; onClose: () => void }) {
  const f = FURNITURE_BY_KIND[it.kind as Kind]
  return (
    <div className="space-y-4">
      <Head icon={<BoxIcon className="size-[18px]" />} title={f?.label ?? it.kind} sub={`${Math.round(it.rot)}° gedreht`} onClose={onClose} />
      <div className="grid grid-cols-3 gap-2">
        <label className="text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Breite</span><NumberField value={it.w} min={0.05} max={20} step={0.01} unit="m" onChange={(w) => onChange({ w })} /></label>
        <label className="text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Tiefe</span><NumberField value={it.d} min={0.02} max={20} step={0.01} unit="m" onChange={(d) => onChange({ d })} /></label>
        <label className="text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Höhe</span><NumberField value={it.h} min={0.01} max={6} step={0.01} unit="m" onChange={(h) => onChange({ h })} /></label>
      </div>
      <div>
        <span className="mb-1.5 block text-[13px] font-medium text-muted">Drehen</span>
        <div className="flex gap-1.5">
          <Button size="sm" variant="ghost" onClick={() => onRotate(-90)} title="90° nach links"><RotateCcw className="size-4" />90°</Button>
          <Button size="sm" variant="ghost" onClick={() => onRotate(-15)} title="15° nach links">−15°</Button>
          <Button size="sm" variant="ghost" onClick={() => onRotate(15)} title="15° nach rechts">+15°</Button>
          <Button size="sm" variant="ghost" onClick={() => onRotate(90)} title="90° nach rechts (R)"><RotateCw className="size-4" />90°</Button>
        </div>
      </div>
      <div><span className="mb-1.5 block text-[13px] font-medium text-muted">Farbe</span><Swatches colors={ITEM_COLORS} value={it.color} onChange={(color) => onChange({ color })} /></div>
      <div className="flex flex-wrap gap-1.5 border-t border-line pt-3">
        <Button size="sm" variant="ghost" onClick={onDuplicate}><Copy className="size-4" />Duplizieren</Button>
        {f && <Button size="sm" variant="ghost" onClick={() => onChange({ w: f.w, d: f.d, h: f.h, color: f.color })}>Standardmaß</Button>}
        <Button size="sm" variant="ghost" className="ml-auto text-red-500" onClick={onRemove}><Trash2 className="size-4" />Entfernen</Button>
      </div>
    </div>
  )
}

function DeviceInspector({ name, y, wall, onY, onRemove, onClose }: { name: string; y: number; wall: number; onY: (y: number) => void; onRemove: () => void; onClose: () => void }) {
  return (
    <div className="space-y-4">
      <Head icon={<Lightbulb className="size-[18px]" />} title={name} sub="Gerät im Grundriss" onClose={onClose} />
      <label className="block text-sm">
        <span className="mb-1.5 flex justify-between text-[13px] font-medium text-muted"><span>Höhe</span><span className="tabular-nums">{y.toFixed(2).replace('.', ',')} m</span></span>
        <input type="range" min={0} max={Math.min(6, wall)} step={0.05} value={y} onChange={(e) => onY(+e.target.value)} className="w-full accent-[var(--color-accent)]" />
      </label>
      <div className="flex flex-wrap gap-1.5">
        {[['Boden', 0.1], ['Tisch', 0.8], ['Schalter', 1.1], ['Decke', +(wall - 0.2).toFixed(2)]].map(([l, v]) => <button key={l} onClick={() => onY(v as number)} className="rounded-full bg-chip px-2.5 py-1 text-xs hover:bg-[var(--line)]">{l}</button>)}
      </div>
      <Button size="sm" variant="ghost" className="text-red-500" onClick={onRemove}><Trash2 className="size-4" />Aus dem Plan nehmen</Button>
    </div>
  )
}

/** Wall tablet widget: the plan, read-only, devices tappable. */
export function FloorplanWidget({ level, view, home, onDevice }: { level: number; view: '3d' | 'top'; home: Overview | null; onDevice: (id: string) => void }) {
  const { plan } = useFloorplan()
  const { look, device } = useLook(home)
  if (!plan) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (!plan.rooms.length && !plan.items.length) return <div className="grid h-full place-items-center px-4 text-center text-sm text-muted">Noch kein Grundriss – in aspectra Home → Grundriss einrichten.</div>
  return (
    <div className="relative h-full overflow-hidden rounded-[inherit]">
      <Plan3D plan={plan} level={Math.min(level, plan.levels.length - 1)} view={view} look={look} walls="low" onDevice={(e) => { const d = device(e); if (d) onDevice(d.id) }} />
      {plan.levels.length > 1 && <span className="pointer-events-none absolute left-3 top-3 rounded-full bg-black/50 px-2 py-0.5 text-[11px] text-white"><Eye className="mr-1 inline size-3" />{plan.levels[Math.min(level, plan.levels.length - 1)]}</span>}
    </div>
  )
}
