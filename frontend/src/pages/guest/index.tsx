// Guest links: a babysitter or visitor opens /guest/<token> and sees only the
// wall tablet board or the devices the link allows – until it expires.
import { LogOut } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, post, type User } from '../../lib/api'
import { dateTime } from '../../lib/format'
import { loadPrefs } from '../../lib/prefs'
import { useHome } from '../home/lib'
import { DeviceSheet, DeviceTile } from '../home/Tiles'
import { type Board, type Ctx, WidgetBody } from '../wall/Widgets'
import { Grid } from '../wall/grid'
import { DoorbellPopup } from '../wall/HouseWidgets'
import { ClockRinger } from '../wall/ClockWidgets'
import { NovaEmpty } from '../../components/Nova'
import { Spinner } from '../../components/ui'
import { Wallpaper } from '../../components/wallpaper/Wallpaper'
import { AskHost } from '../../components/Ask'

type Guest = { id: string; name: string; expires: number; scope: { kind: 'wall' | 'devices' } }
type Phase = { kind: 'loading' } | { kind: 'error'; msg: string } | { kind: 'ready'; user: User; guest: Guest; board?: Board }

export default function GuestApp() {
  const [phase, setPhase] = useState<Phase>({ kind: 'loading' })
  useEffect(() => {
    (async () => {
      const m = location.pathname.match(/^\/guest\/([A-Za-z0-9_-]{20,64})$/)
      if (m) {
        try { await post('/guest/login', { token: m[1] }) } catch (e) { return setPhase({ kind: 'error', msg: (e as Error).message }) }
        history.replaceState(null, '', '/guest') // the token does not stay in the address bar or history
      }
      try {
        const user = await get<User & { guest?: Guest }>('/auth/me')
        if (user.role !== 'guest' || !user.guest) return setPhase({ kind: 'error', msg: 'Bitte den Link aus der Einladung öffnen.' })
        const b = await get<{ board?: Board }>('/guest/board')
        loadPrefs()
        setPhase({ kind: 'ready', user, guest: user.guest, board: b.board })
      } catch {
        setPhase({ kind: 'error', msg: 'Dieser Gastzugang ist abgelaufen oder wurde zurückgezogen.' })
      }
    })()
  }, [])
  return (
    <>
      <Wallpaper authed={phase.kind === 'ready'} />
      <div className="relative z-10 h-full">
        {phase.kind === 'loading' && <div className="grid h-full place-items-center"><Spinner /></div>}
        {phase.kind === 'error' && <div className="grid h-full place-items-center p-6"><div className="glass max-w-sm rounded-[28px] p-6"><NovaEmpty pose="worried" title="Kein Zugang">{phase.msg}</NovaEmpty></div></div>}
        {phase.kind === 'ready' && <GuestView user={phase.user} guest={phase.guest} board={phase.board} onEnd={() => setPhase({ kind: 'error', msg: 'Abgemeldet.' })} />}
      </div>
      <AskHost />
    </>
  )
}

function GuestView({ user, guest, board, onEnd }: { user: User; guest: Guest; board?: Board; onEnd: () => void }) {
  const { data, reload } = useHome()
  const [open, setOpen] = useState<string | null>(null)
  // guests have no live connection: refresh the device states every few seconds
  useEffect(() => { const t = setInterval(reload, 5000); return () => clearInterval(t) }, [reload])
  const ctx: Ctx = { user, home: data, editing: false, openDevice: setOpen }
  const current = data?.devices.find((d) => d.id === open) ?? null
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-center gap-3 px-4 pb-1 pt-[max(env(safe-area-inset-top),12px)] text-sm sm:px-6">
        <span className="min-w-0 flex-1 truncate">Hallo {guest.name} <span className="text-muted">· Gastzugang bis {dateTime(guest.expires)}</span></span>
        <button onClick={async () => { await post('/auth/logout').catch(() => {}); onEnd() }} className="glass flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs"><LogOut className="size-3.5" />Abmelden</button>
      </div>
      <div className="scroll-thin min-h-0 flex-1 overflow-y-auto p-3 sm:p-5">
        {board ? <Grid widgets={board.widgets} render={(w) => <WidgetBody w={w} ctx={ctx} />} />
          : !data ? <div className="grid place-items-center py-16"><Spinner /></div>
          : data.devices.length === 0 ? <NovaEmpty pose="think" title="Keine Geräte freigegeben" />
          : <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">{data.devices.map((d) => <DeviceTile key={d.id} d={d} admin onOpen={() => setOpen(d.id)} />)}</div>}
      </div>
      <DoorbellPopup />
      <ClockRinger />
      <DeviceSheet d={current} admin={false} guest pinned={false} onPin={() => {}} onClose={() => setOpen(null)} />
    </div>
  )
}
