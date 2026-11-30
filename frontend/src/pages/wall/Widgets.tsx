// Wall tablet widgets: what each element type shows.
import { Camera, Play, Printer, Sparkles } from 'lucide-react'
import { useEffect, useState } from 'react'
import { apiSrc, appURL, get, type App, type User } from '../../lib/api'
import { greeting } from '../../lib/format'
import { navigate } from '../../lib/router'
import { ContainerBoard } from '../../components/ContainerBoard'
import { ServerCard } from '../../components/ServerStats'
import { cx, Progress, Spinner } from '../../components/ui'
import { call, cameraSrc, type Device, type Overview, useHomePins } from '../home/lib'
import { DeviceSheet, DeviceTile } from '../home/Tiles'

export type Widget = { id: string; type: WidgetType; w: number; h: number; cfg: Record<string, string> }
export type WidgetType = 'clock' | 'greeting' | 'device' | 'room' | 'scene' | 'camera' | 'server' | 'containers' | 'apps' | 'printing' | 'text'
export type Board = { id: string; name: string; dim: number; widgets: Widget[] }

export const WIDGETS: { type: WidgetType; label: string; hint: string; w: number; h: number; admin?: boolean }[] = [
  { type: 'clock', label: 'Uhr', hint: 'Uhrzeit und Datum', w: 2, h: 1 },
  { type: 'greeting', label: 'Begrüßung', hint: 'Guten Morgen … mit Namen', w: 2, h: 1 },
  { type: 'device', label: 'Gerät', hint: 'Lampe, Steckdose, Thermostat … aus aspectra Home', w: 1, h: 1 },
  { type: 'room', label: 'Raum', hint: 'Alle Geräte eines Raums', w: 2, h: 2 },
  { type: 'scene', label: 'Szenen-Knopf', hint: 'Großer Knopf für eine Szene oder ein Skript', w: 1, h: 1 },
  { type: 'camera', label: 'Kamera', hint: 'Livebild einer Kamera', w: 2, h: 2 },
  { type: 'server', label: 'Server', hint: 'CPU, RAM und Speicher', w: 1, h: 2, admin: true },
  { type: 'containers', label: 'Container', hint: 'Die Container-Kacheln vom Homescreen', w: 2, h: 2, admin: true },
  { type: 'apps', label: 'Apps', hint: 'Installierte Apps zum Öffnen', w: 2, h: 1 },
  { type: 'printing', label: '3D-Drucker', hint: 'Status und Fortschritt aus aspectra Printing', w: 2, h: 1 },
  { type: 'text', label: 'Text', hint: 'Notiz, WLAN-Name, Hinweis …', w: 2, h: 1 },
]

export type Ctx = { user: User; home: Overview | null; editing: boolean; openDevice: (id: string) => void }

export function WidgetBody({ w, ctx }: { w: Widget; ctx: Ctx }) {
  switch (w.type) {
    case 'clock': return <ClockW big={w.h > 1 || w.w > 2} />
    case 'greeting': return <div className="flex h-full flex-col justify-center px-5"><div className="text-2xl font-semibold tracking-tight sm:text-3xl">{greeting()}, {ctx.user.displayName.split(' ')[0]}</div><div className="mt-1 text-sm text-muted">{new Date().toLocaleDateString('de-DE', { weekday: 'long', day: 'numeric', month: 'long' })}</div></div>
    case 'device': return <DeviceW id={w.cfg.id} ctx={ctx} />
    case 'room': return <RoomW area={w.cfg.area} ctx={ctx} />
    case 'scene': return <SceneW id={w.cfg.id} ctx={ctx} label={w.cfg.label} />
    case 'camera': return <CameraW entity={w.cfg.entity} ctx={ctx} />
    case 'server': return <div className="h-full [&>button]:h-full [&>button]:w-full">{w.cfg.id ? <ServerCard id={w.cfg.id} /> : <Missing text="Server wählen" />}</div>
    case 'containers': return <div className="scroll-thin h-full overflow-y-auto px-1 [&>section]:mt-0">{ctx.user.role === 'admin' ? <ContainerBoard /> : <Missing text="Nur für Administratoren" />}</div>
    case 'apps': return <AppsW />
    case 'printing': return <PrintingW />
    case 'text': return <div className={cx('scroll-thin h-full overflow-y-auto whitespace-pre-wrap px-5 py-4', w.cfg.size === 'large' ? 'text-2xl font-semibold' : 'text-base')}>{w.cfg.text || <span className="text-muted">Text eingeben …</span>}</div>
  }
  return null
}

function Missing({ text }: { text: string }) {
  return <div className="grid h-full place-items-center px-4 text-center text-sm text-muted">{text}</div>
}

function ClockW({ big }: { big: boolean }) {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => { const t = setInterval(() => setNow(new Date()), 1000); return () => clearInterval(t) }, [])
  return (
    <div className="flex h-full flex-col items-center justify-center">
      <div className={cx('font-semibold tabular-nums tracking-tight', big ? 'text-7xl sm:text-8xl' : 'text-5xl sm:text-6xl')}>{now.toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' })}</div>
      <div className="mt-1 text-sm text-muted sm:text-base">{now.toLocaleDateString('de-DE', { weekday: 'long', day: 'numeric', month: 'long' })}</div>
    </div>
  )
}

const deviceOf = (ctx: Ctx, id?: string) => ctx.home?.devices.find((d) => d.id === id && d.status === 'added')

function DeviceW({ id, ctx }: { id?: string; ctx: Ctx }) {
  const d = deviceOf(ctx, id)
  if (!ctx.home) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (!d) return <Missing text={id ? 'Gerät nicht (mehr) in aspectra Home' : 'Gerät wählen'} />
  return <div className="h-full [&>div]:h-full [&>div]:min-h-0"><DeviceTile d={d} admin={ctx.user.role === 'admin' && !ctx.editing} compact onOpen={() => !ctx.editing && ctx.openDevice(d.id)} /></div>
}

function RoomW({ area, ctx }: { area?: string; ctx: Ctx }) {
  if (!ctx.home) return <div className="grid h-full place-items-center"><Spinner /></div>
  const name = ctx.home.areas.find((a) => a.id === area)?.name
  const ds = ctx.home.devices.filter((d) => d.status === 'added' && (area === 'none' ? !d.area : d.area === area))
  if (!area || (!name && area !== 'none')) return <Missing text="Raum wählen" />
  return (
    <div className="flex h-full flex-col p-3">
      <div className="mb-2 px-1 text-sm font-semibold">{name ?? 'Ohne Raum'}</div>
      <div className="scroll-thin grid min-h-0 flex-1 auto-rows-[104px] grid-cols-2 gap-2 overflow-y-auto">
        {ds.map((d) => <DeviceTile key={d.id} d={d} admin={ctx.user.role === 'admin' && !ctx.editing} compact onOpen={() => !ctx.editing && ctx.openDevice(d.id)} />)}
      </div>
    </div>
  )
}

function SceneW({ id, ctx, label }: { id?: string; ctx: Ctx; label?: string }) {
  const d = deviceOf(ctx, id)
  const [done, setDone] = useState(false)
  if (!ctx.home) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (!d) return <Missing text="Szene oder Skript wählen" />
  const e = d.entities[0]
  const can = ctx.user.role === 'admin' && !ctx.editing
  return (
    <button disabled={!can} onClick={async () => { if (await call(e, 'turn_on', undefined, d)) { setDone(true); setTimeout(() => setDone(false), 1500) } }}
      className="flex h-full w-full flex-col items-center justify-center gap-2 rounded-[inherit] transition active:scale-[0.97] disabled:cursor-default">
      <span className={cx('grid size-14 place-items-center rounded-2xl text-white shadow-lg transition', done ? 'bg-emerald-500' : 'bg-gradient-to-br from-[var(--color-accent)] to-[var(--color-accent-2)]')}>
        {e.domain === 'script' ? <Play className="size-7" /> : <Sparkles className="size-7" />}
      </span>
      <span className="px-2 text-center text-[15px] font-semibold">{label || d.name}</span>
    </button>
  )
}

function CameraW({ entity, ctx }: { entity?: string; ctx: Ctx }) {
  const [mode, setMode] = useState<'stream' | 'snapshot'>('stream')
  const [t, setT] = useState(Date.now())
  const ok = entity && ctx.home?.devices.some((d) => d.status === 'added' && d.entities.some((e) => e.id === entity))
  useEffect(() => {
    if (mode !== 'snapshot') return
    const i = setInterval(() => setT(Date.now()), 5000)
    return () => clearInterval(i)
  }, [mode])
  if (!ctx.home) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (!ok) return <Missing text="Kamera wählen" />
  // in the editor a still picture is enough
  const m = ctx.editing ? 'snapshot' : mode
  return (
    <div className="relative h-full overflow-hidden rounded-[inherit] bg-black">
      <img src={cameraSrc(entity!, m, t)} alt="" className="size-full object-cover" onError={() => setMode('snapshot')} />
      <span className="absolute left-3 top-3 flex items-center gap-1.5 rounded-full bg-black/50 px-2 py-0.5 text-[11px] text-white"><Camera className="size-3" />{m === 'stream' ? 'Live' : 'Bild'}</span>
    </div>
  )
}

function AppsW() {
  const [apps, setApps] = useState<App[] | null>(null)
  useEffect(() => { get<{ apps: App[] }>('/apps').then((r) => setApps(r.apps.filter((a) => a.installed))).catch(() => setApps([])) }, [])
  if (!apps) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (!apps.length) return <Missing text="Keine Apps installiert" />
  return (
    <div className="scroll-thin flex h-full flex-wrap content-center justify-center gap-4 overflow-y-auto p-3">
      {apps.map((a) => (
        <a key={a.id} href={a.status?.state === 'running' && a.port ? appURL(a) : undefined} target="_blank" rel="noopener noreferrer"
          onClick={(e) => { if (!(a.status?.state === 'running' && a.port)) { e.preventDefault(); navigate('/store/' + a.id) } }}
          className="flex w-16 flex-col items-center gap-1.5 text-center">
          <img src={apiSrc(`/apps/${a.id}/icon`)} alt="" className="size-12 rounded-[14px] shadow" />
          <span className="w-full truncate text-[11px]">{a.name}</span>
        </a>
      ))}
    </div>
  )
}

type PrintCard = { printers: { id: number; name: string; online: boolean; state: string; job: string; progress: number | null; remainingMinutes: number | null }[] }
const PSTATE: Record<string, string> = { IDLE: 'Bereit', PREPARE: 'Bereitet vor', RUNNING: 'Druckt', PAUSE: 'Pausiert', FINISH: 'Fertig', FAILED: 'Abgebrochen' }

function PrintingW() {
  const [c, setC] = useState<PrintCard | null>(null)
  useEffect(() => {
    const load = () => get<PrintCard>('/printing/home').then(setC).catch(() => setC({ printers: [] }))
    load()
    const t = setInterval(load, 10000)
    return () => clearInterval(t)
  }, [])
  if (!c) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (!c.printers.length) return <Missing text="Kein Drucker in aspectra Printing" />
  return (
    <div className="flex h-full flex-col justify-center gap-3 px-5">
      {c.printers.map((p) => (
        <div key={p.id}>
          <div className="flex items-center gap-2 text-sm"><Printer className="size-4 text-muted" /><span className="font-semibold">{p.name}</span>
            <span className="ml-auto text-muted">{p.online ? PSTATE[p.state] ?? p.state : 'Offline'}{p.remainingMinutes ? ` · noch ${p.remainingMinutes} min` : ''}</span></div>
          {p.state === 'RUNNING' && p.progress != null && <div className="mt-2"><div className="mb-1 truncate text-xs text-muted">{p.job} · {p.progress} %</div><Progress value={p.progress} /></div>}
        </div>
      ))}
    </div>
  )
}

/** The device sheet of the wall, with pinning to the normal home screen. */
export function WallDeviceSheet({ d, user, onClose }: { d: Device | null; user: User; onClose: () => void }) {
  const { pins, save } = useHomePins()
  return <DeviceSheet d={d} admin={user.role === 'admin'} pinned={!!d && !!pins?.includes(d.id)} onClose={onClose}
    onPin={(on) => d && pins && save(on ? [...pins, d.id] : pins.filter((p) => p !== d.id))} />
}
