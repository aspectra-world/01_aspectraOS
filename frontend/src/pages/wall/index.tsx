// Wall tablet mode: a full-screen dashboard of its own, designed in a
// WYSIWYG editor. It never changes the normal home screen.
import { AnimatePresence, motion } from 'framer-motion'
import { ArrowLeft, ArrowRight, Check, Expand, GripVertical, LogOut, Minus, Pencil, Plus, Settings2, Shrink, Trash2, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { get, put, type User } from '../../lib/api'
import { toast } from '../../lib/live'
import { navigate } from '../../lib/router'
import { Button, cx, ErrorNote, Input, Modal, Spinner } from '../../components/ui'
import { useMedia } from '../../components/Dock'
import { useHome } from '../home/lib'
import { type Board, type Ctx, type Widget, type WidgetType, WallDeviceSheet, WIDGETS, WidgetBody } from './Widgets'

const DEVICE_KEY = 'aspectra-wall' // this browser opens the wall with this board after login

export const wallBoardOnThisDevice = () => localStorage.getItem(DEVICE_KEY)

const rid = () => Math.random().toString(36).slice(2, 10)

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

/** The dashboard grid: 2 columns on phones, 4 from tablets; widgets span w×h cells. */
function Grid({ widgets, render, wrap }: { widgets: Widget[]; render: (w: Widget) => React.ReactNode; wrap?: (w: Widget, i: number, body: React.ReactNode) => React.ReactNode }) {
  const cols = useMedia('(min-width: 640px)') ? 4 : 2
  return (
    <div className="mx-auto grid max-w-[1600px] auto-rows-[minmax(120px,1fr)] grid-cols-2 gap-3 [grid-auto-flow:dense] sm:grid-cols-4 sm:gap-4 lg:auto-rows-[minmax(140px,1fr)]">
      {widgets.map((w, i) => {
        const body = (
          <div className={cx('relative h-full overflow-hidden rounded-3xl', w.type === 'device' || w.type === 'server' ? '' : 'glass')}>{render(w)}</div>
        )
        return (
          <div key={w.id} className="min-h-0" style={{ gridColumn: `span ${Math.min(w.w, cols)} / span ${Math.min(w.w, cols)}`, gridRow: `span ${w.h} / span ${w.h}` }}>
            {wrap ? wrap(w, i, body) : body}
          </div>
        )
      })}
    </div>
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
        <Button size="sm" variant="ghost" onClick={() => setBoardDlg(true)}><Settings2 className="size-4" />Ansicht</Button>
        <Button size="sm" variant="ghost" onClick={() => { const b = { ...defaultBoard(), name: `Ansicht ${boards.length + 1}`, widgets: [] }; setBoards([...boards, b]); setId(b.id) }} disabled={boards.length >= 10}><Plus className="size-4" />Neue Ansicht</Button>
        <div className="ml-auto flex gap-2">
          <Button size="sm" onClick={() => setAdding(true)}><Plus className="size-4" />Element</Button>
          <Button size="sm" variant="ghost" onClick={() => onDone()}>Abbrechen</Button>
          <Button size="sm" loading={busy} onClick={() => save(false)}>Speichern</Button>
          <Button size="sm" variant="primary" loading={busy} onClick={() => save(true)} title="Speichern und dieses Gerät als Wandtablet verwenden"><Check className="size-4" />Auf diesem Gerät verwenden</Button>
        </div>
      </div>
      <div className="scroll-thin min-h-0 flex-1 overflow-y-auto p-3 sm:p-5">
        {board.widgets.length === 0 && (
          <button onClick={() => setAdding(true)} className="mx-auto mt-10 flex flex-col items-center gap-2 rounded-3xl border-2 border-dashed border-line px-10 py-12 text-sm text-muted hover:border-[var(--color-accent)]">
            <Plus className="size-6" />Erstes Element hinzufügen
          </button>
        )}
        <Grid widgets={board.widgets} render={(w) => <WidgetBody w={w} ctx={ctx} />} wrap={(w, i, body) => (
          <div draggable onDragStart={() => setDrag(i)} onDragEnd={() => setDrag(null)}
            onDragOver={(e) => { e.preventDefault(); if (drag !== null && drag !== i) { moveTo(drag, i); setDrag(i) } }}
            className={cx('group relative h-full rounded-3xl outline-2 outline-offset-2 outline-dashed transition', drag === i ? 'opacity-50 outline-[var(--color-accent)]' : 'outline-[var(--color-accent)]/40')}>
            <div className="pointer-events-none h-full">{body}</div>
            <div className="absolute inset-x-2 top-2 flex items-center gap-1">
              <span className="grid size-7 cursor-grab place-items-center rounded-full bg-black/55 text-white" title="Ziehen zum Verschieben"><GripVertical className="size-4" /></span>
              <span className="truncate rounded-full bg-black/55 px-2 py-0.5 text-[11px] text-white">{WIDGETS.find((x) => x.type === w.type)?.label}</span>
              <div className="ml-auto flex gap-1">
                <EBtn label="Einstellungen" onClick={() => setEditW(w.id)}><Settings2 className="size-3.5" /></EBtn>
                <EBtn label="Entfernen" onClick={() => update({ widgets: board.widgets.filter((x) => x.id !== w.id) })}><Trash2 className="size-3.5" /></EBtn>
              </div>
            </div>
            <div className="absolute inset-x-2 bottom-2 flex flex-wrap items-center justify-center gap-1">
              <EBtn label="Nach vorne" onClick={() => moveTo(i, i - 1)}><ArrowLeft className="size-3.5" /></EBtn>
              <EBtn label="Schmaler" onClick={() => setW(w.id, { w: Math.max(1, w.w - 1) })}><Minus className="size-3.5" /></EBtn>
              <span className="rounded-full bg-black/55 px-2 py-0.5 text-[11px] tabular-nums text-white">{w.w}×{w.h}</span>
              <EBtn label="Breiter" onClick={() => setW(w.id, { w: Math.min(4, w.w + 1) })}><Plus className="size-3.5" /></EBtn>
              <EBtn label="Höhe ändern" onClick={() => setW(w.id, { h: w.h >= 3 ? 1 : w.h + 1 })}><span className="text-[11px] font-semibold">H</span></EBtn>
              <EBtn label="Nach hinten" onClick={() => moveTo(i, i + 1)}><ArrowRight className="size-3.5" /></EBtn>
            </div>
          </div>
        )} />
      </div>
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

function EBtn({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return <button onClick={onClick} aria-label={label} title={label} className="grid size-7 place-items-center rounded-full bg-black/55 text-white transition hover:bg-[var(--color-accent)]">{children}</button>
}

function AddDialog({ open, admin, onClose, onAdd }: { open: boolean; admin: boolean; onClose: () => void; onAdd: (t: WidgetType) => void }) {
  return (
    <Modal open={open} onClose={onClose} title="Element hinzufügen" wide>
      <div className="grid gap-2 sm:grid-cols-2">
        {WIDGETS.filter((w) => !w.admin || admin).map((w) => (
          <button key={w.type} onClick={() => onAdd(w.type)} className="rounded-2xl bg-chip p-3 text-left transition hover:bg-[var(--line)]">
            <div className="text-sm font-semibold">{w.label}</div>
            <div className="text-xs text-muted">{w.hint}</div>
          </button>
        ))}
      </div>
    </Modal>
  )
}

function WidgetDialog({ w, ctx, onClose, onChange }: { w: Widget | null; ctx: Ctx; onClose: () => void; onChange: (cfg: Record<string, string>) => void }) {
  const [servers, setServers] = useState<{ id: string; name: string }[]>([])
  useEffect(() => {
    if (w?.type === 'server') get<{ id: string; name: string }[]>('/docker/hosts').then((h) => setServers([{ id: 'local', name: 'Dieser Server' }, ...h])).catch(() => setServers([{ id: 'local', name: 'Dieser Server' }]))
  }, [w?.type])
  const added = useMemo(() => ctx.home?.devices.filter((d) => d.status === 'added') ?? [], [ctx.home])
  if (!w) return <Modal open={false} onClose={onClose} title="">{null}</Modal>
  const set = (k: string, v: string) => onChange({ ...w.cfg, [k]: v })
  const pick = (label: string, key: string, options: { id: string; name: string }[]) => (
    <label className="block">
      <span className="mb-1.5 block text-[13px] font-medium text-muted">{label}</span>
      <select value={w.cfg[key] ?? ''} onChange={(e) => set(key, e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
        <option value="">Bitte wählen …</option>
        {options.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
      </select>
    </label>
  )
  const noHome = !ctx.home?.status.configured && ['device', 'room', 'scene', 'camera'].includes(w.type)
  return (
    <Modal open onClose={onClose} title={WIDGETS.find((x) => x.type === w.type)?.label ?? 'Element'}>
      <div className="space-y-4">
        {noHome && <ErrorNote>aspectra Home ist noch nicht mit Home Assistant verbunden.</ErrorNote>}
        {w.type === 'device' && pick('Gerät', 'id', added.filter((d) => d.kind !== 'camera').map((d) => ({ id: d.id, name: d.name })))}
        {w.type === 'scene' && <>
          {pick('Szene oder Skript', 'id', added.filter((d) => d.kind === 'scene' || d.kind === 'script').map((d) => ({ id: d.id, name: d.name })))}
          <Input label="Beschriftung (optional)" value={w.cfg.label ?? ''} maxLength={40} onChange={(e) => set('label', e.target.value)} />
        </>}
        {w.type === 'room' && pick('Raum', 'area', [...(ctx.home?.areas ?? []), { id: 'none', name: 'Ohne Raum' }])}
        {w.type === 'camera' && pick('Kamera', 'entity', added.flatMap((d) => d.entities.filter((e) => e.domain === 'camera').map((e) => ({ id: e.id, name: d.name }))))}
        {w.type === 'server' && pick('Server', 'id', servers)}
        {w.type === 'text' && <>
          <label className="block">
            <span className="mb-1.5 block text-[13px] font-medium text-muted">Text</span>
            <textarea value={w.cfg.text ?? ''} maxLength={500} rows={4} onChange={(e) => set('text', e.target.value)}
              className="w-full rounded-xl border border-line bg-chip px-3.5 py-2.5 text-[15px] outline-none focus:border-[var(--color-accent)]" />
          </label>
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={w.cfg.size === 'large'} onChange={(e) => set('size', e.target.checked ? 'large' : '')} />Große Schrift</label>
        </>}
        {['clock', 'greeting', 'apps', 'printing', 'containers'].includes(w.type) && <p className="text-sm text-muted">Für dieses Element gibt es nichts einzustellen. Größe und Position änderst du direkt in der Ansicht.</p>}
        <div className="flex justify-end"><Button variant="primary" onClick={onClose}>Fertig</Button></div>
      </div>
    </Modal>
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
