import { AlertTriangle, ChevronDown, Container, Download, FileDown, HardDrive, Pause, RefreshCw, Server } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { apiSrc, get, post, put, type Job } from '../lib/api'
import { ago, dateTime } from '../lib/format'
import { jobLabel, toast, trackJob, useLive } from '../lib/live'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Input, Modal, Progress, Section, Spinner, Tabs, Toggle } from '../components/ui'

type Component = { installed: string; available: string; update: boolean; error?: string }
type AppUpdate = { id: string; name: string; installedVersion: string; availableVersion: string; catalogUpdate: boolean; imageUpdates: string[]; notice: string; critical: boolean; changelog: string; checkErrors: string[] }
type HostContainer = { id: string; name: string; image: string; update: boolean; error?: string }
type HostUpdates = { id: string; name: string; online: boolean; agentVersion: string; canUpdate: boolean; canSelfUpdate?: boolean; error?: string; containers: HostContainer[]; checked: number; systemState?: 'ok' | 'off' | 'old' | 'error'; system?: HostSystem; systemError?: string }
type HostSystem = { os: string; kernel: string; supported: boolean; packages: { name: string; from: string; to: string; security?: boolean }[]; reboot: boolean; running: boolean; docker: boolean; error?: string }
type Result = { lastCheck: number; apps: AppUpdate[]; docker: Component; compose: Component; system: Component; systemPackages: string[]; aspectra: Component; rebootNeeded: boolean; count: number; hosts?: HostUpdates[]; local?: HostContainer[]; localError?: string }
type Settings = { autoCheck: boolean; checkHours: number; autoApps: 'off' | 'selected' | 'all'; windowStart: string; windowEnd: string; notifySuccess: boolean; notifyFailure: boolean; autoDocker: boolean; autoSystem: boolean; paused: boolean }

const updateKinds = 'app-update,docker-update,system-update,compose-update,aspectra-update,host-update,host-system-update'

type SelfStatus = {
  installed: string; update: boolean; repo: string; channel: 'stable' | 'beta'; tokenSet: boolean; signed: boolean; managed: boolean
  canInstall: boolean; error?: string; checkedAt: number
  release: { version: string; tag: string; name: string; notes: string; url: string; published: string; prerelease: boolean; size: number } | null
}

export default function UpdatesPage() {
  const [tab, setTab] = useState<'overview' | 'history' | 'settings'>('overview')
  return (
    <div className="space-y-6">
      <Tabs value={tab} onChange={setTab} items={[{ id: 'overview', label: 'Übersicht' }, { id: 'history', label: 'Verlauf' }, { id: 'settings', label: 'Automatisch' }]} />
      {tab === 'overview' && <Overview />}
      {tab === 'history' && <History />}
      {tab === 'settings' && <AutoSettings />}
    </div>
  )
}

function Overview() {
  const [r, setR] = useState<Result | null>(null)
  const [checking, setChecking] = useState(false)
  const [err, setErr] = useState('')
  const updatesVersion = useLive((s) => s.updatesVersion)
  const jobs = useLive((s) => s.jobs)
  const running = useMemo(() => Object.values(jobs).filter((j) => j.status === 'running' && updateKinds.includes(j.kind)), [jobs])
  const load = useCallback(() => get<Result>('/updates').then(setR).catch((e) => setErr(e.message)), [])
  useEffect(() => { load() }, [load, updatesVersion])
  const [confirm, setConfirm] = useState<null | 'docker' | 'system' | 'all'>(null)
  const [selfDlg, setSelfDlg] = useState(false)
  const [appDlg, setAppDlg] = useState<AppUpdate | null>(null)

  const check = async () => {
    setChecking(true); setErr('')
    try { setR(await post<Result>('/updates/check')) } catch (e) { setErr((e as Error).message) } finally { setChecking(false) }
  }
  if (!r) return err ? <ErrorNote>{err}</ErrorNote> : <div className="grid h-40 place-items-center"><Spinner /></div>
  const appUpdates = r.apps.filter((a) => a.catalogUpdate || a.imageUpdates.length > 0)
  const busy = (target: string) => running.some((j) => j.target === target)

  return (
    <div className="space-y-8">
      <div className="flex flex-col gap-4 rounded-3xl bg-gradient-to-br from-violet-500/12 to-sky-500/10 p-5 sm:flex-row sm:items-center sm:p-6">
        <div className="grid size-14 shrink-0 place-items-center rounded-2xl bg-[var(--glass-strong)]"><RefreshCw className={cx('size-6', checking && 'animate-spin')} /></div>
        <div className="flex-1">
          <div className="text-xl font-semibold tracking-tight">{r.lastCheck === 0 ? 'Noch nicht geprüft' : r.count === 0 ? 'Alles ist aktuell' : `${r.count} ${r.count === 1 ? 'Update' : 'Updates'} verfügbar`}</div>
          <div className="text-sm text-muted">Zuletzt geprüft: {r.lastCheck ? `${dateTime(r.lastCheck)} (${ago(r.lastCheck)})` : 'nie'}</div>
        </div>
        <div className="flex gap-2">
          <Button loading={checking} onClick={check}>Jetzt prüfen</Button>
          {appUpdates.length > 1 && <Button variant="primary" onClick={() => setConfirm('all')}>Alle Apps aktualisieren</Button>}
        </div>
      </div>
      <ErrorNote>{err}</ErrorNote>
      {r.rebootNeeded && <ErrorNote>Ein Neustart ist erforderlich, um installierte Systemupdates zu aktivieren (Einstellungen → System).</ErrorNote>}

      {running.length > 0 && (
        <Section title="Läuft gerade">
          <div className="space-y-2">{running.map((j) => <JobProgress key={j.id} job={j} />)}</div>
        </Section>
      )}

      <Section title="Apps">
        {appUpdates.length === 0 ? <div className="rounded-2xl bg-chip px-4 py-5 text-sm text-muted">Alle installierten Apps sind aktuell.</div> : (
          <div className="overflow-hidden rounded-2xl border border-line">
            {appUpdates.map((a) => (
              <div key={a.id} className="flex flex-col gap-3 border-b border-line px-4 py-3.5 last:border-0 sm:flex-row sm:items-center">
                <img src={apiSrc(`/apps/${a.id}/icon`)} alt="" className="size-11 rounded-xl" />
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2 font-medium">{a.name}
                    {a.catalogUpdate && <Badge tone="accent">v{a.installedVersion} → v{a.availableVersion}</Badge>}
                    {!a.catalogUpdate && a.imageUpdates.length > 0 && <Badge tone="accent">Neues Image</Badge>}
                    {a.notice && <Badge tone="warn"><AlertTriangle className="size-3" />Hinweis</Badge>}
                  </div>
                  <div className="truncate text-xs text-muted">{a.imageUpdates.length > 0 ? `Neue Image-Digests: ${a.imageUpdates.join(', ')}` : a.changelog}</div>
                </div>
                <Button size="sm" variant="primary" disabled={busy(a.id)} onClick={() => setAppDlg(a)}>Aktualisieren</Button>
              </div>
            ))}
          </div>
        )}
        {r.apps.some((a) => a.checkErrors.length > 0) && (
          <details className="text-xs text-muted"><summary className="cursor-pointer">Einige Images konnten nicht geprüft werden</summary>
            <ul className="mt-2 space-y-1">{r.apps.flatMap((a) => a.checkErrors.map((e) => <li key={a.id + e} className="font-mono">{a.name}: {e}</li>))}</ul></details>
        )}
      </Section>

      {(r.local ?? []).some((c) => c.update || c.error) && <LocalSection items={r.local!} busy={busy} />}

      {(r.hosts?.length ?? 0) > 0 && <HostsSection hosts={r.hosts!} busy={busy} server={r.aspectra.installed} />}

      <Section title="System">
        <div className="overflow-hidden rounded-2xl border border-line">
          <ComponentRow icon={<Server className="size-5" />} name="aspectraOS" c={r.aspectra} busy={busy('aspectraos')} onUpdate={() => setSelfDlg(true)} />
          <ComponentRow icon={<Container className="size-5" />} name="Docker Engine" c={r.docker} busy={busy('docker-engine')} onUpdate={() => setConfirm('docker')} />
          <ComponentRow icon={<Container className="size-5" />} name="Docker Compose" c={r.compose} note={r.compose.update ? 'wird mit der Docker Engine aktualisiert' : undefined} busy={busy('docker-engine')} onUpdate={r.compose.update && !r.docker.update ? () => setConfirm('docker') : undefined} />
          <ComponentRow icon={<HardDrive className="size-5" />} name="Debian-Systempakete" c={{ ...r.system, installed: r.system.installed || '–', available: '' }} busy={busy('system')} onUpdate={() => setConfirm('system')}
            extra={r.systemPackages.length > 0 && <details className="mt-1 text-xs text-muted"><summary className="cursor-pointer">Pakete anzeigen</summary><ul className="mt-1 max-h-40 overflow-y-auto font-mono scroll-thin">{r.systemPackages.map((p) => <li key={p}>{p}</li>)}</ul></details>} />
        </div>
      </Section>

      <Confirm open={confirm === 'docker'} onClose={() => setConfirm(null)} title="Docker aktualisieren?" action="Docker aktualisieren" danger={false}
        body={<>Docker Engine {r.docker.installed} → {r.docker.available} und Compose werden über den Paketmanager aktualisiert. <b>Laufende Container werden dabei kurz unterbrochen</b> und anschließend automatisch neu gestartet.</>}
        onConfirm={async () => trackJob(await post<Job>('/updates/docker', { confirm: true }))} />
      <Confirm open={confirm === 'system'} onClose={() => setConfirm(null)} title="Systemupdates installieren?" action="Installieren" danger={false}
        body={`${r.systemPackages.length} Debian-Pakete werden aktualisiert. Docker-Pakete sind ausgenommen. Eventuell ist danach ein Neustart nötig.`}
        onConfirm={async () => trackJob(await post<Job>('/updates/system', { confirm: true }))} />
      <Confirm open={confirm === 'all'} onClose={() => setConfirm(null)} title="Alle Apps aktualisieren?" action="Alle aktualisieren" danger={false}
        body={`${appUpdates.length} Apps werden nacheinander aktualisiert. Konfiguration und Daten bleiben erhalten; vor jedem Update wird die Konfiguration gesichert.${appUpdates.some((a) => a.notice) ? ' Apps mit wichtigen Hinweisen werden ebenfalls aktualisiert – lies die Hinweise vorher in der Einzelansicht.' : ''}`}
        onConfirm={async () => { await post('/updates/apps', { acknowledged: true }); toast('success', 'App-Updates gestartet', 'Die Apps werden nacheinander aktualisiert.') }} />
      <AppUpdateDialog app={appDlg} onClose={() => setAppDlg(null)} />
      <SelfUpdateDialog open={selfDlg} onClose={() => setSelfDlg(false)} />
    </div>
  )
}

/** "0.6.0" < "0.6.1"; anything that is not a version counts as old. */
export function olderThan(a: string, b: string) {
  const p = (v: string) => v.replace(/^v/, '').split(/[.-]/).slice(0, 3).map((x) => parseInt(x, 10))
  const x = p(a), y = p(b)
  if (x.some(Number.isNaN)) return true
  if (y.some(Number.isNaN)) return false
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] < y[i]
  return false
}

const AGENT_IMG = 'ghcr.io/aspectra-world/aspectra-agent:latest'
export const agentCommand = (hostNet: boolean, system = false) =>
  `docker pull ${AGENT_IMG} && docker rm -f aspectra-agent && docker run -d --name aspectra-agent --restart unless-stopped ` +
  (hostNet ? '--network host ' : '-p 7443:7443 ') + (system ? '-e AGENT_ALLOW_HOST_UPDATES=1 ' : '') + `-v /var/run/docker.sock:/var/run/docker.sock -v aspectra-agent:/data ${AGENT_IMG}`

/** Copyable command that pulls the newest agent and re-creates its container (key and certificate stay in the volume). */
export function AgentCommand({ intro, system: preset = false }: { intro?: string; system?: boolean }) {
  const [hostNet, setHostNet] = useState(false)
  const [system, setSystem] = useState(preset)
  const cmd = agentCommand(hostNet, system)
  return (
    <div className="space-y-2.5">
      {intro && <p className="text-sm text-muted">{intro}</p>}
      <Tabs value={hostNet ? 'host' : 'std'} onChange={(v) => setHostNet(v === 'host')} items={[{ id: 'std', label: 'Standard' }, { id: 'host', label: 'Mit Netzwerkwerten (Host-Netz)' }]} />
      <label className="flex cursor-pointer items-start gap-2.5 text-sm"><input type="checkbox" checked={system} onChange={(e) => setSystem(e.target.checked)} className="mt-0.5 size-4 accent-[var(--color-accent)]" /><span>Systemupdates erlauben (Debian, Ubuntu, Raspberry Pi OS)<span className="block text-xs text-muted">aspectraOS darf dann Pakete dieses Hosts aktualisieren und ihn neu starten.</span></span></label>
      <div className="relative">
        <pre className="scroll-thin overflow-x-auto whitespace-pre-wrap break-all rounded-xl bg-black/80 p-3 pr-24 font-mono text-[12px] leading-relaxed text-emerald-200">{cmd}</pre>
        <Button size="sm" className="absolute right-2 top-2" onClick={async () => {
          try { await navigator.clipboard.writeText(cmd); toast('success', 'Befehl kopiert', 'Auf dem Docker-Host im Terminal einfügen') }
          catch { toast('error', 'Kopieren nicht möglich', 'Befehl bitte markieren und kopieren') }
        }}>Kopieren</Button>
      </div>
      <p className="text-xs text-muted">Lädt das neueste Agent-Image, entfernt den alten Container und startet den neuen mit denselben Einstellungen. Schlüssel und Zertifikat liegen im Volume <code>aspectra-agent</code> und bleiben gleich – in aspectraOS musst du nichts neu einrichten. Hast du beim Agent eigene -e-Angaben gesetzt, ergänze sie.{hostNet && ' Im Host-Netz entfällt -p 7443:7443; der Agent ist trotzdem unter Port 7443 erreichbar.'}</p>
    </div>
  )
}

/** Containers of this server outside the App Store with a newer image. */
function LocalSection({ items, busy }: { items: HostContainer[]; busy: (target: string) => boolean }) {
  const ups = items.filter((c) => c.update)
  const errs = items.filter((c) => c.error)
  const go = async (c: HostContainer) => {
    try { trackJob(await post<Job>(`/docker/containers/${c.id}/update`)) } catch (e) { toast('error', c.name, (e as Error).message) }
  }
  return (
    <Section title="Container auf diesem Server">
      <div className="overflow-hidden rounded-2xl border border-line">
        {ups.map((c) => (
          <div key={c.id} className="flex items-center gap-3 border-b border-line px-4 py-3 last:border-0">
            <div className="min-w-0 flex-1"><div className="truncate font-medium">{c.name}</div><div className="truncate font-mono text-xs text-muted">{c.image} · neues Image verfügbar</div></div>
            <Button size="sm" variant="primary" disabled={busy(c.name)} onClick={() => go(c)}>Aktualisieren</Button>
          </div>
        ))}
        {errs.length > 0 && (
          <details className="px-4 py-2.5 text-xs text-muted"><summary className="cursor-pointer">{errs.length} Container konnten nicht geprüft werden</summary>
            <ul className="mt-1.5 space-y-1">{errs.map((c) => <li key={c.id} className="font-mono">{c.name}: {c.error}</li>)}</ul></details>
        )}
      </div>
      <p className="text-xs text-muted">Automatisch jede Nacht: Einstellungen → Automationen → Vorlage „Container nachts aktualisieren“.</p>
    </Section>
  )
}

function HostsSection({ hosts, busy, server }: { hosts: HostUpdates[]; busy: (target: string) => boolean; server: string }) {
  const [showCmd, setShowCmd] = useState(false)
  const old = hosts.filter((h) => h.online && (!h.agentVersion || olderThan(h.agentVersion, server)))
  const [confirm, setConfirm] = useState<{ host: HostUpdates; items: HostContainer[] } | null>(null)
  const [agentBusy, setAgentBusy] = useState('')
  const updateAgent = async (h: HostUpdates) => {
    setAgentBusy(h.id)
    try {
      const r = await post<{ started: boolean; current: boolean }>(`/updates/hosts/${h.id}/agent`)
      if (r.current) toast('success', h.name, 'Der aspectra-agent ist schon aktuell.')
      else toast('success', h.name, 'Der aspectra-agent wird ausgetauscht und ist in einigen Sekunden wieder da.')
    } catch (e) { toast('error', `Agent auf ${h.name}`, (e as Error).message) } finally { setAgentBusy('') }
  }
  const start = async (host: HostUpdates, items: HostContainer[]) => {
    for (const c of items) {
      try { trackJob(await post<Job>(`/updates/hosts/${host.id}/containers/${c.id}`)) } catch (e) { toast('error', c.name, (e as Error).message) }
    }
  }
  return (
    <Section title="Docker-Hosts">
      <div className="space-y-3">
        {hosts.map((h) => {
          const ups = h.containers.filter((c) => c.update)
          const errs = h.containers.filter((c) => c.error)
          return (
            <div key={h.id} className="overflow-hidden rounded-2xl border border-line">
              <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-3">
                <Server className="size-4 text-muted" />
                <span className="font-medium">{h.name}</span>
                {!h.online ? <Badge tone="bad">nicht erreichbar</Badge>
                  : ups.length ? <Badge tone="accent">{ups.length} {ups.length === 1 ? 'Update' : 'Updates'}</Badge>
                  : !h.error && <Badge tone="ok">{h.checked} Container aktuell</Badge>}
                {h.agentVersion && <span className="text-xs text-muted">Agent {h.agentVersion}</span>}
                {old.includes(h) && <Badge tone="warn">Agent veraltet</Badge>}
                {h.online && h.canSelfUpdate && <Button size="sm" variant="ghost" loading={agentBusy === h.id} onClick={() => updateAgent(h)}>Agent aktualisieren</Button>}
                {ups.length > 1 && h.canUpdate && <Button size="sm" variant="primary" className="ml-auto" onClick={() => setConfirm({ host: h, items: ups })}>Alle aktualisieren</Button>}
              </div>
              {h.error && <div className="px-4 py-3 text-sm text-muted">{h.error}</div>}
              {!h.online && (
                <div className="space-y-1.5 px-4 pb-3 text-xs text-muted">
                  <p>Nach einem Neustart des Hosts den Agent dort starten:</p>
                  <code className="block select-all rounded-lg bg-chip px-2.5 py-1.5 font-mono text-[var(--fg)]">docker start aspectra-agent</code>
                  <p>Startet Docker selbst nicht beim Booten: <code className="select-all font-mono text-[var(--fg)]">sudo systemctl enable --now docker</code>. Ab Agent 0.10.3 sorgt der Agent selbst dafür, dass Docker ihn nach einem Neustart wieder startet.</p>
                </div>
              )}
              {ups.map((c) => (
                <div key={c.id} className="flex items-center gap-3 border-b border-line px-4 py-3 last:border-0">
                  <div className="min-w-0 flex-1"><div className="truncate font-medium">{c.name}</div><div className="truncate font-mono text-xs text-muted">{c.image} · neues Image verfügbar</div></div>
                  <Button size="sm" variant="primary" disabled={!h.canUpdate || busy(`${h.name}/${c.name}`)} onClick={() => setConfirm({ host: h, items: [c] })}>Aktualisieren</Button>
                </div>
              ))}
              {h.online && <HostSystemRow h={h} busy={busy(h.name)} />}
              {errs.length > 0 && (
                <details className="px-4 py-2.5 text-xs text-muted"><summary className="cursor-pointer">{errs.length} Container konnten nicht geprüft werden</summary>
                  <ul className="mt-1.5 space-y-1">{errs.map((c) => <li key={c.id} className="font-mono">{c.name}: {c.error}</li>)}</ul></details>
              )}
            </div>
          )
        })}
      </div>
      {old.length > 0 ? (
        <div className="mt-3 rounded-2xl border border-amber-500/30 bg-amber-500/5 p-4">
          <div className="mb-2 flex items-center gap-2 font-medium"><AlertTriangle className="size-4 text-amber-500" />aspectra-agent aktualisieren auf {old.map((h) => h.name).join(', ')}</div>
          <AgentCommand intro={`Diese Hosts laufen mit einem älteren Agent als aspectraOS ${server}. Neue Funktionen brauchen den aktuellen Agent. Einmal auf dem Host ausführen – ab Agent 0.10.3 geht das danach mit „Agent aktualisieren“ direkt hier:`} />
        </div>
      ) : (
        <button onClick={() => setShowCmd((v) => !v)} className="mt-3 inline-flex items-center gap-1 text-xs text-muted hover:text-[var(--fg)]">
          <ChevronDown className={cx('size-3.5 transition', showCmd && 'rotate-180')} />Befehl zum Aktualisieren des aspectra-agent
        </button>
      )}
      {old.length === 0 && showCmd && <div className="mt-2"><AgentCommand /></div>}
      <Confirm open={!!confirm} onClose={() => setConfirm(null)} danger={false}
        title={confirm && confirm.items.length > 1 ? `${confirm.items.length} Container auf ${confirm.host.name} aktualisieren?` : `${confirm?.items[0]?.name} aktualisieren?`}
        action="Aktualisieren"
        body="Der aspectra-agent lädt das neue Image und erstellt den Container mit denselben Einstellungen neu (Ports, Volumes, Netzwerke, Umgebung). Der Container ist dabei kurz nicht erreichbar. Startet er nicht sauber, läuft automatisch der alte Container wieder. Daten in Volumes bleiben unverändert."
        onConfirm={async () => { if (confirm) await start(confirm.host, confirm.items) }} />
    </Section>
  )
}

/** The host's own packages (apt), below its containers. */
function HostSystemRow({ h, busy }: { h: HostUpdates; busy: boolean }) {
  const [open, setOpen] = useState(false)
  const [dlg, setDlg] = useState<'update' | 'reboot' | 'allow' | null>(null)
  const sys = h.system
  if (!h.systemState || h.systemState === 'old' || (sys && !sys.supported)) return null
  const n = sys?.packages.length ?? 0
  const sec = sys?.packages.filter((p) => p.security).length ?? 0
  return (
    <div className="border-t border-line px-4 py-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <HardDrive className="size-4 shrink-0 text-muted" />
        <div className="min-w-0 flex-1 basis-40">
          <div className="truncate font-medium">{sys?.os || 'Betriebssystem'}</div>
          <div className="text-xs text-muted">
            {h.systemState === 'off' ? <span>Systemupdates sind auf diesem Host noch nicht erlaubt</span>
              : h.systemState === 'error' ? <span>{h.systemError}</span>
              : <><span>{n === 0 ? 'Alle Pakete aktuell' : n === 1 ? '1 Paket aktualisierbar' : `${n} Pakete aktualisierbar`}</span>{sec > 0 && <span className="text-amber-600 dark:text-amber-300">{sec === 1 ? ' · 1 Sicherheitsupdate' : ` · ${sec} Sicherheitsupdates`}</span>}</>}
          </div>
        </div>
        {sys?.reboot && <Badge tone="warn">Neustart nötig</Badge>}
        <div className="flex gap-2">
          {h.systemState === 'off' && <Button size="sm" onClick={() => setDlg('allow')}>Erlauben</Button>}
          {n > 0 && <Button size="sm" variant="ghost" onClick={() => setOpen((v) => !v)} aria-expanded={open}><ChevronDown className={cx('size-3.5 transition', open && 'rotate-180')} />Paketliste</Button>}
          {sys?.reboot && <Button size="sm" disabled={busy} onClick={() => setDlg('reboot')}>Host neu starten</Button>}
          {(n > 0 || sys?.running) && <Button size="sm" variant="primary" disabled={busy} onClick={() => setDlg('update')}>Aktualisieren</Button>}
        </div>
      </div>
      {sys?.error && <p className="mt-2 text-xs text-amber-600 dark:text-amber-300">{sys.error}</p>}
      {open && n > 0 && (
        <div className="scroll-thin mt-3 max-h-64 overflow-y-auto rounded-xl bg-chip px-3 py-1.5 font-mono text-[11.5px]" data-no-i18n>
          {sys!.packages.map((p) => <div key={p.name} className="flex flex-wrap justify-between gap-x-4 py-1"><span className={cx(p.security && 'text-amber-600 dark:text-amber-300')}>{p.name}</span><span className="text-muted">{p.from ? `${p.from} → ` : ''}{p.to}</span></div>)}
        </div>
      )}
      <Confirm open={dlg === 'update'} onClose={() => setDlg(null)} danger={false} title={`System von ${h.name} aktualisieren?`} action="Aktualisieren"
        body={'Der Host lädt und installiert die neuen Pakete (apt upgrade). Eigene Konfigurationsdateien bleiben erhalten, nichts wird entfernt.' + (sys?.docker ? ' Docker selbst ist dabei: Alle Container auf diesem Host starten dabei kurz neu.' : '')}
        onConfirm={async () => { trackJob(await post<Job>(`/updates/hosts/${h.id}/system`)) }} />
      <Confirm open={dlg === 'reboot'} onClose={() => setDlg(null)} title={`${h.name} neu starten?`} action="Neu starten"
        body="Der ganze Rechner startet neu. Alle Container und Dienste darauf sind für einige Minuten nicht erreichbar."
        onConfirm={async () => { await post(`/updates/hosts/${h.id}/reboot`); toast('success', h.name, 'Der Host startet neu.') }} />
      <Modal open={dlg === 'allow'} onClose={() => setDlg(null)} title={`Systemupdates auf ${h.name} erlauben`} wide>
        <AgentCommand system intro="Der Agent braucht dafür deine Erlaubnis auf dem Host selbst. Führe dort einmal diesen Befehl aus und suche danach hier erneut nach Updates." />
      </Modal>
    </div>
  )
}

function SelfUpdateDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [st, setSt] = useState<SelfStatus | null>(null)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (open) { setSt(null); setErr(''); get<SelfStatus>('/updates/aspectra?check=1').then(setSt).catch((e) => setErr(e.message)) } }, [open])
  const rel = st?.release
  const blocked = st && !st.canInstall ? (!st.managed ? 'Updates lassen sich nur auf einem installierten aspectraOS einspielen.' : !st.signed ? 'Dieser Build enthält keinen Signaturschlüssel – Updates sind deaktiviert.' : st.error) : ''
  return (
    <Modal open={open} onClose={onClose} title={rel && st?.update ? `aspectraOS ${rel.version}` : 'aspectraOS-Update'}>
      {err && <ErrorNote>{err}</ErrorNote>}
      {!st && !err ? <div className="grid h-28 place-items-center"><Spinner /></div> : st && (
        <div className="space-y-4">
          <p className="text-sm text-muted">Installiert: {st.installed}{rel && <> · Neueste: {rel.version}{rel.prerelease && ' (Beta)'}{rel.published && `, ${dateTime(Date.parse(rel.published) / 1000)}`}</>}</p>
          {rel?.notes && <div className="scroll-thin max-h-60 overflow-y-auto whitespace-pre-wrap rounded-2xl bg-chip px-4 py-3 text-sm">{rel.notes}</div>}
          <p className="text-xs text-muted">Das Paket wird von {st.repo} geladen und vor der Installation mit dem aspectraOS-Schlüssel geprüft. aspectraOS startet dabei neu, die Weboberfläche ist etwa eine Minute nicht erreichbar. Apps laufen weiter. Startet die neue Version nicht sauber, wird die bisherige automatisch wiederhergestellt.</p>
          {blocked && <ErrorNote>{blocked}</ErrorNote>}
          <div className="flex justify-end gap-2">
            {rel && <a href={rel.url} target="_blank" rel="noreferrer"><Button variant="ghost">Auf GitHub ansehen</Button></a>}
            <Button variant="primary" loading={busy} disabled={!st.canInstall} onClick={async () => {
              setBusy(true)
              try { trackJob(await post<Job>('/updates/aspectra', { confirm: true })); onClose() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
            }}><Download className="size-4" />Jetzt aktualisieren</Button>
          </div>
        </div>
      )}
    </Modal>
  )
}

function ComponentRow({ icon, name, c, onUpdate, busy, note, extra }: { icon: React.ReactNode; name: string; c: Component; onUpdate?: () => void; busy?: boolean; note?: string; extra?: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-3 border-b border-line px-4 py-3.5 last:border-0 sm:flex-row sm:items-center">
      <div className="grid size-11 shrink-0 place-items-center rounded-xl bg-chip text-muted">{icon}</div>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2 font-medium">{name}
          {c.update ? <Badge tone="accent">{c.installed} → {c.available}</Badge> : c.installed && <Badge>{c.installed}</Badge>}</div>
        {(c.error || note) && <div className="text-xs text-muted">{note ?? c.error}</div>}
        {extra}
      </div>
      {c.update && onUpdate && <Button size="sm" variant="primary" disabled={busy} onClick={onUpdate}><Download className="size-3.5" />Aktualisieren</Button>}
    </div>
  )
}

function AppUpdateDialog({ app, onClose }: { app: AppUpdate | null; onClose: () => void }) {
  const [ack, setAck] = useState(false)
  const [backup, setBackup] = useState(true)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => { setAck(false); setBackup(true); setErr('') }, [app])
  if (!app) return null
  return (
    <Modal open onClose={onClose} title={`${app.name} aktualisieren`}>
      <div className="space-y-4 text-sm">
        <p className="text-muted">{app.catalogUpdate ? `Version ${app.installedVersion} → ${app.availableVersion}.` : 'Für die installierte Version sind neue Images verfügbar.'} Vorher werden Compose-Konfiguration, Umgebung und Image-Digests gesichert. Volumes und Nutzerdaten werden nicht gelöscht.</p>
        {app.changelog && <div className="rounded-xl bg-chip p-3 text-muted">{app.changelog}</div>}
        {app.notice && (
          <div className="rounded-xl bg-amber-500/12 p-3">
            <div className="flex items-center gap-2 font-medium text-amber-600 dark:text-amber-300"><AlertTriangle className="size-4" />Wichtiger Hinweis</div>
            <p className="mt-1">{app.notice}</p>
            <label className="mt-3 flex items-center gap-2"><input type="checkbox" checked={ack} onChange={(e) => setAck(e.target.checked)} />Gelesen und verstanden</label>
          </div>
        )}
        {app.critical && (
          <label className="flex items-center justify-between gap-3 rounded-xl bg-chip px-3 py-2.5">
            <span><span className="font-medium">App-Daten vorher sichern</span><br /><span className="text-xs text-muted">Stoppt die App kurz und kopiert den Datenordner. Benötigt entsprechend Speicherplatz.</span></span>
            <Toggle checked={backup} onChange={setBackup} label="Daten sichern" />
          </label>
        )}
        <p className="text-xs text-muted">Schlägt das Update fehl, stellt aspectraOS die vorherige Konfiguration und die alten Images wieder her (best effort). Datenbankmigrationen der neuen Version werden dadurch nicht rückgängig gemacht – dafür ist die Datensicherung da.</p>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant="primary" loading={busy} disabled={!!app.notice && !ack} onClick={async () => {
            setBusy(true); setErr('')
            try { trackJob(await post<Job>(`/updates/apps/${app.id}`, { acknowledged: ack, backupData: app.critical && backup })); onClose() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
          }}>Aktualisieren</Button>
        </div>
      </div>
    </Modal>
  )
}

function JobProgress({ job }: { job: Job }) {
  return (
    <div className="rounded-2xl bg-chip p-4">
      <div className="mb-2 flex justify-between gap-3 text-sm"><span className="truncate font-medium">{jobLabel(job.kind)} · {job.target}</span><span className="text-muted">{job.progress}%</span></div>
      <Progress value={job.progress} />
      <div className="mt-2 truncate text-xs text-muted">{job.step}</div>
    </div>
  )
}

const statusTone = { succeeded: 'ok', failed: 'bad', rolled_back: 'warn', interrupted: 'warn', running: 'accent', queued: 'neutral' } as const
const statusText: Record<string, string> = { succeeded: 'Erfolgreich', failed: 'Fehlgeschlagen', rolled_back: 'Zurückgesetzt', interrupted: 'Unterbrochen', running: 'Läuft', queued: 'Wartet' }

function History() {
  const jobVersion = useLive((s) => s.jobVersion)
  const [jobs, setJobs] = useState<Job[] | null>(null)
  const [open, setOpen] = useState<number | null>(null)
  const [log, setLog] = useState('')
  useEffect(() => { get<Job[]>(`/jobs?kind=${updateKinds}`).then(setJobs).catch(() => setJobs([])) }, [jobVersion])
  useEffect(() => { if (open) get<{ log: string }>(`/jobs/${open}`).then((r) => setLog(r.log)) }, [open])
  if (!jobs) return <div className="grid h-40 place-items-center"><Spinner /></div>
  if (jobs.length === 0) return <Empty icon={<RefreshCw className="size-6" />} title="Noch keine Updates durchgeführt" />
  return (
    <div className="overflow-hidden rounded-2xl border border-line">
      {jobs.map((j) => (
        <div key={j.id} className="border-b border-line last:border-0">
          <button onClick={() => setOpen(open === j.id ? null : j.id)} className="flex w-full items-center gap-3 px-4 py-3 text-left hover:bg-chip">
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2 text-sm font-medium">{jobLabel(j.kind)} · {j.target}
                <Badge tone={statusTone[j.status]}>{statusText[j.status] ?? j.status}</Badge>
                {j.trigger === 'auto' && <Badge>automatisch</Badge>}</div>
              <div className="text-xs text-muted">{dateTime(j.startedAt)}{j.finishedAt > 0 && ` · ${Math.max(1, j.finishedAt - j.startedAt)} s`}{(j.fromVersion || j.toVersion) && ` · ${j.fromVersion || '–'} → ${j.toVersion || '–'}`} · {j.user}</div>
            </div>
            <ChevronDown className={cx('size-4 text-muted transition', open === j.id && 'rotate-180')} />
          </button>
          {open === j.id && (
            <div className="space-y-3 px-4 pb-4 text-sm">
              {j.error && <ErrorNote>{j.error}</ErrorNote>}
              {j.recovery && <div className="rounded-xl bg-amber-500/10 p-3 text-amber-700 dark:text-amber-200"><b>Wiederherstellung:</b> {j.recovery}</div>}
              {(j.fromDigests || j.toDigests) && (
                <div className="grid gap-2 font-mono text-[11px] sm:grid-cols-2">
                  <div className="rounded-xl bg-chip p-2.5"><div className="mb-1 font-sans text-xs text-muted">Vorher</div>{digestLines(j.fromDigests)}</div>
                  <div className="rounded-xl bg-chip p-2.5"><div className="mb-1 font-sans text-xs text-muted">Nachher</div>{digestLines(j.toDigests)}</div>
                </div>
              )}
              <pre className="scroll-thin max-h-72 overflow-auto rounded-xl bg-black/80 p-3 text-[11px] leading-relaxed text-zinc-200">{log || '…'}</pre>
              <a href={`/api/jobs/${j.id}/log`}><Button size="sm" variant="ghost"><FileDown className="size-3.5" />Log herunterladen</Button></a>
            </div>
          )}
        </div>
      ))}
    </div>
  )
}

function digestLines(json: string) {
  if (!json) return <span className="text-muted">–</span>
  try {
    return Object.entries(JSON.parse(json) as Record<string, string>).map(([k, v]) => <div key={k} className="break-all"><span className="text-muted">{k}</span><br />{v}</div>)
  } catch { return json }
}

function AutoSettings() {
  const [s, setS] = useState<Settings | null>(null)
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => { get<Settings>('/updates/settings').then(setS).catch((e) => setErr(e.message)) }, [])
  if (!s) return err ? <ErrorNote>{err}</ErrorNote> : <div className="grid h-40 place-items-center"><Spinner /></div>
  const save = async (next: Settings) => {
    setS(next); setSaving(true); setErr('')
    try { setS(await put<Settings>('/updates/settings', next)) } catch (e) { setErr((e as Error).message) } finally { setSaving(false) }
  }
  return (
    <div className="max-w-2xl space-y-6">
      {s.paused && <div className="flex items-center gap-2 rounded-2xl bg-amber-500/12 px-4 py-3 text-sm text-amber-700 dark:text-amber-200"><Pause className="size-4" />Alle automatischen Updates und Prüfungen sind pausiert.</div>}
      <ErrorNote>{err}</ErrorNote>
      <div className="overflow-hidden rounded-2xl border border-line">
        <Row title="Alle Automatiken pausieren" sub="Stoppt geplante Prüfungen und Updates sofort"><Toggle checked={s.paused} onChange={(v) => save({ ...s, paused: v })} label="Pausieren" /></Row>
        <Row title="Automatisch nach Updates suchen" sub={`Alle ${s.checkHours} Stunden`}><Toggle checked={s.autoCheck} onChange={(v) => save({ ...s, autoCheck: v })} label="Automatisch prüfen" /></Row>
        <Row title="Prüfintervall (Stunden)"><input type="number" min={1} max={168} value={s.checkHours} onChange={(e) => setS({ ...s, checkHours: +e.target.value })} onBlur={() => save(s)} className="h-9 w-20 rounded-lg border border-line bg-chip px-2 text-right text-sm" /></Row>
      </div>
      <div className="overflow-hidden rounded-2xl border border-line">
        <Row title="App-Updates automatisch installieren" sub="Apps mit Hinweisen oder wichtigen Daten werden nie automatisch aktualisiert">
          <select value={s.autoApps} onChange={(e) => save({ ...s, autoApps: e.target.value as Settings['autoApps'] })} className="h-9 rounded-lg border border-line bg-chip px-2 text-sm">
            <option value="off">Aus</option><option value="selected">Ausgewählte Apps</option><option value="all">Alle kompatiblen</option>
          </select>
        </Row>
        <Row title="Debian-Systemupdates automatisch" sub="Sicherheits- und Paketupdates im Zeitfenster"><Toggle checked={s.autoSystem} onChange={(v) => save({ ...s, autoSystem: v })} label="Systemupdates" /></Row>
        <Row title="Docker Engine automatisch aktualisieren" sub="Standard: manuell. Unterbricht laufende Container kurz."><Toggle checked={s.autoDocker} onChange={(v) => save({ ...s, autoDocker: v })} label="Docker-Updates" /></Row>
        <Row title="Zeitfenster">
          <div className="flex items-center gap-2 text-sm">
            <Input type="time" value={s.windowStart} onChange={(e) => setS({ ...s, windowStart: e.target.value })} onBlur={() => save(s)} className="h-9 w-28" />–
            <Input type="time" value={s.windowEnd} onChange={(e) => setS({ ...s, windowEnd: e.target.value })} onBlur={() => save(s)} className="h-9 w-28" />
          </div>
        </Row>
      </div>
      <div className="overflow-hidden rounded-2xl border border-line">
        <Row title="Bei Erfolg benachrichtigen"><Toggle checked={s.notifySuccess} onChange={(v) => save({ ...s, notifySuccess: v })} label="Erfolg" /></Row>
        <Row title="Bei Fehlern benachrichtigen"><Toggle checked={s.notifyFailure} onChange={(v) => save({ ...s, notifyFailure: v })} label="Fehler" /></Row>
      </div>
      {saving && <div className="text-xs text-muted">Speichert …</div>}
      <SelfSource />
    </div>
  )
}

function SelfSource() {
  const [st, setSt] = useState<SelfStatus | null>(null)
  const [repo, setRepo] = useState('')
  const [channel, setChannel] = useState<'stable' | 'beta'>('stable')
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => { get<SelfStatus>('/updates/aspectra').then((s) => { setSt(s); setRepo(s.repo); setChannel(s.channel) }).catch((e) => setErr(e.message)) }, [])
  if (!st) return err ? <ErrorNote>{err}</ErrorNote> : null
  const save = async (body: Record<string, unknown>) => {
    setBusy(true); setErr('')
    try { const s = await put<SelfStatus>('/updates/aspectra/config', { repo, channel, ...body }); setSt(s); setToken(''); toast('success', 'Update-Quelle gespeichert', s.error ?? (s.update ? `Version ${s.release?.version} verfügbar` : 'aspectraOS ist aktuell')) }
    catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <Section title="aspectraOS-Updates">
      <div className="space-y-3 rounded-2xl border border-line p-4">
        <p className="text-sm text-muted">aspectraOS lädt neue Versionen aus den Releases dieses GitHub-Repositorys. Installiert wird nur ein Paket, das mit dem aspectraOS-Schlüssel signiert ist{st.signed ? '' : ' – dieser Build enthält keinen Schlüssel, Updates sind deaktiviert'}.</p>
        <div className="grid gap-3 sm:grid-cols-[1fr_auto]">
          <Input value={repo} onChange={(e) => setRepo(e.target.value)} placeholder="besitzer/repository" spellCheck={false} />
          <select value={channel} onChange={(e) => setChannel(e.target.value as 'stable' | 'beta')} className="h-11 rounded-xl border border-line bg-chip px-3 text-sm">
            <option value="stable">Stabile Versionen</option><option value="beta">Auch Beta-Versionen</option>
          </select>
        </div>
        <Input type="password" value={token} onChange={(e) => setToken(e.target.value)} autoComplete="off"
          placeholder={st.tokenSet ? 'Token hinterlegt – leer lassen zum Beibehalten' : 'GitHub-Token (nur für private Repositorys)'} />
        <ErrorNote>{err}</ErrorNote>
        <div className="flex flex-wrap justify-end gap-2">
          {st.tokenSet && <Button variant="ghost" disabled={busy} onClick={() => save({ token: '' })}>Token entfernen</Button>}
          <Button variant="primary" loading={busy} onClick={() => save(token ? { token } : {})}>Speichern und prüfen</Button>
        </div>
      </div>
    </Section>
  )
}

function Row({ title, sub, children }: { title: string; sub?: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-4 border-b border-line px-4 py-3.5 last:border-0"><div><div className="text-sm font-medium">{title}</div>{sub && <div className="text-xs text-muted">{sub}</div>}</div>{children}</div>
  )
}
