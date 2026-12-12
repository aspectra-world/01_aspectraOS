// Wall tablet widgets: what each element type shows.
import { motion } from 'framer-motion'
import { Camera, Download, Play, Sparkles } from 'lucide-react'
import { lazy, Suspense, useEffect, useState } from 'react'
import { apiSrc, appURL, get, type App, type User } from '../../lib/api'
import { greeting } from '../../lib/format'
import { navigate } from '../../lib/router'
import { ContainerBoard } from '../../components/ContainerBoard'
import { ServerCard, ServerStats } from '../../components/ServerStats'
import { PrinterWidget } from './PrinterWidget'
import { WeatherWidget } from './WeatherWidget'
import { MusicWidget } from './MusicWidget'
import { ChoresWidget, DeparturesWidget, MealsWidget, PeopleWidget, PowerPriceWidget } from './HouseWidgets'
import { CalendarWidget, EnergyWidget, ListWidget, NovaWidget, UptimeWidget, WasteWidget } from './BoardWidgets'
import { HomeBoard } from '../../components/HomeBoard'
import { cx, Spinner, StatusDot } from '../../components/ui'
import { useLive } from '../../lib/live'
import { call, cameraSrc, type Device, type Overview, useHomePins } from '../home/lib'
import { DeviceSheet, DeviceTile } from '../home/Tiles'
import { LOC } from '../../lib/i18n'
import { TimerWidget } from './ClockWidgets'
import { ParcelsWidget } from './ParcelWidgets'

const FloorplanWidget = lazy(() => import('../home/floorplan').then((m) => ({ default: m.FloorplanWidget })))

export type Widget = { id: string; type: WidgetType; w: number; h: number; cfg: Record<string, string> }
export type WidgetType = 'weather' | 'music' | 'people' | 'chores' | 'meals' | 'departures' | 'power' | 'calendar' | 'waste' | 'list' | 'energy' | 'uptime' | 'nova' | 'clock' | 'greeting' | 'device' | 'room' | 'scene' | 'camera' | 'server' | 'servers' | 'pinned' | 'containers' | 'apps' | 'printing' | 'text' | 'timer' | 'parcels' | 'floorplan'
export type Board = { id: string; name: string; dim: number; format?: string; widgets: Widget[]; saver?: '' | 'photos'; photoSource?: string; photoAlbum?: string; photoSeconds?: number }

export const WIDGETS: { type: WidgetType; label: string; hint: string; w: number; h: number; admin?: boolean }[] = [
  { type: 'clock', label: 'Uhr', hint: 'Uhrzeit und Datum', w: 2, h: 1 },
  { type: 'timer', label: 'Timer & Wecker', hint: 'Küchentimer starten, Wecker stellen – klingelt am Tablet', w: 2, h: 2 },
  { type: 'floorplan', label: 'Grundriss 3D', hint: 'Die Wohnung in 3D, Geräte zum Antippen', w: 2, h: 2 },
  { type: 'parcels', label: 'Pakete', hint: 'Sendungen verfolgen: Code aus der Versandmail einfügen', w: 2, h: 2 },
  { type: 'weather', label: 'Wetter', hint: 'Jetzt, die nächsten Stunden und Tage (Open-Meteo)', w: 2, h: 1 },
  { type: 'music', label: 'Musik', hint: 'Navidrome hier abspielen oder Spotify steuern', w: 2, h: 1 },
  { type: 'calendar', label: 'Kalender', hint: 'Termine der nächsten Tage (Nextcloud, Google, iCal)', w: 2, h: 2 },
  { type: 'waste', label: 'Müllabfuhr', hint: 'Welche Tonne als Nächstes abgeholt wird', w: 2, h: 1 },
  { type: 'list', label: 'Einkaufsliste / Notiz', hint: 'Geteilte Liste oder Notiz für alle', w: 2, h: 2 },
  { type: 'energy', label: 'Energie', hint: 'Verbrauch pro Tag und Monat mit Kosten', w: 2, h: 1 },
  { type: 'uptime', label: 'Erreichbarkeit', hint: 'Sind alle Dienste erreichbar? Letzte 24 Stunden', w: 2, h: 1 },
  { type: 'people', label: 'Wer ist zu Hause', hint: 'Personen aus Home Assistant', w: 2, h: 1 },
  { type: 'chores', label: 'Putzplan', hint: 'Aufgaben im Haushalt zum Abhaken, mit Punkten', w: 2, h: 2 },
  { type: 'meals', label: 'Essensplan', hint: 'Was es die nächsten Tage gibt', w: 2, h: 2 },
  { type: 'departures', label: 'Abfahrten', hint: 'Bus und Bahn an deiner Haltestelle', w: 2, h: 2 },
  { type: 'power', label: 'Strompreis', hint: 'Dynamischer Tarif: jetzt, heute und die günstigste Stunde', w: 2, h: 1 },
  { type: 'nova', label: 'Nova', hint: 'Begrüßung, Hinweise zu Müll und Terminen, Tipps', w: 2, h: 1 },
  { type: 'greeting', label: 'Begrüßung', hint: 'Guten Morgen … mit Namen', w: 2, h: 1 },
  { type: 'device', label: 'Gerät', hint: 'Lampe, Steckdose, Thermostat … aus aspectra Home', w: 1, h: 1 },
  { type: 'room', label: 'Raum', hint: 'Alle Geräte eines Raums', w: 2, h: 2 },
  { type: 'scene', label: 'Szenen-Knopf', hint: 'Großer Knopf für eine Szene oder ein Skript', w: 1, h: 1 },
  { type: 'camera', label: 'Kamera', hint: 'Livebild einer Kamera', w: 2, h: 2 },
  { type: 'server', label: 'Server', hint: 'CPU, RAM und Speicher eines Servers', w: 1, h: 2, admin: true },
  { type: 'servers', label: 'Server-Übersicht', hint: 'Die gewählten Server mit ihren Werten', w: 4, h: 1 },
  { type: 'pinned', label: 'Zuhause', hint: 'Deine Geräte aus aspectra Home für den Homescreen', w: 4, h: 1 },
  { type: 'containers', label: 'Container', hint: 'Die Container-Kacheln vom Homescreen', w: 2, h: 2, admin: true },
  { type: 'apps', label: 'Apps', hint: 'Installierte Apps zum Öffnen', w: 2, h: 1 },
  { type: 'printing', label: '3D-Drucker', hint: 'Fortschritt, Datei, Temperaturen, AMS, Statistik und Kamera', w: 2, h: 2 },
  { type: 'text', label: 'Text', hint: 'Notiz, WLAN-Name, Hinweis …', w: 2, h: 1 },
]

export type Ctx = { user: User; home: Overview | null; editing: boolean; openDevice: (id: string) => void }

// widgets that bring their own cards sit without a panel behind them
const BARE = new Set<WidgetType>(['device', 'server', 'servers', 'pinned', 'containers'])
export const bare = (w: Widget) => (w.cfg.bg ? w.cfg.bg === 'none' : BARE.has(w.type))

export function WidgetBody({ w, ctx }: { w: Widget; ctx: Ctx }) {
  switch (w.type) {
    case 'weather': return <WeatherWidget lat={w.cfg.lat} lon={w.cfg.lon} place={w.cfg.place} wide={w.w >= 2} tall={w.h >= 2} />
    case 'calendar': return <CalendarWidget days={Number(w.cfg.days) || 7} compact={w.h < 2} editing={ctx.editing} />
    case 'waste': return <WasteWidget wide={w.w >= 3 || (w.w >= 2 && w.h < 2)} />
    case 'list': return <ListWidget id={w.cfg.list} editing={ctx.editing} />
    case 'energy': return <EnergyWidget entities={w.cfg.entities} price={w.cfg.price} tall={w.h >= 2} />
    case 'uptime': return <UptimeWidget bars={w.cfg.bars !== '0'} />
    case 'people': return <PeopleWidget />
    case 'chores': return <ChoresWidget editing={ctx.editing} me={ctx.user.displayName.split(' ')[0]} />
    case 'meals': return <MealsWidget editing={ctx.editing} days={w.h >= 2 ? 7 : 2} />
    case 'departures': return <DeparturesWidget stop={w.cfg.stop} name={w.cfg.name} products={w.cfg.products} walk={w.cfg.walk} tall={w.h >= 2} />
    case 'power': return <PowerPriceWidget tall={w.h >= 2} />
    case 'nova': return <NovaWidget name={ctx.user.displayName.split(' ')[0]} wide={w.w >= 2} />
    case 'music': return <MusicWidget source={w.cfg.source} big={w.w >= 2 && w.h >= 2} />
    case 'clock': return <ClockW big={w.h > 1 || w.w > 2} greet={w.cfg.greeting === '1' ? ctx.user.displayName.split(' ')[0] : ''} />
    case 'greeting': return <div className="flex h-full flex-col justify-center px-5"><div className="text-2xl font-semibold tracking-tight sm:text-3xl">{greeting()}, {ctx.user.displayName.split(' ')[0]}</div><div className="mt-1 text-sm text-muted">{new Date().toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long' })}</div></div>
    case 'device': return <DeviceW id={w.cfg.id} ctx={ctx} />
    case 'room': return <RoomW area={w.cfg.area} ctx={ctx} />
    case 'scene': return <SceneW id={w.cfg.id} ctx={ctx} label={w.cfg.label} />
    case 'camera': return <CameraW entity={w.cfg.entity} ctx={ctx} />
    case 'server': return <div className="h-full [&>button]:h-full [&>button]:w-full">{w.cfg.id ? <ServerCard id={w.cfg.id} /> : <Missing text="Server wählen" />}</div>
    case 'servers': return <ServerStats user={ctx.user} />
    case 'pinned': return <HomeBoard user={ctx.user} />
    case 'containers': return <div className="scroll-thin -mx-1 h-full overflow-y-auto px-1 [&>section]:mt-0">{ctx.user.role === 'admin' ? <ContainerBoard /> : <Missing text="Nur für Administratoren" />}</div>
    case 'apps': return <AppsW big={w.cfg.big === '1'} />
    case 'printing': return <PrinterWidget id={w.cfg.id} stats={w.cfg.stats !== '0'} camera={w.cfg.camera === '1'} big={w.w >= 2 && w.h >= 2} />
    case 'timer': return <TimerWidget tall={w.h >= 2} editing={ctx.editing} />
    case 'parcels': return <ParcelsWidget tall={w.h >= 2} editing={ctx.editing} />
    case 'floorplan': return <Suspense fallback={<div className="grid h-full place-items-center"><Spinner /></div>}><FloorplanWidget level={Number(w.cfg.level) || 0} view={w.cfg.view === 'top' ? 'top' : '3d'} home={ctx.home} onDevice={ctx.openDevice} /></Suspense>
    case 'text': return <div className={cx('scroll-thin h-full overflow-y-auto whitespace-pre-wrap px-5 py-4', w.cfg.size === 'large' ? 'text-2xl font-semibold' : 'text-base')}>{w.cfg.text || <span className="text-muted">Text eingeben …</span>}</div>
  }
  return null
}

function Missing({ text }: { text: string }) {
  return <div className="grid h-full place-items-center px-4 text-center text-sm text-muted">{text}</div>
}

function ClockW({ big, greet }: { big: boolean; greet: string }) {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => { const t = setInterval(() => setNow(new Date()), 1000); return () => clearInterval(t) }, [])
  return (
    <div className="flex h-full flex-col items-center justify-center py-3">
      <div className={cx('font-display tabular-nums', big ? 'text-7xl sm:text-8xl' : 'text-5xl sm:text-6xl')}>{now.toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })}</div>
      <div className="mt-1 text-sm text-muted sm:text-base">{now.toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long' })}</div>
      {greet && <div className="font-display mt-2 text-xl sm:text-2xl">{greeting()}, {greet}</div>}
    </div>
  )
}

const deviceOf = (ctx: Ctx, id?: string) => ctx.home?.devices.find((d) => d.id === id && d.status === 'added')

function DeviceW({ id, ctx }: { id?: string; ctx: Ctx }) {
  const d = deviceOf(ctx, id)
  if (!ctx.home) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (!d) return <Missing text={id ? 'Gerät nicht (mehr) in aspectra Home' : 'Gerät wählen'} />
  return <div className="h-full [&>div]:h-full [&>div]:min-h-0"><DeviceTile d={d} admin={ctx.user.role !== 'user' && !ctx.editing} compact onOpen={() => !ctx.editing && ctx.openDevice(d.id)} /></div>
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
        {ds.map((d) => <DeviceTile key={d.id} d={d} admin={ctx.user.role !== 'user' && !ctx.editing} compact onOpen={() => !ctx.editing && ctx.openDevice(d.id)} />)}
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
  const can = ctx.user.role !== 'user' && !ctx.editing // admins and guests (only their devices reach them)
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

function AppsW({ big }: { big: boolean }) {
  const [apps, setApps] = useState<App[] | null>(null)
  const jobVersion = useLive((x) => x.jobVersion)
  useEffect(() => { get<{ apps: App[] }>('/apps').then((r) => setApps(r.apps.filter((a) => a.installed))).catch(() => setApps([])) }, [jobVersion])
  if (!apps) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  if (!apps.length) return (
    <div className="flex h-full flex-col items-center justify-center gap-3 p-4 text-center">
      <p className="text-sm text-muted">Noch keine Apps installiert.</p>
      <button onClick={() => navigate('/store')} className="glass ring-hover inline-flex h-10 items-center gap-2 rounded-xl px-4 text-sm font-medium"><Download className="size-4" />App Store öffnen</button>
    </div>
  )
  return big ? (
    <div className="grid grid-cols-4 gap-x-2 gap-y-6 py-2 @lg:grid-cols-6 @3xl:grid-cols-8">
      {apps.map((a, i) => <AppIcon key={a.id} app={a} index={i} />)}
    </div>
  ) : (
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

function AppIcon({ app, index }: { app: App; index: number }) {
  const state = app.busy ? 'running-job' : app.status?.state ?? 'stopped'
  const usable = app.status?.state === 'running' && app.port > 0
  return (
    <motion.a
      href={usable ? appURL(app) : undefined} target="_blank" rel="noopener noreferrer"
      onClick={(e) => { if (!usable) { e.preventDefault(); navigate('/store/' + app.id) } }}
      initial={{ opacity: 0, y: 12, scale: 0.9 }} animate={{ opacity: 1, y: 0, scale: 1 }} transition={{ delay: index * 0.03, type: 'spring', stiffness: 400, damping: 28 }}
      whileHover={{ y: -4 }} whileTap={{ scale: 0.94 }}
      className="group flex flex-col items-center gap-2 text-center">
      <div className="relative">
        <img src={apiSrc(`/apps/${app.id}/icon`)} alt="" className={cx('size-16 rounded-[18px] shadow-lg transition sm:size-[72px] sm:rounded-[20px]', !usable && 'opacity-55 grayscale-[40%]')} />
        {state !== 'running' && <span className="absolute -bottom-0.5 -right-0.5 rounded-full bg-[var(--bg)] p-[3px]"><StatusDot state={state} /></span>}
      </div>
      <span className="max-w-full truncate text-[12.5px] font-medium drop-shadow-sm">{app.name}</span>
    </motion.a>
  )
}


/** The device sheet of the wall, with pinning to the normal home screen. */
export function WallDeviceSheet({ d, user, onClose }: { d: Device | null; user: User; onClose: () => void }) {
  const { pins, save } = useHomePins()
  return <DeviceSheet d={d} admin={user.role === 'admin'} pinned={!!d && !!pins?.includes(d.id)} onClose={onClose}
    onPin={(on) => d && pins && save(on ? [...pins, d.id] : pins.filter((p) => p !== d.id))} />
}
