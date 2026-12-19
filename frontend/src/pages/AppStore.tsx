import { motion } from 'framer-motion'
import { AlertTriangle, ArrowLeft, ExternalLink, Link2, Play, Plus, RefreshCw, RotateCw, Search, Square, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { apiSrc, appURL, del, get, post, put, type App, type Job, type StoreSource } from '../lib/api'
import { ago } from '../lib/format'
import { toast, trackJob, useLive } from '../lib/live'
import { navigate, usePath } from '../lib/router'
import type { ShellCtx } from '../components/Shell'
import { DOCK_APPS } from '../components/Dock'
import { APP_OF_PATH, canOpen, isReady, useAccess } from '../lib/access'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Field, Input, Modal, Progress, Section, Spinner, StatusDot, Tabs, Toggle } from '../components/ui'

const categories: Record<string, string> = { all: 'Alle', files: 'Dateien & Fotos', media: 'Medien', home: 'Smart Home', network: 'Netzwerk', tools: 'Werkzeuge' }

export default function AppStore({ user }: ShellCtx) {
  const path = usePath()
  const id = path.split('/')[2]
  const [apps, setApps] = useState<App[] | null>(null)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [err, setErr] = useState('')
  const [reload, setReload] = useState(0)
  const jobVersion = useLive((s) => s.jobVersion)
  useEffect(() => {
    get<{ apps: App[]; catalogErrors: Record<string, string> }>('/apps').then((r) => { setApps(r.apps); setErrors(r.catalogErrors ?? {}) }).catch((e) => setErr(e.message))
  }, [jobVersion, reload])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!apps) return <div className="grid h-40 place-items-center"><Spinner /></div>
  const app = id ? apps.find((a) => a.id === id) : undefined
  if (id && app) return <AppDetail app={app} admin={user.role === 'admin'} />
  return <Catalog apps={apps} admin={user.role === 'admin'} errors={errors} onSourcesChanged={() => setReload((n) => n + 1)} />
}

const BUILTIN_TAG: Record<string, string> = {
  '/photos': 'Deine Immich-Mediathek mit Timeline, Alben und Personen',
  '/files': 'Deine Nextcloud oder ein WebDAV-Speicher',
  '/printing': 'Bambu-Lab-Drucker mit Kamera, Archiv und Filament',
  '/smarthome': 'Geräte aus Home Assistant steuern',
}

/** The apps of aspectraOS itself that are not set up yet – they join the task bar once they are. */
function BuiltIn({ admin }: { admin: boolean }) {
  const access = useAccess()
  // Printing and Home are set up by administrators; Photos by everyone only in personal mode
  const own = (p: string) => admin || p === '/files' || (p === '/photos' && access?.photosMode === 'personal')
  const open = DOCK_APPS.filter((d) => APP_OF_PATH[d.path] && canOpen(access, d.path) && !isReady(access, d.path) && own(d.path))
  if (!access || open.length === 0) return null
  return (
    <Section title="In aspectraOS enthalten">
      <div className="grid gap-3 sm:grid-cols-2">
        {open.map((d) => (
          <button key={d.path} onClick={() => navigate(d.path)} className="glass flex items-center gap-4 rounded-2xl p-4 text-left ring-hover">
            <span className="grid size-12 shrink-0 place-items-center rounded-[14px] bg-chip text-[var(--fg)]"><d.icon className="size-5" /></span>
            <span className="min-w-0 flex-1">
              <span className="block font-medium">{d.label}</span>
              <span className="block truncate text-sm text-muted">{BUILTIN_TAG[d.path]}</span>
            </span>
            <span className="shrink-0 text-sm font-medium text-[var(--color-accent)]">Einrichten</span>
          </button>
        ))}
      </div>
      <p className="text-xs text-muted">Eingerichtete Apps erscheinen in der Taskleiste.</p>
    </Section>
  )
}

function Catalog({ apps, admin, errors, onSourcesChanged }: { apps: App[]; admin: boolean; errors: Record<string, string>; onSourcesChanged: () => void }) {
  const [cat, setCat] = useState('all')
  const [src, setSrc] = useState('all')
  const [q, setQ] = useState('')
  const [sourcesOpen, setSourcesOpen] = useState(false)
  const sourceNames = useMemo(() => Array.from(new Set(apps.filter((a) => a.sourceName).map((a) => a.sourceName!))), [apps])
  const filtered = useMemo(() => apps.filter((a) =>
    (cat === 'all' || a.category === cat) &&
    (src === 'all' || (src === 'builtin' ? !a.sourceId : a.sourceName === src)) &&
    (!q || (a.name + ' ' + a.tagline + ' ' + a.description).toLowerCase().includes(q.toLowerCase()))), [apps, cat, src, q])
  const featured = apps.filter((a) => a.featured && !a.unverified)
  const installed = apps.filter((a) => a.installed)
  const cats = ['all', ...Array.from(new Set(apps.map((a) => a.category)))]
  return (
    <div className="space-y-8">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute left-3.5 top-1/2 size-4 -translate-y-1/2 text-muted" />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Apps durchsuchen"
            className="h-11 w-full rounded-xl border border-line bg-chip pl-10 pr-4 text-[15px] outline-none focus:border-[var(--color-accent)]" />
        </div>
        {admin && <Button className="h-11 shrink-0" onClick={() => setSourcesOpen(true)}><Link2 className="size-4" />Quellen</Button>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Tabs value={cat} onChange={setCat} items={cats.map((c) => ({ id: c, label: categories[c] ?? c }))} />
        {sourceNames.length > 0 && (
          <select value={src} onChange={(e) => setSrc(e.target.value)} aria-label="Quelle" className="h-9 max-w-full rounded-xl border border-line bg-chip px-2.5 text-sm">
            <option value="all">Alle Quellen</option>
            <option value="builtin">aspectraOS (geprüft)</option>
            {sourceNames.map((n) => <option key={n} value={n}>{n}</option>)}
          </select>
        )}
      </div>
      {admin && <SourcesDialog open={sourcesOpen} onClose={() => setSourcesOpen(false)} errors={errors} onChanged={onSourcesChanged} />}

      {!q && cat === 'all' && src === 'all' && featured.length > 0 && (
        <Section title="Empfohlen">
          <div className="grid gap-3 md:grid-cols-2">
            {featured.slice(0, 4).map((a, i) => (
              <motion.button key={a.id} onClick={() => navigate('/store/' + a.id)}
                initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: i * 0.04 }}
                className="group relative flex items-center gap-4 overflow-hidden rounded-3xl border border-line bg-gradient-to-br from-violet-500/12 via-transparent to-sky-500/12 p-5 text-left transition hover:border-[var(--color-accent)]/40">
                <img src={apiSrc(`/apps/${a.id}/icon`)} alt="" className="size-16 rounded-[18px] shadow-lg transition group-hover:scale-105" />
                <div className="min-w-0">
                  <div className="font-semibold">{a.name}</div>
                  <div className="mt-0.5 line-clamp-2 text-sm text-muted">{a.tagline}</div>
                </div>
              </motion.button>
            ))}
          </div>
        </Section>
      )}

      {!q && cat === 'all' && src === 'all' && <BuiltIn admin={admin} />}

      {!q && cat === 'all' && src === 'all' && installed.length > 0 && (
        <Section title="Installiert">
          <AppGrid apps={installed} />
        </Section>
      )}

      <Section title={q ? `Ergebnisse für „${q}“` : src === 'all' ? categories[cat] ?? cat : src === 'builtin' ? 'aspectraOS (geprüft)' : src}>
        {filtered.length === 0 ? <Empty title="Keine Apps gefunden" /> : <AppGrid apps={filtered} />}
      </Section>
    </div>
  )
}

function AppGrid({ apps }: { apps: App[] }) {
  return (
    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
      {apps.map((a) => (
        <button key={a.id} onClick={() => navigate('/store/' + a.id)} className="flex min-w-0 items-center gap-3.5 rounded-2xl p-3 text-left transition hover:bg-chip">
          <img src={apiSrc(`/apps/${a.id}/icon`)} alt="" loading="lazy" decoding="async" className="size-14 shrink-0 rounded-2xl shadow" />
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2 font-medium"><span className="truncate">{a.name}</span>{a.installed && <StatusDot state={a.busy ? 'running-job' : a.status?.state ?? 'stopped'} />}</div>
            <div className="truncate text-sm text-muted">{a.unverified ? (a.tagline || a.sourceName) : a.tagline}</div>
          </div>
          {a.unverified ? <UnverifiedBadge source={a.sourceName} /> : !a.installed && !a.availability.installable && <Badge tone="warn">Nicht verfügbar</Badge>}
        </button>
      ))}
    </div>
  )
}

const stateLabel: Record<string, string> = { running: 'Läuft', stopped: 'Gestoppt', starting: 'Startet', error: 'Fehler', partial: 'Teilweise aktiv' }

function AppDetail({ app, admin }: { app: App; admin: boolean }) {
  const [installOpen, setInstallOpen] = useState(false)
  const [uninstallOpen, setUninstallOpen] = useState(false)
  const [deleteData, setDeleteData] = useState(false)
  const [auto, setAuto] = useState(app.autoUpdate)
  const jobs = useLive((s) => s.jobs)
  const job = useMemo(() => Object.values(jobs).filter((j) => j.target === app.id && j.status === 'running').at(-1), [jobs, app.id])
  const state = app.status?.state ?? 'stopped'

  const action = async (a: string) => {
    try { trackJob(await post<Job>(`/apps/${app.id}/action/${a}`)) } catch (e) { toast('error', app.name, (e as Error).message) }
  }

  return (
    <div className="space-y-8">
      <button onClick={() => navigate('/store')} className="-ml-1 inline-flex items-center gap-1.5 rounded-lg px-1 py-1 text-sm text-muted hover:text-[var(--fg)]"><ArrowLeft className="size-4" />App Store</button>
      <div className="flex flex-col gap-5 sm:flex-row sm:items-center">
        <motion.img layoutId={`icon-${app.id}`} src={apiSrc(`/apps/${app.id}/icon`)} alt="" className="size-24 rounded-[26px] shadow-xl" />
        <div className="min-w-0 flex-1">
          <h2 className="text-2xl font-semibold tracking-tight">{app.name}</h2>
          <p className="mt-1 text-muted">{app.tagline}</p>
          <div className="mt-2 flex flex-wrap items-center gap-2 text-sm">
            <Badge>{app.installed ? `v${app.installedVersion}` : `v${app.version}`}</Badge>
            {app.installed && <Badge tone={state === 'running' ? 'ok' : state === 'error' ? 'bad' : 'neutral'}><StatusDot state={state} />{stateLabel[state] ?? state}</Badge>}
            {app.installed && app.installedVersion !== app.version && <Badge tone="accent">Update auf v{app.version}</Badge>}
            {app.unverified && <UnverifiedBadge source={app.sourceName} />}
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          {app.installed ? (
            <>
              {state === 'running' && app.port > 0 && <a href={appURL(app)} target="_blank" rel="noopener noreferrer"><Button variant="primary"><ExternalLink className="size-4" />Öffnen</Button></a>}
              {admin && (state === 'stopped'
                ? <Button onClick={() => action('start')} disabled={app.busy}><Play className="size-4" />Starten</Button>
                : <><Button onClick={() => action('restart')} disabled={app.busy}><RotateCw className="size-4" />Neu starten</Button><Button onClick={() => action('stop')} disabled={app.busy}><Square className="size-4" />Stoppen</Button></>)}
            </>
          ) : admin && (
            <Button variant="primary" disabled={!app.availability.installable || app.busy} onClick={() => setInstallOpen(true)}>Installieren</Button>
          )}
        </div>
      </div>

      {job && (
        <div className="rounded-2xl bg-chip p-4">
          <div className="mb-2 flex justify-between text-sm"><span className="font-medium">{job.step}</span><span className="text-muted">{job.progress}%</span></div>
          <Progress value={job.progress} />
        </div>
      )}

      {app.unverified && (
        <div className="flex gap-3 rounded-2xl border border-amber-500/30 bg-amber-500/10 p-4 text-sm">
          <AlertTriangle className="mt-0.5 size-5 shrink-0 text-amber-500" />
          <div><div className="font-medium">Nicht von aspectraOS geprüft</div>
            <p className="mt-0.5 text-muted">Diese App stammt aus der Fremdquelle „{app.sourceName}“. aspectraOS hat die Compose-Datei nur auf gefährliche Einstellungen (Docker-Socket, privileged, Host-Pfade) untersucht. Images, Updates und Funktion sind ungeprüft – installiere sie nur, wenn du der Quelle vertraust.</p></div>
        </div>
      )}

      {!app.installed && !app.availability.installable && (
        <ErrorNote><div className="font-medium">Installation derzeit nicht möglich</div><ul className="mt-1 list-disc pl-4">{app.availability.reasons.map((r) => <li key={r}>{r}</li>)}</ul></ErrorNote>
      )}

      {app.screenshots && app.screenshots.length > 0 && (
        <div className="scroll-thin -mx-1 flex gap-3 overflow-x-auto px-1 pb-2">
          {app.screenshots.map((_, i) => <img key={i} src={apiSrc(`/apps/${app.id}/screenshots/${i}`)} alt="" className="h-56 rounded-2xl border border-line" />)}
        </div>
      )}

      <div className="grid gap-8 lg:grid-cols-[1fr_320px]">
        <div className="space-y-6">
          <Section title="Über die App"><p className="whitespace-pre-line leading-relaxed text-[15px]">{app.description}</p></Section>
          {app.notes && <Section title="Hinweise"><p className="text-sm leading-relaxed text-muted">{app.notes}</p></Section>}
          {app.changelog && <Section title="Neu in dieser Version"><p className="text-sm leading-relaxed text-muted">{app.changelog}</p></Section>}
          {app.installed && app.status && app.status.containers.length > 0 && (
            <Section title="Container">
              <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4">
                {app.status.containers.map((c) => (
                  <div key={c.name} className="flex items-center justify-between gap-3 py-2.5 text-sm">
                    <span className="truncate font-mono text-[13px]">{c.name}</span>
                    <span className="flex items-center gap-2 text-muted"><StatusDot state={c.health || c.state} />{c.health || c.state}</span>
                  </div>
                ))}
              </div>
            </Section>
          )}
        </div>
        <div className="space-y-6">
          <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4">
            <Field label="Version">{app.version}</Field>
            <Field label="Entwickler">{app.developer}</Field>
            {app.license && <Field label="Lizenz">{app.license}</Field>}
            {app.port > 0 && <Field label="Port">{app.port}</Field>}
            {(app.architectures?.length ?? 0) > 0 && <Field label="Architektur">{app.architectures.join(', ')}</Field>}
            {app.requires.memoryMB > 0 && <Field label="Min. RAM">{app.requires.memoryMB >= 1024 ? `${app.requires.memoryMB / 1024} GB` : `${app.requires.memoryMB} MB`}</Field>}
            {app.unverified && <Field label="Quelle">{app.sourceName}</Field>}
            {safeHost(app.website) && <Field label="Website"><a className="text-[var(--color-accent)] hover:underline" href={app.website} target="_blank" rel="noopener noreferrer">{safeHost(app.website)}</a></Field>}
            {safeHost(app.source) && <Field label="Quellcode"><a className="text-[var(--color-accent)] hover:underline" href={app.source} target="_blank" rel="noopener noreferrer">ansehen</a></Field>}
          </div>
          {admin && app.installed && (
            <div className="space-y-3 rounded-2xl bg-chip p-4">
              <div className="flex items-center justify-between gap-3 text-sm">
                <div><div className="font-medium">Automatische Updates</div><div className="text-xs text-muted">Wenn in den Update-Einstellungen „ausgewählte Apps“ aktiv ist</div></div>
                <Toggle checked={auto} label="Automatische Updates" onChange={async (v) => {
                  try { await put(`/apps/${app.id}/autoupdate`, { enabled: v }); setAuto(v); toast('success', app.name, v ? 'Automatische Updates aktiviert' : 'Automatische Updates deaktiviert') } catch (e) { toast('error', app.name, (e as Error).message) }
                }} />
              </div>
              <Button variant="ghost" className="w-full text-red-500" disabled={app.busy} onClick={() => setUninstallOpen(true)}><Trash2 className="size-4" />Deinstallieren</Button>
            </div>
          )}
        </div>
      </div>

      <InstallDialog app={app} open={installOpen} onClose={() => setInstallOpen(false)} />
      <Confirm open={uninstallOpen} onClose={() => setUninstallOpen(false)} title={`${app.name} deinstallieren?`} action="Deinstallieren"
        typeToConfirm={deleteData ? app.id : undefined}
        body={deleteData ? 'Container, Konfiguration UND alle App-Daten werden unwiderruflich gelöscht.' : 'Container werden entfernt. Deine App-Daten bleiben erhalten und werden bei einer erneuten Installation wiederverwendet.'}
        onConfirm={async () => trackJob(await post<Job>(`/apps/${app.id}/uninstall`, { deleteData, confirm: app.id }))}>
        <label className="flex items-center justify-between gap-3 rounded-xl bg-chip px-3 py-2.5 text-sm">
          <span>Auch alle App-Daten löschen</span><Toggle checked={deleteData} onChange={setDeleteData} label="Daten löschen" />
        </label>
      </Confirm>
    </div>
  )
}

function InstallDialog({ app, open, onClose }: { app: App; open: boolean; onClose: () => void }) {
  const fields = app.env ?? []
  const [env, setEnv] = useState<Record<string, string>>({})
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const [ack, setAck] = useState(false)
  useEffect(() => { if (open) { setEnv(Object.fromEntries(fields.map((f) => [f.key, f.default ?? '']))); setErr(''); setAck(false) } }, [open]) // eslint-disable-line
  const invalid = fields.some((f) => (f.required && !env[f.key]) || (f.pattern && env[f.key] && !new RegExp(f.pattern).test(env[f.key])))
  return (
    <Modal open={open} onClose={onClose} title={`${app.name} installieren`}>
      <div className="space-y-4">
        <p className="text-sm text-muted">Die benötigten Images werden heruntergeladen und die App wird gestartet. Das kann je nach Verbindung einige Minuten dauern.</p>
        {fields.map((f) => (
          <Input key={f.key} label={f.label + (f.required ? ' *' : '')} hint={f.description || (f.pattern === '^.{10,}$' ? 'Mindestens 10 Zeichen' : undefined)}
            type={f.secret ? 'password' : 'text'} autoComplete={f.secret ? 'new-password' : 'off'} value={env[f.key] ?? ''}
            onChange={(e) => setEnv({ ...env, [f.key]: e.target.value })}
            className={cx(f.pattern && env[f.key] && !new RegExp(f.pattern).test(env[f.key]) && 'border-red-400')} />
        ))}
        {app.unverified && (
          <label className="flex items-start gap-3 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-sm">
            <input type="checkbox" checked={ack} onChange={(e) => setAck(e.target.checked)} className="mt-0.5 size-4 accent-amber-500" />
            <span>Ich weiß, dass diese App aus der Fremdquelle „{app.sourceName}“ stammt und nicht von aspectraOS geprüft wurde.</span>
          </label>
        )}
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant="primary" loading={busy} disabled={invalid || (app.unverified && !ack)} onClick={async () => {
            setBusy(true); setErr('')
            try { trackJob(await post<Job>(`/apps/${app.id}/install`, { env })); onClose() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
          }}>Installieren</Button>
        </div>
      </div>
    </Modal>
  )
}

function safeHost(u: string) {
  try { const x = new URL(u); return x.protocol === 'https:' || x.protocol === 'http:' ? x.hostname : '' } catch { return '' }
}

function UnverifiedBadge({ source }: { source?: string }) {
  return <span className="shrink-0" title={source ? `Fremdquelle: ${source}` : undefined}><Badge tone="warn"><AlertTriangle className="size-3" />Nicht geprüft</Badge></span>
}

const formatLabel: Record<string, string> = { aspectra: 'aspectraOS-Format', casaos: 'CasaOS-Format', mixed: 'gemischt' }

function SourcesDialog({ open, onClose, errors, onChanged }: { open: boolean; onClose: () => void; errors: Record<string, string>; onChanged: () => void }) {
  const [list, setList] = useState<StoreSource[] | null>(null)
  const [url, setUrl] = useState('')
  const [busy, setBusy] = useState<string>('')
  const [err, setErr] = useState('')
  const [rm, setRm] = useState<StoreSource | null>(null)
  const [details, setDetails] = useState('')
  const load = () => get<StoreSource[]>('/store/sources').then(setList).catch((e) => setErr(e.message))
  useEffect(() => { if (open) { setErr(''); load() } }, [open])
  const run = async (key: string, fn: () => Promise<unknown>) => {
    setBusy(key); setErr('')
    try { await fn(); await load(); onChanged() } catch (e) { setErr((e as Error).message); load() } finally { setBusy('') }
  }
  return (
    <Modal open={open} onClose={onClose} title="App-Store-Quellen" wide>
      <div className="space-y-5">
        <p className="text-sm text-muted">Füge einen https-Link zu einem App-Katalog hinzu: ein ZIP- oder tar.gz-Archiv oder ein GitHub-Repository. Unterstützt werden das aspectraOS-Katalogformat und CasaOS-App-Stores (docker-compose mit <code className="text-xs">x-casaos</code>).</p>
        <form className="flex flex-col gap-2 sm:flex-row" onSubmit={(e) => { e.preventDefault(); run('add', async () => { const s = await post<StoreSource>('/store/sources', { url }); setUrl(''); toast('success', 'Quelle hinzugefügt', `${s.apps} Apps aus ${s.name}`) }) }}>
          <div className="min-w-0 flex-1"><Input placeholder="https://github.com/… oder https://…/katalog.zip" value={url} onChange={(e) => setUrl(e.target.value)} inputMode="url" autoComplete="off" aria-label="Link zur Quelle" /></div>
          <Button variant="primary" className="h-11" loading={busy === 'add'} disabled={!url.trim().startsWith('https://') || !!busy}><Plus className="size-4" />Hinzufügen</Button>
        </form>
        {busy === 'add' && <p className="text-xs text-muted">Wird heruntergeladen und geprüft – große Kataloge brauchen bis zu einigen Minuten.</p>}
        <ErrorNote>{err}</ErrorNote>
        <div className="flex gap-3 rounded-2xl border border-amber-500/30 bg-amber-500/10 p-3 text-xs">
          <AlertTriangle className="size-4 shrink-0 text-amber-500" />
          <span>Apps aus Fremdquellen sind <b>nicht geprüft</b> und im Store so gekennzeichnet. Compose-Dateien mit Docker-Socket, privileged-Modus oder Host-Pfaden außerhalb des App-Datenordners werden beim Import abgelehnt. Bereits vorhandene App-IDs werden übersprungen.</span>
        </div>
        {!list ? <Spinner /> : list.length === 0 ? <p className="py-4 text-center text-sm text-muted">Noch keine zusätzlichen Quellen.</p> : (
          <div className="overflow-hidden rounded-2xl border border-line">
            {list.map((s) => {
              const skipped = Object.entries(errors).filter(([k]) => k.startsWith(s.name + '/'))
              return (
                <div key={s.id} className="border-b border-line px-4 py-3 text-sm last:border-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2 font-medium"><span className="truncate">{s.name}</span>{s.format && <Badge>{formatLabel[s.format] ?? s.format}</Badge>}</div>
                      <div className="truncate font-mono text-xs text-muted">{s.url}</div>
                    </div>
                    <div className="flex gap-1">
                      <Button size="sm" variant="ghost" aria-label="Aktualisieren" loading={busy === 'r' + s.id} disabled={!!busy} onClick={() => run('r' + s.id, async () => { const r = await post<StoreSource>(`/store/sources/${s.id}/refresh`); toast('success', 'Quelle aktualisiert', `${r.apps} Apps`) })}><RefreshCw className="size-4" /></Button>
                      <Button size="sm" variant="ghost" aria-label="Entfernen" disabled={!!busy} onClick={() => setRm(s)}><Trash2 className="size-4" /></Button>
                    </div>
                  </div>
                  <div className="mt-1 text-xs text-muted">
                    {s.apps} Apps{s.skipped > 0 && <> · <button className="underline" onClick={() => setDetails(details === s.id ? '' : s.id)}>{s.skipped} übersprungen</button></>} · aktualisiert {ago(s.updatedAt)}
                  </div>
                  {s.error && <div className="mt-1 text-xs text-red-400">Letzte Aktualisierung fehlgeschlagen: {s.error}</div>}
                  {details === s.id && skipped.length > 0 && (
                    <ul className="mt-2 max-h-40 space-y-1 overflow-y-auto rounded-xl bg-chip p-2.5 text-xs scroll-thin">
                      {skipped.map(([k, v]) => <li key={k}><span className="font-medium">{k.slice(s.name.length + 1)}</span>: <span className="text-muted">{v}</span></li>)}
                    </ul>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </div>
      <Confirm open={!!rm} onClose={() => setRm(null)} title={`Quelle „${rm?.name}“ entfernen?`} action="Entfernen"
        body="Die Apps dieser Quelle verschwinden aus dem Store. Installierte Apps aus dieser Quelle müssen vorher deinstalliert werden."
        onConfirm={() => run('rm', () => del(`/store/sources/${rm!.id}`))} />
    </Modal>
  )
}
