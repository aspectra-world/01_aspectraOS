import { Archive, FileDown, HardDrive, Info, KeyRound, Network, Power, ScrollText, Shield, Trash2, UserPlus, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import { apiSrc, del, get, post, put, type SystemInfo, type User } from '../lib/api'
import { bytes, dateTime, duration, pct } from '../lib/format'
import { toast, useLive } from '../lib/live'
import { navigate, usePath } from '../lib/router'
import type { ShellCtx } from '../components/Shell'
import { Badge, Button, Confirm, cx, ErrorNote, Field, Input, Modal, Progress, Section, Spinner, Tabs } from '../components/ui'

const sections = [
  { id: 'account', label: 'Konto', icon: KeyRound, admin: false },
  { id: 'users', label: 'Benutzer', icon: Users, admin: true },
  { id: 'network', label: 'Netzwerk', icon: Network, admin: true },
  { id: 'storage', label: 'Speicher', icon: HardDrive, admin: true },
  { id: 'backups', label: 'Sicherungen', icon: Archive, admin: true },
  { id: 'system', label: 'System', icon: Info, admin: false },
  { id: 'logs', label: 'Logs & Audit', icon: ScrollText, admin: true },
] as const

export default function SettingsPage({ user, onUserChange }: ShellCtx) {
  const path = usePath()
  const items = sections.filter((s) => !s.admin || user.role === 'admin')
  const current = items.find((s) => s.id === path.split('/')[2]) ?? items[0]
  return (
    <div className="flex flex-col gap-6 md:flex-row">
      <nav className="scroll-thin flex shrink-0 gap-1 overflow-x-auto md:w-52 md:flex-col">
        {items.map((s) => (
          <button key={s.id} onClick={() => navigate('/settings/' + s.id, true)}
            className={cx('flex shrink-0 items-center gap-2.5 rounded-xl px-3 py-2.5 text-sm font-medium transition', current.id === s.id ? 'bg-[var(--fg)] text-[var(--bg)]' : 'text-muted hover:bg-chip hover:text-[var(--fg)]')}>
            <s.icon className="size-4" />{s.label}
          </button>
        ))}
      </nav>
      <div className="min-w-0 flex-1">
        {current.id === 'account' && <Account user={user} onUserChange={onUserChange} />}
        {current.id === 'users' && <UsersSection me={user} />}
        {current.id === 'network' && <NetworkSection />}
        {current.id === 'storage' && <Storage />}
        {current.id === 'backups' && <Backups />}
        {current.id === 'system' && <SystemSection admin={user.role === 'admin'} />}
        {current.id === 'logs' && <Logs />}
      </div>
    </div>
  )
}

function Account({ user }: ShellCtx) {
  const [cur, setCur] = useState('')
  const [n1, setN1] = useState('')
  const [n2, setN2] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <div className="max-w-lg space-y-8">
      <div className="flex items-center gap-4">
        <span className="grid size-16 place-items-center rounded-full bg-gradient-to-br from-violet-400 to-sky-400 text-2xl font-semibold text-white">{user.displayName.slice(0, 1).toUpperCase()}</span>
        <div><div className="text-lg font-semibold">{user.displayName}</div><div className="text-sm text-muted">@{user.username} · {user.role === 'admin' ? 'Administrator' : 'Benutzer'}</div></div>
      </div>
      <Section title="Passwort ändern">
        <form className="space-y-3" onSubmit={async (e) => {
          e.preventDefault(); setBusy(true); setErr('')
          try { await post('/auth/password', { current: cur, new: n1 }); setCur(''); setN1(''); setN2(''); toast('success', 'Passwort geändert', 'Andere Sitzungen wurden abgemeldet.') } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
        }}>
          <Input type="password" placeholder="Aktuelles Passwort" autoComplete="current-password" value={cur} onChange={(e) => setCur(e.target.value)} />
          <Input type="password" placeholder="Neues Passwort (mind. 10 Zeichen)" autoComplete="new-password" value={n1} onChange={(e) => setN1(e.target.value)} />
          <Input type="password" placeholder="Neues Passwort wiederholen" autoComplete="new-password" value={n2} onChange={(e) => setN2(e.target.value)} />
          <ErrorNote>{err}</ErrorNote>
          <Button variant="primary" loading={busy} disabled={!cur || n1.length < 10 || n1 !== n2}>Passwort ändern</Button>
        </form>
      </Section>
    </div>
  )
}

function UsersSection({ me }: { me: User }) {
  const [users, setUsers] = useState<User[] | null>(null)
  const [add, setAdd] = useState(false)
  const [rm, setRm] = useState<User | null>(null)
  const [reset, setReset] = useState<User | null>(null)
  const load = () => get<User[]>('/users').then(setUsers)
  useEffect(() => { load() }, [])
  if (!users) return <Spinner />
  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between"><p className="text-sm text-muted">Administratoren verwalten das System. Benutzer können Apps öffnen und Fotos ansehen.</p><Button onClick={() => setAdd(true)}><UserPlus className="size-4" />Hinzufügen</Button></div>
      <div className="overflow-hidden rounded-2xl border border-line">
        {users.map((u) => (
          <div key={u.id} className="flex flex-wrap items-center gap-3 border-b border-line px-4 py-3 last:border-0">
            <span className="grid size-9 place-items-center rounded-full bg-chip font-semibold">{u.displayName.slice(0, 1).toUpperCase()}</span>
            <div className="min-w-0 flex-1"><div className="font-medium">{u.displayName} {u.id === me.id && <span className="text-xs text-muted">(du)</span>}</div><div className="text-xs text-muted">@{u.username} · seit {dateTime(u.createdAt)}</div></div>
            <select value={u.role} disabled={u.id === me.id} onChange={async (e) => { try { await put(`/users/${u.id}/role`, { role: e.target.value }); load() } catch (er) { toast('error', 'Rolle', (er as Error).message) } }}
              className="h-9 rounded-lg border border-line bg-chip px-2 text-sm"><option value="admin">Administrator</option><option value="user">Benutzer</option></select>
            <Button size="sm" variant="ghost" onClick={() => setReset(u)}>Passwort</Button>
            {u.id !== me.id && <Button size="sm" variant="ghost" onClick={() => setRm(u)}><Trash2 className="size-4" /></Button>}
          </div>
        ))}
      </div>
      <AddUser open={add} onClose={() => setAdd(false)} onDone={() => { setAdd(false); load() }} />
      <ResetPassword user={reset} onClose={() => setReset(null)} />
      <Confirm open={!!rm} onClose={() => setRm(null)} title={`${rm?.displayName} löschen?`} action="Löschen" body="Das Konto und alle Sitzungen werden entfernt." onConfirm={async () => { await del(`/users/${rm!.id}`); load() }} />
    </div>
  )
}

function AddUser({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: () => void }) {
  const [f, setF] = useState({ username: '', displayName: '', password: '', role: 'user' })
  const [err, setErr] = useState('')
  useEffect(() => { if (open) { setF({ username: '', displayName: '', password: '', role: 'user' }); setErr('') } }, [open])
  return (
    <Modal open={open} onClose={onClose} title="Benutzer hinzufügen">
      <form className="space-y-3" onSubmit={async (e) => { e.preventDefault(); try { await post('/users', f); onDone() } catch (er) { setErr((er as Error).message) } }}>
        <Input placeholder="Name" value={f.displayName} onChange={(e) => setF({ ...f, displayName: e.target.value })} />
        <Input placeholder="Benutzername" value={f.username} onChange={(e) => setF({ ...f, username: e.target.value.toLowerCase() })} />
        <Input placeholder="Passwort (mind. 10 Zeichen)" type="password" autoComplete="new-password" value={f.password} onChange={(e) => setF({ ...f, password: e.target.value })} />
        <select value={f.role} onChange={(e) => setF({ ...f, role: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-sm"><option value="user">Benutzer</option><option value="admin">Administrator</option></select>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" disabled={!f.username || f.password.length < 10}>Hinzufügen</Button></div>
      </form>
    </Modal>
  )
}

function ResetPassword({ user, onClose }: { user: User | null; onClose: () => void }) {
  const [p, setP] = useState('')
  const [err, setErr] = useState('')
  useEffect(() => { setP(''); setErr('') }, [user])
  return (
    <Modal open={!!user} onClose={onClose} title={`Passwort für ${user?.displayName} setzen`}>
      <form className="space-y-3" onSubmit={async (e) => { e.preventDefault(); try { await put(`/users/${user!.id}/password`, { password: p }); toast('success', 'Passwort gesetzt'); onClose() } catch (er) { setErr((er as Error).message) } }}>
        <Input type="password" placeholder="Neues Passwort" autoComplete="new-password" value={p} onChange={(e) => setP(e.target.value)} />
        <p className="text-xs text-muted">Alle Sitzungen dieses Benutzers werden beendet.</p>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" disabled={p.length < 10}>Speichern</Button></div>
      </form>
    </Modal>
  )
}

type NetState = { config: { mode: 'dhcp' | 'static'; address?: string; gateway?: string; dns?: string[] }; interfaces: { name: string; mac: string; up: boolean; addrs: string[] }[]; hostname: string; managed: boolean }

function NetworkSection() {
  const [n, setN] = useState<NetState | null>(null)
  const [hostname, setHostname] = useState('')
  const [mode, setMode] = useState<'dhcp' | 'static'>('dhcp')
  const [addr, setAddr] = useState('')
  const [gw, setGw] = useState('')
  const [dns, setDns] = useState('')
  const [confirm, setConfirm] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => {
    get<NetState>('/system/network').then((r) => {
      setN(r); setHostname(r.hostname); setMode(r.config.mode); setAddr(r.config.address ?? ''); setGw(r.config.gateway ?? ''); setDns((r.config.dns ?? []).join(', '))
    }).catch((e) => setErr(e.message))
  }, [])
  if (!n) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  return (
    <div className="max-w-xl space-y-8">
      {!n.managed && <ErrorNote>Entwicklungsmodus: Netzwerk- und Hostname-Änderungen sind nur auf einem installierten aspectraOS möglich.</ErrorNote>}
      <Section title="Schnittstellen">
        <div className="overflow-hidden rounded-2xl border border-line">
          {n.interfaces.map((i) => (
            <div key={i.name} className="flex items-center justify-between gap-3 border-b border-line px-4 py-3 text-sm last:border-0">
              <div><div className="font-medium">{i.name}</div><div className="font-mono text-xs text-muted">{i.mac}</div></div>
              <div className="text-right"><Badge tone={i.up ? 'ok' : 'neutral'}>{i.up ? 'verbunden' : 'getrennt'}</Badge><div className="mt-1 font-mono text-xs text-muted">{i.addrs.join(', ')}</div></div>
            </div>
          ))}
        </div>
      </Section>
      <Section title="Hostname">
        <form className="flex gap-2" onSubmit={async (e) => { e.preventDefault(); try { await put('/system/hostname', { hostname }); toast('success', 'Hostname geändert', `Erreichbar unter ${hostname}.local (sofern mDNS im Netz funktioniert)`) } catch (er) { toast('error', 'Hostname', (er as Error).message) } }}>
          <Input value={hostname} onChange={(e) => setHostname(e.target.value.toLowerCase())} />
          <Button className="h-11" disabled={hostname === n.hostname}>Speichern</Button>
        </form>
      </Section>
      <Section title="IPv4-Konfiguration">
        <div className="space-y-3">
          <Tabs value={mode} onChange={setMode} items={[{ id: 'dhcp', label: 'Automatisch (DHCP)' }, { id: 'static', label: 'Statisch' }]} />
          {mode === 'static' && (
            <div className="grid gap-3 sm:grid-cols-2">
              <Input label="Adresse/Präfix" placeholder="192.168.1.20/24" value={addr} onChange={(e) => setAddr(e.target.value)} />
              <Input label="Gateway" placeholder="192.168.1.1" value={gw} onChange={(e) => setGw(e.target.value)} />
              <Input label="DNS-Server" placeholder="192.168.1.1, 1.1.1.1" value={dns} onChange={(e) => setDns(e.target.value)} className="sm:col-span-2" />
            </div>
          )}
          <Button variant="primary" onClick={() => setConfirm(true)}>Übernehmen</Button>
        </div>
      </Section>
      <Confirm open={confirm} onClose={() => setConfirm(false)} title="Netzwerk ändern?" action="Übernehmen"
        body={mode === 'static' ? `Der Server wechselt auf ${addr}. Die Verbindung zu dieser Seite bricht ab – öffne danach http://${addr.split('/')[0]}. Bei Fehlkonfiguration ist der Server nur noch an der lokalen Konsole erreichbar.` : 'Der Server bezieht seine Adresse per DHCP. Die IP-Adresse kann sich dadurch ändern.'}
        onConfirm={() => put('/system/network', { mode, address: addr, gateway: gw, dns: dns.split(/[,\s]+/).filter(Boolean), confirm: true })} />
    </div>
  )
}

type Disk = { name: string; model: string; size: number; type: string; mountpoint: string; fstype: string; fsUsed: number; fsSize: number; children?: Disk[] }

function Storage() {
  const [disks, setDisks] = useState<Disk[] | null>(null)
  const [err, setErr] = useState('')
  const s = useLive((x) => x.stats)
  useEffect(() => { get<Disk[]>('/system/disks').then(setDisks).catch((e) => setErr(e.message)) }, [])
  const flat = (d: Disk, depth = 0): React.ReactNode[] => [
    <div key={d.name} className="flex items-center gap-3 border-b border-line px-4 py-3 text-sm last:border-0" style={{ paddingLeft: 16 + depth * 20 }}>
      <HardDrive className="size-4 shrink-0 text-muted" />
      <div className="min-w-0 flex-1"><div className="font-medium">{d.name} {d.model && <span className="text-muted">· {d.model}</span>}</div>
        <div className="text-xs text-muted">{d.type} · {bytes(d.size)}{d.fstype && ` · ${d.fstype}`}{d.mountpoint && ` · ${d.mountpoint}`}</div>
        {d.fsSize > 0 && <div className="mt-2 max-w-xs"><Progress value={pct(d.fsUsed, d.fsSize)} /></div>}</div>
      {d.fsSize > 0 && <span className="text-xs text-muted">{bytes(d.fsUsed)} / {bytes(d.fsSize)}</span>}
    </div>,
    ...(d.children ?? []).flatMap((c) => flat(c, depth + 1)),
  ]
  return (
    <div className="space-y-8">
      {s && (
        <Section title="Datenspeicher">
          <div className="rounded-2xl bg-chip p-5">
            <div className="flex items-end justify-between"><div className="text-2xl font-semibold">{bytes(s.diskUsed)}</div><div className="text-sm text-muted">von {bytes(s.diskTotal)} · {bytes(s.diskTotal - s.diskUsed)} frei</div></div>
            <div className="mt-3"><Progress value={pct(s.diskUsed, s.diskTotal)} tone={pct(s.diskUsed, s.diskTotal) > 90 ? 'bad' : 'accent'} /></div>
          </div>
        </Section>
      )}
      <Section title="Laufwerke">
        {err ? <ErrorNote>{err}</ErrorNote> : !disks ? <Spinner /> : <div className="overflow-hidden rounded-2xl border border-line">{disks.flatMap((d) => flat(d))}</div>}
      </Section>
    </div>
  )
}

function SystemSection({ admin }: { admin: boolean }) {
  const [info, setInfo] = useState<SystemInfo | null>(null)
  const [power, setPower] = useState<'reboot' | 'poweroff' | null>(null)
  const s = useLive((x) => x.stats)
  useEffect(() => { get<SystemInfo>('/system/info').then(setInfo) }, [])
  if (!info) return <Spinner />
  return (
    <div className="max-w-2xl space-y-8">
      <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4">
        <Field label="aspectraOS">{info.version}</Field>
        <Field label="Hostname">{info.hostname}</Field>
        <Field label="IP-Adressen"><span className="font-mono">{info.ips.join(', ') || '–'}</span></Field>
        <Field label="Betriebssystem">{info.os}</Field>
        <Field label="Kernel">{info.kernel}</Field>
        <Field label="Prozessor">{info.cpuModel || info.arch} · {info.cpuCores} Kerne</Field>
        {s && <Field label="Arbeitsspeicher">{bytes(s.memTotal)}</Field>}
        {s && <Field label="Laufzeit">{duration(s.uptime)}</Field>}
        {info.timezone && <Field label="Zeitzone">{info.timezone}</Field>}
        <Field label="Modus">{info.managed ? 'Installiertes System' : <Badge tone="warn">Entwicklung</Badge>}</Field>
      </div>
      {admin && (
        <Section title="Energie">
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => setPower('reboot')}><Power className="size-4" />Neu starten</Button>
            <Button variant="danger" onClick={() => setPower('poweroff')}><Power className="size-4" />Herunterfahren</Button>
          </div>
        </Section>
      )}
      <Confirm open={!!power} onClose={() => setPower(null)} title={power === 'reboot' ? 'Server neu starten?' : 'Server herunterfahren?'} action={power === 'reboot' ? 'Neu starten' : 'Herunterfahren'}
        body={power === 'reboot' ? 'Alle Apps sind während des Neustarts für etwa eine Minute nicht erreichbar.' : 'Alle Apps werden beendet. Der Server muss danach am Gerät wieder eingeschaltet werden.'}
        onConfirm={async () => { await post('/system/power', { action: power, confirm: power }); toast('success', power === 'reboot' ? 'Neustart eingeleitet' : 'Wird heruntergefahren') }} />
    </div>
  )
}

type AuditEntry = { id: number; ts: number; user: string; action: string; target: string; result: string; detail: string }

function Logs() {
  const [tab, setTab] = useState<'audit' | 'aspectrad' | 'docker'>('audit')
  const [audit, setAudit] = useState<AuditEntry[] | null>(null)
  const [log, setLog] = useState<string | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    setErr(''); setLog(null)
    if (tab === 'audit') get<AuditEntry[]>('/system/audit').then(setAudit).catch((e) => setErr(e.message))
    else get<{ log: string }>(`/system/logs?unit=${tab}&lines=500`).then((r) => setLog(r.log)).catch((e) => setErr(e.message))
  }, [tab])
  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-2">
        <Tabs value={tab} onChange={setTab} items={[{ id: 'audit', label: 'Audit' }, { id: 'aspectrad', label: 'aspectrad' }, { id: 'docker', label: 'Docker' }]} />
        {tab !== 'audit' && <a href={`/api/system/logs?unit=${tab}&lines=2000&download=1`}><Button size="sm" variant="ghost"><FileDown className="size-3.5" />Herunterladen</Button></a>}
      </div>
      <ErrorNote>{err}</ErrorNote>
      {tab === 'audit' && audit && (
        <div className="overflow-hidden rounded-2xl border border-line text-sm">
          {audit.map((a) => (
            <div key={a.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line px-4 py-2.5 last:border-0">
              <Shield className={cx('size-4', a.result === 'ok' ? 'text-emerald-400' : 'text-red-400')} />
              <span className="font-mono text-xs">{a.action}</span><span className="truncate text-muted">{a.target}</span>
              <span className="ml-auto text-xs text-muted">{a.user} · {dateTime(a.ts)}</span>
              {a.result !== 'ok' && <div className="w-full text-xs text-red-400">{a.detail}</div>}
            </div>
          ))}
        </div>
      )}
      {tab !== 'audit' && log !== null && <pre className="scroll-thin max-h-[60vh] overflow-auto rounded-2xl bg-black/80 p-4 text-[11.5px] leading-relaxed text-zinc-200">{log || 'Keine Einträge'}</pre>}
    </div>
  )
}

type BackupEntry = { app: string; name: string; version: string; createdAt: number; hasData: boolean; size: number }

function Backups() {
  const [data, setData] = useState<{ backups: BackupEntry[]; freeBytes: number } | null>(null)
  const [rm, setRm] = useState<BackupEntry | null>(null)
  const [err, setErr] = useState('')
  const load = () => get<{ backups: BackupEntry[]; freeBytes: number }>('/backups').then(setData).catch((e) => setErr(e.message))
  useEffect(() => { load() }, [])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <Spinner />
  const total = data.backups.reduce((a, b) => a + b.size, 0)
  return (
    <div className="space-y-6">
      <p className="max-w-2xl text-sm text-muted">Vor jedem App-Update sichert aspectraOS Compose-Konfiguration, Umgebung und Image-Digests. Bei kritischen Apps kann zusätzlich der Datenordner kopiert werden. Pro App bleiben die letzten 5 Sicherungen erhalten. Zeitgesteuerte Sicherungen auf externe Ziele sind noch nicht verfügbar.</p>
      <div className="grid grid-cols-2 gap-3 sm:max-w-md">
        <div className="rounded-2xl bg-chip p-4"><div className="text-xs text-muted">Sicherungen</div><div className="mt-1 text-xl font-semibold">{data.backups.length}</div></div>
        <div className="rounded-2xl bg-chip p-4"><div className="text-xs text-muted">Belegt</div><div className="mt-1 text-xl font-semibold">{bytes(total)}</div></div>
      </div>
      {data.backups.length === 0 ? <p className="text-sm text-muted">Noch keine Sicherungen – sie entstehen beim ersten App-Update.</p> : (
        <div className="overflow-hidden rounded-2xl border border-line">
          {data.backups.map((b) => (
            <div key={b.app + b.name} className="flex items-center gap-3 border-b border-line px-4 py-3 text-sm last:border-0">
              <img src={apiSrc(`/apps/${b.app}/icon`)} alt="" className="size-9 rounded-lg" />
              <div className="min-w-0 flex-1">
                <div className="font-medium">{b.app} <span className="text-muted">v{b.version || '?'}</span></div>
                <div className="text-xs text-muted">{dateTime(b.createdAt)} · {bytes(b.size)} · {b.hasData ? 'Konfiguration + Daten' : 'Konfiguration'}</div>
              </div>
              <Button size="sm" variant="ghost" onClick={() => setRm(b)}><Trash2 className="size-4" /></Button>
            </div>
          ))}
        </div>
      )}
      <Confirm open={!!rm} onClose={() => setRm(null)} title="Sicherung löschen?" action="Löschen" body={`Die Sicherung von ${rm?.app} vom ${rm ? dateTime(rm.createdAt) : ''} wird endgültig gelöscht.`}
        onConfirm={async () => { await del(`/backups/${rm!.app}/${rm!.name}`, { confirm: rm!.name }); load() }} />
    </div>
  )
}
