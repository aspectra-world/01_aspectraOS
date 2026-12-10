// The VMs app: virtual machines with QEMU/KVM – Home Assistant OS in one tap,
// any other system from an ISO, console right in the browser (noVNC).
import { Cpu, Disc3, Download, HardDrive, History, Monitor, Network, Play, Plus, Power, RotateCcw, Square, Trash2, Upload } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { csrf, del, get, post, put, type Job } from '../../lib/api'
import { bytes, dateTime } from '../../lib/format'
import { toast, trackJob } from '../../lib/live'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Input, Modal, Section, Spinner, StatusDot, Toggle } from '../../components/ui'
import { ask } from '../../components/Ask'
import { HelpButton } from '../../components/Help'
import { LANG, LOC } from '../../lib/i18n'

export type Port = { host: number; guest: number; proto: 'tcp' | 'udp' }
export type VM = { id: string; name: string; os: 'haos' | 'linux' | 'windows' | 'other'; cpus: number; memoryMB: number; diskGB: number; firmware: 'uefi' | 'bios'; net: 'bridge' | 'nat' | 'none'; ports: Port[]; iso: string; autostart: boolean; mac: string; created: number }
export type Snap = { name: string; created: number }
export type VMStatus = VM & { state: 'running' | 'stopped' | 'creating' | 'failed'; ip: string; diskUsed: number; snapshots: Snap[] | null; backup: boolean }
type Info = { available: boolean; kvm: boolean; bridge: boolean; managed: boolean; isos: { name: string; size: number }[]; vms: VMStatus[]; memoryMB: number; cpus: number }

const Console = lazy(() => import('./Console'))

export const OS_LABEL: Record<VM['os'], string> = { haos: 'Home Assistant OS', linux: 'Linux', windows: 'Windows', other: 'Anderes System' }
const STATE: Record<VMStatus['state'], { label: string; dot: string }> = {
  running: { label: 'Läuft', dot: 'running' }, stopped: { label: 'Aus', dot: 'exited' }, creating: { label: 'Wird angelegt', dot: 'restarting' }, failed: { label: 'Fehler', dot: 'dead' },
}

export default function VMsPage() {
  const [info, setInfo] = useState<Info | null>(null)
  const [err, setErr] = useState('')
  const [creating, setCreating] = useState(false)
  const [edit, setEdit] = useState<VMStatus | null>(null)
  const [consoleOf, setConsoleOf] = useState<VMStatus | null>(null)
  const [removing, setRemoving] = useState<VMStatus | null>(null)
  const [snapsOf, setSnapsOf] = useState<string | null>(null)
  const load = useCallback(() => get<Info>('/vms').then((x) => { setInfo(x); setErr('') }).catch((e) => setErr(e.message)), [])
  useEffect(() => {
    load()
    window.addEventListener('aspectra-vms', load)
    const t = setInterval(load, 15000)
    return () => { window.removeEventListener('aspectra-vms', load); clearInterval(t) }
  }, [load])

  if (!info) return err ? <ErrorNote>{err}</ErrorNote> : <div className="grid h-40 place-items-center"><Spinner /></div>
  const power = async (v: VMStatus, action: 'start' | 'shutdown' | 'reset' | 'stop') => {
    if (action === 'stop' && !(await ask({ title: `${v.name} hart ausschalten?`, body: 'Wie Stecker ziehen – nicht gespeicherte Daten in der VM gehen verloren. Besser erst „Herunterfahren“.', action: 'Ausschalten' }))) return
    try { await post(`/vms/${v.id}/${action}`); toast('success', v.name, { start: 'Startet', shutdown: 'Fährt herunter', reset: 'Neustart', stop: 'Ausgeschaltet' }[action]); setTimeout(load, 1500) }
    catch (e) { toast('error', v.name, (e as Error).message) }
  }

  if (!info.available) return <Setup info={info} onDone={load} />
  const usedMem = info.vms.filter((v) => v.state === 'running').reduce((a, v) => a + v.memoryMB, 0)
  return (
    <div className="space-y-6">
      {!info.kvm && <ErrorNote>Dieser Rechner bietet keine Hardware-Virtualisierung (KVM). VMs laufen trotzdem, aber sehr langsam. Im BIOS/UEFI „Intel VT-x“ bzw. „AMD-V/SVM“ einschalten.</ErrorNote>}
      <div className="flex flex-wrap items-center gap-3">
        <div className="text-sm text-muted">{info.vms.length} {info.vms.length === 1 ? 'Maschine' : 'Maschinen'} · {(usedMem / 1024).toLocaleString(undefined, { maximumFractionDigits: 1 })} von {(info.memoryMB / 1024).toFixed(0)} GB RAM vergeben · {info.cpus} Kerne</div>
        <HelpButton topic="vms" className="ml-auto" />
        <Button variant="primary" onClick={() => setCreating(true)}><Plus className="size-4" />Neue VM</Button>
      </div>

      {info.vms.length === 0 ? (
        <Empty icon={<Monitor className="size-6" />} title="Noch keine virtuelle Maschine">Am schnellsten: Home Assistant OS – aspectraOS lädt die aktuelle Version und startet sie. Oder ein beliebiges System von einer ISO-Datei.</Empty>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {info.vms.map((v) => (
            <div key={v.id} className="flex min-w-0 flex-col gap-3 rounded-3xl border border-line p-4 transition [background:var(--panel)] hover:border-[var(--color-accent)]/50">
              <div className="flex items-start gap-3">
                <span className="grid size-10 shrink-0 place-items-center rounded-2xl bg-chip text-[var(--color-accent)]"><Monitor className="size-5" /></span>
                <div className="min-w-0 flex-1">
                  <div className="truncate font-display text-[16px]">{v.name}</div>
                  <div className="truncate text-xs text-muted">{OS_LABEL[v.os]} · {v.cpus} {v.cpus === 1 ? 'Kern' : 'Kerne'} · {v.memoryMB >= 1024 ? `${v.memoryMB / 1024} GB` : `${v.memoryMB} MB`} RAM · {v.diskGB} GB</div>
                </div>
                <span className="flex items-center gap-1.5 text-xs"><StatusDot state={STATE[v.state].dot} />{STATE[v.state].label}</span>
              </div>
              <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted">
                <span className="flex items-center gap-1"><Network className="size-3.5" />{v.net === 'bridge' ? 'Eigene IP im Heimnetz' : v.net === 'nat' ? 'Hinter dem Server (NAT)' : 'Kein Netz'}{v.ip && <b className="ml-1 font-mono text-[var(--fg)]">{v.ip}</b>}</span>
                {v.diskUsed > 0 && <span className="flex items-center gap-1"><HardDrive className="size-3.5" />{bytes(v.diskUsed)} belegt</span>}
                {v.iso && <span className="flex items-center gap-1"><Disc3 className="size-3.5" />{v.iso}</span>}
                {v.autostart && <span>Startet mit dem Server</span>}
                {v.backup && <span className="text-[var(--color-accent)]">Wird gerade gesichert</span>}
                {v.os === 'haos' && v.ip && <a href={`http://${v.ip}:8123`} target="_blank" rel="noreferrer" className="text-[var(--color-accent)]">Home Assistant öffnen</a>}
              </div>
              <div className="mt-auto flex flex-wrap gap-1.5">
                {v.state === 'running' ? <>
                  <Button size="sm" onClick={() => setConsoleOf(v)}><Monitor className="size-4" />Konsole</Button>
                  <Button size="sm" variant="ghost" onClick={() => power(v, 'shutdown')} aria-label="Herunterfahren" title="Sauber herunterfahren"><Power className="size-4" /></Button>
                  <Button size="sm" variant="ghost" onClick={() => power(v, 'reset')} aria-label="Neustart" title="Neustart"><RotateCcw className="size-4" /></Button>
                  <Button size="sm" variant="ghost" onClick={() => power(v, 'stop')} aria-label="Hart ausschalten" title="Hart ausschalten"><Square className="size-4" /></Button>
                </> : v.state === 'creating' ? <span className="flex items-center gap-2 text-xs text-muted"><Spinner className="size-4" />Wird vorbereitet …</span> : <>
                  <Button size="sm" variant="primary" onClick={() => power(v, 'start')}><Play className="size-4" />Starten</Button>
                  <Button size="sm" variant="ghost" onClick={() => setEdit(v)}>Bearbeiten</Button>
                </>}
                {v.state !== 'creating' && <Button size="sm" variant="ghost" onClick={() => setSnapsOf(v.id)} aria-label="Snapshots" title="Snapshots"><History className="size-4" />{v.snapshots?.length ? <span className="tabular-nums">{v.snapshots.length}</span> : null}</Button>}
                {v.state !== 'running' && v.state !== 'creating' && <Button size="sm" variant="ghost" className="ml-auto text-red-500" onClick={() => setRemoving(v)} aria-label="Löschen" title="Löschen"><Trash2 className="size-4" /></Button>}
              </div>
            </div>
          ))}
        </div>
      )}

      <ISOs info={info} onChange={load} />
      <BridgeSection info={info} onChange={load} />

      <VMDialog open={creating || !!edit} vm={edit} info={info} onClose={() => { setCreating(false); setEdit(null) }} onDone={() => { setCreating(false); setEdit(null); load() }} />
      <Confirm open={!!removing} onClose={() => setRemoving(null)} title={`${removing?.name} löschen?`} typeToConfirm={removing?.name}
        body="Die VM und ihre virtuelle Festplatte werden endgültig gelöscht. Das lässt sich nicht rückgängig machen." action="Endgültig löschen"
        onConfirm={async () => { if (!removing) return; await del(`/vms/${removing.id}`, { confirm: removing.name }); toast('success', 'VM gelöscht', removing.name); setRemoving(null); load() }} />
      <Snapshots vm={info.vms.find((v) => v.id === snapsOf) ?? null} onClose={() => setSnapsOf(null)} onChange={load} />
      {consoleOf && <Suspense fallback={null}><Console vm={consoleOf} onClose={() => setConsoleOf(null)} /></Suspense>}
    </div>
  )
}

function Setup({ info, onDone }: { info: Info; onDone: () => void }) {
  const [busy, setBusy] = useState(false)
  return (
    <div className="max-w-xl space-y-4">
      <Empty icon={<Monitor className="size-6" />} title="Virtuelle Maschinen">
        Home Assistant OS, ein Windows oder ein zweites Linux – direkt auf diesem Server, mit Konsole im Browser. Dafür braucht aspectraOS QEMU (etwa 150 MB).
      </Empty>
      {!info.managed ? <p className="text-center text-sm text-muted">Nur auf einem installierten aspectraOS möglich.</p> : (
        <div className="flex justify-center">
          <Button variant="primary" loading={busy} onClick={async () => {
            setBusy(true)
            try { const j = await post<Job>('/system/packages/vm'); trackJob(j); toast('info', 'QEMU wird installiert', 'Das dauert ein, zwei Minuten.') ; const t = setInterval(() => get<Info>('/vms').then((x) => { if (x.available) { clearInterval(t); onDone() } }).catch(() => {}), 5000) }
            catch (e) { toast('error', 'VMs', (e as Error).message); setBusy(false) }
          }}><Download className="size-4" />QEMU installieren</Button>
        </div>
      )}
    </div>
  )
}

function VMDialog({ open, vm, info, onClose, onDone }: { open: boolean; vm: VMStatus | null; info: Info; onClose: () => void; onDone: () => void }) {
  const blank: VM = { id: '', name: 'Home Assistant', os: 'haos', cpus: 2, memoryMB: 4096, diskGB: 32, firmware: 'uefi', net: info.bridge ? 'bridge' : 'nat', ports: [], iso: '', autostart: true, mac: '', created: 0 }
  const [v, setV] = useState<VM>(blank)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (open) { setV(vm ? { ...vm } : blank); setErr('') } }, [open, vm]) // eslint-disable-line
  const set = (p: Partial<VM>) => setV((x) => ({ ...x, ...p }))
  const maxMem = Math.max(1024, info.memoryMB - 1024)
  const submit = async () => {
    setBusy(true); setErr('')
    try {
      if (vm) { await put(`/vms/${vm.id}`, v); toast('success', 'VM gespeichert', v.name) }
      else { const j = await post<Job>('/vms', v); trackJob(j); toast('info', 'VM wird angelegt', v.os === 'haos' ? 'Home Assistant OS wird heruntergeladen …' : v.name) }
      onDone()
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <Modal open={open} onClose={onClose} title={vm ? `${vm.name} bearbeiten` : 'Neue virtuelle Maschine'}>
      <div className="space-y-4">
        {!vm && (
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            {(Object.keys(OS_LABEL) as VM['os'][]).map((os) => (
              <button key={os} onClick={() => set(os === 'haos' ? { os, name: 'Home Assistant', cpus: 2, memoryMB: 4096, diskGB: 32, firmware: 'uefi', iso: '', autostart: true }
                : os === 'windows' ? { os, name: v.os === 'haos' ? 'Windows' : v.name, cpus: 4, memoryMB: 8192, diskGB: 80, firmware: 'uefi', autostart: false }
                : { os, name: v.os === 'haos' ? (os === 'linux' ? 'Linux' : 'VM') : v.name, cpus: 2, memoryMB: 2048, diskGB: 20, autostart: false })}
                aria-pressed={v.os === os}
                className={cx('rounded-2xl border px-3 py-2.5 text-left text-sm transition', v.os === os ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line hover:border-[var(--color-accent)]/50')}>
                {OS_LABEL[os]}
              </button>
            ))}
          </div>
        )}
        {v.os === 'haos' && !vm && <p className="text-sm text-muted">aspectraOS lädt die neueste Version von Home Assistant OS von GitHub, legt die Festplatte an und startet die VM. Danach unter <span className="font-mono">http://IP:8123</span> einrichten und in aspectra Home verbinden.</p>}
        <Input label="Name" value={v.name} maxLength={40} onChange={(e) => set({ name: e.target.value })} />
        <div className="grid grid-cols-3 gap-2">
          <label className="text-sm"><span className="mb-1.5 flex items-center gap-1 text-[13px] font-medium text-muted"><Cpu className="size-3.5" />CPU-Kerne</span>
            <select value={v.cpus} onChange={(e) => set({ cpus: +e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3">{Array.from({ length: Math.max(1, Math.min(16, info.cpus)) }, (_, i) => i + 1).map((n) => <option key={n}>{n}</option>)}</select></label>
          <label className="text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">RAM</span>
            <select value={v.memoryMB} onChange={(e) => set({ memoryMB: +e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3">
              {[512, 1024, 2048, 3072, 4096, 6144, 8192, 12288, 16384, 24576, 32768].filter((m) => m <= maxMem || m === v.memoryMB).map((m) => <option key={m} value={m}>{m >= 1024 ? `${m / 1024} GB` : `${m} MB`}</option>)}
            </select></label>
          <label className="text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Festplatte (GB)</span>
            <input inputMode="numeric" value={v.diskGB} onChange={(e) => set({ diskGB: +e.target.value.replace(/\D/g, '') || 0 })} className="h-11 w-full rounded-xl border border-line bg-chip px-3" /></label>
        </div>
        {vm && <p className="-mt-2 text-xs text-muted">Die Festplatte kann nur wachsen. Im Gastsystem danach die Partition vergrößern.</p>}
        {v.os !== 'haos' && (
          <label className="block text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Installations-ISO</span>
            <select value={v.iso} onChange={(e) => set({ iso: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3">
              <option value="">Keine (von der Festplatte starten)</option>{info.isos.map((i) => <option key={i.name} value={i.name}>{i.name} ({bytes(i.size)})</option>)}
            </select>
            {!info.isos.length && <span className="mt-1 block text-xs text-muted">ISO-Dateien lädst du unten unter „ISO-Dateien“ hoch oder lässt sie von einem Link laden.</span>}
          </label>
        )}
        <div>
          <span className="mb-1.5 block text-[13px] font-medium text-muted">Netzwerk</span>
          <div className="flex flex-wrap gap-1.5 text-sm">
            {([['bridge', 'Eigene IP im Heimnetz'], ['nat', 'Hinter dem Server (NAT)'], ['none', 'Kein Netz']] as const).map(([n, l]) => (
              <button key={n} disabled={n === 'bridge' && !info.bridge} onClick={() => set({ net: n })} aria-pressed={v.net === n}
                className={cx('rounded-full border px-3 py-1 disabled:opacity-40', v.net === n ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{l}</button>
            ))}
          </div>
          {!info.bridge && <p className="mt-1 text-xs text-muted">„Eigene IP“ braucht die Netzwerkbrücke – unten einschalten. Home Assistant findet Geräte im Heimnetz nur so zuverlässig.</p>}
        </div>
        {v.net === 'nat' && <Ports ports={v.ports} onChange={(ports) => set({ ports })} haos={v.os === 'haos'} />}
        {v.os !== 'haos' && (
          <label className="flex items-center justify-between gap-3 text-sm"><span>Firmware</span>
            <select value={v.firmware} onChange={(e) => set({ firmware: e.target.value as VM['firmware'] })} className="h-10 rounded-xl border border-line bg-chip px-3">
              <option value="uefi">UEFI (empfohlen)</option><option value="bios">BIOS (ältere Systeme)</option>
            </select></label>
        )}
        <div className="flex items-center justify-between gap-3 text-sm"><span>Mit dem Server starten</span><Toggle label="Mit dem Server starten" checked={v.autostart} onChange={(autostart) => set({ autostart })} /></div>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant="primary" loading={busy} onClick={submit}>{vm ? 'Speichern' : 'Anlegen'}</Button>
        </div>
      </div>
    </Modal>
  )
}

function Ports({ ports, onChange, haos }: { ports: Port[]; onChange: (p: Port[]) => void; haos: boolean }) {
  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between"><span className="text-[13px] font-medium text-muted">Weitergeleitete Ports (Server → VM)</span>
        <button onClick={() => onChange([...ports, haos && !ports.length ? { host: 8123, guest: 8123, proto: 'tcp' } : { host: 0, guest: 0, proto: 'tcp' }])} className="text-xs text-[var(--color-accent)]">Port hinzufügen</button></div>
      {ports.map((p, i) => (
        <div key={i} className="flex items-center gap-2 text-sm">
          <input inputMode="numeric" value={p.host || ''} placeholder="Server" onChange={(e) => onChange(ports.map((x, j) => (j === i ? { ...x, host: +e.target.value.replace(/\D/g, '') } : x)))} className="h-9 w-24 rounded-lg border border-line bg-chip px-2" aria-label="Port am Server" />
          <span className="text-muted">→</span>
          <input inputMode="numeric" value={p.guest || ''} placeholder="VM" onChange={(e) => onChange(ports.map((x, j) => (j === i ? { ...x, guest: +e.target.value.replace(/\D/g, '') } : x)))} className="h-9 w-24 rounded-lg border border-line bg-chip px-2" aria-label="Port in der VM" />
          <select value={p.proto} onChange={(e) => onChange(ports.map((x, j) => (j === i ? { ...x, proto: e.target.value as Port['proto'] } : x)))} className="h-9 rounded-lg border border-line bg-chip px-2"><option>tcp</option><option>udp</option></select>
          <button onClick={() => onChange(ports.filter((_, j) => j !== i))} aria-label="Port entfernen" className="ml-auto text-muted hover:text-red-500"><Trash2 className="size-4" /></button>
        </div>
      ))}
    </div>
  )
}

function ISOs({ info, onChange }: { info: Info; onChange: () => void }) {
  const [url, setUrl] = useState('')
  const [up, setUp] = useState<{ name: string; pct: number } | null>(null)
  const file = useRef<HTMLInputElement>(null)
  const upload = (f: File) => {
    const name = f.name.replace(/[^A-Za-z0-9._-]/g, '_')
    const x = new XMLHttpRequest()
    x.open('PUT', `/api/vms/isos/${encodeURIComponent(name)}`)
    x.setRequestHeader('X-CSRF-Token', csrf())
    x.upload.onprogress = (e) => setUp({ name, pct: e.lengthComputable ? Math.round((e.loaded / e.total) * 100) : 0 })
    x.onload = () => { setUp(null); if (x.status < 300) { toast('success', 'ISO hochgeladen', name); onChange() } else toast('error', 'Hochladen fehlgeschlagen', (() => { try { return JSON.parse(x.responseText).error } catch { return `Fehler ${x.status}` } })()) }
    x.onerror = () => { setUp(null); toast('error', 'Hochladen fehlgeschlagen', 'Server nicht erreichbar') }
    setUp({ name, pct: 0 })
    x.send(f)
  }
  return (
    <Section title="ISO-Dateien" action={<Button size="sm" variant="ghost" onClick={() => file.current?.click()} disabled={!!up}><Upload className="size-4" />Hochladen</Button>}>
      <input ref={file} type="file" accept=".iso,.img" className="hidden" onChange={(e) => { const f = e.target.files?.[0]; if (f) upload(f); e.target.value = '' }} />
      {up && <div className="text-sm">{up.name}: {up.pct} %</div>}
      {info.isos.length === 0 ? <p className="text-sm text-muted">Noch keine ISO-Dateien. Lade eine hoch oder lass sie direkt vom Server herunterladen (z. B. Ubuntu, Debian, Windows-ISO von microsoft.com).</p> : (
        <div className="divide-y divide-[var(--line)]">
          {info.isos.map((i) => (
            <div key={i.name} className="flex items-center gap-3 py-2 text-sm">
              <Disc3 className="size-4 text-muted" /><span className="min-w-0 flex-1 truncate font-mono text-[13px]">{i.name}</span><span className="text-xs text-muted">{bytes(i.size)}</span>
              <button aria-label={`${i.name} löschen`} onClick={async () => { if (await ask({ title: `${i.name} löschen?`, body: 'Die Datei wird vom Server gelöscht.', action: 'Löschen' })) { await del(`/vms/isos/${encodeURIComponent(i.name)}`).catch((e) => toast('error', 'ISO', e.message)); onChange() } }} className="text-muted hover:text-red-500"><Trash2 className="size-4" /></button>
            </div>
          ))}
        </div>
      )}
      <div className="flex gap-2">
        <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://…/system.iso" className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-chip px-3 text-sm" aria-label="Link zur ISO-Datei" />
        <Button size="sm" disabled={!url.startsWith('https://')} onClick={async () => { try { const j = await post<Job>('/vms/isos', { url: url.trim() }); trackJob(j); setUrl(''); toast('info', 'ISO wird heruntergeladen') } catch (e) { toast('error', 'ISO', (e as Error).message) } }}><Download className="size-4" />Laden</Button>
      </div>
    </Section>
  )
}

function BridgeSection({ info, onChange }: { info: Info; onChange: () => void }) {
  const [busy, setBusy] = useState(false)
  if (!info.managed) return null
  return (
    <Section title="Netzwerkbrücke">
      <p className="text-sm text-muted">Mit der Brücke bekommen VMs eine eigene IP-Adresse von deinem Router – wie ein eigener Rechner im Heimnetz. Beim Umschalten ist der Server einige Sekunden nicht erreichbar; seine IP bleibt gleich, wenn der Router sie nach der MAC-Adresse vergibt.</p>
      <div className="flex items-center justify-between gap-3">
        <span className="flex items-center gap-2 text-sm">{info.bridge ? <Badge tone="ok">Eingeschaltet (br0)</Badge> : <Badge>Aus</Badge>}</span>
        <Button size="sm" loading={busy} onClick={async () => {
          if (!(await ask({ title: info.bridge ? 'Brücke ausschalten?' : 'Brücke einschalten?', body: 'Die Netzwerkverbindung des Servers wird kurz unterbrochen. Lade die Seite danach neu, falls sie nicht von selbst zurückkommt.', action: info.bridge ? 'Ausschalten' : 'Einschalten', danger: false }))) return
          setBusy(true)
          try { await put('/vms/bridge', { on: !info.bridge }); toast('success', 'Netzwerk umgestellt') } catch (e) { toast('error', 'Brücke', (e as Error).message) } finally { setBusy(false); setTimeout(onChange, 4000) }
        }}>{info.bridge ? 'Ausschalten' : 'Einschalten'}</Button>
      </div>
    </Section>
  )
}

function Snapshots({ vm, onClose, onChange }: { vm: VMStatus | null; onClose: () => void; onChange: () => void }) {
  const [name, setName] = useState('')
  const [busy, setBusy] = useState('')
  const [err, setErr] = useState('')
  useEffect(() => { if (vm) { setErr(''); setName((LANG === 'en' ? 'State ' : 'Stand ') + new Date().toLocaleDateString(LOC, { day: '2-digit', month: '2-digit', year: 'numeric' })) } }, [vm?.id]) // eslint-disable-line react-hooks/exhaustive-deps
  const off = vm?.state !== 'running'
  const act = async (action: 'create' | 'apply' | 'delete', n: string) => {
    if (!vm) return
    if (action === 'apply' && !(await ask({ title: `Zu „${n}“ zurückkehren?`, body: `Die Festplatte von ${vm.name} wird auf diesen Stand zurückgesetzt. Was seitdem in der VM passiert ist, geht verloren (andere Snapshots bleiben).`, action: 'Zurückkehren', danger: true }))) return
    if (action === 'delete' && !(await ask({ title: `Snapshot „${n}“ löschen?`, action: 'Löschen', danger: true }))) return
    setBusy(action + n); setErr('')
    try {
      await post(`/vms/${vm.id}/snapshots`, { action, name: n })
      toast('success', vm.name, { create: 'Snapshot angelegt', apply: 'Zurückgesetzt auf „' + n + '“', delete: 'Snapshot gelöscht' }[action])
      onChange()
    } catch (e) { setErr((e as Error).message) } finally { setBusy('') }
  }
  return (
    <Modal open={!!vm} onClose={onClose} title={vm ? `Snapshots von ${vm.name}` : ''}>
      {vm && <div className="space-y-4 text-sm">
        <p className="text-muted">Ein Snapshot hält den Stand der Festplatte fest – etwa vor einem Update im Gast-System. Zurückkehren dauert Sekunden. Snapshots liegen in der VM-Festplatte selbst und ersetzen keine Sicherung auf einer anderen Platte (Einstellungen → Sicherungen).</p>
        {!off && <ErrorNote>Snapshots gehen bei ausgeschalteter VM. Bitte erst herunterfahren.</ErrorNote>}
        {vm.snapshots?.length ? (
          <div className="overflow-hidden rounded-2xl border border-line">
            {[...vm.snapshots].reverse().map((x) => (
              <div key={x.name} className="flex items-center gap-2 border-b border-line px-4 py-3 last:border-0">
                <div className="min-w-0 flex-1"><div className="truncate">{x.name}</div><div className="text-xs text-muted">{dateTime(x.created)}</div></div>
                <Button size="sm" variant="ghost" disabled={!off || !!busy} loading={busy === 'apply' + x.name} onClick={() => act('apply', x.name)} aria-label="Zurückkehren" title="Zurückkehren"><RotateCcw className="size-4" /><span className="hidden sm:inline">Zurückkehren</span></Button>
                <Button size="sm" variant="ghost" className="text-red-500" disabled={!off || !!busy} loading={busy === 'delete' + x.name} onClick={() => act('delete', x.name)} aria-label="Löschen" title="Löschen"><Trash2 className="size-4" /></Button>
              </div>
            ))}
          </div>
        ) : <p className="rounded-2xl bg-chip p-4 text-muted">Noch kein Snapshot.</p>}
        <div className="flex items-end gap-2">
          <div className="flex-1"><Input label="Neuer Snapshot" value={name} maxLength={40} onChange={(e) => setName(e.target.value)} /></div>
          <Button variant="primary" disabled={!off || !name.trim() || !!busy} loading={busy === 'create' + name} onClick={() => act('create', name.trim())}><Plus className="size-4" />Anlegen</Button>
        </div>
        <ErrorNote>{err}</ErrorNote>
      </div>}
    </Modal>
  )
}
