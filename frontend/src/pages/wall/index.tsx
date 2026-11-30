// Wall tablet mode: a full-screen dashboard of its own, designed in a
// WYSIWYG editor. It never changes the normal home screen.
import { AnimatePresence, motion } from 'framer-motion'
import { Check, RectangleHorizontal, Expand, LogOut, Pencil, Plus, Settings2, Shrink, Trash2, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { get, put, type User } from '../../lib/api'
import { toast } from '../../lib/live'
import { navigate } from '../../lib/router'
import { Button, cx, ErrorNote, Input, Modal, Spinner } from '../../components/ui'
import { FORMATS, parseFormat } from './formats'
import { useHome } from '../home/lib'
import { type Board, type Ctx, type Widget, WallDeviceSheet, WIDGETS, WidgetBody } from './Widgets'
import { AddDialog, EditFrame, Grid, rid, WidgetDialog } from './grid'

const DEVICE_KEY = 'aspectra-wall' // this browser opens the wall with this board after login

export const wallBoardOnThisDevice = () => localStorage.getItem(DEVICE_KEY)


function defaultBoard(): Board {
  return {
    id: rid(), name: 'Wandtablet', dim: 10, widgets: [
      { id: rid(), type: 'clock', w: 2, h: 1, cfg: {} },
      { id: rid(), type: 'greeting', w: 2, h: 1, cfg: {} },
      { id: rid(), type: 'room', w: 2, h: 2, cfg: {} },
      { id: rid(), type: 'apps', w: 2, h: 1, cfg: {} },
    ],
  }
}

export default function WallPage({ user }: { user: User }) {
  const [boards, setBoards] = useState<Board[] | null>(null)
  const [boardId, setBoardId] = useState<string>(() => wallBoardOnThisDevice() ?? '')
  const [editing, setEditing] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => {
    get<Board[]>('/profile/wall').then((b) => {
      if (b.length === 0) { b = [defaultBoard()]; setEditing(true) }
      setBoards(b)
    }).catch((e) => setErr(e.message))
  }, [])
  const board = boards?.find((b) => b.id === boardId) ?? boards?.[0]
  if (err) return <div className="grid h-full place-items-center p-6"><ErrorNote>{err}</ErrorNote></div>
  if (!boards || !board) return <div className="grid h-full place-items-center"><Spinner /></div>
  return editing
    ? <Editor user={user} boards={boards} initial={board.id} onDone={(b, id) => { if (b) setBoards(b); if (id) setBoardId(id); setEditing(false) }} />
    : <WallView user={user} board={board} onEdit={() => setEditing(true)} />
}

// ---------- view ----------

function WallView({ user, board, onEdit }: { user: User; board: Board; onEdit: () => void }) {
  const { data } = useHome()
  const [open, setOpen] = useState<string | null>(null)
  const [idle, setIdle] = useState(false)   // controls faded
  const [asleep, setAsleep] = useState(false) // screen dimmed
  const [fs, setFs] = useState(!!document.fullscreenElement)
  const onThisDevice = wallBoardOnThisDevice() === board.id
  const ctx: Ctx = { user, home: data, editing: false, openDevice: setOpen }

  // keep the screen on while the wall is shown (needs HTTPS in most browsers)
  useEffect(() => {
    let lock: { release: () => Promise<void> } | null = null
    const get = async () => { try { lock = await (navigator as any).wakeLock?.request('screen') } catch { /* not allowed */ } }
    get()
    const vis = () => { if (!document.hidden) get() }
    document.addEventListener('visibilitychange', vis)
    return () => { document.removeEventListener('visibilitychange', vis); lock?.release().catch(() => {}) }
  }, [])
  // controls fade after a few seconds, the screen dims after the board's idle time
  useEffect(() => {
    let a: ReturnType<typeof setTimeout>, b: ReturnType<typeof setTimeout>
    const wake = () => {
      setIdle(false); setAsleep(false)
      clearTimeout(a); clearTimeout(b)
      a = setTimeout(() => setIdle(true), 4000)
      if (board.dim > 0) b = setTimeout(() => setAsleep(true), board.dim * 60_000)
    }
    wake()
    const evs = ['pointerdown', 'pointermove', 'keydown', 'wheel'] as const
    evs.forEach((e) => window.addEventListener(e, wake, { passive: true }))
    return () => { clearTimeout(a); clearTimeout(b); evs.forEach((e) => window.removeEventListener(e, wake)) }
  }, [board.dim])
  useEffect(() => { const f = () => setFs(!!document.fullscreenElement); document.addEventListener('fullscreenchange', f); return () => document.removeEventListener('fullscreenchange', f) }, [])

  const exit = () => { localStorage.removeItem(DEVICE_KEY); document.fullscreenElement && document.exitFullscreen().catch(() => {}); navigate('/') }
  const current = data?.devices.find((d) => d.id === open) ?? null
  return (
    <div className="relative h-full overflow-hidden">
      <div className="scroll-thin h-full overflow-y-auto p-3 pt-[max(env(safe-area-inset-top),12px)] sm:p-5">
        <Grid widgets={board.widgets} render={(w) => <WidgetBody w={w} ctx={ctx} />} />
      </div>
      <div className={cx('fixed right-3 top-3 z-30 flex gap-2 transition-opacity duration-700 sm:right-5 sm:top-5', idle && 'pointer-events-none opacity-0')}>
        <WallBtn label="Bearbeiten" onClick={onEdit}><Pencil className="size-4" /></WallBtn>
        {document.fullscreenEnabled && <WallBtn label={fs ? 'Vollbild verlassen' : 'Vollbild'} onClick={() => (fs ? document.exitFullscreen() : document.documentElement.requestFullscreen()).catch(() => {})}>{fs ? <Shrink className="size-4" /> : <Expand className="size-4" />}</WallBtn>}
        <HoldButton label={onThisDevice ? 'Gedrückt halten zum Beenden' : 'Beenden'} hold={onThisDevice} onDone={exit}><LogOut className="size-4" /></HoldButton>
      </div>
      <AnimatePresence>
        {asleep && (
          <motion.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 1.2 }}
            className="fixed inset-0 z-40 grid place-items-center bg-black text-white/70" onPointerDown={() => setAsleep(false)}>
            <SleepClock />
          </motion.div>
        )}
      </AnimatePresence>
      <WallDeviceSheet d={current} user={user} onClose={() => setOpen(null)} />
    </div>
  )
}

function SleepClock() {
  const [now, setNow] = useState(new Date())
  const [pos, setPos] = useState({ x: 0, y: 0 })
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 10_000)
    // moves a little every minute, so nothing burns into the panel
    const m = setInterval(() => setPos({ x: Math.round(Math.random() * 60 - 30), y: Math.round(Math.random() * 60 - 30) }), 60_000)
    return () => { clearInterval(t); clearInterval(m) }
  }, [])
  return (
    <div className="text-center transition-transform duration-[3000ms]" style={{ transform: `translate(${pos.x}px, ${pos.y}px)` }}>
      <div className="text-8xl font-extralight tabular-nums tracking-tight">{now.toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' })}</div>
      <div className="mt-2 text-lg">{now.toLocaleDateString('de-DE', { weekday: 'long', day: 'numeric', month: 'long' })}</div>
    </div>
  )
}

function WallBtn({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return <button onClick={onClick} aria-label={label} title={label} className="glass grid size-10 place-items-center rounded-full shadow">{children}</button>
}

/** On a mounted tablet leaving needs a 1.5 s press, so children don't leave by accident. */
function HoldButton({ label, hold, onDone, children }: { label: string; hold: boolean; onDone: () => void; children: React.ReactNode }) {
  const [p, setP] = useState(0)
  const t = useRef<ReturnType<typeof setInterval>>(undefined)
  const stop = () => { clearInterval(t.current); setP(0) }
  if (!hold) return <WallBtn label={label} onClick={onDone}>{children}</WallBtn>
  return (
    <button aria-label={label} title={label} className="glass relative grid size-10 place-items-center overflow-hidden rounded-full shadow"
      onPointerDown={() => { const s = Date.now(); t.current = setInterval(() => { const v = (Date.now() - s) / 1500; if (v >= 1) { stop(); onDone() } else setP(v) }, 30) }}
      onPointerUp={stop} onPointerLeave={stop} onContextMenu={(e) => e.preventDefault()}>
      <span className="absolute inset-x-0 bottom-0 bg-[var(--color-accent)]/60" style={{ height: `${p * 100}%` }} />
      <span className="relative">{children}</span>
    </button>
  )
}

// ---------- editor ----------

function Editor({ user, boards: initialBoards, initial, onDone }: { user: User; boards: Board[]; initial: string; onDone: (boards?: Board[], id?: string) => void }) {
  const [boards, setBoards] = useState<Board[]>(() => structuredClone(initialBoards))
  const [id, setId] = useState(initial)
  const [busy, setBusy] = useState(false)
  const [adding, setAdding] = useState(false)
  const [editW, setEditW] = useState<string | null>(null)
  const [boardDlg, setBoardDlg] = useState(false)
  const [drag, setDrag] = useState<number | null>(null)
  const { data } = useHome()
  const board = boards.find((b) => b.id === id) ?? boards[0]
  const ctx: Ctx = { user, home: data, editing: true, openDevice: () => {} }
  const admin = user.role === 'admin'

  const update = useCallback((patch: Partial<Board>) => setBoards((bs) => bs.map((b) => (b.id === board.id ? { ...b, ...patch } : b))), [board.id])
  const setW = (wid: string, patch: Partial<Widget>) => update({ widgets: board.widgets.map((w) => (w.id === wid ? { ...w, ...patch } : w)) })
  const moveTo = (from: number, to: number) => {
    if (from === to || to < 0 || to >= board.widgets.length) return
    const ws = [...board.widgets]
    const [x] = ws.splice(from, 1)
    ws.splice(to, 0, x)
    update({ widgets: ws })
  }
  const save = async (useHere: boolean) => {
    setBusy(true)
    try {
      const saved = await put<Board[]>('/profile/wall', boards)
      if (useHere) localStorage.setItem(DEVICE_KEY, board.id)
      toast('success', 'Wandtablet gespeichert', useHere ? `Dieses Gerät startet nach der Anmeldung mit „${board.name}“.` : undefined)
      onDone(saved, board.id)
    } catch (e) { toast('error', 'Wandtablet', (e as Error).message) } finally { setBusy(false) }
  }
  const editing = board.widgets.find((w) => w.id === editW)

  return (
    <div className="flex h-full flex-col">
      <div className="glass-strong z-20 flex flex-wrap items-center gap-2 border-b border-line px-3 py-2.5 sm:px-5">
        <span className="mr-1 text-sm font-semibold">Wandtablet bearbeiten</span>
        <select value={board.id} onChange={(e) => setId(e.target.value)} aria-label="Ansicht" className="h-9 rounded-xl border border-line bg-chip px-2 text-sm">
          {boards.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </select>
        <FormatPicker value={board.format ?? ''} onChange={(format) => update({ format })} />
        <Button size="sm" variant="ghost" onClick={() => setBoardDlg(true)}><Settings2 className="size-4" />Ansicht</Button>
        <Button size="sm" variant="ghost" onClick={() => { const b = { ...defaultBoard(), name: `Ansicht ${boards.length + 1}`, widgets: [] }; setBoards([...boards, b]); setId(b.id) }} disabled={boards.length >= 10}><Plus className="size-4" />Neue Ansicht</Button>
        <div className="ml-auto flex gap-2">
          <Button size="sm" onClick={() => setAdding(true)}><Plus className="size-4" />Element</Button>
          <Button size="sm" variant="ghost" onClick={() => onDone()}>Abbrechen</Button>
          <Button size="sm" loading={busy} onClick={() => save(false)}>Speichern</Button>
          <Button size="sm" variant="primary" loading={busy} onClick={() => save(true)} title="Speichern und dieses Gerät als Wandtablet verwenden"><Check className="size-4" />Auf diesem Gerät verwenden</Button>
        </div>
      </div>
      <DeviceCanvas format={board.format}>{(width) => (<>
        {board.widgets.length === 0 && (
          <button onClick={() => setAdding(true)} className="mx-auto mt-10 flex flex-col items-center gap-2 rounded-3xl border-2 border-dashed border-line px-10 py-12 text-sm text-muted hover:border-[var(--color-accent)]">
            <Plus className="size-6" />Erstes Element hinzufügen
          </button>
        )}
        <Grid width={width} widgets={board.widgets} render={(w) => <WidgetBody w={w} ctx={ctx} />} wrap={(w, i, body) => (
          <EditFrame w={w} i={i} body={body} drag={drag} setDrag={setDrag} onMove={moveTo} onChange={(patch) => setW(w.id, patch)}
            onRemove={() => update({ widgets: board.widgets.filter((x) => x.id !== w.id) })} onSettings={() => setEditW(w.id)} />
        )} />
      </>)}</DeviceCanvas>
      <AddDialog open={adding} admin={admin} onClose={() => setAdding(false)} onAdd={(type) => {
        const def = WIDGETS.find((x) => x.type === type)!
        const w: Widget = { id: rid(), type, w: def.w, h: def.h, cfg: {} }
        update({ widgets: [...board.widgets, w] })
        setAdding(false)
        if (['device', 'room', 'scene', 'camera', 'server', 'text'].includes(type)) setEditW(w.id)
      }} />
      <WidgetDialog w={editing ?? null} ctx={ctx} onClose={() => setEditW(null)} onChange={(cfg) => editing && setW(editing.id, { cfg })} />
      <BoardDialog open={boardDlg} board={board} canDelete={boards.length > 1} onClose={() => setBoardDlg(false)} onChange={update}
        onDelete={() => { const rest = boards.filter((b) => b.id !== board.id); setBoards(rest); setId(rest[0].id); setBoardDlg(false) }} />
    </div>
  )
}

function BoardDialog({ open, board, canDelete, onClose, onChange, onDelete }: {
  open: boolean; board: Board; canDelete: boolean; onClose: () => void; onChange: (p: Partial<Board>) => void; onDelete: () => void
}) {
  return (
    <Modal open={open} onClose={onClose} title="Ansicht">
      <div className="space-y-4">
        <Input label="Name" value={board.name} maxLength={40} onChange={(e) => onChange({ name: e.target.value })} />
        <label className="block">
          <span className="mb-1.5 block text-[13px] font-medium text-muted">Bildschirm abdunkeln nach</span>
          <select value={board.dim} onChange={(e) => onChange({ dim: +e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
            {[0, 1, 2, 5, 10, 15, 30, 60].map((m) => <option key={m} value={m}>{m === 0 ? 'Nie' : `${m} Minute${m === 1 ? '' : 'n'} ohne Berührung`}</option>)}
          </select>
          <span className="mt-1 block text-xs text-muted">Zeigt dann eine dezente Uhr auf Schwarz; eine Berührung weckt die Ansicht.</span>
        </label>
        <div className="flex justify-between gap-2 pt-1">
          {canDelete ? <Button variant="ghost" onClick={onDelete}><Trash2 className="size-4" />Ansicht löschen</Button> : <span />}
          <Button variant="primary" onClick={onClose}><X className="size-4" />Schließen</Button>
        </div>
      </div>
    </Modal>
  )
}

/** The editor's work area: either the window, or a device frame in the chosen format, scaled to fit. */
function DeviceCanvas({ format, children }: { format?: string; children: (width: number) => React.ReactNode }) {
  const fmt = parseFormat(format)
  const ref = useRef<HTMLDivElement>(null)
  const [box, setBox] = useState({ w: 0, h: 0 })
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const ro = new ResizeObserver(() => setBox({ w: el.clientWidth, h: el.clientHeight }))
    ro.observe(el)
    return () => ro.disconnect()
  }, [fmt?.w])
  if (!fmt) return <div className="scroll-thin min-h-0 flex-1 overflow-y-auto p-3 sm:p-5">{children(0)}</div>
  const scale = box.w ? Math.min((box.w - 40) / fmt.w, (box.h - 56) / fmt.h, 1) : 0
  return (
    <div ref={ref} className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 overflow-hidden bg-black/35 p-5">
      {scale > 0 && (
        <>
          <div className="relative shrink-0" style={{ width: fmt.w * scale, height: fmt.h * scale }}>
            <div className="absolute left-0 top-0 overflow-hidden rounded-[22px] shadow-2xl ring-[7px] ring-[#15171d]"
              style={{ width: fmt.w, height: fmt.h, transform: `scale(${scale})`, transformOrigin: 'top left' }}>
              <div className={cx('scroll-thin h-full overflow-y-auto', fmt.w >= 640 ? 'p-5' : 'p-3')}>{children(fmt.w)}</div>
            </div>
          </div>
          <div className="text-xs tabular-nums text-muted">{fmt.w} × {fmt.h} px · {Math.round(scale * 100)} %{fmt.h < 600 || fmt.w < 600 ? '' : ' · Inhalt unterhalb des Rands wird auf dem Gerät gescrollt'}</div>
        </>
      )}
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
        onChange={(e) => {
          const v = e.target.value
          onChange(v === 'custom' ? `${cw}x${ch}` : turn(v, !!f?.portrait))
        }}>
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
          <RectangleHorizontal className={cx('size-4 transition', f?.portrait && 'rotate-90')} />{f?.portrait ? 'Hochformat' : 'Querformat'}
        </Button>
      )}
    </div>
  )
}
