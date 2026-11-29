import { motion } from 'framer-motion'
import { ArrowLeft, ExternalLink, Play, RotateCw, Search, Square, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { apiSrc, appURL, get, post, put, type App, type Job } from '../lib/api'
import { toast, trackJob, useLive } from '../lib/live'
import { navigate, usePath } from '../lib/router'
import type { ShellCtx } from '../components/Shell'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Field, Input, Modal, Progress, Section, Spinner, StatusDot, Tabs, Toggle } from '../components/ui'

const categories: Record<string, string> = { all: 'Alle', files: 'Dateien & Fotos', media: 'Medien', home: 'Smart Home', network: 'Netzwerk', tools: 'Werkzeuge' }

export default function AppStore({ user }: ShellCtx) {
  const path = usePath()
  const id = path.split('/')[2]
  const [apps, setApps] = useState<App[] | null>(null)
  const [err, setErr] = useState('')
  const jobVersion = useLive((s) => s.jobVersion)
  useEffect(() => {
    get<{ apps: App[] }>('/apps').then((r) => setApps(r.apps)).catch((e) => setErr(e.message))
  }, [jobVersion])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!apps) return <div className="grid h-40 place-items-center"><Spinner /></div>
  const app = id ? apps.find((a) => a.id === id) : undefined
  if (id && app) return <AppDetail app={app} admin={user.role === 'admin'} />
  return <Catalog apps={apps} />
}

function Catalog({ apps }: { apps: App[] }) {
  const [cat, setCat] = useState('all')
  const [q, setQ] = useState('')
  const filtered = useMemo(() => apps.filter((a) =>
    (cat === 'all' || a.category === cat) &&
    (!q || (a.name + ' ' + a.tagline + ' ' + a.description).toLowerCase().includes(q.toLowerCase()))), [apps, cat, q])
  const featured = apps.filter((a) => a.featured)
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
        <Tabs value={cat} onChange={setCat} items={cats.map((c) => ({ id: c, label: categories[c] ?? c }))} />
      </div>

      {!q && cat === 'all' && featured.length > 0 && (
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

      {!q && cat === 'all' && installed.length > 0 && (
        <Section title="Installiert">
          <AppGrid apps={installed} />
        </Section>
      )}

      <Section title={q ? `Ergebnisse für „${q}“` : categories[cat] ?? cat}>
        {filtered.length === 0 ? <Empty title="Keine Apps gefunden" /> : <AppGrid apps={filtered} />}
      </Section>
    </div>
  )
}

function AppGrid({ apps }: { apps: App[] }) {
  return (
    <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
      {apps.map((a) => (
        <button key={a.id} onClick={() => navigate('/store/' + a.id)} className="flex items-center gap-3.5 rounded-2xl p-3 text-left transition hover:bg-chip">
          <img src={apiSrc(`/apps/${a.id}/icon`)} alt="" className="size-14 shrink-0 rounded-2xl shadow" />
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2 font-medium"><span className="truncate">{a.name}</span>{a.installed && <StatusDot state={a.busy ? 'running-job' : a.status?.state ?? 'stopped'} />}</div>
            <div className="truncate text-sm text-muted">{a.tagline}</div>
          </div>
          {!a.installed && !a.availability.installable && <Badge tone="warn">Nicht verfügbar</Badge>}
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
            <Field label="Lizenz">{app.license}</Field>
            {app.port > 0 && <Field label="Port">{app.port}</Field>}
            <Field label="Architektur">{app.architectures.join(', ')}</Field>
            {app.requires.memoryMB > 0 && <Field label="Min. RAM">{app.requires.memoryMB >= 1024 ? `${app.requires.memoryMB / 1024} GB` : `${app.requires.memoryMB} MB`}</Field>}
            <Field label="Website"><a className="text-[var(--color-accent)] hover:underline" href={app.website} target="_blank" rel="noopener noreferrer">{new URL(app.website).hostname}</a></Field>
            {app.source && <Field label="Quellcode"><a className="text-[var(--color-accent)] hover:underline" href={app.source} target="_blank" rel="noopener noreferrer">ansehen</a></Field>}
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
  useEffect(() => { if (open) { setEnv(Object.fromEntries(fields.map((f) => [f.key, f.default ?? '']))); setErr('') } }, [open]) // eslint-disable-line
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
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant="primary" loading={busy} disabled={invalid} onClick={async () => {
            setBusy(true); setErr('')
            try { trackJob(await post<Job>(`/apps/${app.id}/install`, { env })); onClose() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
          }}>Installieren</Button>
        </div>
      </div>
    </Modal>
  )
}
