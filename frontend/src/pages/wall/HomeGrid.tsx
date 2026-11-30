// The home screen as a grid of widgets – the same widgets as the wall tablet.
// Arranged in the edit mode (pencil at the top right); rows grow with their content.
import { motion } from 'framer-motion'
import { Pencil, Plus } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { get, put, type User } from '../../lib/api'
import { setEditMode } from '../../lib/edit'
import { toast } from '../../lib/live'
import { getPrefs } from '../../lib/prefs'
import { Spinner } from '../../components/ui'
import { useHome } from '../home/lib'
import { AddDialog, EditFrame, Grid, rid, WidgetDialog } from './grid'
import { type Board, type Ctx, type Widget, WallDeviceSheet, WIDGETS, WidgetBody } from './Widgets'

/** The first home board, built from the sections the user had before (0.7). */
function fromSections(admin: boolean): Board {
  const p = getPrefs()
  const widgets: Widget[] = [{ id: rid(), type: 'clock', w: 4, h: 1, cfg: { greeting: '1', bg: 'none' } }]
  if (!p.clock) widgets[0] = { id: rid(), type: 'greeting', w: 4, h: 1, cfg: { bg: 'none' } }
  const order = [...p.sections, ...['servers', 'home', 'containers', 'apps'].filter((x) => !p.sections.includes(x))]
  for (const s of order) {
    if (p.hiddenSections.includes(s)) continue
    if (s === 'servers') widgets.push({ id: rid(), type: 'servers', w: 4, h: 1, cfg: {} })
    if (s === 'home') widgets.push({ id: rid(), type: 'pinned', w: 4, h: 1, cfg: {} })
    if (s === 'containers' && admin) widgets.push({ id: rid(), type: 'containers', w: 4, h: 1, cfg: {} })
    if (s === 'apps') widgets.push({ id: rid(), type: 'apps', w: 4, h: 1, cfg: { big: '1', bg: 'none' } })
  }
  return { id: 'home', name: 'Homescreen', dim: 0, widgets }
}

const CONFIGURABLE = new Set(['weather', 'music', 'clock', 'device', 'room', 'scene', 'camera', 'server', 'text', 'apps', 'servers', 'pinned', 'containers', 'greeting', 'printing'])

export default function HomeGrid({ user, editing }: { user: User; editing: boolean }) {
  const admin = user.role === 'admin'
  const [board, setBoard] = useState<Board | null>(null)
  const [open, setOpen] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const [editW, setEditW] = useState<string | null>(null)
  const [drag, setDrag] = useState<number | null>(null)
  const { data } = useHome()
  const saveTimer = useRef<ReturnType<typeof setTimeout>>(undefined)

  useEffect(() => {
    get<Board | null>('/profile/home').then((b) => setBoard(b ?? fromSections(admin))).catch(() => setBoard(fromSections(admin)))
  }, [admin])

  if (!board) return <div className="grid h-40 place-items-center"><Spinner /></div>
  const widgets = board.widgets.filter((w) => admin || !WIDGETS.find((x) => x.type === w.type)?.admin)
  const change = (ws: Widget[]) => {
    const next = { ...board, widgets: ws }
    setBoard(next)
    clearTimeout(saveTimer.current)
    saveTimer.current = setTimeout(() => put('/profile/home', next).catch((e) => toast('error', 'Homescreen', (e as Error).message)), 500)
  }
  const setW = (id: string, patch: Partial<Widget>) => change(board.widgets.map((w) => (w.id === id ? { ...w, ...patch } : w)))
  const moveTo = (from: number, to: number) => {
    if (from === to || to < 0 || to >= board.widgets.length) return
    const ws = [...board.widgets]
    const [x] = ws.splice(from, 1)
    ws.splice(to, 0, x)
    change(ws)
  }
  const ctx: Ctx = { user, home: data, editing: false, openDevice: setOpen }
  const current = data?.devices.find((d) => d.id === open) ?? null
  const editing_ = board.widgets.find((w) => w.id === editW) ?? null

  return (
    <>
      {editing && (
        <motion.div initial={{ opacity: 0, y: -6 }} animate={{ opacity: 1, y: 0 }} className="glass mx-auto mb-6 mt-2 flex max-w-xl flex-wrap items-center gap-3 rounded-2xl px-4 py-2.5 text-sm">
          <Pencil className="size-4 shrink-0 text-[var(--color-accent)]" />
          <span className="min-w-0 flex-1 text-muted">Widgets verschieben, breiter oder schmaler machen, hinzufügen.</span>
          <button onClick={() => setAdding(true)} className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-chip px-3 py-1 text-xs font-medium"><Plus className="size-3.5" />Widget</button>
          <button onClick={() => setEditMode(false)} className="shrink-0 rounded-full bg-[var(--color-accent)] px-3 py-1 text-xs font-medium text-white">Fertig</button>
        </motion.div>
      )}
      <Grid autoRows widgets={widgets} render={(w) => <WidgetBody w={w} ctx={ctx} />} wrap={editing ? (w, i, body) => (
        <EditFrame live noHeight w={w} i={board.widgets.indexOf(w) >= 0 ? board.widgets.indexOf(w) : i} body={body} drag={drag} setDrag={setDrag} onMove={moveTo}
          onChange={(patch) => setW(w.id, patch)} onRemove={() => change(board.widgets.filter((x) => x.id !== w.id))}
          onSettings={CONFIGURABLE.has(w.type) ? () => setEditW(w.id) : undefined} />
      ) : undefined} />
      {editing && widgets.length === 0 && (
        <button onClick={() => setAdding(true)} className="mx-auto mt-6 flex flex-col items-center gap-2 rounded-3xl border-2 border-dashed border-line px-10 py-12 text-sm text-muted">
          <Plus className="size-6" />Erstes Widget hinzufügen
        </button>
      )}
      <AddDialog open={adding} admin={admin} onClose={() => setAdding(false)} onAdd={(type) => {
        const def = WIDGETS.find((x) => x.type === type)!
        const w: Widget = { id: rid(), type, w: def.w, h: def.h, cfg: {} }
        change([...board.widgets, w])
        setAdding(false)
        if (['device', 'room', 'scene', 'camera', 'server', 'text', 'weather', 'music'].includes(type)) setEditW(w.id)
      }} />
      <WidgetDialog w={editing_} ctx={{ ...ctx, editing: true }} onClose={() => setEditW(null)} onChange={(cfg) => editing_ && setW(editing_.id, { cfg })} />
      <WallDeviceSheet d={current} user={user} onClose={() => setOpen(null)} />
    </>
  )
}
