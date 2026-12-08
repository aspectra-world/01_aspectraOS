import { ChevronRight, CloudDownload, Copy, Download, FileDown, Pin as PinIcon, PinOff, Play, Plus, RotateCw, Search, Server, Square, Trash2 } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { del, get, post, type Job } from '../lib/api'
import { ago, bytes, copyText, dateTime } from '../lib/format'
import { toast, trackJob, useLive } from '../lib/live'
import { navigate } from '../lib/router'
import { updateContainer } from '../lib/containerUpdate'
import { ask } from '../components/Ask'
import { samePin, savePins, usePins } from '../lib/pins'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Field, Input, Modal, Section, Spinner, StatusDot, Tabs } from '../components/ui'

type Tab = 'containers' | 'images' | 'volumes' | 'networks' | 'compose' | 'vms'
const VMsPage = lazy(() => import('./vms'))

type Container = {
  id: string; name: string; image: string; state: string; status: string; health: string; created: number
  ports: { IP: string; PrivatePort: number; PublicPort: number; Type: string }[]
  origin: 'app' | 'compose' | 'manual'; appId?: string; project?: string; service?: string
}

/** Append the selected Docker host (?host=) to an API path; '' = this server. */
export function withHost(path: string, host: string) {
  return host ? `${path}${path.includes('?') ? '&' : '?'}host=${encodeURIComponent(host)}` : path
}

type HostStatus = { id: string; name: string; url: string; fingerprint: string; addedAt: number; online: boolean; version?: string; containers: number; running: number; error?: string }

function useData<T>(path: string, deps: unknown[] = []) {
  const [data, setData] = useState<T | null>(null)
  const [err, setErr] = useState('')
  const load = useCallback(() => {
    get<T>(path).then((d) => { setData(d); setErr('') }).catch((e) => setErr(e.message))
  }, [path])
  useEffect(load, [load, ...deps]) // eslint-disable-line
  return { data, err, reload: load }
}

export default function DockerPage() {
  const [tab, setTab] = useState<Tab>('containers')
  const [host, setHost] = useState(() => localStorage.getItem('aspectra-docker-host') ?? '')
  const [manage, setManage] = useState(false)
  const hosts = useData<HostStatus[]>('/docker/hosts')
  const pick = (h: string) => { setHost(h); localStorage.setItem('aspectra-docker-host', h); if (h && (tab === 'compose' || tab === 'vms')) setTab('containers') }
  // a stored host that was removed in the meantime falls back to this server
  useEffect(() => { if (host && hosts.data && !hosts.data.some((h) => h.id === host)) pick('') }, [hosts.data]) // eslint-disable-line
  const info = useData<{ engine: { Version: string; ApiVersion: string; Os: string; Arch: string }; compose: string }>(withHost('/docker/info', host))
  const remote = hosts.data?.find((h) => h.id === host)
  return (
    <div className="space-y-6">
      <div className="scroll-thin -mx-1 flex items-center gap-1.5 overflow-x-auto px-1 pb-1">
        <HostChip active={!host} online onClick={() => pick('')} label="Dieser Server" />
        {hosts.data?.map((h) => <HostChip key={h.id} active={host === h.id} online={h.online} onClick={() => pick(h.id)} label={h.name} />)}
        <button onClick={() => setManage(true)} className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-full px-3 text-sm text-muted transition hover:bg-chip hover:text-[var(--fg)]">
          <Plus className="size-4" />{hosts.data?.length ? 'Hosts' : 'Docker-Host einbinden'}
        </button>
      </div>
      <div className="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
        <Tabs value={tab} onChange={setTab} items={[
          { id: 'containers', label: 'Container' }, { id: 'images', label: 'Images' }, { id: 'volumes', label: 'Volumes' },
          { id: 'networks', label: 'Netzwerke' }, ...(host ? [] : [{ id: 'compose' as const, label: 'Compose' }, { id: 'vms' as const, label: 'VMs' }]),
        ]} />
        {info.data && <div className="text-xs text-muted">Docker Engine {info.data.engine.Version}{!host && ` · Compose ${info.data.compose || '–'}`} · {info.data.engine.Arch}</div>}
      </div>
      {remote && <p className="text-sm text-muted">Eingebunden über aspectra-agent ({remote.url}). Hier sind Ansehen, Logs sowie Starten, Stoppen und Neustarten möglich.</p>}
      {info.err && <ErrorNote>{info.err}</ErrorNote>}
      {tab === 'containers' && <Containers key={host} host={host} />}
      {tab === 'images' && <Images key={host} host={host} />}
      {tab === 'volumes' && <Volumes key={host} host={host} />}
      {tab === 'networks' && <Networks key={host} host={host} />}
      {tab === 'compose' && !host && <Compose />}
      {tab === 'vms' && !host && <Suspense fallback={<Spinner />}><VMsPage /></Suspense>}
      <HostsDialog open={manage} onClose={() => setManage(false)} hosts={hosts.data ?? []} reload={hosts.reload} onAdded={(id) => { pick(id); setManage(false) }} />
    </div>
  )
}

function HostChip({ active, online, label, onClick }: { active: boolean; online: boolean; label: string; onClick: () => void }) {
  return (
    <button onClick={onClick} className={cx('inline-flex h-9 shrink-0 items-center gap-2 rounded-full border px-3.5 text-sm transition',
      active ? 'border-transparent bg-[var(--fg)] text-[var(--bg)]' : 'border-line hover:bg-chip')}>
      <span className={cx('size-1.5 rounded-full', online ? 'bg-emerald-500' : 'bg-red-500')} />{label}
    </button>
  )
}

const agentRun = 'docker run -d --name aspectra-agent --restart unless-stopped \\\n  -p 7443:7443 -v /var/run/docker.sock:/var/run/docker.sock \\\n  -v aspectra-agent:/data ghcr.io/aspectra-world/aspectra-agent:latest'

function HostsDialog({ open, onClose, hosts, reload, onAdded }: { open: boolean; onClose: () => void; hosts: HostStatus[]; reload: () => void; onAdded: (id: string) => void }) {
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [key, setKey] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const [rm, setRm] = useState<HostStatus | null>(null)
  const pre = useRef<HTMLPreElement>(null)
  const selectPre = () => { if (pre.current) window.getSelection()?.selectAllChildren(pre.current) }
  useEffect(() => { if (open) { reload(); setErr('') } }, [open]) // eslint-disable-line
  const add = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setErr('')
    try {
      const h = await post<HostStatus>('/docker/hosts', { name, url, key })
      setName(''); setUrl(''); setKey(''); reload(); onAdded(h.id)
      toast('success', 'Docker-Host eingebunden', `${h.name}: ${h.running}/${h.containers} Container aktiv`)
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <Modal open={open} onClose={onClose} title="Docker-Hosts" wide>
      <div className="space-y-6">
        {hosts.length > 0 && (
          <div className="overflow-hidden rounded-2xl border border-line">
            {hosts.map((h) => (
              <div key={h.id} className="flex items-center gap-3 border-b border-line px-4 py-3 last:border-0">
                <Server className="size-4 shrink-0 text-muted" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2"><span className="truncate font-medium">{h.name}</span>
                    <Badge tone={h.online ? 'ok' : 'bad'}>{h.online ? 'verbunden' : 'nicht erreichbar'}</Badge></div>
                  <div className="truncate text-xs text-muted">{h.url}{h.online ? ` · Docker ${h.version} · ${h.running}/${h.containers} aktiv` : h.error && ` · ${h.error}`}</div>
                </div>
                <Button size="sm" variant="ghost" onClick={() => setRm(h)} aria-label={`${h.name} entfernen`}><Trash2 className="size-4" /></Button>
              </div>
            ))}
          </div>
        )}
        <Section title="Host einbinden">
          <ol className="mb-4 list-decimal space-y-2 pl-5 text-sm text-muted">
            <li>Auf dem anderen Docker-Host den aspectra-agent starten:
              <div className="relative mt-2">
                <pre ref={pre} className="scroll-thin select-all overflow-x-auto rounded-xl bg-black/80 p-3 pr-10 font-mono text-[11.5px] text-zinc-200">{agentRun}</pre>
                <button type="button" onClick={async () => {
                  if (await copyText(agentRun)) toast('success', 'Befehl kopiert')
                  else { selectPre(); toast('error', 'Kopieren nicht möglich', 'Der Befehl ist markiert – bitte mit Strg/⌘+C kopieren.') }
                }} className="absolute right-2 top-2 grid size-7 place-items-center rounded-lg text-zinc-400 hover:bg-white/10 hover:text-white" aria-label="Befehl kopieren"><Copy className="size-3.5" /></button>
              </div>
            </li>
            <li>Den Verbindungsschlüssel anzeigen: <code className="rounded bg-chip px-1 font-mono text-xs">docker logs aspectra-agent</code></li>
            <li>Adresse des Hosts und Schlüssel hier eintragen. Port 7443 muss von diesem Server aus erreichbar sein.</li>
          </ol>
          <form onSubmit={add} className="space-y-3">
            <div className="grid gap-3 sm:grid-cols-2">
              <Input placeholder="Name, z. B. NAS" value={name} onChange={(e) => setName(e.target.value)} />
              <Input placeholder="Adresse, z. B. 192.168.1.20:7443" value={url} onChange={(e) => setUrl(e.target.value)} />
            </div>
            <Input placeholder="Verbindungsschlüssel (aak1_…)" value={key} onChange={(e) => setKey(e.target.value)} className="font-mono" autoComplete="off" spellCheck={false} />
            {err && <ErrorNote>{err}</ErrorNote>}
            <div className="flex justify-end"><Button variant="primary" loading={busy} disabled={!name || !url || !key}>Verbinden</Button></div>
          </form>
        </Section>
        <p className="text-xs text-muted">Der Agent gibt nur Lesezugriff sowie Start, Stopp und Neustart frei – keine Befehlsausführung in Containern, kein Anlegen oder Löschen. Die Verbindung ist verschlüsselt, das Zertifikat ist über den Schlüssel fest hinterlegt.</p>
      </div>
      <Confirm open={!!rm} onClose={() => setRm(null)} title={`${rm?.name} entfernen?`} action="Entfernen" typeToConfirm={rm?.name ?? ''}
        body="aspectraOS vergisst diesen Host. Container und der Agent auf dem Host bleiben unverändert."
        onConfirm={async () => { await del(`/docker/hosts/${rm!.id}`, { confirm: rm!.name }); reload() }} />
    </Modal>
  )
}

function Containers({ host }: { host: string }) {
  const jobVersion = useLive((s) => s.jobVersion)
  const { data, err, reload } = useData<Container[]>(withHost('/docker/containers', host), [jobVersion])
  const [filter, setFilter] = useState<'all' | 'running' | 'stopped'>('all')
  const [origin, setOrigin] = useState<'all' | 'app' | 'compose' | 'manual'>('all')
  const [q, setQ] = useState('')
  const [sel, setSel] = useState<string | null>(null)
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set(JSON.parse(localStorage.getItem('aspectra-docker-collapsed') ?? '[]')))
  const toggle = (k: string) => setCollapsed((c) => {
    const n = new Set(c)
    if (n.has(k)) n.delete(k); else n.add(k)
    localStorage.setItem('aspectra-docker-collapsed', JSON.stringify([...n]))
    return n
  })
  useEffect(() => { const t = setInterval(reload, 5000); return () => clearInterval(t) }, [reload])
  const list = useMemo(() => (data ?? []).filter((c) =>
    (filter === 'all' || (filter === 'running' ? c.state === 'running' : c.state !== 'running')) &&
    (origin === 'all' || c.origin === origin) &&
    (!q || (c.name + c.image).toLowerCase().includes(q.toLowerCase()))), [data, filter, origin, q])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <div className="grid h-40 place-items-center"><Spinner /></div>
  const running = data.filter((c) => c.state === 'running').length
  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-2 lg:flex-row lg:items-center">
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Container filtern" className="h-10 w-full rounded-xl border border-line bg-chip pl-9 pr-3 text-sm outline-none focus:border-[var(--color-accent)]" />
        </div>
        <Tabs value={filter} onChange={setFilter} items={[{ id: 'all', label: 'Alle', count: data.length }, { id: 'running', label: 'Aktiv', count: running }, { id: 'stopped', label: 'Gestoppt', count: data.length - running }]} />
        {!host && <Tabs value={origin} onChange={setOrigin} items={[{ id: 'all', label: 'Jede Herkunft' }, { id: 'app', label: 'Apps' }, { id: 'compose', label: 'Compose' }, { id: 'manual', label: 'Manuell' }]} />}
      </div>
      {list.length === 0 ? <Empty title="Keine Container" /> : (
        <div className="space-y-3">
          {groupContainers(list).map((g) => (
            <ContainerGroup key={g.key} g={g} host={host} open={!collapsed.has(g.key)} onToggle={() => toggle(g.key)} onSelect={setSel} />
          ))}
        </div>
      )}
      <ContainerDetail id={sel} host={host} onClose={() => { setSel(null); reload() }} />
    </div>
  )
}

type Group = { key: string; name: string; kind: 'app' | 'compose' | 'name' | 'single'; items: Container[] }

/** Containers that belong together under one heading: an App Store app, a
 *  Compose project, or – without labels – the same name start (nextcloud_app,
 *  nextcloud_db, nextcloud-redis → nextcloud). The rest under "Einzelne Container". */
export function groupContainers(list: Container[]): Group[] {
  const groups = new Map<string, Group>()
  const add = (key: string, name: string, kind: Group['kind'], c: Container) => {
    if (!groups.has(key)) groups.set(key, { key, name, kind, items: [] })
    groups.get(key)!.items.push(c)
  }
  const rest: Container[] = []
  for (const c of list) {
    if (c.origin === 'app' && c.appId) add('app:' + c.appId, c.appId, 'app', c)
    else if (c.project) add('compose:' + c.project, c.project, 'compose', c)
    else rest.push(c)
  }
  const prefix = (n: string) => n.toLowerCase().split(/[_.-]/)[0]
  const counts = new Map<string, number>()
  for (const c of rest) counts.set(prefix(c.name), (counts.get(prefix(c.name)) ?? 0) + 1)
  const single: Container[] = []
  for (const c of rest) {
    const p = prefix(c.name)
    if (p.length >= 2 && (counts.get(p) ?? 0) > 1) add('name:' + p, p, 'name', c)
    else single.push(c)
  }
  const out = [...groups.values()].sort((a, b) => a.name.localeCompare(b.name))
  for (const g of out) g.items.sort((a, b) => a.name.localeCompare(b.name))
  if (single.length) out.push({ key: 'single', name: 'Einzelne Container', kind: 'single', items: single.sort((a, b) => a.name.localeCompare(b.name)) })
  return out
}

const KIND_LABEL: Record<Group['kind'], string> = { app: 'App', compose: 'Compose', name: 'Zusammengehörig', single: '' }

function ContainerGroup({ g, host, open, onToggle, onSelect }: { g: Group; host: string; open: boolean; onToggle: () => void; onSelect: (id: string) => void }) {
  const running = g.items.filter((c) => c.state === 'running').length
  const unhealthy = g.items.some((c) => c.health === 'unhealthy')
  const state = unhealthy ? 'unhealthy' : running === g.items.length ? 'running' : running === 0 ? 'stopped' : 'partial'
  const updateAll = async () => {
    const ok = await ask({ title: `${g.items.length} Container von „${g.name}“ aktualisieren?`, danger: false, action: 'Alle aktualisieren',
      body: 'Jeder Container lädt sein Image neu und wird bei einem neuen Image mit denselben Einstellungen neu erstellt – nacheinander, mit automatischer Rückkehr bei Fehlern.' })
    if (!ok) return
    for (const c of g.items) {
      try { trackJob(await post<Job>(withHost(`/docker/containers/${c.id}/update`, host))) } catch (e) { toast('error', c.name, (e as Error).message) }
    }
  }
  return (
    <section className="overflow-hidden rounded-2xl border border-line">
      {g.kind !== 'single' || g.items.length > 0 ? (
        <div className="flex items-center gap-2 bg-chip px-3 py-2">
          <button onClick={onToggle} aria-expanded={open} className="flex min-w-0 flex-1 items-center gap-2.5 text-left">
            <ChevronRight className={cx('size-4 shrink-0 text-muted transition', open && 'rotate-90')} />
            <StatusDot state={state} />
            <span className="truncate font-display text-[15px]">{g.name}</span>
            {KIND_LABEL[g.kind] && <Badge tone={g.kind === 'app' ? 'accent' : 'neutral'}>{KIND_LABEL[g.kind]}</Badge>}
            <span className="shrink-0 text-xs tabular-nums text-muted">{running}/{g.items.length} aktiv</span>
          </button>
          {g.kind !== 'app' && g.kind !== 'single' && (
            <Button size="sm" variant="ghost" onClick={updateAll} title="Alle Container dieser Gruppe aktualisieren"><CloudDownload className="size-3.5" /><span className="hidden sm:inline">Aktualisieren</span></Button>
          )}
        </div>
      ) : null}
      {open && g.items.map((c) => (
        <button key={c.id} onClick={() => onSelect(c.id)} className="flex w-full items-center gap-3 border-t border-line px-4 py-3 pl-9 text-left hover:bg-chip">
          <StatusDot state={c.health === 'unhealthy' ? 'unhealthy' : c.state} />
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2"><span className="truncate font-medium">{c.service || c.name}</span>
              {c.service && c.service !== c.name && <span className="truncate font-mono text-[11px] text-muted">{c.name}</span>}</div>
            <div className="truncate font-mono text-xs text-muted">{c.image}</div>
          </div>
          <div className="hidden text-right text-xs text-muted md:block">
            <div>{c.status}</div>
            <div className="font-mono">{c.ports.filter((p) => p.PublicPort).map((p) => `${p.PublicPort}→${p.PrivatePort}/${p.Type}`).filter((v, i, a) => a.indexOf(v) === i).join(', ')}</div>
          </div>
        </button>
      ))}
    </section>
  )
}

type Detail = {
  id: string; name: string; image: string; imageId: string; created: string; state: string; running: boolean; startedAt: string
  exitCode: number; health: string; restartCount: number; restartPolicy: string
  env: { key: string; value: string; masked: boolean }[]; ports: string[]; networks: Record<string, string>
  mounts: { type: string; name: string; source: string; destination: string; rw: boolean }[]; cmd: string[] | null
  origin: string; appId: string; project: string; service: string
}
type CStats = { cpu: number; mem: number; memLimit: number; netRx: number; netTx: number; blkRead: number; blkWrite: number }

function ContainerDetail({ id, host, onClose }: { id: string | null; host: string; onClose: () => void }) {
  const [d, setD] = useState<Detail | null>(null)
  const [st, setSt] = useState<CStats | null>(null)
  const [tab, setTab] = useState<'overview' | 'logs' | 'env'>('overview')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState('')
  const [removeOpen, setRemoveOpen] = useState(false)
  const pins = usePins()
  const pinned = !!d && !!pins?.some((p) => samePin(p, { host, name: d.name }))
  const togglePin = async () => {
    if (!d || !pins) return
    const me = { host, name: d.name }
    try {
      await savePins(pinned ? pins.filter((p) => !samePin(p, me)) : [...pins, me])
      toast('success', pinned ? 'Vom Homescreen entfernt' : 'Auf dem Homescreen', d.name)
    } catch (e) { toast('error', 'Homescreen', (e as Error).message) }
  }
  const load = useCallback(() => {
    if (!id) return
    get<Detail>(withHost(`/docker/containers/${id}`, host)).then(setD).catch((e) => setErr(e.message))
  }, [id, host])
  useEffect(() => { setD(null); setSt(null); setErr(''); setTab('overview'); load() }, [id, load])
  useEffect(() => {
    if (!id || !d?.running) return
    const f = () => get<CStats>(withHost(`/docker/containers/${id}/stats`, host)).then(setSt).catch(() => {})
    f(); const t = setInterval(f, 3000); return () => clearInterval(t)
  }, [id, host, d?.running])
  const act = async (a: string) => {
    setBusy(a)
    try { await post(withHost(`/docker/containers/${id}/action/${a}`, host)); load() } catch (e) { toast('error', d?.name ?? 'Container', (e as Error).message) } finally { setBusy('') }
  }
  return (
    <Modal open={!!id} onClose={onClose} title={d?.name ?? 'Container'} wide>
      {err && <ErrorNote>{err}</ErrorNote>}
      {!d ? <div className="grid h-32 place-items-center"><Spinner /></div> : (
        <div className="space-y-5">
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone={d.running ? 'ok' : 'neutral'}><StatusDot state={d.state} />{d.state}</Badge>
            {d.health && <Badge tone={d.health === 'healthy' ? 'ok' : d.health === 'unhealthy' ? 'bad' : 'warn'}>{d.health}</Badge>}
            <div className="ml-auto flex flex-wrap gap-2">
              <Button size="sm" onClick={() => updateContainer(d.id, d.name, host)} title="Neues Image laden und Container neu erstellen"><CloudDownload className="size-3.5" />Aktualisieren</Button>
              {d.running ? <>
                <Button size="sm" loading={busy === 'restart'} onClick={() => act('restart')}><RotateCw className="size-3.5" />Neu starten</Button>
                <Button size="sm" loading={busy === 'stop'} onClick={() => act('stop')}><Square className="size-3.5" />Stoppen</Button>
              </> : <Button size="sm" loading={busy === 'start'} onClick={() => act('start')}><Play className="size-3.5" />Starten</Button>}
              <Button size="sm" variant="ghost" onClick={togglePin} title={pinned ? 'Vom Homescreen entfernen' : 'Auf den Homescreen legen'}>
                {pinned ? <><PinOff className="size-3.5" />Vom Homescreen</> : <><PinIcon className="size-3.5" />Auf Homescreen</>}
              </Button>
              {host ? null : d.origin === 'app'
                ? <Button size="sm" variant="ghost" onClick={() => navigate('/store/' + d.appId)}>Zur App</Button>
                : <Button size="sm" variant="ghost" className="text-red-500" onClick={() => setRemoveOpen(true)}><Trash2 className="size-3.5" />Entfernen</Button>}
            </div>
          </div>
          <Tabs value={tab} onChange={setTab} items={[{ id: 'overview', label: 'Übersicht' }, { id: 'logs', label: 'Logs' }, { id: 'env', label: 'Umgebung' }]} />
          {tab === 'overview' && (
            <div className="space-y-5">
              {st && (
                <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                  {[['CPU', `${st.cpu}%`], ['RAM', bytes(st.mem)], ['Netzwerk', `↓${bytes(st.netRx)} ↑${bytes(st.netTx)}`], ['I/O', `R ${bytes(st.blkRead)} · W ${bytes(st.blkWrite)}`]].map(([k, v]) => (
                    <div key={k} className="rounded-xl bg-chip p-3"><div className="text-xs text-muted">{k}</div><div className="mt-1 truncate text-sm font-semibold tabular-nums">{v}</div></div>
                  ))}
                </div>
              )}
              <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4">
                <Field label="Image"><span className="font-mono text-xs">{d.image}</span></Field>
                <Field label="Erstellt">{dateTime(Date.parse(d.created) / 1000)}</Field>
                {d.running && <Field label="Gestartet">{ago(Date.parse(d.startedAt) / 1000)}</Field>}
                {!d.running && <Field label="Exit-Code">{d.exitCode}</Field>}
                <Field label="Neustart-Richtlinie">{d.restartPolicy || 'no'} · {d.restartCount}× neu gestartet</Field>
                <Field label="Herkunft">{d.origin === 'app' ? `App ${d.appId}` : d.origin === 'compose' ? `Compose ${d.project} / ${d.service}` : 'Manuell erstellt'}</Field>
                <Field label="Ports"><span className="font-mono text-xs">{d.ports.length ? d.ports.join(', ') : '–'}</span></Field>
                <Field label="Netzwerke"><span className="font-mono text-xs">{Object.entries(d.networks).map(([n, ip]) => `${n} ${ip}`).join(', ') || '–'}</span></Field>
              </div>
              {d.mounts.length > 0 && (
                <Section title="Speicher">
                  <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4 font-mono text-xs">
                    {d.mounts.map((m) => <div key={m.destination} className="flex justify-between gap-3 py-2"><span className="truncate">{m.name || m.source}</span><span className="text-muted">→ {m.destination}{m.rw ? '' : ' (ro)'}</span></div>)}
                  </div>
                </Section>
              )}
            </div>
          )}
          {tab === 'logs' && <Logs id={d.id} host={host} />}
          {tab === 'env' && (
            <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4 font-mono text-xs">
              {d.env.map((e) => <div key={e.key} className="flex gap-3 py-2"><span className="shrink-0 text-muted">{e.key}</span><span className={cx('min-w-0 break-all', e.masked && 'text-muted')}>{e.value}</span></div>)}
              <p className="py-2 font-sans text-xs text-muted">Werte, die wie Passwörter, Tokens oder Schlüssel aussehen, werden nicht angezeigt.</p>
            </div>
          )}
          <Confirm open={removeOpen} onClose={() => setRemoveOpen(false)} title="Container entfernen?" action="Entfernen" typeToConfirm={d.name}
            body="Der Container wird gelöscht. Benannte Volumes bleiben erhalten." onConfirm={async () => { await del(`/docker/containers/${d.id}`, { confirm: d.name, force: d.running }); onClose() }} />
        </div>
      )}
    </Modal>
  )
}

function Logs({ id, host }: { id: string; host: string }) {
  const [lines, setLines] = useState<{ stream: string; line: string }[]>([])
  const [follow, setFollow] = useState(true)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    setLines([])
    if (!follow) {
      get<{ stream: string; line: string }[]>(withHost(`/docker/containers/${id}/logs?tail=500`, host)).then(setLines).catch(() => {})
      return
    }
    const es = new EventSource('/api' + withHost(`/docker/containers/${id}/logs?follow=1&tail=300`, host))
    let buf: { stream: string; line: string }[] = []
    const flush = setInterval(() => { if (buf.length) { const b = buf; buf = []; setLines((l) => [...l, ...b].slice(-2000)) } }, 250)
    es.onmessage = (e) => buf.push(JSON.parse(e.data))
    return () => { es.close(); clearInterval(flush) }
  }, [id, host, follow])
  useEffect(() => { if (follow && box.current) box.current.scrollTop = box.current.scrollHeight }, [lines, follow])
  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <Tabs value={follow ? 'live' : 'tail'} onChange={(v) => setFollow(v === 'live')} items={[{ id: 'live', label: 'Live' }, { id: 'tail', label: 'Letzte 500' }]} />
        <a href={'/api' + withHost(`/docker/containers/${id}/logs?tail=5000&download=1`, host)}><Button size="sm" variant="ghost"><FileDown className="size-3.5" />Herunterladen</Button></a>
      </div>
      <div ref={box} className="scroll-thin h-[46vh] overflow-auto rounded-2xl bg-black/80 p-3 font-mono text-[11.5px] leading-relaxed text-zinc-200">
        {lines.length === 0 ? <span className="text-zinc-500">Keine Ausgabe</span> : lines.map((l, i) => (
          <div key={i} className={cx('whitespace-pre-wrap break-all', l.stream === 'stderr' && 'text-amber-300', l.stream === 'error' && 'text-red-400')}>{l.line}</div>
        ))}
      </div>
    </div>
  )
}

function Images({ host }: { host: string }) {
  const jobVersion = useLive((s) => s.jobVersion)
  const { data, err, reload } = useData<{ Id: string; RepoTags: string[]; Created: number; Size: number; inUse: number }[]>(withHost('/docker/images', host), [jobVersion])
  const [pull, setPull] = useState('')
  const [rm, setRm] = useState<{ id: string; tag: string } | null>(null)
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <div className="grid h-40 place-items-center"><Spinner /></div>
  return (
    <div className="space-y-4">
      {!host && <form className="flex gap-2" onSubmit={async (e) => {
        e.preventDefault()
        try { trackJob(await post<Job>('/docker/images/pull', { image: pull })); setPull('') } catch (e) { toast('error', 'Image', (e as Error).message) }
      }}>
        <Input placeholder="Image herunterladen, z. B. nginx:1.27" value={pull} onChange={(e) => setPull(e.target.value)} />
        <Button variant="primary" className="h-11" disabled={!pull}><Download className="size-4" />Pull</Button>
      </form>}
      <div className="overflow-hidden rounded-2xl border border-line">
        {data.map((i) => (
          <div key={i.Id} className="flex items-center gap-3 border-b border-line px-4 py-3 last:border-0">
            <div className="min-w-0 flex-1">
              <div className="truncate font-mono text-[13px]">{i.RepoTags[0] ?? '<ohne Tag>'}</div>
              <div className="text-xs text-muted">{i.Id.slice(7, 19)} · {bytes(i.Size)} · {ago(i.Created)}{i.RepoTags.length > 1 && ` · +${i.RepoTags.length - 1} Tags`}</div>
            </div>
            {i.inUse > 0 ? <Badge tone="ok">{i.inUse} Container</Badge> : <Badge>unbenutzt</Badge>}
            {!host && <Button size="sm" variant="ghost" disabled={i.inUse > 0} title={i.inUse > 0 ? 'Wird verwendet' : 'Löschen'} onClick={() => setRm({ id: i.Id.slice(7), tag: i.RepoTags[0] ?? i.Id.slice(7, 19) })}><Trash2 className="size-4" /></Button>}
          </div>
        ))}
      </div>
      <Confirm open={!!rm} onClose={() => setRm(null)} title="Image löschen?" action="Löschen" body={`„${rm?.tag}“ wird vom Server entfernt. Es kann jederzeit erneut heruntergeladen werden.`}
        onConfirm={async () => { await del(`/docker/images/${rm!.id}`); reload() }} />
    </div>
  )
}

function Volumes({ host }: { host: string }) {
  const { data, err, reload } = useData<{ name: string; driver: string; createdAt: string; project: string; usedBy: string[] }[]>(withHost('/docker/volumes', host))
  const [name, setName] = useState('')
  const [rm, setRm] = useState<string | null>(null)
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <div className="grid h-40 place-items-center"><Spinner /></div>
  return (
    <div className="space-y-4">
      {!host && <form className="flex gap-2" onSubmit={async (e) => { e.preventDefault(); try { await post('/docker/volumes', { name }); setName(''); reload() } catch (e) { toast('error', 'Volume', (e as Error).message) } }}>
        <Input placeholder="Neues Volume" value={name} onChange={(e) => setName(e.target.value)} />
        <Button variant="primary" className="h-11" disabled={!name}><Plus className="size-4" />Erstellen</Button>
      </form>}
      {data.length === 0 ? <Empty title="Keine Volumes" /> : (
        <div className="overflow-hidden rounded-2xl border border-line">
          {data.map((v) => (
            <div key={v.name} className="flex items-center gap-3 border-b border-line px-4 py-3 last:border-0">
              <div className="min-w-0 flex-1">
                <div className="truncate font-mono text-[13px]">{v.name}</div>
                <div className="truncate text-xs text-muted">{v.driver}{v.project && ` · ${v.project}`}{v.usedBy.length > 0 && ` · genutzt von ${v.usedBy.join(', ')}`}</div>
              </div>
              {!host && <Button size="sm" variant="ghost" disabled={v.usedBy.length > 0} onClick={() => setRm(v.name)}><Trash2 className="size-4" /></Button>}
            </div>
          ))}
        </div>
      )}
      <Confirm open={!!rm} onClose={() => setRm(null)} title="Volume löschen?" action="Endgültig löschen" typeToConfirm={rm ?? ''}
        body="Alle Daten in diesem Volume werden unwiderruflich gelöscht." onConfirm={async () => { await del(`/docker/volumes/${rm}`, { confirm: rm }); reload() }} />
    </div>
  )
}

function Networks({ host }: { host: string }) {
  const { data, err, reload } = useData<{ id: string; name: string; driver: string; scope: string; containers: number; builtin: boolean; project: string }[]>(withHost('/docker/networks', host))
  const [name, setName] = useState('')
  const [rm, setRm] = useState<{ id: string; name: string } | null>(null)
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <div className="grid h-40 place-items-center"><Spinner /></div>
  return (
    <div className="space-y-4">
      {!host && <form className="flex gap-2" onSubmit={async (e) => { e.preventDefault(); try { await post('/docker/networks', { name }); setName(''); reload() } catch (e) { toast('error', 'Netzwerk', (e as Error).message) } }}>
        <Input placeholder="Neues Bridge-Netzwerk" value={name} onChange={(e) => setName(e.target.value)} />
        <Button variant="primary" className="h-11" disabled={!name}><Plus className="size-4" />Erstellen</Button>
      </form>}
      <div className="overflow-hidden rounded-2xl border border-line">
        {data.map((n) => (
          <div key={n.id} className="flex items-center gap-3 border-b border-line px-4 py-3 last:border-0">
            <div className="min-w-0 flex-1">
              <div className="truncate font-mono text-[13px]">{n.name}</div>
              <div className="text-xs text-muted">{n.driver} · {n.scope}{n.project && ` · ${n.project}`} · {n.containers} Container</div>
            </div>
            {n.builtin ? <Badge>System</Badge> : host ? null : <Button size="sm" variant="ghost" disabled={n.containers > 0} onClick={() => setRm(n)}><Trash2 className="size-4" /></Button>}
          </div>
        ))}
      </div>
      <Confirm open={!!rm} onClose={() => setRm(null)} title="Netzwerk entfernen?" action="Entfernen" body={`„${rm?.name}“ wird entfernt.`}
        onConfirm={async () => { await del(`/docker/networks/${rm!.id}`); reload() }} />
    </div>
  )
}

type Project = { name: string; workingDir: string; configFiles: string[]; containers: number; running: number; kind: 'app' | 'adopted' | 'external'; appId?: string; manageable: boolean; reason?: string }

function Compose() {
  const jobVersion = useLive((s) => s.jobVersion)
  const { data, err, reload } = useData<Project[]>('/docker/compose', [jobVersion])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <div className="grid h-40 place-items-center"><Spinner /></div>
  const run = async (fn: () => Promise<unknown>) => { try { const r = await fn(); if (r && typeof r === 'object' && 'id' in r) trackJob(r as Job); reload() } catch (e) { toast('error', 'Compose', (e as Error).message) } }
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted">aspectraOS erkennt alle Compose-Projekte. App-Projekte werden über den App Store verwaltet. Manuell angelegte Projekte können aufgenommen werden, wenn ihre Compose-Dateien auf dem Server lesbar sind – danach lassen sie sich hier steuern und aktualisieren.</p>
      {data.length === 0 ? <Empty title="Keine Compose-Projekte" /> : (
        <div className="overflow-hidden rounded-2xl border border-line">
          {data.map((p) => (
            <div key={p.name} className="flex flex-col gap-3 border-b border-line px-4 py-3 last:border-0 sm:flex-row sm:items-center">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2"><span className="truncate font-medium">{p.name}</span>
                  <Badge tone={p.kind === 'app' ? 'accent' : p.kind === 'adopted' ? 'ok' : 'neutral'}>{p.kind === 'app' ? 'App' : p.kind === 'adopted' ? 'Verwaltet' : 'Nicht verwaltet'}</Badge></div>
                <div className="truncate text-xs text-muted">{p.running}/{p.containers} aktiv{p.reason && ` · ${p.reason}`}{p.configFiles[0] && ` · ${p.configFiles.join(', ')}`}</div>
              </div>
              <div className="flex flex-wrap gap-2">
                {p.kind === 'app' && <Button size="sm" onClick={() => navigate('/store/' + p.appId)}>Zur App</Button>}
                {p.kind === 'external' && p.reason === 'Nicht in die Verwaltung aufgenommen' && <Button size="sm" onClick={() => run(() => post(`/docker/compose/${p.name}/adopt`))}>Aufnehmen</Button>}
                {p.kind === 'adopted' && <>
                  <Button size="sm" onClick={() => run(() => post(`/docker/compose/${p.name}/action/restart`))}><RotateCw className="size-3.5" />Neu starten</Button>
                  <Button size="sm" onClick={() => run(() => post(`/updates/compose/${p.name}`))}><Download className="size-3.5" />Aktualisieren</Button>
                  <Button size="sm" variant="ghost" onClick={() => run(() => post(`/docker/compose/${p.name}/release`))}>Freigeben</Button>
                </>}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
