// The VMs app: virtual machines with QEMU/KVM – Home Assistant OS in one tap,
// any other system from an ISO, console right in the browser (noVNC).
import { Copy, Cpu, Disc3, Download, Ellipsis, FileText, HardDrive, History, type LucideIcon, Monitor, Network, Play, Plus, Power, RotateCcw, ServerCog, Settings2, Square, Trash2, TriangleAlert, Upload, Usb } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { csrf, del, get, post, put, type Job } from '../../lib/api'
import { bytes, dateTime } from '../../lib/format'
import { toast, trackJob } from '../../lib/live'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Input, Modal, Section, Spinner, StatusDot, Toggle } from '../../components/ui'
import { ask } from '../../components/Ask'
import { HelpButton } from '../../components/Help'
import { LANG, LOC } from '../../lib/i18n'
import { MoveModal, ReceiveModal, type Receiving } from './Move'

export type Port = { host: number; guest: number; proto: 'tcp' | 'udp' }
export type VM = { id: string; name: string; os: 'haos' | 'linux' | 'windows' | 'other'; cpus: number; memoryMB: number; diskGB: number; firmware: 'uefi' | 'bios'; net: 'bridge' | 'nat' | 'none'; ports: Port[]; iso: string; autostart: boolean; mac: string; created: number; tpm: boolean; virtio: boolean; usb: USB[] | null; machine: string; gpu: GPU | null; moved: string }
export type GPU = { addr: string; id: string; name: string }
export type USB = { id: string; name: string }
export type Snap = { name: string; created: number; live?: boolean }
export type VMStatus = VM & { state: 'running' | 'paused' | 'stopped' | 'creating' | 'failed'; ip: string; diskUsed: number; snapshots: Snap[] | null; backup: boolean; cpu: number; memory: number; since: number; problem: string }
type Info = { available: boolean; kvm: boolean; bridge: boolean; managed: boolean; isos: { name: string; size: number }[]; vms: VMStatus[]; memoryMB: number; cpus: number; freeMB: number; diskFree: number; tpm: boolean; usb: USB[] | null; gpus: (GPU & { ok: boolean; why: string; primary: boolean })[] | null; iommu: boolean; receiving: Receiving | null }

const VIRTIO = { name: 'virtio-win.iso', url: 'https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/stable-virtio/virtio-win.iso' }
const Console = lazy(() => import('./Console'))

export const OS_LABEL: Record<VM['os'], string> = { haos: 'Home Assistant OS', linux: 'Linux', windows: 'Windows', other: 'Anderes System' }
const STATE: Record<VMStatus['state'], { label: string; dot: string }> = {
  running: { label: 'Läuft', dot: 'running' }, paused: { label: 'Angehalten', dot: 'restarting' }, stopped: { label: 'Aus', dot: 'exited' }, creating: { label: 'Wird angelegt', dot: 'restarting' }, failed: { label: 'Fehler', dot: 'dead' },
}

export default function VMsPage() {
  const [info, setInfo] = useState<Info | null>(null)
  const [err, setErr] = useState('')
  const [creating, setCreating] = useState(false)
  const [edit, setEdit] = useState<VMStatus | null>(null)
  const [consoleOf, setConsoleOf] = useState<VMStatus | null>(null)
  const [removing, setRemoving] = useState<VMStatus | null>(null)
  const [snapsOf, setSnapsOf] = useState<string | null>(null)
  const [moreOf, setMoreOf] = useState<string | null>(null)
  const [logOf, setLogOf] = useState<VMStatus | null>(null)
  const [cloning, setCloning] = useState<VMStatus | null>(null)
  const [moving, setMoving] = useState<VMStatus | null>(null)
  const [receive, setReceive] = useState(false)
  const load = useCallback(() => get<Info>('/vms').then((x) => { setInfo(x); setErr('') }).catch((e) => setErr(e.message)), [])
  useEffect(() => {
    load()
    window.addEventListener('aspectra-vms', load)
    const t = setInterval(load, 15000)
    return () => { window.removeEventListener('aspectra-vms', load); clearInterval(t) }
  }, [load])

  if (!info) return err ? <ErrorNote>{err}</ErrorNote> : <div className="grid h-40 place-items-center"><Spinner /></div>
  const power = async (v: VMStatus, action: 'start' | 'shutdown' | 'reset' | 'stop' | 'resume') => {
    if (action === 'stop' && !(await ask({ title: `${v.name} hart ausschalten?`, body: 'Wie Stecker ziehen – nicht gespeicherte Daten in der VM gehen verloren. Besser erst „Herunterfahren“.', action: 'Ausschalten' }))) return
    if (action === 'start' && v.moved && !(await ask({ title: `${v.name} hier wieder starten?`, body: `Sie ist auf ${v.moved} umgezogen. Läuft sie dort noch, sind beide mit derselben Adresse im Netz und stören sich.`, action: 'Hier starten' }))) return
    try { await post(`/vms/${v.id}/${action}`); toast('success', v.name, { start: 'Startet', shutdown: 'Fährt herunter', reset: 'Neustart', stop: 'Ausgeschaltet', resume: 'Läuft weiter' }[action]); setTimeout(load, 1500) }
    catch (e) { toast('error', v.name, (e as Error).message) }
  }

  if (!info.available) return <Setup info={info} onDone={load} />
  const usedMem = info.vms.filter((v) => v.state === 'running' || v.state === 'paused').reduce((a, v) => a + v.memoryMB, 0)
  const more = info.vms.find((v) => v.id === moreOf) ?? null
  return (
    <div className="space-y-6">
      {!info.kvm && <ErrorNote>Dieser Rechner bietet keine Hardware-Virtualisierung (KVM). VMs laufen trotzdem, aber sehr langsam. Im BIOS/UEFI „Intel VT-x“ bzw. „AMD-V/SVM“ einschalten.</ErrorNote>}
      <div className="flex flex-wrap items-center gap-3">
        <div className="text-sm text-muted">{info.vms.length} {info.vms.length === 1 ? 'Maschine' : 'Maschinen'} · {(usedMem / 1024).toLocaleString(undefined, { maximumFractionDigits: 1 })} von {(info.memoryMB / 1024).toFixed(0)} GB RAM vergeben · {info.cpus} Kerne</div>
        <HelpButton topic="vms" className="ml-auto" />
        <Button variant="primary" onClick={() => setCreating(true)}><Plus className="size-4" />Neue VM</Button>
      </div>

      {info.receiving && !receive && <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-chip px-4 py-3 text-sm"><Spinner className="size-4" /><span className="min-w-0 flex-1">Wartet auf eine VM von einem anderen Server</span><Button size="sm" onClick={() => setReceive(true)}>Code zeigen</Button></div>}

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
                {v.gpu && <span data-no-i18n>{v.gpu.name}</span>}
                {v.moved && <span>Umgezogen auf {v.moved}</span>}
                {v.backup && <span className="text-[var(--color-accent)]">Wird gerade gesichert</span>}
                {v.state === 'running' && v.memory > 0 && <span className="flex items-center gap-1 tabular-nums"><Cpu className="size-3.5" />{v.cpu} % · {bytes(v.memory)} RAM</span>}
                {v.os === 'haos' && v.ip && <a href={`http://${v.ip}:8123`} target="_blank" rel="noreferrer" className="text-[var(--color-accent)]">Home Assistant öffnen</a>}
              </div>
              {v.problem && <p className="flex items-start gap-2 rounded-xl bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300"><TriangleAlert className="mt-0.5 size-3.5 shrink-0" /><span className="min-w-0 break-words">{v.problem}</span></p>}
              <div className="mt-auto flex flex-wrap gap-1.5">
                {v.state === 'running' ? <>
                  <Button size="sm" onClick={() => setConsoleOf(v)}><Monitor className="size-4" />Konsole</Button>
                  <Button size="sm" variant="ghost" onClick={() => power(v, 'shutdown')} aria-label="Herunterfahren" title="Sauber herunterfahren"><Power className="size-4" /></Button>
                </> : v.state === 'paused' ? <Button size="sm" variant="primary" onClick={() => power(v, 'resume')}><Play className="size-4" />Fortsetzen</Button>
                  : v.state === 'creating' ? <span className="flex items-center gap-2 text-xs text-muted"><Spinner className="size-4" />Wird vorbereitet …</span>
                  : <Button size="sm" variant="primary" onClick={() => power(v, 'start')}><Play className="size-4" />Starten</Button>}
                {v.state !== 'creating' && <Button size="sm" variant="ghost" onClick={() => setSnapsOf(v.id)} aria-label="Snapshots" title="Snapshots"><History className="size-4" />{v.snapshots?.length ? <span className="tabular-nums">{v.snapshots.length}</span> : null}</Button>}
                {v.state !== 'creating' && <Button size="sm" variant="ghost" className="ml-auto" onClick={() => setMoreOf(v.id)} aria-label={`Mehr zu ${v.name}`} title="Mehr"><Ellipsis className="size-4" /></Button>}
              </div>
            </div>
          ))}
        </div>
      )}

      <ISOs info={info} onChange={load} />
      <BridgeSection info={info} onChange={load} />

      <VMDialog open={creating || !!edit} vm={edit} info={info} onReceive={() => { setCreating(false); setReceive(true) }} onClose={() => { setCreating(false); setEdit(null) }} onDone={() => { setCreating(false); setEdit(null); load() }} />
      <Confirm open={!!removing} onClose={() => setRemoving(null)} title={`${removing?.name} löschen?`} typeToConfirm={removing?.name}
        body="Die VM und ihre virtuelle Festplatte werden endgültig gelöscht. Das lässt sich nicht rückgängig machen." action="Endgültig löschen"
        onConfirm={async () => { if (!removing) return; await del(`/vms/${removing.id}`, { confirm: removing.name }); toast('success', 'VM gelöscht', removing.name); setRemoving(null); load() }} />
      <Modal open={!!more} onClose={() => setMoreOf(null)} title={more?.name ?? ''}>
        {more && <div className="-mx-2 text-sm">
          {([
            [Settings2, 'Bearbeiten', '', () => setEdit(more)],
            ...(more.state === 'running' || more.state === 'paused' ? [
              [RotateCcw, 'Neustart', 'Wie die Reset-Taste am Gerät', () => power(more, 'reset')],
              [Square, 'Hart ausschalten', 'Nur wenn Herunterfahren nicht klappt', () => power(more, 'stop')],
            ] as const : []),
            [Copy, 'Klonen', 'Eine unabhängige Kopie der VM anlegen', () => setCloning(more)],
            [ServerCog, 'Auf einen anderen Server umziehen', 'Mit Festplatte, Einstellungen und Snapshots', () => setMoving(more)],
            [FileText, 'Protokoll', 'Starts, Abstürze und Meldungen von QEMU', () => setLogOf(more)],
            ...(more.state === 'stopped' || more.state === 'failed' ? [[Trash2, 'Löschen', '', () => setRemoving(more)] as const] : []),
          ] as (readonly [LucideIcon, string, string, () => void])[]).map(([Icon, label, hint, fn]) => (
            <button key={label} onClick={() => { setMoreOf(null); fn() }} className={cx('flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left transition hover:bg-chip', label === 'Löschen' && 'text-red-500')}>
              <Icon className="size-4 shrink-0" /><span className="min-w-0"><span className="block">{label}</span>{hint && <span className="block text-xs text-muted">{hint}</span>}</span>
            </button>
          ))}
          <div className="mt-2 space-y-0.5 border-t border-line px-3 pt-3 text-xs text-muted">
            {more.since > 0 && more.state === 'running' && <div>Läuft seit {dateTime(more.since)}</div>}
            <div>MAC-Adresse: <span className="font-mono">{more.mac}</span></div>
          </div>
        </div>}
      </Modal>
      <LogModal vm={logOf} onClose={() => setLogOf(null)} />
      <MoveModal vm={moving} onClose={() => setMoving(null)} />
      <ReceiveModal open={receive} receiving={info.receiving} onClose={() => setReceive(false)} onChange={load} />
      <CloneModal vm={cloning} onClose={() => setCloning(null)} />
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

function VMDialog({ open, vm, info, onClose, onDone, onReceive }: { open: boolean; vm: VMStatus | null; info: Info; onClose: () => void; onDone: () => void; onReceive: () => void }) {
  const blank: VM = { id: '', name: 'Home Assistant', os: 'haos', cpus: 2, memoryMB: 4096, diskGB: 32, firmware: 'uefi', net: info.bridge ? 'bridge' : 'nat', ports: [], iso: '', autostart: true, mac: '', created: 0, tpm: false, virtio: false, usb: [], machine: '', gpu: null, moved: '' }
  const [v, setV] = useState<VM>(blank)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (open) { setV(vm ? { ...vm } : blank); setErr('') } }, [open, vm]) // eslint-disable-line
  const set = (p: Partial<VM>) => setV((x) => ({ ...x, ...p }))
  const live = !!vm && (vm.state === 'running' || vm.state === 'paused')
  const usb = v.usb ?? []
  const plugged = [...(info.usb ?? []), ...usb.filter((u) => !(info.usb ?? []).some((x) => x.id === u.id))]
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
              <button key={os} onClick={() => set(os === 'haos' ? { os, name: 'Home Assistant', cpus: 2, memoryMB: 4096, diskGB: 32, firmware: 'uefi', iso: '', autostart: true, tpm: false, virtio: false }
                : os === 'windows' ? { os, name: v.os === 'haos' ? 'Windows' : v.name, cpus: 4, memoryMB: 8192, diskGB: 80, firmware: 'uefi', autostart: false, tpm: info.tpm, virtio: false }
                : { os, name: v.os === 'haos' ? (os === 'linux' ? 'Linux' : 'VM') : v.name, cpus: 2, memoryMB: 2048, diskGB: 20, autostart: false, tpm: false, virtio: false })}
                aria-pressed={v.os === os}
                className={cx('rounded-2xl border px-3 py-2.5 text-left text-sm transition', v.os === os ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line hover:border-[var(--color-accent)]/50')}>
                {OS_LABEL[os]}
              </button>
            ))}
          </div>
        )}
        {v.os === 'haos' && !vm && <p className="text-sm text-muted">aspectraOS lädt die neueste Version von Home Assistant OS von GitHub, legt die Festplatte an und startet die VM. Danach unter <span className="font-mono">http://IP:8123</span> einrichten und in aspectra Home verbinden.</p>}
        <Input label="Name" value={v.name} maxLength={40} onChange={(e) => set({ name: e.target.value })} />
        {live && <p className="text-xs text-muted">Kerne, RAM, Netzwerk und Geräte lassen sich ändern, wenn die VM aus ist.</p>}
        {live && vm.iso && <div className="flex items-center justify-between gap-3 rounded-2xl bg-chip px-4 py-3 text-sm"><span className="min-w-0"><span className="block">ISO eingelegt</span><span className="block truncate font-mono text-xs text-muted">{vm.iso}</span></span>
          {v.iso ? <Button size="sm" onClick={() => set({ iso: '' })}>Auswerfen</Button> : <span className="text-xs text-muted">Wird beim Speichern ausgeworfen</span>}</div>}
        {!live && <>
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
        {v.os === 'windows' && <div className="space-y-3 rounded-2xl bg-chip p-4 text-sm">
          <div className="flex items-center justify-between gap-3"><div><div>TPM und Secure Boot</div><div className="text-xs text-muted">Windows 11 verlangt beides.</div></div>
            {info.tpm || v.tpm ? <Toggle label="TPM und Secure Boot" checked={v.tpm} onChange={(tpm) => set(tpm ? { tpm, firmware: 'uefi' } : { tpm })} />
              : <Button size="sm" onClick={async () => { try { trackJob(await post<Job>('/system/packages/vm')); toast('info', 'TPM wird installiert') } catch (e) { toast('error', 'VMs', (e as Error).message) } }}>Installieren</Button>}</div>
          {vm && vm.tpm !== v.tpm && <p className="text-xs text-amber-600 dark:text-amber-300">Ein installiertes Windows startet nach dem Umschalten womöglich nicht mehr. Lege vorher einen Snapshot an.</p>}
          <div className="flex items-center justify-between gap-3"><div><div>Schnelle Treiber (virtio)</div><div className="text-xs text-muted">Festplatte und Netzwerk laufen deutlich schneller. Windows braucht dafür Treiber von einer zweiten CD, die aspectraOS selbst einlegt.</div></div>
            {info.isos.some((i) => i.name === VIRTIO.name) ? <Toggle label="Schnelle Treiber (virtio)" checked={v.virtio} onChange={(virtio) => set({ virtio })} />
              : <Button size="sm" onClick={async () => { try { trackJob(await post<Job>('/vms/isos', { url: VIRTIO.url })); toast('info', 'Treiber werden heruntergeladen', 'Etwa 700 MB, von fedorapeople.org') } catch (e) { toast('error', 'ISO', (e as Error).message) } }}><Download className="size-4" />Treiber laden</Button>}</div>
          {v.virtio && !vm && <p className="text-xs text-muted">Bei „Wo möchten Sie Windows installieren?“ auf „Treiber laden“ klicken und auf der virtio-CD den Ordner viostor → w11 → amd64 wählen.</p>}
          {v.virtio && vm && !vm.virtio && <p className="text-xs text-amber-600 dark:text-amber-300">Installiere vorher in Windows die Treiber von der virtio-CD (virtio-win-guest-tools), sonst startet es nicht.</p>}
        </div>}
        {plugged.length > 0 && <div>
          <span className="mb-1.5 flex items-center gap-1 text-[13px] font-medium text-muted"><Usb className="size-3.5" />USB-Geräte des Servers an die VM geben</span>
          <div className="space-y-1.5">{plugged.map((u) => (
            <label key={u.id} className="flex items-center gap-2.5 text-sm"><input type="checkbox" className="size-4 accent-[var(--color-accent)]" checked={usb.some((x) => x.id === u.id)} onChange={(e) => set({ usb: e.target.checked ? [...usb, u] : usb.filter((x) => x.id !== u.id) })} />
              <span className="min-w-0 flex-1 truncate" data-no-i18n>{u.name || u.id}</span>{!(info.usb ?? []).some((x) => x.id === u.id) && <span className="text-xs text-muted">nicht eingesteckt</span>}</label>))}</div>
          <p className="mt-1 text-xs text-muted">Zum Beispiel ein Zigbee- oder Z-Wave-Stick für Home Assistant.</p>
        </div>}
        {info.kvm && v.os !== 'haos' && ((info.gpus ?? []).length > 0 || v.gpu) && <GPUField info={info} value={v.gpu} onChange={(gpu) => set({ gpu })} />}
        </>}
        <div className="flex items-center justify-between gap-3 text-sm"><span>Mit dem Server starten</span><Toggle label="Mit dem Server starten" checked={v.autostart} onChange={(autostart) => set({ autostart })} /></div>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex flex-wrap justify-end gap-2">
          {!vm && <button onClick={onReceive} className="mr-auto text-sm text-[var(--color-accent)]">Von einem anderen Server holen</button>}
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant="primary" loading={busy} onClick={submit}>{vm ? 'Speichern' : 'Anlegen'}</Button>
        </div>
      </div>
    </Modal>
  )
}

function GPUField({ info, value, onChange }: { info: Info; value: GPU | null; onChange: (g: GPU | null) => void }) {
  const [busy, setBusy] = useState(false)
  const gpus = info.gpus ?? []
  const here = gpus.find((g) => g.addr === value?.addr && g.id === value?.id) ?? gpus.find((g) => g.id === value?.id)
  if (!info.iommu && !value) return (
    <div className="flex items-center justify-between gap-3 text-sm"><div><div>Grafikkarte des Servers</div><div className="text-xs text-muted">Damit eine VM sie bekommen kann, muss der Server sie abtrennen dürfen. Dafür im BIOS/UEFI „VT-d“ bzw. „IOMMU“ einschalten, dann hier.</div></div>
      <Button size="sm" loading={busy} onClick={async () => { setBusy(true); try { await put('/vms/iommu', {}); toast('success', 'Vorbereitet', 'Gilt ab dem nächsten Neustart des Servers.') } catch (e) { toast('error', 'VMs', (e as Error).message) } finally { setBusy(false) } }}>Einschalten</Button></div>
  )
  return (
    <label className="block text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Grafikkarte des Servers</span>
      <select value={here?.addr ?? (value ? 'gone' : '')} onChange={(e) => { const g = gpus.find((x) => x.addr === e.target.value); onChange(g ? { addr: g.addr, id: g.id, name: g.name } : null) }} className="h-11 w-full rounded-xl border border-line bg-chip px-3">
        <option value="">Keine</option>
        {value && !here && <option value="gone">{value.name} (nicht eingebaut)</option>}
        {gpus.map((g) => <option key={g.addr} value={g.addr} disabled={!g.ok}>{g.name}</option>)}
      </select>
      {gpus.filter((g) => !g.ok).map((g) => <span key={g.addr} className="mt-1 block text-xs text-muted"><span data-no-i18n>{g.name}</span>: <span>{g.why}</span></span>)}
      {value && <span className="mt-1 block text-xs text-muted">Solange die VM läuft, gehört ihr die Karte allein. Apps wie Jellyfin können sie dann nicht benutzen.</span>}
      {value && here?.primary && <span className="mt-1 block text-xs text-amber-600 dark:text-amber-300">An dieser Karte hängt der Bildschirm des Servers. Er bleibt schwarz, solange die VM läuft; aspectraOS im Browser geht weiter.</span>}
    </label>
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
  const live = vm?.state === 'running' || vm?.state === 'paused'
  const act = async (action: 'create' | 'apply' | 'delete', n: string) => {
    if (!vm) return
    if (action === 'apply' && !(await ask({ title: `Zu „${n}“ zurückkehren?`, body: `${vm.name} wird auf diesen Stand zurückgesetzt. Was seitdem in der VM passiert ist, geht verloren (andere Snapshots bleiben).`, action: 'Zurückkehren', danger: true }))) return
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
        <p className="text-muted">Ein Snapshot hält den Stand der VM fest, etwa vor einem Update im Gast-System. Er liegt in der VM-Festplatte selbst und ersetzt keine Sicherung (Einstellungen → Sicherungen).</p>
        {live && <p className="rounded-xl bg-chip px-3 py-2.5 text-muted">Die VM läuft: Der Snapshot enthält auch ihren Arbeitsspeicher. Sie steht dabei kurz still, je nach RAM einige Sekunden bis Minuten.</p>}
        {vm.snapshots?.length ? (
          <div className="overflow-hidden rounded-2xl border border-line">
            {[...vm.snapshots].reverse().map((x) => (
              <div key={x.name} className="flex items-center gap-2 border-b border-line px-4 py-3 last:border-0">
                <div className="min-w-0 flex-1"><div className="truncate">{x.name}</div><div className="text-xs text-muted">{dateTime(x.created)}{x.live && <span> · im Betrieb</span>}</div></div>
                <Button size="sm" variant="ghost" disabled={!!busy} loading={busy === 'apply' + x.name} onClick={() => act('apply', x.name)} aria-label="Zurückkehren" title="Zurückkehren"><RotateCcw className="size-4" /><span className="hidden sm:inline">Zurückkehren</span></Button>
                <Button size="sm" variant="ghost" className="text-red-500" disabled={!!busy} loading={busy === 'delete' + x.name} onClick={() => act('delete', x.name)} aria-label="Löschen" title="Löschen"><Trash2 className="size-4" /></Button>
              </div>
            ))}
          </div>
        ) : <p className="rounded-2xl bg-chip p-4 text-muted">Noch kein Snapshot.</p>}
        <div className="flex items-end gap-2">
          <div className="flex-1"><Input label="Neuer Snapshot" value={name} maxLength={40} onChange={(e) => setName(e.target.value)} /></div>
          <Button variant="primary" disabled={!name.trim() || !!busy} loading={busy === 'create' + name} onClick={() => act('create', name.trim())}><Plus className="size-4" />Anlegen</Button>
        </div>
        <ErrorNote>{err}</ErrorNote>
      </div>}
    </Modal>
  )
}

function LogModal({ vm, onClose }: { vm: VMStatus | null; onClose: () => void }) {
  const [log, setLog] = useState<string | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => { if (vm) { setLog(null); setErr(''); get<{ log: string }>(`/vms/${vm.id}/log`).then((x) => setLog(x.log)).catch((e) => setErr(e.message)) } }, [vm?.id]) // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Modal open={!!vm} onClose={onClose} title={vm ? `Protokoll von ${vm.name}` : ''} wide>
      {err ? <ErrorNote>{err}</ErrorNote> : log === null ? <Spinner /> : log.trim() ? <pre className="scroll-thin max-h-[60dvh] overflow-auto whitespace-pre-wrap break-words rounded-2xl bg-chip p-4 font-mono text-xs">{log}</pre> : <p className="text-sm text-muted">Noch keine Einträge.</p>}
    </Modal>
  )
}

function CloneModal({ vm, onClose }: { vm: VMStatus | null; onClose: () => void }) {
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => { if (vm) { setName((vm.name + ' 2').slice(0, 40)); setErr('') } }, [vm?.id]) // eslint-disable-line react-hooks/exhaustive-deps
  const on = vm?.state === 'running' || vm?.state === 'paused'
  return (
    <Modal open={!!vm} onClose={onClose} title={vm ? `${vm.name} klonen` : ''}>
      <form className="space-y-4 text-sm" onSubmit={async (e) => { e.preventDefault(); setBusy(true); setErr(''); try { trackJob(await post<Job>(`/vms/${vm!.id}/clone`, { name: name.trim() })); onClose() } catch (x) { setErr((x as Error).message) } finally { setBusy(false) } }}>
        <p className="text-muted">Die Kopie bekommt eine eigene MAC-Adresse und damit eine eigene IP. Snapshots werden nicht mitkopiert.</p>
        {on && <ErrorNote>Zum Klonen muss die VM aus sein.</ErrorNote>}
        <Input label="Name der Kopie" value={name} maxLength={40} onChange={(e) => setName(e.target.value)} />
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button type="submit" variant="primary" loading={busy} disabled={on || !name.trim()}>Klonen</Button></div>
      </form>
    </Modal>
  )
}
