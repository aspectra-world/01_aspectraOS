// The wall tablet editor: the dashboard exactly as the device shows it, with a
// side panel. Click a widget to select it, drag it to move it, pull its corner
// to resize it; zoom the work area on its own (buttons, Ctrl/⌘ + wheel, pinch).
import {
  Activity, AppWindow, ArrowLeft, ArrowRight, Camera, Check, Clock, Cloud, Copy, HousePlug, Lightbulb, Maximize, Minus, Music2, Plus,
  Printer, RectangleHorizontal, Users as UsersIcon, Brush, Utensils, TrainFront, Euro, CalendarDays, Trash, ListChecks, Zap, HeartPulse, Rocket, Redo2, Server, Sparkles, SunMedium, Text as TextIcon, Trash2, Undo2, Box, LayoutGrid, AlarmClock, Package, Boxes,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { get, put, type User } from '../../lib/api'
import { toast } from '../../lib/live'
import { Button, cx, Input } from '../../components/ui'
import { useHome } from '../home/lib'
import { FORMATS, parseFormat } from './formats'
import { Grid, rid, WidgetSettingsForm } from './grid'
import { type Board, type Ctx, type Widget, type WidgetType, WIDGETS, WidgetBody } from './Widgets'

const ICON: Record<WidgetType, typeof Clock> = {
  clock: Clock, greeting: SunMedium, weather: Cloud, music: Music2, device: Lightbulb, room: HousePlug, scene: Sparkles, camera: Camera,
  server: Server, servers: Activity, pinned: LayoutGrid, containers: Box, apps: AppWindow, printing: Printer, text: TextIcon,
  calendar: CalendarDays, waste: Trash, list: ListChecks, energy: Zap, uptime: HeartPulse, nova: Rocket,
  people: UsersIcon, chores: Brush, meals: Utensils, departures: TrainFront, power: Euro,
  timer: AlarmClock, parcels: Package, floorplan: Boxes,
}

const SIZES: { w: number; h: number }[] = [{ w: 1, h: 1 }, { w: 2, h: 1 }, { w: 1, h: 2 }, { w: 2, h: 2 }, { w: 3, h: 2 }, { w: 4, h: 1 }, { w: 4, h: 2 }, { w: 4, h: 3 }]

export function Editor({ user, boards: initialBoards, initial, deviceKey, onDone }: {
  user: User; boards: Board[]; initial: string; deviceKey: string; onDone: (boards?: Board[], id?: string) => void
}) {
  const [boards, setBoards] = useState<Board[]>(() => structuredClone(initialBoards))
  const [past, setPast] = useState<Board[][]>([])
  const [future, setFuture] = useState<Board[][]>([])
  const [id, setId] = useState(initial)
  const [sel, setSel] = useState<string | null>(null)
  const [drag, setDrag] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const [zoom, setZoom] = useState<number | 'fit'>('fit')
  const { data } = useHome()
  const board = boards.find((b) => b.id === id) ?? boards[0]
  const ctx: Ctx = { user, home: data, editing: true, openDevice: () => {} }
  const admin = user.role === 'admin'
  const selected = board.widgets.find((w) => w.id === sel) ?? null

  // every change can be undone; resizing records once at the start of the pull
  const change = useCallback((next: Board[], record = true) => {
    if (record) { setPast((p) => [...p.slice(-60), boards]); setFuture([]) }
    setBoards(next)
  }, [boards])
  const update = (patch: Partial<Board>, record = true) => change(boards.map((b) => (b.id === board.id ? { ...b, ...patch } : b)), record)
  const setW = (wid: string, patch: Partial<Widget>, record = true) => update({ widgets: board.widgets.map((w) => (w.id === wid ? { ...w, ...patch } : w)) }, record)
  const moveTo = (from: number, to: number) => {
    if (from === to || to < 0 || to >= board.widgets.length) return
    const ws = [...board.widgets]
    const [x] = ws.splice(from, 1)
    ws.splice(to, 0, x)
    update({ widgets: ws })
  }
  const add = (type: WidgetType) => {
    const def = WIDGETS.find((x) => x.type === type)!
    const w: Widget = { id: rid(), type, w: def.w, h: def.h, cfg: {} }
    update({ widgets: [...board.widgets, w] })
    setSel(w.id)
  }
  const remove = (wid: string) => { update({ widgets: board.widgets.filter((x) => x.id !== wid) }); setSel(null) }
  const duplicate = (w: Widget) => {
    const copy = { ...structuredClone(w), id: rid() }
    const i = board.widgets.indexOf(w)
    update({ widgets: [...board.widgets.slice(0, i + 1), copy, ...board.widgets.slice(i + 1)] })
    setSel(copy.id)
  }
  const undo = () => { if (!past.length) return; setFuture((f) => [boards, ...f]); setBoards(past[past.length - 1]); setPast((p) => p.slice(0, -1)) }
  const redo = () => { if (!future.length) return; setPast((p) => [...p, boards]); setBoards(future[0]); setFuture((f) => f.slice(1)) }

  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable || document.querySelector('[role="dialog"]')) return
      const mod = e.metaKey || e.ctrlKey
      if (mod && e.key.toLowerCase() === 'z') { e.preventDefault(); if (e.shiftKey) redo(); else undo() }
      else if (mod && e.key.toLowerCase() === 'y') { e.preventDefault(); redo() }
      else if (mod && e.key.toLowerCase() === 'd' && selected) { e.preventDefault(); duplicate(selected) }
      else if ((e.key === 'Delete' || e.key === 'Backspace') && selected) { e.preventDefault(); remove(selected.id) }
      else if (e.key === 'Escape') setSel(null)
      else if (selected && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) { const i = board.widgets.indexOf(selected); moveTo(i, i + (e.key === 'ArrowLeft' ? -1 : 1)) }
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  })

  const save = async (useHere: boolean) => {
    setBusy(true)
    try {
      const saved = await put<Board[]>('/profile/wall', boards)
      if (useHere) localStorage.setItem(deviceKey, board.id)
      toast('success', 'Wandtablet gespeichert', useHere ? `Dieses Gerät startet nach der Anmeldung mit „${board.name}“.` : undefined)
      onDone(saved, board.id)
    } catch (e) { toast('error', 'Wandtablet', (e as Error).message) } finally { setBusy(false) }
  }

  return (
    <div className="flex h-full flex-col">
      {/* toolbar */}
      <div className="glass-strong z-20 flex flex-wrap items-center gap-2 border-b border-line px-3 py-2.5 sm:px-5">
        <span className="kicker mr-1">Wandtablet</span>
        <select value={board.id} onChange={(e) => { setId(e.target.value); setSel(null) }} aria-label="Ansicht" className="h-9 rounded-xl border border-line bg-chip px-2 text-sm">
          {boards.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </select>
        <Button size="sm" variant="ghost" disabled={boards.length >= 10} title="Neue Ansicht"
          onClick={() => { const b: Board = { id: rid(), name: `Ansicht ${boards.length + 1}`, dim: 10, format: board.format, widgets: [] }; change([...boards, b]); setId(b.id); setSel(null) }}><Plus className="size-4" /></Button>
        <FormatPicker value={board.format ?? ''} onChange={(format) => { update({ format }); setZoom('fit') }} />
        <span className="mx-1 h-6 w-px bg-[var(--line)]" />
        <Button size="sm" variant="ghost" disabled={!past.length} onClick={undo} title="Rückgängig (Strg/⌘+Z)"><Undo2 className="size-4" /></Button>
        <Button size="sm" variant="ghost" disabled={!future.length} onClick={redo} title="Wiederholen (Strg/⌘+Umschalt+Z)"><Redo2 className="size-4" /></Button>
        <div className="ml-auto flex gap-2">
          <Button size="sm" variant="ghost" onClick={() => onDone()}>Abbrechen</Button>
          <Button size="sm" loading={busy} onClick={() => save(false)}>Speichern</Button>
          <Button size="sm" variant="primary" loading={busy} onClick={() => save(true)} title="Speichern und dieses Gerät als Wandtablet verwenden"><Check className="size-4" />Auf diesem Gerät verwenden</Button>
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <DeviceCanvas format={board.format} zoom={zoom} setZoom={setZoom} onBackground={() => setSel(null)}>{(width, scale) => (
          <>
            {board.widgets.length === 0 && (
              <div className="mx-auto mt-16 max-w-sm rounded-3xl border-2 border-dashed border-line px-8 py-10 text-center text-sm text-muted">
                Wähle rechts ein Element, um es hinzuzufügen.
              </div>
            )}
            <Grid width={width} widgets={board.widgets} render={(w) => <WidgetBody w={w} ctx={ctx} />} wrap={(w, i, body) => (
              <EditCell w={w} i={i} body={body} selected={sel === w.id} scale={scale} gap={width >= 640 ? 16 : 12}
                drag={drag} setDrag={setDrag} onMove={moveTo} onSelect={() => setSel(w.id)}
                onResizeStart={() => setPast((p) => [...p.slice(-60), boards])} onResize={(size) => setW(w.id, size, false)} />
            )} />
          </>
        )}</DeviceCanvas>

        {/* side panel */}
        <aside className="glass-strong scroll-thin max-h-[45vh] shrink-0 overflow-y-auto border-t border-line p-4 lg:max-h-none lg:w-80 lg:border-l lg:border-t-0">
          {selected ? (
            <Inspector w={selected} ctx={ctx} index={board.widgets.indexOf(selected)} count={board.widgets.length}
              onChange={(patch) => setW(selected.id, patch)} onMove={(d) => { const i = board.widgets.indexOf(selected); moveTo(i, i + d) }}
              onDuplicate={() => duplicate(selected)} onRemove={() => remove(selected.id)} onClose={() => setSel(null)} />
          ) : (
            <div className="space-y-5">
              <div>
                <h3 className="kicker mb-2">Elemente</h3>
                <div className="grid grid-cols-2 gap-1.5">
                  {WIDGETS.filter((w) => !w.admin || admin).map((w) => {
                    const Icon = ICON[w.type]
                    return (
                      <button key={w.type} onClick={() => add(w.type)} title={w.hint}
                        className="ring-hover flex items-center gap-2 rounded-xl bg-chip px-2.5 py-2 text-left text-[13px]">
                        <Icon className="size-4 shrink-0 text-[var(--color-accent)]" /><span className="truncate">{w.label}</span>
                      </button>
                    )
                  })}
                </div>
                <p className="mt-2 text-xs text-muted">Klick fügt hinzu. In der Ansicht: anklicken zum Einstellen, ziehen zum Verschieben, an der Ecke ziehen für die Größe.</p>
              </div>
              <BoardSettings board={board} canDelete={boards.length > 1} onChange={(p) => update(p)}
                onDelete={() => { const rest = boards.filter((b) => b.id !== board.id); change(rest); setId(rest[0].id) }} />
              <p className="text-xs text-muted">Tastatur: Entf löscht, Strg/⌘+D dupliziert, ←/→ verschiebt, Strg/⌘+Z macht rückgängig, Esc hebt die Auswahl auf.</p>
            </div>
          )}
        </aside>
      </div>
    </div>
  )
}

/** One widget in the editor: select by click, move by drag, resize by its corner. */
function EditCell({ w, i, body, selected, scale, gap, drag, setDrag, onMove, onSelect, onResizeStart, onResize }: {
  w: Widget; i: number; body: React.ReactNode; selected: boolean; scale: number; gap: number
  drag: number | null; setDrag: (i: number | null) => void; onMove: (from: number, to: number) => void
  onSelect: () => void; onResizeStart: () => void; onResize: (size: { w: number; h: number }) => void
}) {
  const ref = useRef<HTMLDivElement>(null)
  const [sizing, setSizing] = useState(false)
  const resize = (e: React.PointerEvent) => {
    e.stopPropagation()
    e.preventDefault()
    const rect = ref.current!.getBoundingClientRect()
    const g = gap * scale
    const colW = (rect.width + g) / w.w, rowH = (rect.height + g) / w.h
    const x0 = e.clientX, y0 = e.clientY
    onResizeStart()
    setSizing(true)
    const move = (ev: PointerEvent) => {
      const nw = Math.max(1, Math.min(4, Math.round((rect.width + (ev.clientX - x0) + g) / colW)))
      const nh = Math.max(1, Math.min(3, Math.round((rect.height + (ev.clientY - y0) + g) / rowH)))
      onResize({ w: nw, h: nh })
    }
    const up = () => { setSizing(false); window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', up) }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
  }
  const label = WIDGETS.find((x) => x.type === w.type)?.label
  return (
    <div ref={ref} draggable={!sizing} onClick={(e) => { e.stopPropagation(); onSelect() }}
      onDragStart={() => { setDrag(i); onSelect() }} onDragEnd={() => setDrag(null)}
      onDragOver={(e) => { e.preventDefault(); if (drag !== null && drag !== i) { onMove(drag, i); setDrag(i) } }}
      className={cx('group relative h-full cursor-pointer rounded-3xl outline-offset-2 transition',
        selected ? 'outline-2 outline-[var(--color-accent)]' : 'outline-1 outline-transparent hover:outline-dashed hover:outline-[var(--color-accent)]/60',
        drag === i && 'opacity-40')}>
      <div className="pointer-events-none h-full">{body}</div>
      <span className={cx('pointer-events-none absolute left-2 top-2 rounded-full bg-black/60 px-2 py-0.5 text-[11px] text-white transition', selected ? 'opacity-100' : 'opacity-0 group-hover:opacity-100')}>
        {label} · {w.w}×{w.h}
      </span>
      {selected && (
        <span onPointerDown={resize} title="Ziehen, um die Größe zu ändern" aria-label="Größe ändern"
          className="absolute -bottom-2 -right-2 grid size-6 cursor-nwse-resize place-items-center rounded-full bg-[var(--color-accent)] text-white shadow-lg">
          <Maximize className="size-3 rotate-90" />
        </span>
      )}
    </div>
  )
}

function Inspector({ w, ctx, index, count, onChange, onMove, onDuplicate, onRemove, onClose }: {
  w: Widget; ctx: Ctx; index: number; count: number; onChange: (p: Partial<Widget>) => void; onMove: (d: -1 | 1) => void
  onDuplicate: () => void; onRemove: () => void; onClose: () => void
}) {
  const def = WIDGETS.find((x) => x.type === w.type)
  const Icon = ICON[w.type]
  return (
    <div className="space-y-5">
      <div className="flex items-center gap-2">
        <span className="grid size-9 place-items-center rounded-xl text-[var(--color-accent)]" style={{ background: 'var(--app-tile)', boxShadow: 'var(--app-tile-edge)' }}><Icon className="size-[18px]" /></span>
        <div className="min-w-0 flex-1"><div className="font-display text-[15px]">{def?.label}</div><div className="truncate text-xs text-muted">{def?.hint}</div></div>
        <button onClick={onClose} className="text-xs text-muted hover:text-[var(--fg)]">Fertig</button>
      </div>
      <div>
        <h3 className="kicker mb-2">Größe</h3>
        <div className="grid grid-cols-4 gap-1.5">
          {SIZES.map((s) => (
            <button key={`${s.w}x${s.h}`} onClick={() => onChange(s)} aria-pressed={w.w === s.w && w.h === s.h} title={`${s.w} Spalten × ${s.h} Zeilen`}
              className={cx('flex flex-col items-center gap-1 rounded-xl p-1.5 text-[11px] tabular-nums transition', w.w === s.w && w.h === s.h ? 'bg-[var(--color-accent)]/15 text-[var(--color-accent)]' : 'bg-chip hover:bg-[var(--line)]')}>
              <span className="grid h-5 w-8 gap-px" style={{ gridTemplateColumns: 'repeat(4, 1fr)', gridTemplateRows: 'repeat(3, 1fr)' }}>
                {Array.from({ length: 12 }, (_, k) => <span key={k} className={cx('rounded-[1px]', k % 4 < s.w && Math.floor(k / 4) < s.h ? 'bg-current' : 'bg-current/15')} />)}
              </span>
              {s.w}×{s.h}
            </button>
          ))}
        </div>
      </div>
      <div>
        <h3 className="kicker mb-2">Einstellungen</h3>
        <WidgetSettingsForm w={w} ctx={ctx} onChange={(cfg) => onChange({ cfg })} />
      </div>
      <div className="flex flex-wrap gap-1.5 border-t border-line pt-4">
        <Button size="sm" variant="ghost" disabled={index === 0} onClick={() => onMove(-1)} title="Nach vorne (←)"><ArrowLeft className="size-4" /></Button>
        <Button size="sm" variant="ghost" disabled={index === count - 1} onClick={() => onMove(1)} title="Nach hinten (→)"><ArrowRight className="size-4" /></Button>
        <Button size="sm" variant="ghost" onClick={onDuplicate} title="Duplizieren (Strg/⌘+D)"><Copy className="size-4" />Duplizieren</Button>
        <Button size="sm" variant="ghost" className="ml-auto text-red-500" onClick={onRemove} title="Entfernen (Entf)"><Trash2 className="size-4" />Entfernen</Button>
      </div>
    </div>
  )
}

function BoardSettings({ board, canDelete, onChange, onDelete }: { board: Board; canDelete: boolean; onChange: (p: Partial<Board>) => void; onDelete: () => void }) {
  return (
    <div className="space-y-3 border-t border-line pt-4">
      <h3 className="kicker">Ansicht</h3>
      <Input label="Name" value={board.name} maxLength={40} onChange={(e) => onChange({ name: e.target.value })} />
      <label className="block">
        <span className="mb-1.5 block text-[13px] font-medium text-muted">Bildschirm abdunkeln nach</span>
        <select value={board.dim} onChange={(e) => onChange({ dim: +e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
          {[0, 1, 2, 5, 10, 15, 30, 60].map((m) => <option key={m} value={m}>{m === 0 ? 'Nie' : `${m} Minute${m === 1 ? '' : 'n'} ohne Berührung`}</option>)}
        </select>
      </label>
      {board.dim > 0 && <SaverSettings board={board} onChange={onChange} />}
      {canDelete && <Button size="sm" variant="ghost" className="text-red-500" onClick={onDelete}><Trash2 className="size-4" />Ansicht löschen</Button>}
    </div>
  )
}

function SaverSettings({ board, onChange }: { board: Board; onChange: (p: Partial<Board>) => void }) {
  const [albums, setAlbums] = useState<{ id: string; albumName: string }[]>([])
  useEffect(() => { if (board.saver === 'photos') get<{ id: string; albumName: string }[]>('/photos/albums').then(setAlbums).catch(() => setAlbums([])) }, [board.saver])
  return (
    <div className="space-y-3">
      <label className="block">
        <span className="mb-1.5 block text-[13px] font-medium text-muted">Dann zeigen</span>
        <select value={board.saver ?? ''} onChange={(e) => onChange({ saver: e.target.value as Board['saver'], photoSource: board.photoSource || 'memories' })} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
          <option value="">Uhr auf dunklem Bildschirm</option><option value="photos">Fotorahmen (aspectra Photos)</option>
        </select>
      </label>
      {board.saver === 'photos' && <>
        <select value={board.photoSource || 'memories'} onChange={(e) => onChange({ photoSource: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]" aria-label="Fotos">
          <option value="memories">Heute vor x Jahren (sonst zufällig)</option><option value="random">Zufällig aus allen Fotos</option><option value="favorites">Favoriten</option><option value="album">Ein Album</option>
        </select>
        {board.photoSource === 'album' && <select value={board.photoAlbum ?? ''} onChange={(e) => onChange({ photoAlbum: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]" aria-label="Album">
          <option value="">Album wählen …</option>{albums.map((a) => <option key={a.id} value={a.id}>{a.albumName}</option>)}
        </select>}
        <select value={board.photoSeconds || 15} onChange={(e) => onChange({ photoSeconds: +e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]" aria-label="Wechsel">
          {[8, 15, 30, 60, 300].map((x) => <option key={x} value={x}>{x < 60 ? `alle ${x} Sekunden` : `alle ${x / 60} Minute${x === 60 ? '' : 'n'}`} ein neues Foto</option>)}
        </select>
      </>}
    </div>
  )
}

// ---------- work area with its own zoom ----------

const clampZoom = (z: number) => Math.min(2, Math.max(0.2, z))

/** The device in its format (or this window), scaled by the editor's own zoom – not the browser's. */
function DeviceCanvas({ format, zoom, setZoom, onBackground, children }: {
  format?: string; zoom: number | 'fit'; setZoom: (z: number | 'fit') => void; onBackground: () => void
  children: (width: number, scale: number) => React.ReactNode
}) {
  const ref = useRef<HTMLDivElement>(null)
  const [box, setBox] = useState({ w: 0, h: 0 })
  const [win] = useState(() => ({ w: window.innerWidth, h: window.innerHeight }))
  const fmt = parseFormat(format) ?? { w: win.w, h: win.h, portrait: false, id: '' }
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const ro = new ResizeObserver(() => setBox({ w: el.clientWidth, h: el.clientHeight }))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const fit = box.w ? Math.min((box.w - 48) / fmt.w, (box.h - 96) / fmt.h, 1) : 0
  const scale = zoom === 'fit' ? fit : zoom
  // Ctrl/⌘ + wheel and trackpad pinch zoom the work area (not the page)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const wheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return
      e.preventDefault()
      setZoom(clampZoom((zoom === 'fit' ? fit : zoom) * Math.exp(-e.deltaY * 0.01)))
    }
    el.addEventListener('wheel', wheel, { passive: false })
    return () => el.removeEventListener('wheel', wheel)
  }, [zoom, fit, setZoom])
  const step = (f: number) => setZoom(clampZoom(Math.round((scale * f) * 20) / 20))
  return (
    <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
      <div ref={ref} onClick={onBackground} className="scroll-thin min-h-0 flex-1 overflow-auto bg-black/35">
        {scale > 0 && (
          <div className="flex min-h-full min-w-full items-center justify-center p-6 pb-20" style={{ width: fmt.w * scale + 48, height: fmt.h * scale + 96 }}>
            <div className="relative shrink-0" style={{ width: fmt.w * scale, height: fmt.h * scale }}>
              <div className="absolute left-0 top-0 overflow-hidden rounded-[22px] shadow-2xl ring-[7px] ring-[#15171d]"
                style={{ width: fmt.w, height: fmt.h, transform: `scale(${scale})`, transformOrigin: 'top left' }}>
                <div className={cx('scroll-thin h-full overflow-y-auto', fmt.w >= 640 ? 'p-5' : 'p-3')}>{children(fmt.w, scale)}</div>
              </div>
            </div>
          </div>
        )}
      </div>
      <div className="glass absolute bottom-3 left-1/2 flex -translate-x-1/2 items-center gap-1 whitespace-nowrap rounded-full px-1.5 py-1 text-xs tabular-nums">
        <button onClick={() => step(1 / 1.2)} aria-label="Verkleinern" className="grid size-7 place-items-center rounded-full hover:bg-chip"><Minus className="size-3.5" /></button>
        <span className="w-12 text-center">{Math.round(scale * 100)} %</span>
        <button onClick={() => step(1.2)} aria-label="Vergrößern" className="grid size-7 place-items-center rounded-full hover:bg-chip"><Plus className="size-3.5" /></button>
        <span className="mx-1 h-4 w-px bg-[var(--line)]" />
        <button onClick={() => setZoom('fit')} className={cx('rounded-full px-2 py-1 hover:bg-chip', zoom === 'fit' && 'text-[var(--color-accent)]')}>Einpassen</button>
        <button onClick={() => setZoom(1)} className={cx('rounded-full px-2 py-1 hover:bg-chip', zoom === 1 && 'text-[var(--color-accent)]')}>100 %</button>
        <span className="mx-1 hidden h-4 w-px bg-[var(--line)] sm:block" />
        <span className="hidden px-1 text-muted sm:inline">{fmt.w} × {fmt.h}</span>
      </div>
    </div>
  )
}

function FormatPicker({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const f = parseFormat(value)
  const custom = !!value && /^\d/.test(value)
  const [cw, setCw] = useState(f && custom ? String(f.w) : '1280')
  const [ch, setCh] = useState(f && custom ? String(f.h) : '800')
  const base = value.split(':')[0]
  const turn = (v: string, portrait: boolean) => (v ? v.split(':')[0] + (portrait ? ':portrait' : '') : v)
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <select aria-label="Gerät" value={custom ? 'custom' : base} className="h-9 max-w-52 rounded-xl border border-line bg-chip px-2 text-sm"
        onChange={(e) => { const v = e.target.value; onChange(v === 'custom' ? `${cw}x${ch}` : turn(v, !!f?.portrait)) }}>
        <option value="">Format: dieses Fenster</option>
        {FORMATS.map((x) => <option key={x.id} value={x.id}>{x.label}</option>)}
        <option value="custom">Eigene Größe …</option>
      </select>
      {custom && (
        <span className="flex items-center gap-1 text-sm">
          <input aria-label="Breite" value={cw} inputMode="numeric" onChange={(e) => setCw(e.target.value.replace(/\D/g, '').slice(0, 4))}
            onBlur={() => +cw >= 320 && +ch >= 320 && onChange(turn(`${cw}x${ch}`, !!f?.portrait))} className="h-9 w-16 rounded-xl border border-line bg-chip px-2 text-center" />
          ×
          <input aria-label="Höhe" value={ch} inputMode="numeric" onChange={(e) => setCh(e.target.value.replace(/\D/g, '').slice(0, 4))}
            onBlur={() => +cw >= 320 && +ch >= 320 && onChange(turn(`${cw}x${ch}`, !!f?.portrait))} className="h-9 w-16 rounded-xl border border-line bg-chip px-2 text-center" />
        </span>
      )}
      {value && (
        <Button size="sm" variant="ghost" onClick={() => onChange(turn(value, !f?.portrait))} title="Hoch- oder Querformat">
          <RectangleHorizontal className={cx('size-4 transition', f?.portrait && 'rotate-90')} />{f?.portrait ? 'Hoch' : 'Quer'}
        </Button>
      )}
    </div>
  )
}
