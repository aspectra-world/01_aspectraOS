// aspectra Home: Home Assistant devices by room, suggestions and the connection.
import { AlarmClock, Boxes, Cog, HousePlug, LayoutGrid, Package, Radar, RotateCcw } from 'lucide-react'
import { lazy, Suspense, useMemo, useState } from 'react'
import type { ShellCtx } from '../../components/Shell'
import { Badge, Button, cx, Empty, ErrorNote, Input, Spinner } from '../../components/ui'
import { del, put } from '../../lib/api'
import { toast } from '../../lib/live'
import { navigate, usePath } from '../../lib/router'
import { decide, type Device, type Overview, PROBLEM, useHome, useHomePins } from './lib'
import { DeviceSheet, DeviceTile, KIND_ICON, KIND_LABEL } from './Tiles'
import { TimerWidget } from '../wall/ClockWidgets'
import { HelpButton } from '../../components/Help'
import { ParcelsWidget } from '../wall/ParcelWidgets'

const FloorplanPage = lazy(() => import('./floorplan'))

type Section = 'rooms' | 'plan' | 'parcels' | 'timer' | 'found' | 'settings'

export default function HomePage({ user }: ShellCtx) {
  const admin = user.role === 'admin'
  const path = usePath()
  const sec = path.split('/')[2] ?? ''
  const { data, err, reload } = useHome()
  const newCount = data?.devices.filter((d) => d.status === 'new').length ?? 0
  const nav: { id: Section; label: string; icon: typeof Cog; count?: number }[] = [
    { id: 'rooms', label: 'Räume', icon: LayoutGrid },
    { id: 'plan', label: 'Grundriss', icon: Boxes },
    { id: 'parcels', label: 'Pakete', icon: Package },
    { id: 'timer', label: 'Timer & Wecker', icon: AlarmClock },
    ...(admin ? [{ id: 'found' as Section, label: 'Gefunden', icon: Radar, count: newCount }, { id: 'settings' as Section, label: 'Verbindung', icon: Cog }] : []),
  ]
  const configured = data?.status.configured
  const section: Section = nav.some((n) => n.id === sec) ? (sec as Section) : admin && data && !configured ? 'settings' : 'rooms'
  const go = (s: Section) => navigate(s === 'rooms' ? '/smarthome' : `/smarthome/${s}`)

  return (
    <div className="flex h-full min-h-0 flex-col md:flex-row">
      <nav aria-label="Home-Bereiche" className="shrink-0 border-line md:w-52 md:border-r md:py-4 md:pl-4 md:pr-3">
        <div className="scroll-thin flex gap-1.5 overflow-x-auto px-4 pb-3 md:flex-col md:gap-0.5 md:overflow-visible md:p-0">
          {nav.map((n) => {
            const active = section === n.id
            return (
              <button key={n.id} onClick={() => go(n.id)} aria-current={active ? 'page' : undefined}
                className={cx('flex shrink-0 items-center gap-2.5 rounded-full px-3.5 py-2 text-sm transition md:rounded-lg md:px-2.5 md:py-1.5',
                  active ? 'bg-[var(--fg)] text-[var(--bg)] md:bg-chip md:font-medium md:text-[var(--fg)]' : 'bg-chip md:bg-transparent md:text-muted md:hover:text-[var(--fg)]')}>
                <n.icon className={cx('size-4', active && 'md:text-[var(--color-accent)]')} strokeWidth={1.9} />{n.label}
                {!!n.count && <span className="ml-auto rounded-full bg-[var(--color-accent)] px-1.5 text-[11px] font-semibold text-white">{n.count}</span>}
              </button>
            )
          })}
        </div>
      </nav>
      <div className="scroll-thin relative min-h-0 flex-1 overflow-y-auto px-4 pb-28 sm:px-6 md:pb-8 md:pt-4">
        <header className="mb-5 flex flex-wrap items-center gap-3">
          <h2 className="text-2xl font-semibold tracking-tight">{nav.find((n) => n.id === section)?.label}</h2>
          {data && <StatusBadge o={data} />}
          <HelpButton topic={({ rooms: 'home', plan: 'floorplan', parcels: 'parcels', timer: 'timer', found: 'home', settings: 'home' } as const)[section]} className="ml-auto" />
        </header>
        <ErrorNote>{err}</ErrorNote>
        {!data ? <div className="grid h-60 place-items-center"><Spinner /></div> : (
          <>
            {section === 'rooms' && <Rooms o={data} admin={admin} newCount={newCount} onFound={() => go('found')} onSetup={() => go('settings')} />}
            {section === 'plan' && <PlanSection o={data} admin={admin} />}
            {section === 'parcels' && <div className="h-[calc(100vh-14rem)] min-h-[420px] overflow-hidden rounded-3xl border border-line [background:var(--panel)] md:max-w-2xl"><ParcelsWidget tall editing={false} /></div>}
            {section === 'timer' && <div className="h-[calc(100vh-14rem)] min-h-[460px] overflow-hidden rounded-3xl border border-line [background:var(--panel)] md:max-w-2xl"><TimerWidget tall editing={false} /></div>}
            {section === 'found' && admin && <Found o={data} onDone={reload} />}
            {section === 'settings' && admin && <Connection o={data} onSaved={() => { reload(); go(newCount || !configured ? 'found' : 'rooms') }} />}
          </>
        )}
      </div>
    </div>
  )
}

function StatusBadge({ o }: { o: Overview }) {
  if (!o.status.configured) return <Badge>Nicht verbunden</Badge>
  if (o.status.connected) return <Badge tone="ok">Verbunden{o.status.version ? ` · HA ${o.status.version}` : ''}</Badge>
  return <Badge tone={o.status.problem ? 'bad' : 'warn'}>{o.status.problem ? 'Getrennt' : 'Verbinde …'}</Badge>
}

/** Devices grouped by Home Assistant area, areas in name order, "Ohne Raum" last. */
function groupByArea(o: Overview, devices: Device[]) {
  const groups = o.areas.map((a) => ({ id: a.id, name: a.name, devices: devices.filter((d) => d.area === a.id) }))
  groups.push({ id: 'none', name: 'Ohne Raum', devices: devices.filter((d) => !d.area) })
  return groups.filter((g) => g.devices.length > 0)
}

function Rooms({ o, admin, newCount, onFound, onSetup }: { o: Overview; admin: boolean; newCount: number; onFound: () => void; onSetup: () => void }) {
  const [open, setOpen] = useState<string | null>(null)
  const { pins, save } = useHomePins()
  const added = useMemo(() => o.devices.filter((d) => d.status === 'added'), [o.devices])
  const groups = useMemo(() => groupByArea(o, added), [o, added])
  const [room, setRoom] = useState('')
  const shown = room ? groups.filter((g) => g.id === room) : groups
  const current = added.find((d) => d.id === open) ?? null

  if (!o.status.configured)
    return (
      <Empty icon={<HousePlug className="size-6" />} title="Home Assistant verbinden">
        {admin ? <>Verbinde aspectra Home mit deinem Home Assistant, dann erscheinen hier deine Lampen, Steckdosen, Kameras und Sensoren nach Räumen.
          <div className="mt-4"><Button variant="primary" onClick={onSetup}>Jetzt verbinden</Button></div></>
          : 'Ein Administrator kann aspectra Home mit Home Assistant verbinden.'}
      </Empty>
    )
  return (
    <div className="space-y-7">
      {o.status.problem && <ErrorNote>{PROBLEM[o.status.problem] ?? o.status.problem} aspectra Home versucht es weiter.</ErrorNote>}
      {admin && newCount > 0 && (
        <button onClick={onFound} className="glass flex w-full items-center gap-3 rounded-3xl p-4 text-left text-sm ring-hover">
          <span className="grid size-10 shrink-0 place-items-center rounded-2xl bg-[var(--color-accent)] text-white"><Radar className="size-5" /></span>
          <span className="min-w-0 flex-1"><span className="font-semibold">{newCount === 1 ? '1 neues Gerät gefunden' : `${newCount} neue Geräte gefunden`}</span>
            <span className="block text-muted">Mit einem Klick hinzufügen oder ignorieren</span></span>
        </button>
      )}
      {added.length === 0 ? (
        <Empty icon={<LayoutGrid className="size-6" />} title="Noch keine Geräte">
          {admin ? 'Füge unter „Gefunden“ die Geräte hinzu, die du hier sehen möchtest.' : 'Ein Administrator kann Geräte aus Home Assistant hinzufügen.'}
        </Empty>
      ) : (
        <>
          {groups.length > 1 && (
            <div className="scroll-thin -mt-2 flex gap-1.5 overflow-x-auto pb-1">
              {[{ id: '', name: 'Alle' }, ...groups].map((g) => (
                <button key={g.id || 'all'} onClick={() => setRoom(g.id)} className={cx('shrink-0 rounded-full px-3 py-1.5 text-[13px] transition', room === g.id ? 'bg-[var(--fg)] text-[var(--bg)]' : 'bg-chip')}>{g.name}</button>
              ))}
            </div>
          )}
          {shown.map((g) => (
            <section key={g.id}>
              <h3 className="mb-3 text-[15px] font-semibold tracking-tight">{g.name} <span className="font-normal text-muted">{g.devices.length}</span></h3>
              <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4">
                {g.devices.map((d, i) => <DeviceTile key={d.id} d={d} admin={admin} index={i} onOpen={() => setOpen(d.id)} />)}
              </div>
            </section>
          ))}
        </>
      )}
      <DeviceSheet d={current} admin={admin} pinned={!!current && !!pins?.includes(current.id)} onClose={() => setOpen(null)}
        onPin={(on) => current && pins && save(on ? [...pins, current.id] : pins.filter((p) => p !== current.id))} />
    </div>
  )
}

function PlanSection({ o, admin }: { o: Overview; admin: boolean }) {
  const [open, setOpen] = useState<string | null>(null)
  const { pins, save } = useHomePins()
  const current = o.devices.find((d) => d.id === open) ?? null
  return (
    <>
      <Suspense fallback={<div className="grid h-60 place-items-center"><Spinner /></div>}>
        <FloorplanPage admin={admin} home={o} onDevice={(d) => setOpen(d.id)} />
      </Suspense>
      <DeviceSheet d={current} admin={admin} pinned={!!current && !!pins?.includes(current.id)} onClose={() => setOpen(null)}
        onPin={(on) => current && pins && save(on ? [...pins, current.id] : pins.filter((p) => p !== current.id))} />
    </>
  )
}

function Found({ o, onDone }: { o: Overview; onDone: () => void }) {
  const [busy, setBusy] = useState('')
  const [showIgnored, setShowIgnored] = useState(false)
  const fresh = o.devices.filter((d) => d.status === 'new')
  const ignored = o.devices.filter((d) => d.status === 'ignored')
  const areaName = (id: string) => o.areas.find((a) => a.id === id)?.name ?? ''
  const act = async (ids: string[], status: 'added' | 'ignored' | '', key: string) => {
    setBusy(key)
    try { await decide(ids, status); onDone() } catch (e) { toast('error', 'aspectra Home', (e as Error).message) } finally { setBusy('') }
  }
  if (!o.status.configured) return <Empty icon={<Radar className="size-6" />} title="Noch nicht verbunden">Verbinde zuerst Home Assistant unter „Verbindung“.</Empty>
  const row = (d: Device, actions: React.ReactNode) => {
    const Icon = KIND_ICON[d.kind] ?? HousePlug
    return (
      <li key={d.id} className="flex items-center gap-3 rounded-2xl bg-chip p-3">
        <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--glass-strong)] text-muted"><Icon className="size-[18px]" /></span>
        <div className="min-w-0 flex-1">
          <div className="truncate text-sm font-medium">{d.name}</div>
          <div className="truncate text-xs text-muted">{[KIND_LABEL[d.kind], areaName(d.area), d.manufacturer].filter(Boolean).join(' · ')}</div>
        </div>
        <div className="flex shrink-0 gap-1.5">{actions}</div>
      </li>
    )
  }
  return (
    <div className="space-y-6">
      {fresh.length === 0 ? (
        <Empty icon={<Radar className="size-6" />} title="Keine neuen Geräte">
          {o.status.connected ? 'Alles sortiert. Neue Geräte in Home Assistant erscheinen hier automatisch.' : 'Sobald Home Assistant verbunden ist, erscheinen hier die gefundenen Geräte.'}
        </Empty>
      ) : (
        <section className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-sm text-muted">{fresh.length} Geräte aus Home Assistant. Was du hinzufügst, erscheint unter „Räume“.</p>
            <Button size="sm" variant="primary" loading={busy === 'all'} onClick={() => act(fresh.map((d) => d.id), 'added', 'all')}>Alle hinzufügen</Button>
          </div>
          <ul className="space-y-2">
            {fresh.map((d) => row(d, <>
              <Button size="sm" variant="ghost" disabled={!!busy} onClick={() => act([d.id], 'ignored', d.id + 'i')}>Ignorieren</Button>
              <Button size="sm" variant="primary" loading={busy === d.id} disabled={!!busy} onClick={() => act([d.id], 'added', d.id)}>Hinzufügen</Button>
            </>))}
          </ul>
        </section>
      )}
      {ignored.length > 0 && (
        <section className="space-y-3">
          <button onClick={() => setShowIgnored((v) => !v)} className="text-sm text-muted hover:text-[var(--fg)]">{showIgnored ? 'Ignorierte ausblenden' : `Ignorierte anzeigen (${ignored.length})`}</button>
          {showIgnored && (
            <ul className="space-y-2">
              {ignored.map((d) => row(d, <Button size="sm" variant="ghost" loading={busy === d.id} disabled={!!busy} onClick={() => act([d.id], '', d.id)}><RotateCcw className="size-3.5" />Wieder vorschlagen</Button>))}
            </ul>
          )}
        </section>
      )}
    </div>
  )
}

function Connection({ o, onSaved }: { o: Overview; onSaved: () => void }) {
  const [url, setUrl] = useState(o.status.url || '')
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const configured = o.status.configured
  return (
    <div className="max-w-xl space-y-6">
      <form className="space-y-3" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try { await put('/home/config', { url, token }); setToken(''); toast('success', 'aspectra Home', 'Mit Home Assistant verbunden'); onSaved() }
        catch (x) { setErr((x as Error).message) } finally { setBusy(false) }
      }}>
        <Input label="Adresse von Home Assistant" placeholder="http://homeassistant.local:8123" value={url} onChange={(e) => setUrl(e.target.value)} inputMode="url" autoComplete="off" spellCheck={false} />
        <Input label="Long-Lived Access Token" type="password" autoComplete="off" spellCheck={false} value={token} onChange={(e) => setToken(e.target.value)}
          placeholder={configured ? 'gespeichert – leer lassen, um ihn zu behalten' : 'eyJhbGciOi…'}
          hint="In Home Assistant: Profil → Sicherheit → Langlebige Zugriffstoken → Token erstellen. Der Token bleibt auf diesem Server." />
        <ErrorNote>{err}</ErrorNote>
        <div className="flex flex-wrap gap-2 pt-1">
          <Button variant="primary" loading={busy} disabled={!url || (!configured && !token)}>{configured ? 'Speichern' : 'Verbinden'}</Button>
          {configured && (
            <Button type="button" variant="ghost" onClick={async () => {
              if (!confirm('Verbindung zu Home Assistant trennen? Die Auswahl der Geräte bleibt erhalten.')) return
              await del('/home/config').catch((x) => toast('error', 'aspectra Home', (x as Error).message)); setUrl(''); onSaved()
            }}>Trennen</Button>
          )}
        </div>
      </form>
      {configured && (
        <div className="rounded-2xl bg-chip px-4 py-3 text-sm">
          <div className="flex justify-between gap-3 py-1"><span className="text-muted">Status</span><span>{o.status.connected ? 'Verbunden' : o.status.problem ? PROBLEM[o.status.problem] ?? o.status.problem : 'Verbinde …'}</span></div>
          {o.status.version && <div className="flex justify-between gap-3 py-1"><span className="text-muted">Version</span><span>{o.status.version}</span></div>}
          <div className="flex justify-between gap-3 py-1"><span className="text-muted">Geräte</span><span>{o.devices.filter((d) => d.status === 'added').length} hinzugefügt · {o.devices.filter((d) => d.status === 'new').length} neu</span></div>
        </div>
      )}
      <p className="text-xs leading-relaxed text-muted">Alle angemeldeten Benutzer sehen die hinzugefügten Geräte. Schalten, Geräte auswählen und die Verbindung ändern können nur Administratoren; jeder Befehl landet im Audit-Log.</p>
    </div>
  )
}
