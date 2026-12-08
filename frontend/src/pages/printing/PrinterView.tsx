// The printer page: live camera, state, progress, temperatures, control, AMS, messages, plug.
import { AlertTriangle, Camera, CameraOff, ExternalLink, Gauge, Lightbulb, Pause, Play, Plug, Power, Square, Thermometer, Wifi } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { post, put } from '../../lib/api'
import { toast, trackJob, useLive } from '../../lib/live'
import type { Job } from '../../lib/api'
import { Badge, Button, Confirm, cx, Empty, StatusDot, Tabs, Toggle } from '../../components/ui'
import { type ErrorText, hm, type Live, media, modelOf, P, type Printer, problem, slotLabel, SPEED_LABEL, STATE_LABEL, Swatch, useData } from './lib'
import { LOC } from '../../lib/i18n'

type Power = { available: boolean; on: boolean | null; error: string | null; autoOff: { enabled: boolean; waiting: boolean; problem: string | null } | null }

export function PrinterView({ printer, admin, onReload }: { printer: Printer; admin: boolean; onReload: () => void }) {
  const pushed = useLive((s) => s.printers[printer.id]) as Live | undefined
  const live = pushed ?? printer.live
  const st = live?.status
  const online = live?.connection === 'online'
  const busy = !!st && ['PREPARE', 'RUNNING', 'PAUSE'].includes(st.state)
  const [confirmStop, setConfirmStop] = useState(false)
  const [sending, setSending] = useState('')
  const messages: ErrorText[] = useMemo(() => {
    // live codes come without text: keep the texts the page loaded, add bare codes for new ones
    const known = new Map(printer.messages.map((m) => [m.code, m]))
    return (st?.errors ?? []).map((c) => known.get(c) ?? { code: c, text: null, help: null })
  }, [st?.errors, printer.messages])
  useEffect(() => { if ((st?.errors ?? []).some((c) => !printer.messages.some((m) => m.code === c))) onReload() }, [st?.errors?.join()]) // eslint-disable-line

  const cmd = async (body: object, key: string) => {
    setSending(key)
    try { await post(`${P}/printers/${printer.id}/command`, body) } catch (e) { toast('error', printer.name, problem(e)) } finally { setSending('') }
  }

  return (
    <div className="space-y-5">
      <div className="grid gap-5 lg:grid-cols-[minmax(0,1.35fr)_minmax(0,1fr)]">
        <CameraBox printer={printer} online={online} admin={admin} cameraMode={st?.camera ?? ''} />
        <div className="space-y-4">
          <div className="flex items-center gap-2">
            <StatusDot state={!online ? (live?.connection === 'error' ? 'error' : 'starting') : busy ? 'running' : 'stopped'} />
            <span className="text-sm font-medium">{!live ? 'Nicht verbunden' : live.connection === 'connecting' ? 'Verbindet …' : live.connection === 'error' ? 'Verbindungsfehler' : STATE_LABEL[st?.state ?? 'UNKNOWN'] ?? st?.state}</span>
            {modelOf(printer.serial) && <Badge>{modelOf(printer.serial)}</Badge>}
            {printer.source === 'cloud' && <Badge>Bambu-Konto</Badge>}
            {live?.firmware && <span className="ml-auto text-xs text-muted">Firmware {live.firmware}</span>}
          </div>
          {live?.connection === 'error' && <p className="rounded-xl bg-red-500/10 px-3 py-2 text-sm text-red-600 dark:text-red-300">{connectionHint(live.error)}</p>}

          {st && busy ? (
            <div className="rounded-3xl bg-chip p-4">
              <div className="truncate text-lg font-semibold tracking-tight" title={st.job}>{st.job || 'Druck'}</div>
              <div className="mt-3 flex items-end justify-between gap-3">
                <div className="text-4xl font-semibold tabular-nums tracking-tight">{Math.round(st.progress ?? 0)}<span className="text-xl text-muted">%</span></div>
                <div className="text-right text-sm text-muted tabular-nums">
                  <div>noch {hm(st.remainingMinutes)}</div>
                  {st.remainingMinutes != null && <div>fertig ca. {new Date(Date.now() + st.remainingMinutes * 60000).toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })}</div>}
                </div>
              </div>
              <div className="mt-3 h-2 overflow-hidden rounded-full bg-[var(--line)]"><div className="h-full rounded-full bg-gradient-to-r from-[#4e9bd6] to-[#b5a9eb] transition-all duration-700" style={{ width: `${st.progress ?? 0}%` }} /></div>
              {st.totalLayers ? <div className="mt-2 text-xs text-muted tabular-nums">Schicht {st.layer ?? 0} von {st.totalLayers}</div> : null}
              {admin && printer.source === 'lan' && (
                <div className="mt-4 flex flex-wrap gap-2">
                  {st.state === 'PAUSE'
                    ? <Button size="sm" loading={sending === 'resume'} onClick={() => cmd({ action: 'resume' }, 'resume')}><Play className="size-3.5" />Fortsetzen</Button>
                    : <Button size="sm" loading={sending === 'pause'} disabled={st.state !== 'RUNNING'} onClick={() => cmd({ action: 'pause' }, 'pause')}><Pause className="size-3.5" />Pause</Button>}
                  <Button size="sm" variant="ghost" className="text-red-500" onClick={() => setConfirmStop(true)}><Square className="size-3.5" />Abbrechen</Button>
                </div>
              )}
            </div>
          ) : (
            <div className="rounded-3xl bg-chip p-4 text-sm text-muted">
              {online ? (st?.state === 'FINISH' ? `Fertig: ${st.job}. Druckbett leeren, dann kann der nächste Druck starten.` : st?.state === 'FAILED' ? `Abgebrochen: ${st.job}` : 'Der Drucker ist frei.') : 'Keine Live-Daten.'}
            </div>
          )}

          <div className={cx('grid gap-2', st?.chamber != null ? 'grid-cols-3' : 'grid-cols-2')}>
            <Temp label="Düse" value={st?.nozzle} target={st?.nozzleTarget} />
            <Temp label="Druckbett" value={st?.bed} target={st?.bedTarget} />
            {st?.chamber != null && <Temp label="Kammer" value={st.chamber} target={null} />}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {admin && (
              <button disabled={!online || sending === 'light'} onClick={() => cmd({ action: 'light', on: !st?.light }, 'light')}
                className={cx('inline-flex h-9 items-center gap-1.5 rounded-full px-3 text-sm transition disabled:opacity-40', st?.light ? 'bg-amber-400/90 text-black' : 'bg-chip')}>
                <Lightbulb className="size-4" />Licht {st?.light ? 'an' : 'aus'}
              </button>
            )}
            {admin && printer.source === 'lan' && busy && (
              <div className="inline-flex items-center gap-1 rounded-full bg-chip p-1 text-xs">
                <Gauge className="ml-1.5 size-4 text-muted" />
                {[1, 2, 3, 4].map((l) => (
                  <button key={l} onClick={() => cmd({ action: 'speed', level: l }, 'speed')}
                    className={cx('rounded-full px-2.5 py-1 transition', st?.speed === l ? 'bg-[var(--fg)] text-[var(--bg)]' : 'hover:bg-[var(--line)]')}>{SPEED_LABEL[l]}</button>
                ))}
              </div>
            )}
            {st?.fan != null && <span className="text-xs text-muted">Lüfter {st.fan} %</span>}
            {st?.wifi && <span className="inline-flex items-center gap-1 text-xs text-muted"><Wifi className="size-3.5" />{st.wifi}</span>}
          </div>
          <PowerBox admin={admin} />
        </div>
      </div>

      {messages.length > 0 && (
        <div className="space-y-2">
          {messages.map((m) => (
            <div key={m.code} className="flex gap-3 rounded-2xl bg-amber-500/12 px-4 py-3 text-sm">
              <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-500" />
              <div className="min-w-0 flex-1">
                <div>{m.text ?? 'Meldung des Druckers'}</div>
                <div className="mt-0.5 font-mono text-xs text-muted">{m.code}</div>
              </div>
              {m.help && <a href={m.help} target="_blank" rel="noreferrer" className="shrink-0 self-start text-xs text-[var(--color-accent)] hover:underline">Hilfe <ExternalLink className="inline size-3" /></a>}
            </div>
          ))}
        </div>
      )}

      <AMS trays={live?.trays ?? []} />
      <TempChart printerId={printer.id} />
      <ErrorHistory printerId={printer.id} />

      <Confirm open={confirmStop} onClose={() => setConfirmStop(false)} title="Druck abbrechen?" action="Abbrechen"
        body={`„${st?.job}“ wird abgebrochen. Das lässt sich nicht fortsetzen.`} onConfirm={() => cmd({ action: 'stop' }, 'stop')} />
    </div>
  )
}

function connectionHint(err: string) {
  if (/not authori[sz]ed|bad user name or password/i.test(err)) return 'Der Drucker lehnt die Anmeldung ab: Zugangscode prüfen (am Drucker unter Einstellungen → WLAN) und ob der LAN-Modus aktiv ist.'
  if (err === 'no-account') return 'Nicht beim Bambu-Konto angemeldet (Einstellungen → Bambu-Konto).'
  if (/timeout|i\/o timeout|no route|refused/i.test(err)) return 'Der Drucker antwortet nicht: Ist er eingeschaltet und die Adresse richtig?'
  return err || 'Verbindungsfehler'
}

function Temp({ label, value, target }: { label: string; value: number | null | undefined; target: number | null | undefined }) {
  const heating = target != null && target > 0 && value != null && Math.abs(target - value) > 2
  return (
    <div className="flex items-center gap-3 rounded-2xl bg-chip px-4 py-3">
      <Thermometer className={cx('size-5', target ? 'text-orange-400' : 'text-muted')} />
      <div>
        <div className="text-xs text-muted">{label}</div>
        <div className="font-semibold tabular-nums">{value != null ? `${Math.round(value)} °C` : '–'}</div>
        <div className="text-xs text-muted tabular-nums">{target ? `Soll ${Math.round(target)} °C${heating ? ' · heizt' : ''}` : 'aus'}</div>
      </div>
    </div>
  )
}

function CameraBox({ printer, online, admin, cameraMode }: { printer: Printer; online: boolean; admin: boolean; cameraMode: string }) {
  const [on, setOn] = useState(true)
  const [failed, setFailed] = useState(false)
  const [nonce, setNonce] = useState(() => Date.now())
  const cam = useData<{ mode: string; ffmpeg: boolean; error?: string; frameAge?: number }>(`${P}/printers/${printer.id}/camera`, [cameraMode])
  const [stuck, setStuck] = useState('') // why the camera sends nothing; kept until "try again"
  // while the stream is open: ask why no picture arrives (the stream itself stays silent)
  useEffect(() => {
    if (!on || !online || failed || stuck) return
    const t = setInterval(() => cam.reload(), 3000)
    return () => clearInterval(t)
  }, [on, online, failed, stuck]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const d = cam.data
    if (d?.error && (d.frameAge === undefined || d.frameAge < 0 || d.frameAge > 10)) setStuck(d.error)
  }, [cam.data])
  const stalled = !!stuck
  const [installing, setInstalling] = useState(false)
  if (!printer.host) return <div className="grid aspect-video place-items-center rounded-3xl bg-black/80 text-sm text-white/60">Ohne Adresse im Heimnetz keine Kamera</div>
  const mode = cam.data?.mode ?? cameraMode
  const message = !online ? 'Drucker nicht verbunden'
    : mode === 'disabled' ? 'Kamera am Drucker aus: Einstellungen → Netzwerk → „LAN Only Liveview“ einschalten'
    : mode === 'rtsp' && cam.data && !cam.data.ffmpeg ? 'Für die Kamera dieses Druckers (RTSP) wird ffmpeg gebraucht'
    : stalled && on ? stuck
    : failed ? (mode === 'rtsp' ? 'Kamera nicht erreichbar' : 'Kamera nicht erreichbar – am Drucker unter Einstellungen → Netzwerk „LAN Only Liveview“ einschalten (Port 6000 muss im Heimnetz erreichbar sein)')
    : !on ? 'Kamera aus' : ''
  const install = async () => {
    setInstalling(true)
    try {
      const job = await post<Job>('/system/ffmpeg')
      trackJob(job)
      toast('success', 'ffmpeg wird installiert', 'Das dauert ein bis zwei Minuten.')
      const t = setInterval(() => { cam.reload() }, 5000)
      setTimeout(() => { clearInterval(t); setInstalling(false); setNonce(Date.now()) }, 120000)
    } catch (e) { toast('error', 'ffmpeg', problem(e)); setInstalling(false) }
  }
  return (
    <div className="relative aspect-video overflow-hidden rounded-3xl bg-black">
      {!message
        ? <img src={media(`/printers/${printer.id}/camera.mjpeg?n=${nonce}`)} alt="Kamera des Druckers" onError={() => setFailed(true)} className="size-full object-contain" />
        : <div className="grid size-full place-items-center p-6 text-center text-sm text-white/70">
            <div className="space-y-3">
              <div>{message}</div>
              {mode === 'rtsp' && cam.data && !cam.data.ffmpeg && admin && <Button size="sm" loading={installing} onClick={install}>ffmpeg installieren</Button>}
              {(failed || stalled) && <Button size="sm" onClick={() => { setFailed(false); setStuck(''); setNonce(Date.now()) }}>Erneut versuchen</Button>}
            </div>
          </div>}
      {mode === 'rtsp' && !message && <span className="absolute left-3 top-3 rounded-full bg-black/50 px-2 py-0.5 text-[11px] text-white/80 backdrop-blur">1080p · 5 fps</span>}
      <button onClick={() => { setOn((v) => !v); setFailed(false) }} className="absolute right-3 top-3 grid size-9 place-items-center rounded-full bg-black/50 text-white backdrop-blur hover:bg-black/70" aria-label={on ? 'Kamera aus' : 'Kamera an'}>
        {on ? <CameraOff className="size-4" /> : <Camera className="size-4" />}
      </button>
    </div>
  )
}

function AMS({ trays }: { trays: Live['trays'] }) {
  if (trays.length === 0) return null
  return (
    <section>
      <h3 className="mb-2 text-sm font-semibold">Filament im Drucker</h3>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 2xl:grid-cols-5">
        {trays.map((t) => (
          <div key={t.slot} className={cx('flex items-center gap-3 rounded-2xl bg-chip px-3 py-2.5', t.empty && 'opacity-50')}>
            {t.empty ? <span className="size-8 rounded-full border-2 border-dashed border-[var(--line)]" /> : <Swatch color={t.color} className="size-8" ring />}
            <div className="min-w-0">
              <div className="truncate text-sm font-medium">{t.empty ? 'Leer' : t.material}{t.brand && !t.empty && <span className="font-normal text-muted"> · {t.brand}</span>}</div>
              <div className="truncate text-xs text-muted">{slotLabel(t.slot)}{t.remain != null && ` · ${t.remain} %`}</div>
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}

type Point = { at: number; nozzle: number | null; nozzleTarget: number | null; bed: number | null; bedTarget: number | null }

function TempChart({ printerId }: { printerId: number }) {
  const [hours, setHours] = useState<'6' | '24' | '168'>('6')
  const { data } = useData<Point[]>(`${P}/printers/${printerId}/temperatures?hours=${hours}`, [hours])
  const pts = data ?? []
  const W = 600, H = 120
  const max = Math.max(60, ...pts.map((p) => Math.max(p.nozzle ?? 0, p.nozzleTarget ?? 0)))
  const line = (k: keyof Point) => {
    if (pts.length < 2) return ''
    const t0 = pts[0].at, t1 = pts[pts.length - 1].at || t0 + 1
    return pts.filter((p) => p[k] != null).map((p) => `${((p.at - t0) / (t1 - t0 || 1)) * W},${H - ((p[k] as number) / max) * (H - 6) - 3}`).join(' ')
  }
  return (
    <section>
      <div className="mb-2 flex items-center justify-between">
        <h3 className="text-sm font-semibold">Temperaturen</h3>
        <Tabs value={hours} onChange={setHours} items={[{ id: '6', label: '6 h' }, { id: '24', label: '24 h' }, { id: '168', label: '7 Tage' }]} />
      </div>
      <div className="rounded-2xl bg-chip p-3">
        {pts.length < 2 ? <div className="grid h-[120px] place-items-center text-sm text-muted">Noch keine Werte – sie werden jede Minute aufgezeichnet.</div> : (
          <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="h-[120px] w-full">
            <polyline points={line('nozzleTarget')} fill="none" stroke="#fb923c" strokeOpacity=".35" strokeDasharray="4 4" strokeWidth="1.2" vectorEffect="non-scaling-stroke" />
            <polyline points={line('bedTarget')} fill="none" stroke="#b5a9eb" strokeOpacity=".35" strokeDasharray="4 4" strokeWidth="1.2" vectorEffect="non-scaling-stroke" />
            <polyline points={line('nozzle')} fill="none" stroke="#fb923c" strokeWidth="1.8" vectorEffect="non-scaling-stroke" />
            <polyline points={line('bed')} fill="none" stroke="#b5a9eb" strokeWidth="1.8" vectorEffect="non-scaling-stroke" />
          </svg>
        )}
        <div className="mt-1 flex gap-4 text-xs text-muted"><span><span className="mr-1 inline-block size-2 rounded-full bg-orange-400" />Düse</span><span><span className="mr-1 inline-block size-2 rounded-full bg-sky-400" />Druckbett</span><span>gestrichelt: Soll</span></div>
      </div>
    </section>
  )
}

type HistError = ErrorText & { id: number; firstSeen: number; lastSeen: number; clearedAt: number | null; job: string | null }

function ErrorHistory({ printerId }: { printerId: number }) {
  const { data } = useData<HistError[]>(`${P}/printers/${printerId}/errors`)
  if (!data || data.length === 0) return null
  return (
    <details className="rounded-2xl bg-chip px-4 py-3 text-sm">
      <summary className="cursor-pointer font-semibold">Meldungsverlauf ({data.length})</summary>
      <ul className="mt-3 space-y-2">
        {data.map((e) => (
          <li key={e.id} className="flex gap-3">
            <span className="w-28 shrink-0 text-xs text-muted tabular-nums">{new Date(e.firstSeen).toLocaleString(LOC, { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })}</span>
            <span className="min-w-0 flex-1">{e.text ?? e.code}{e.job && <span className="text-muted"> · {e.job}</span>}{!e.clearedAt && <Badge tone="warn">aktiv</Badge>}</span>
          </li>
        ))}
      </ul>
    </details>
  )
}

function PowerBox({ admin }: { admin: boolean }) {
  const { data, reload } = useData<Power>(`${P}/power`)
  const [busy, setBusy] = useState(false)
  if (!data?.available) return null
  const set = async (on: boolean) => {
    setBusy(true)
    try { await post(`${P}/power`, { on }); setTimeout(reload, 800) } catch (e) { toast('error', 'Steckdose', problem(e)) } finally { setBusy(false) }
  }
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-chip px-4 py-3 text-sm">
      <Plug className="size-4 text-muted" />
      <span>Steckdose: {data.on === null ? 'nicht erreichbar' : data.on ? 'an' : 'aus'}</span>
      {admin && data.on !== null && <Button size="sm" loading={busy} onClick={() => set(!data.on)}><Power className="size-3.5" />{data.on ? 'Ausschalten' : 'Einschalten'}</Button>}
      {admin && data.autoOff && (
        <label className="ml-auto flex items-center gap-2 text-xs text-muted">
          Nach dem Druck ausschalten
          <Toggle checked={data.autoOff.enabled} onChange={async (v) => { await put(`${P}/power/auto-off`, { enabled: v }).catch((e) => toast('error', 'Auto-Aus', problem(e))); reload() }} label="Auto-Aus" />
        </label>
      )}
      {data.autoOff?.waiting && <span className="w-full text-xs text-muted">Schaltet aus, sobald die Düse unter 50 °C ist.</span>}
    </div>
  )
}

export function NoPrinter({ admin, onAdd }: { admin: boolean; onAdd: () => void }) {
  return (
    <Empty icon={<Camera className="size-6" />} title="Noch kein Drucker">
      {admin ? <>Am einfachsten: in den Einstellungen mit dem Bambu-Konto anmelden und den Drucker übernehmen – Kamera und Dateien laufen dann im Heimnetz. Ohne Konto geht es im LAN-only-Modus mit IP-Adresse, Seriennummer und Zugangscode.
        <div className="mt-4"><Button variant="primary" onClick={onAdd}>Drucker hinzufügen</Button></div></> : 'Ein Administrator muss den Drucker einrichten.'}
    </Empty>
  )
}

