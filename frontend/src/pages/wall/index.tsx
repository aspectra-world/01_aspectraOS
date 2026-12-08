// Wall tablet mode: a full-screen dashboard of its own, designed in a
// WYSIWYG editor. It never changes the normal home screen.
import { AnimatePresence, motion } from 'framer-motion'
import { Expand, LogOut, Pencil, Shrink } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { get, type User } from '../../lib/api'
import { navigate } from '../../lib/router'
import { cx, ErrorNote, Spinner } from '../../components/ui'
import { useHome } from '../home/lib'
import { type Board, type Ctx, WallDeviceSheet, WidgetBody } from './Widgets'
import { Grid, rid } from './grid'
import { Editor } from './Editor'
import { DoorbellPopup, PhotoFrame } from './HouseWidgets'
import { ClockRinger } from './ClockWidgets'
import { LOC } from '../../lib/i18n'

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
    ? <Editor user={user} boards={boards} initial={board.id} deviceKey={DEVICE_KEY} onDone={(b, id) => { if (b) setBoards(b); if (id) setBoardId(id); setEditing(false) }} />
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
  // automations can dim or wake every wall tablet
  useEffect(() => {
    const f = (e: Event) => setAsleep((e as CustomEvent).detail === 'dim')
    window.addEventListener('aspectra-wall-cmd', f)
    return () => window.removeEventListener('aspectra-wall-cmd', f)
  }, [])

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
      {asleep && board.saver === 'photos' && <PhotoFrame source={board.photoSource} album={board.photoAlbum} seconds={board.photoSeconds} onWake={() => setAsleep(false)} />}
      <DoorbellPopup />
      <ClockRinger />
      <AnimatePresence>
        {asleep && board.saver !== 'photos' && (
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
      <div className="text-8xl font-extralight tabular-nums tracking-tight">{now.toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })}</div>
      <div className="mt-2 text-lg">{now.toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long' })}</div>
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

