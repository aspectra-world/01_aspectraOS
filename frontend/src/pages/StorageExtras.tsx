// Settings → Speicher (disk health, network shares) and Settings → USV.
import { BatteryCharging, BatteryWarning, FolderOpen, Plus, RefreshCw, Trash2, Zap } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, post, put, type Job } from '../lib/api'
import { toast, trackJob, useLive } from '../lib/live'
import { NovaEmpty } from '../components/Nova'
import { Badge, Button, cx, ErrorNote, Input, Section, Spinner, Toggle } from '../components/ui'
import { LOC } from '../lib/i18n'

// ---------- disk health (SMART) ----------

export type Health = { disk: string; model: string; kind: string; state: 'ok' | 'warning' | 'failing' | 'unsupported'; reasons: string[]; temperature?: number; powerOnHours?: number; wear?: number; checked: number }

export function useSmart() {
  const [d, setD] = useState<{ disks: Health[]; installed: boolean; managed: boolean } | null>(null)
  const load = (refresh = false) => get<{ disks: Health[]; installed: boolean; managed: boolean }>(`/storage/smart${refresh ? '?refresh=1' : ''}`).then(setD).catch(() => setD({ disks: [], installed: false, managed: false }))
  useEffect(() => { load() }, [])
  return { data: d, reload: load }
}

export function HealthBadge({ h }: { h?: Health }) {
  if (!h || h.state === 'unsupported') return null
  const tone = h.state === 'ok' ? 'ok' : h.state === 'warning' ? 'warn' : 'bad'
  const label = h.state === 'ok' ? 'gesund' : h.state === 'warning' ? 'Warnung' : 'fällt aus'
  return <span title={h.reasons.join('\n')}><Badge tone={tone}>{label}</Badge></span>
}

export function HealthLine({ h }: { h?: Health }) {
  if (!h) return null
  const bits = [h.temperature != null && `${h.temperature} °C`, h.powerOnHours != null && `${Math.round(h.powerOnHours / 24).toLocaleString(LOC)} Tage in Betrieb`, h.wear != null && `${h.wear} % abgenutzt`].filter(Boolean)
  return (
    <>
      {bits.length > 0 && <div className="text-xs text-muted">{bits.join(' · ')}</div>}
      {h.state !== 'ok' && h.reasons.length > 0 && <div className={cx('text-xs', h.state === 'failing' ? 'text-red-500' : h.state === 'warning' ? 'text-amber-500' : 'text-muted')}>{h.reasons.join(' · ')}</div>}
    </>
  )
}

export function SmartFooter({ data, reload }: { data: { installed: boolean; managed: boolean } | null; reload: (r?: boolean) => void }) {
  const [busy, setBusy] = useState(false)
  if (!data) return null
  if (!data.installed) return data.managed
    ? <p className="text-xs text-muted">Für die Gesundheit der Festplatten fehlt smartmontools. <button className="text-[var(--color-accent)]" onClick={async () => trackJob(await post<Job>('/system/packages/smart'))}>Installieren</button></p>
    : null
  return <button className="inline-flex items-center gap-1 text-xs text-muted hover:text-[var(--fg)]" onClick={async () => { setBusy(true); await reload(true); setBusy(false) }}>
    <RefreshCw className={cx('size-3.5', busy && 'animate-spin')} />Gesundheit jetzt prüfen (sonst alle 6 Stunden, mit Meldung bei Problemen)</button>
}

// ---------- network shares ----------

type Share = { id: string; name: string; path: string; smb: boolean; nfs: boolean; readOnly: boolean; users: string[]; guest: boolean; timeMachine: boolean; nfsClients: string }
type SharesResp = { shares: Share[]; status: { installed: boolean; smb: boolean; nfs: boolean }; folders: string[]; users: string[]; hostname: string; managed: boolean }

export function SharesSection() {
  const [d, setD] = useState<SharesResp | null>(null)
  const [list, setList] = useState<Share[]>([])
  const [saved, setSaved] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const jobVersion = useLive((x) => x.jobVersion)
  const load = () => get<SharesResp>('/shares').then((x) => { setD(x); setList(x.shares); setSaved(JSON.stringify(x.shares)) }).catch((e) => setErr(e.message))
  useEffect(() => { load() }, [jobVersion])
  if (!d) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const set = (i: number, p: Partial<Share>) => setList(list.map((x, j) => (j === i ? { ...x, ...p } : x)))
  const dirty = JSON.stringify(list) !== saved
  const host = d.hostname || 'aspectra'
  const subnet = '192.168.1.0/24'
  return (
    <Section title="Freigaben im Netzwerk" action={d.status.installed ? <Button size="sm" variant="ghost" onClick={() => setList([...list, { id: '', name: '', path: d.folders[0] ?? '', smb: true, nfs: false, readOnly: false, users: [], guest: false, timeMachine: false, nfsClients: subnet }])}><Plus className="size-4" />Freigabe</Button> : undefined}>
      {!d.status.installed ? (
        <div className="rounded-2xl bg-chip p-4 text-sm">
          <p className="text-muted">Für Freigaben (SMB/NFS) fehlen Samba und NFS. Neue Installationen haben sie schon.</p>
          {d.managed && <Button size="sm" className="mt-2" onClick={async () => trackJob(await post<Job>('/system/packages/shares'))}>Samba und NFS installieren</Button>}
        </div>
      ) : (
        <>
          <p className="text-sm text-muted">Ordner auf den Festplatten für Windows, Mac, Handys (SMB) und Linux (NFS). Anmelden mit dem aspectraOS-Benutzernamen und Passwort – wer sich nach dem Einrichten einmal neu bei aspectraOS anmeldet, kann es sofort nutzen.
            {(d.status.smb || d.status.nfs) && <> Erreichbar als <code className="font-mono text-[var(--fg)]">\\{host}\…</code> bzw. <code className="font-mono text-[var(--fg)]">smb://{host}.local/…</code>.</>}</p>
          {list.length === 0 && <div className="rounded-2xl bg-chip"><NovaEmpty pose="point" title="Noch keine Freigabe">Formatiere zuerst eine Festplatte oder nutze den Ordner auf dem Systemlaufwerk.</NovaEmpty></div>}
          {list.map((x, i) => (
            <div key={i} className="space-y-3 rounded-2xl bg-chip p-4 text-sm">
              <div className="flex items-center gap-2">
                <FolderOpen className="size-4 text-muted" />
                <input value={x.name} onChange={(e) => set(i, { name: e.target.value.replace(/[^A-Za-z0-9_-]/g, '') })} maxLength={32} placeholder="Name, z. B. Familie" aria-label="Name" className="min-w-0 flex-1 bg-transparent font-medium outline-none" />
                <button aria-label="Entfernen" className="text-muted hover:text-red-500" onClick={() => setList(list.filter((_, j) => j !== i))}><Trash2 className="size-4" /></button>
              </div>
              <label className="block"><span className="mb-1.5 block text-[13px] font-medium text-muted">Ordner</span>
                <div className="flex gap-2">
                  <select value={d.folders.find((f) => x.path === f || x.path.startsWith(f + '/')) ?? ''} onChange={(e) => set(i, { path: e.target.value + (x.name ? '/' + x.name : '') })} className="h-10 rounded-xl border border-line bg-[var(--glass)] px-2" aria-label="Laufwerk">
                    {d.folders.map((f) => <option key={f} value={f}>{f.startsWith('/mnt/aspectra/') ? `Platte ${f.split('/').pop()}` : 'Systemlaufwerk'}</option>)}
                  </select>
                  <input value={x.path} onChange={(e) => set(i, { path: e.target.value })} aria-label="Pfad" className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-[var(--glass)] px-3 font-mono text-xs" />
                </div></label>
              <div className="flex flex-wrap gap-x-5 gap-y-2">
                <label className="flex items-center gap-2"><Toggle label="SMB" checked={x.smb} onChange={(v) => set(i, { smb: v })} />SMB (Windows, Mac, Handy)</label>
                <label className="flex items-center gap-2"><Toggle label="NFS" checked={x.nfs} onChange={(v) => set(i, { nfs: v })} />NFS (Linux)</label>
                <label className="flex items-center gap-2"><Toggle label="Nur lesen" checked={x.readOnly} onChange={(v) => set(i, { readOnly: v, timeMachine: v ? false : x.timeMachine })} />Nur lesen</label>
                {x.smb && <label className="flex items-center gap-2"><Toggle label="Gäste" checked={x.guest} onChange={(v) => set(i, { guest: v, readOnly: v || x.readOnly })} />Ohne Anmeldung (nur lesen)</label>}
                {x.smb && !x.readOnly && <label className="flex items-center gap-2"><Toggle label="Time Machine" checked={x.timeMachine} onChange={(v) => set(i, { timeMachine: v })} />Time-Machine-Ziel</label>}
              </div>
              {!x.guest && (
                <div className="space-y-1.5"><div className="text-[13px] font-medium text-muted">Wer darf zugreifen</div>
                  <div className="flex flex-wrap gap-2">
                    <button onClick={() => set(i, { users: [] })} className={cx('rounded-full border px-3 py-1', x.users.length === 0 ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>Alle</button>
                    {d.users.map((u) => { const on = x.users.includes(u); return <button key={u} onClick={() => set(i, { users: on ? x.users.filter((y) => y !== u) : [...x.users, u] })} className={cx('rounded-full border px-3 py-1', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{u}</button> })}
                  </div></div>
              )}
              {x.nfs && <Input label="NFS: erlaubtes Netz" value={x.nfsClients} onChange={(e) => set(i, { nfsClients: e.target.value })} placeholder="192.168.1.0/24" hint="NFS hat keine Anmeldung – nur Geräte aus diesem Netz dürfen zugreifen." />}
            </div>
          ))}
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
            <span>SMB {d.status.smb ? 'läuft' : 'aus'} · NFS {d.status.nfs ? 'läuft' : 'aus'}</span>
            <Button variant="primary" loading={busy} disabled={!dirty} onClick={async () => {
              setBusy(true); setErr('')
              try { const r = await put<{ shares: Share[] }>('/shares', list); setList(r.shares); setSaved(JSON.stringify(r.shares)); toast('success', 'Freigaben gespeichert'); load() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
            }}>Speichern</Button>
          </div>
          <ErrorNote>{err}</ErrorNote>
        </>
      )}
    </Section>
  )
}

// ---------- UPS ----------

type UPSConfig = { mode: 'off' | 'usb' | 'remote'; driver: string; host: string; port: number; name: string; afterMinutes: number; minRuntime: number; hosts: string[] }
type UPSStatus = { configured: boolean; reachable: boolean; error?: string; status: string; raw: string; charge?: number; runtime?: number; load?: number; model: string; since: number; shuttingDown: boolean; inputVoltage?: number }
type UPSResp = { config: UPSConfig; status: UPSStatus; installed: boolean; drivers: string[]; managed: boolean }

export function UPSSettings() {
  const [d, setD] = useState<UPSResp | null>(null)
  const [c, setC] = useState<UPSConfig | null>(null)
  const [hosts, setHosts] = useState<{ id: string; name: string }[]>([])
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const jobVersion = useLive((x) => x.jobVersion)
  const load = () => get<UPSResp>('/ups').then((x) => { setD(x); setC((cur) => cur ?? x.config) }).catch((e) => setErr(e.message))
  useEffect(() => { load(); get<{ id: string; name: string }[]>('/docker/hosts').then(setHosts).catch(() => {}) }, [jobVersion]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { const t = setInterval(load, 5000); return () => clearInterval(t) }, []) // eslint-disable-line react-hooks/exhaustive-deps
  if (!d || !c) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const st = d.status
  const Icon = st.status === 'online' ? BatteryCharging : st.status === 'unknown' ? Zap : BatteryWarning
  return (
    <div className="max-w-2xl space-y-8">
      <p className="text-sm text-muted">Mit einer USV (unterbrechungsfreien Stromversorgung) fährt aspectraOS bei einem Stromausfall rechtzeitig und sauber herunter – auf Wunsch auch deine Docker-Hosts.</p>
      {!d.installed && d.managed && (
        <div className="rounded-2xl bg-chip p-4 text-sm"><p className="text-muted">Dafür fehlt NUT (Network UPS Tools).</p>
          <Button size="sm" className="mt-2" onClick={async () => trackJob(await post<Job>('/system/packages/ups'))}>NUT installieren</Button></div>
      )}
      {st.configured && (
        <div className={cx('flex items-center gap-4 rounded-2xl p-4', st.status === 'online' ? 'bg-chip' : st.reachable ? 'border border-amber-500/40 bg-amber-500/10' : 'bg-chip')}>
          <Icon className={cx('size-8 shrink-0', st.status === 'online' ? 'text-emerald-500' : st.status === 'unknown' ? 'text-muted' : 'text-amber-500')} />
          <div className="min-w-0 flex-1 text-sm">
            <div className="font-medium">{!st.reachable ? 'USV nicht erreichbar' : st.status === 'online' ? 'Am Netz' : st.status === 'low' ? 'Batterie fast leer' : st.status === 'battery' ? 'Läuft auf Batterie' : `Status ${st.raw}`}{st.shuttingDown && ' – fährt herunter'}</div>
            <div className="text-xs text-muted">{st.reachable ? [st.model, st.charge != null && `Akku ${st.charge} %`, st.runtime != null && `reicht ${Math.round(st.runtime / 60)} min`, st.load != null && `Last ${st.load} %`, st.inputVoltage != null && `${Math.round(st.inputVoltage)} V`].filter(Boolean).join(' · ') : st.error}</div>
          </div>
        </div>
      )}
      <Section title="Verbindung">
        <div className="grid grid-cols-3 gap-2 text-sm">
          {([['off', 'Keine USV', ''], ['usb', 'Per USB an diesem Server', ''], ['remote', 'An einem anderen Gerät', 'NUT-Server, z. B. Synology']] as const).map(([m, l, h]) => (
            <button key={m} onClick={() => setC({ ...c, mode: m })} className={cx('rounded-2xl border p-3 text-left', c.mode === m ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line bg-chip')}>
              <div className="font-medium">{l}</div>{h && <div className="text-xs text-muted">{h}</div>}</button>
          ))}
        </div>
        {c.mode === 'usb' && <label className="block text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Treiber</span>
          <select value={c.driver} onChange={(e) => setC({ ...c, driver: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3">
            {d.drivers.map((x) => <option key={x} value={x}>{x === 'usbhid-ups' ? 'usbhid-ups (APC, Eaton, CyberPower … – meistens richtig)' : x}</option>)}
          </select></label>}
        {c.mode === 'remote' && <div className="grid gap-3 sm:grid-cols-3">
          <Input label="Adresse" value={c.host} onChange={(e) => setC({ ...c, host: e.target.value })} placeholder="192.168.1.5" />
          <Input label="Port" inputMode="numeric" value={String(c.port || 3493)} onChange={(e) => setC({ ...c, port: +e.target.value.replace(/\D/g, '') })} />
          <Input label="Name der USV" value={c.name} onChange={(e) => setC({ ...c, name: e.target.value })} placeholder="ups" hint="Synology: „ups“; dort diese IP als erlaubt eintragen" />
        </div>}
      </Section>
      {c.mode !== 'off' && (
        <Section title="Herunterfahren">
          <div className="grid gap-3 sm:grid-cols-2">
            <Input label="Nach so vielen Minuten auf Batterie" inputMode="numeric" value={String(c.afterMinutes)} onChange={(e) => setC({ ...c, afterMinutes: +e.target.value.replace(/\D/g, '') })} hint="0 = erst wenn der Akku fast leer ist" />
            <Input label="Oder wenn die Restlaufzeit unter (Minuten) fällt" inputMode="numeric" value={String(Math.round(c.minRuntime / 60))} onChange={(e) => setC({ ...c, minRuntime: +e.target.value.replace(/\D/g, '') * 60 })} />
          </div>
          {hosts.length > 0 && (
            <div className="space-y-1.5 text-sm"><div className="text-[13px] font-medium text-muted">Docker-Hosts vorher herunterfahren</div>
              <div className="flex flex-wrap gap-2">{hosts.map((h) => { const on = c.hosts.includes(h.id); return <button key={h.id} onClick={() => setC({ ...c, hosts: on ? c.hosts.filter((x) => x !== h.id) : [...c.hosts, h.id] })} className={cx('rounded-full border px-3 py-1', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{h.name}</button> })}</div>
              <p className="text-xs text-muted">Der Agent auf dem Host muss das erlauben: mit <code className="font-mono">-e AGENT_ALLOW_POWEROFF=1</code> starten (ab Agent 0.11.0, nur Hosts mit systemd).</p></div>
          )}
        </Section>
      )}
      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-end"><Button variant="primary" loading={busy} disabled={JSON.stringify(c) === JSON.stringify(d.config)} onClick={async () => {
        setBusy(true); setErr('')
        try { const r = await put<{ config: UPSConfig }>('/ups', c); setC(r.config); toast('success', 'USV gespeichert'); load() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
      }}>Speichern</Button></div>
    </div>
  )
}
