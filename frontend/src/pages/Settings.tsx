import { Arrays } from './StorageArrays'
import { Search as SearchIcon, Activity, Archive, House as HouseIcon, BatteryCharging, Bell, CalendarDays, DoorOpen, FileDown, Globe, Workflow, HardDrive, ImagePlus, Info, KeyRound, Network, Palette, Power, ScrollText, Shield, Trash2, UserPlus, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import { apiSrc, del, get, post, put, type Job, type SystemInfo, type User } from '../lib/api'
import { bytes, dateTime, duration, pct } from '../lib/format'
import { toast, trackJob, useLive } from '../lib/live'
import { navigate, usePath } from '../lib/router'
import type { ShellCtx } from '../components/Shell'
import { Badge, Button, Confirm, cx, ErrorNote, Field, Input, Modal, Progress, Section, Spinner, Tabs, Toggle } from '../components/ui'
import { Avatar, AvatarControls } from '../components/Avatar'
import { WallpaperThumb } from '../components/wallpaper/Wallpaper'
import { DOCK_APPS } from '../components/Dock'
import { SETTINGS_GROUPS, searchWords } from '../lib/settingsIndex'
import { isReady, useAccess } from '../lib/access'
import { HttpsSettings } from './HttpsSettings'
import { AccessSettings } from './AccessSettings'
import { NotifySettings } from './NotifySettings'
import { ResticBackups } from './BackupSettings'
import { BoardSettings } from './BoardSettings'
import { HouseholdSettings } from './HouseholdSettings'
import { AccountSecurity, GuestSettings } from './SecuritySettings'
import { CleanupSection, HistorySection } from './HistoryView'
import { HealthBadge, HealthLine, SharesSection, SmartFooter, UPSSettings, useSmart } from './StorageExtras'
import { ask } from '../components/Ask'
import { AutomationSettings } from './AutomationSettings'
import { RemoteSettings } from './RemoteSettings'
import { PushSettings } from '../components/PushSettings'
import { LANG, setLang, type Lang } from '../lib/i18n'
import { accentColor, accents, removeWallpaper, updatePrefs, uploadWallpaper, usePrefs, wallpapers, type Prefs } from '../lib/prefs'

const sections = [
  { id: 'account', label: 'Konto', icon: KeyRound, admin: false },
  { id: 'personalization', label: 'Personalisierung', icon: Palette, admin: false },
  { id: 'users', label: 'Benutzer', icon: Users, admin: true },
  { id: 'access', label: 'Apps & Freigaben', icon: Shield, admin: true },
  { id: 'guests', label: 'Gastzugang', icon: DoorOpen, admin: true },
  { id: 'notify', label: 'Benachrichtigungen', icon: Bell, admin: true },
  { id: 'automations', label: 'Automationen', icon: Workflow, admin: true },
  { id: 'board', label: 'Kalender & Dienste', icon: CalendarDays, admin: true },
  { id: 'home', label: 'Zuhause', icon: HouseIcon, admin: true },
  { id: 'network', label: 'Netzwerk', icon: Network, admin: true },
  { id: 'remote', label: 'Fernzugriff', icon: Globe, admin: true },
  { id: 'storage', label: 'Speicher', icon: HardDrive, admin: true },
  { id: 'ups', label: 'USV', icon: BatteryCharging, admin: true },
  { id: 'history', label: 'Verlauf', icon: Activity, admin: true },
  { id: 'backups', label: 'Sicherungen', icon: Archive, admin: true },
  { id: 'system', label: 'System', icon: Info, admin: false },
  { id: 'logs', label: 'Logs & Audit', icon: ScrollText, admin: true },
] as const

export default function SettingsPage({ user, onUserChange }: ShellCtx) {
  const path = usePath()
  const items = sections.filter((s) => !s.admin || user.role === 'admin')
  const current = items.find((s) => s.id === path.split('/')[2]) ?? items[0]
  const [q, setQ] = useState('')
  const ql = q.trim().toLowerCase()
  const match = (s: (typeof items)[number]) => !ql || `${s.label} ${searchWords(s.id)}`.toLowerCase().includes(ql)
  // five groups instead of one long list; the search narrows them as you type
  const groups = SETTINGS_GROUPS.map((g) => ({ ...g, items: g.sections.map((id) => items.find((s) => s.id === id)).filter((s) => !!s).filter(match) })).filter((g) => g.items.length > 0)
  const first = groups[0]?.items[0]
  // on the phone the sections are one row: keep the open one in view
  useEffect(() => { document.querySelector('nav[aria-label="Einstellungen"] [aria-current="page"]')?.scrollIntoView({ block: 'nearest', inline: 'center' }) }, [current.id])
  return (
    <div className="flex flex-col gap-6 md:flex-row">
      <nav className="shrink-0 md:w-52" aria-label="Einstellungen">
        <label className="relative mb-3 block">
          <SearchIcon className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Suchen" aria-label="Einstellungen durchsuchen"
            onKeyDown={(e) => { if (e.key === 'Enter' && first) { navigate('/settings/' + first.id, true); setQ('') } if (e.key === 'Escape') setQ('') }}
            className="h-9 w-full rounded-xl border border-line bg-chip pl-9 pr-3 text-sm outline-none focus:border-[var(--color-accent)]" />
        </label>
        {groups.length === 0 && <p className="px-3 py-2 text-sm text-muted">Nichts gefunden</p>}
        <div className="scroll-thin flex gap-1 overflow-x-auto md:flex-col md:gap-0">
          {groups.map((g, gi) => (
            <div key={g.id} className={cx('flex shrink-0 gap-1 md:flex-col md:gap-0.5', gi > 0 && 'border-l border-line pl-1 md:mt-5 md:border-l-0 md:pl-0')}>
              <div className="hidden px-3 pb-1.5 text-xs font-medium text-muted md:block">{g.label}</div>
              {g.items.map((s) => (
                <button key={s.id} onClick={() => { navigate('/settings/' + s.id, true); setQ('') }} aria-current={current.id === s.id ? 'page' : undefined}
                  className={cx('flex h-9 shrink-0 items-center gap-2.5 rounded-xl px-3 text-sm font-medium transition-colors', current.id === s.id ? 'bg-[var(--fg)] text-[var(--bg)]' : 'text-muted hover:bg-chip hover:text-[var(--fg)]')}>
                  <s.icon className="size-4" />{s.label}
                </button>
              ))}
            </div>
          ))}
        </div>
      </nav>
      <div className="min-w-0 flex-1">
        {current.id === 'account' && <Account user={user} onUserChange={onUserChange} />}
        {current.id === 'personalization' && <Personalization admin={user.role === 'admin'} />}
        {current.id === 'access' && <AccessSettings />}
        {current.id === 'guests' && <GuestSettings />}
        {current.id === 'notify' && <NotifySettings />}
        {current.id === 'automations' && <AutomationSettings />}
        {current.id === 'board' && <BoardSettings />}
        {current.id === 'home' && <HouseholdSettings />}
        {current.id === 'ups' && <UPSSettings />}
        {current.id === 'history' && <HistorySection />}
        {current.id === 'remote' && <RemoteSettings />}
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

function Account({ user, onUserChange }: ShellCtx) {
  const [cur, setCur] = useState('')
  const [n1, setN1] = useState('')
  const [n2, setN2] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <div className="max-w-lg space-y-8">
      <AvatarControls user={user} onUserChange={onUserChange} />
      {user.role !== 'admin' && <PushSettings />}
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
      <AccountSecurity />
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
            <Avatar user={u} className="size-9 text-sm" />
            <div className="min-w-0 flex-1"><div className="font-medium">{u.displayName} {u.id === me.id && <span className="text-xs text-muted">(du)</span>}</div><div className="text-xs text-muted">@{u.username} · seit {dateTime(u.createdAt)}</div></div>
            <select value={u.role} disabled={u.id === me.id} onChange={async (e) => { try { await put(`/users/${u.id}/role`, { role: e.target.value }); load() } catch (er) { toast('error', 'Rolle', (er as Error).message) } }}
              className="h-9 rounded-lg border border-line bg-chip px-2 text-sm"><option value="admin">Administrator</option><option value="user">Benutzer</option></select>
            <Button size="sm" variant="ghost" onClick={() => setReset(u)}>Passwort</Button>
            {u.id !== me.id && <Button size="sm" variant="ghost" title="Bestätigung in zwei Schritten zurücksetzen, z. B. wenn das Handy weg ist" onClick={async () => {
              if (await ask({ title: `2FA von ${u.displayName} zurücksetzen?`, body: 'Danach reicht für dieses Konto wieder das Passwort, bis die Bestätigung neu eingerichtet ist.', action: 'Zurücksetzen' })) { try { await del(`/users/${u.id}/totp`); toast('success', '2FA zurückgesetzt', u.displayName) } catch (er) { toast('error', '2FA', (er as Error).message) } }
            }}>2FA</Button>}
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

type Disk = { name: string; model: string; size: number; type: string; mountpoint: string; fstype: string; fsUsed: number; fsSize: number; children?: Disk[]; formattable?: boolean; reason?: string }

function Storage() {
  const [disks, setDisks] = useState<Disk[] | null>(null)
  const [err, setErr] = useState('')
  const [fmt, setFmt] = useState<Disk | null>(null)
  const [label, setLabel] = useState('daten')
  const s = useLive((x) => x.stats)
  const jobVersion = useLive((x) => x.jobVersion)
  const smart = useSmart()
  const health = (name: string) => smart.data?.disks.find((h) => h.disk === name)
  useEffect(() => { get<Disk[]>('/system/disks').then(setDisks).catch((e) => setErr(e.message)) }, [jobVersion])
  const flat = (d: Disk, depth = 0): React.ReactNode[] => [
    <div key={d.name} className="flex items-center gap-3 border-b border-line px-4 py-3 text-sm last:border-0" style={{ paddingLeft: 16 + depth * 20 }}>
      <HardDrive className="size-4 shrink-0 text-muted" />
      <div className="min-w-0 flex-1"><div className="flex flex-wrap items-center gap-2 font-medium">{d.name} {d.model && <span className="font-normal text-muted">· {d.model}</span>}{depth === 0 && <HealthBadge h={health(d.name)} />}</div>
        {depth === 0 && <HealthLine h={health(d.name)} />}
        <div className="text-xs text-muted">{d.type} · {bytes(d.size)}{d.fstype && ` · ${d.fstype}`}{d.mountpoint && ` · ${d.mountpoint}`}</div>
        {d.fsSize > 0 && <div className="mt-2 max-w-xs"><Progress value={pct(d.fsUsed, d.fsSize)} /></div>}</div>
      {d.fsSize > 0 && <span className="text-xs text-muted">{bytes(d.fsUsed)} / {bytes(d.fsSize)}</span>}
      {depth === 0 && d.type === 'disk' && (d.formattable && smart.data?.managed
        ? <Button size="sm" variant="ghost" onClick={() => { setLabel('daten'); setFmt(d) }}>Formatieren</Button>
        : d.reason && <span className="hidden text-xs text-muted sm:inline" title={d.reason}>{d.reason === 'Auf diesem Laufwerk läuft aspectraOS' ? 'Systemlaufwerk' : d.reason.startsWith('Gehört zum Verbund') ? 'im Verbund' : 'in Benutzung'}</span>)}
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
        <SmartFooter data={smart.data} reload={smart.reload} />
        <p className="text-xs text-muted">Weitere Festplatten lassen sich hier für aspectraOS formatieren. Sie werden dauerhaft unter /mnt/aspectra/&lt;Name&gt; eingehängt – z. B. als Ziel für Sicherungen oder für App-Daten.</p>
      </Section>
      {disks && <Arrays disks={disks} />}
      <SharesSection />
      <CleanupSection />
      <Confirm open={!!fmt} onClose={() => setFmt(null)} title={`${fmt?.name ?? ''} formatieren?`} action="Formatieren" typeToConfirm={fmt?.name}
        body={<>Alle Daten auf <b className="text-[var(--fg)]">{fmt?.name}{fmt?.model ? ` (${fmt.model}, ${bytes(fmt.size)})` : ''}</b> werden <b className="text-[var(--fg)]">endgültig gelöscht</b>. Danach hat das Laufwerk eine ext4-Partition und ist unter /mnt/aspectra/{label || '…'} nutzbar.</>}
        onConfirm={async () => { trackJob(await post<Job>(`/system/disks/${fmt!.name}/format`, { confirm: fmt!.name, name: label })) }}>
        <Input label="Name im System" value={label} maxLength={16} onChange={(e) => setLabel(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ''))} hint="a–z, 0–9 und -; wird zu /mnt/aspectra/<Name>" />
      </Confirm>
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
      {admin && <HttpsSettings />}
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
      <p className="max-w-2xl text-sm text-muted">Verschlüsselte, platzsparende Sicherungen von aspectraOS, Apps, virtuellen Maschinen und Docker-Hosts auf NAS, USB-Platte oder in die Cloud.</p>
      <ResticBackups />
      <h2 className="pt-4 font-display text-lg font-semibold">Sicherungen vor App-Updates</h2>
      <p className="max-w-2xl text-sm text-muted">Vor jedem App-Update sichert aspectraOS zusätzlich Compose-Konfiguration, Umgebung und Image-Digests lokal. Pro App bleiben die letzten 5 erhalten.</p>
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

const wallpaperGroups: { kind: string; label: string }[] = [
  { kind: 'gradient', label: 'Verläufe' },
  { kind: 'scene', label: 'Szenen' },
  { kind: 'animated', label: 'Animiert' },
]

/** Downscales a picked picture in the browser before it is uploaded (the server re-encodes it again). */
async function shrinkForUpload(file: File, max = 2560): Promise<Blob> {
  let bmp: ImageBitmap
  try { bmp = await createImageBitmap(file) } catch { throw new Error('Dieses Bildformat kann der Browser nicht öffnen. Bitte JPEG, PNG oder WebP verwenden.') }
  const s = Math.min(1, max / Math.max(bmp.width, bmp.height))
  const c = document.createElement('canvas')
  c.width = Math.round(bmp.width * s); c.height = Math.round(bmp.height * s)
  c.getContext('2d')!.drawImage(bmp, 0, 0, c.width, c.height)
  bmp.close()
  const blob = await new Promise<Blob | null>((r) => c.toBlob(r, 'image/jpeg', 0.88))
  if (!blob) throw new Error('Bild konnte nicht verarbeitet werden')
  return blob
}

function Personalization({ admin }: { admin: boolean }) {
  const p = usePrefs()
  const [busy, setBusy] = useState(false)
  const [dark, setDark] = useState(document.documentElement.classList.contains('dark'))
  const set = (patch: Partial<Prefs>) => updatePrefs(patch, (m) => toast('error', 'Personalisierung', m))
  const custom = p.customWallpaper ? apiSrc(`/profile/wallpaper?v=${p.customWallpaper}`) : undefined
  const isHex = /^#/.test(p.accent)
  const tile = (id: string, label: string, extra?: React.ReactNode) => (
    <button key={id} onClick={() => set({ wallpaper: id })} aria-pressed={p.wallpaper === id} title={label}
      className={cx('group relative overflow-hidden rounded-2xl border-2 text-left transition', p.wallpaper === id ? 'border-[var(--color-accent)]' : 'border-transparent hover:border-[var(--line)]')}>
      <div className="aspect-[16/10]"><WallpaperThumb id={id} customSrc={id === 'custom' ? custom : undefined} /></div>
      <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/70 to-transparent px-2.5 pb-1.5 pt-5 text-xs font-medium text-white">{label}</div>
      {extra}
    </button>
  )
  return (
    <div className="max-w-3xl space-y-8">
      <Section title="Erscheinungsbild">
        <Tabs value={dark ? 'dark' : 'light'} onChange={(v) => {
          const d = v === 'dark'
          setDark(d)
          document.documentElement.classList.toggle('dark', d)
          localStorage.setItem('aspectra-theme', d ? 'dark' : 'light')
        }} items={[{ id: 'dark', label: 'Dunkel' }, { id: 'light', label: 'Hell' }]} />
      </Section>

      <Section title="Sprache">
        <Tabs value={LANG} onChange={(v) => setLang(v as Lang)} items={[{ id: 'de', label: 'Deutsch' }, { id: 'en', label: 'English' }]} />
        <p className="mt-2 text-xs text-muted">Gilt für dieses Gerät. Die Seite wird danach neu geladen.</p>
      </Section>

      <Section title="Hintergrund">
        <div className="space-y-5">
          {wallpaperGroups.map((g) => (
            <div key={g.kind}>
              <div className="mb-2 text-xs font-medium text-muted">{g.label}</div>
              <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4">
                {wallpapers.filter((w) => w.kind === g.kind).map((w) => tile(w.id, w.label))}
              </div>
            </div>
          ))}
          <div>
            <div className="mb-2 text-xs font-medium text-muted">Eigenes Bild</div>
            <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4">
              {p.customWallpaper > 0 && tile('custom', 'Eigenes Bild')}
              <label className={cx('grid aspect-[16/10] cursor-pointer place-items-center rounded-2xl border-2 border-dashed border-line text-center text-xs text-muted transition hover:border-[var(--color-accent)] hover:text-[var(--fg)]', busy && 'pointer-events-none opacity-60')}>
                <span className="flex flex-col items-center gap-1.5">{busy ? <Spinner /> : <ImagePlus className="size-5" />}{p.customWallpaper ? 'Anderes Bild' : 'Bild hochladen'}</span>
                <input type="file" accept="image/jpeg,image/png,image/webp,image/gif" className="hidden" onChange={async (e) => {
                  const f = e.target.files?.[0]; e.target.value = ''
                  if (!f) return
                  setBusy(true)
                  try { await uploadWallpaper(await shrinkForUpload(f)); toast('success', 'Hintergrund gespeichert') } catch (er) { toast('error', 'Hintergrund', (er as Error).message) } finally { setBusy(false) }
                }} />
              </label>
            </div>
            {p.customWallpaper > 0 && <Button size="sm" variant="ghost" className="mt-2" onClick={async () => { try { await removeWallpaper() } catch (er) { toast('error', 'Hintergrund', (er as Error).message) } }}><Trash2 className="size-3.5" />Eigenes Bild entfernen</Button>}
            <p className="mt-2 text-xs text-muted">JPEG, PNG, WebP oder GIF bis 25 MB. Das Bild wird auf höchstens 2560 × 1600 Pixel verkleinert und nur auf diesem Server gespeichert.</p>
          </div>
        </div>
      </Section>

      <Section title="Hintergrund anpassen">
        <div className="space-y-4 rounded-2xl bg-chip p-4">
          <Slider label="Unschärfe" value={p.blur} max={24} unit=" px" onChange={(v) => set({ blur: v })} />
          <Slider label="Abdunklung" value={p.dim} max={70} unit=" %" onChange={(v) => set({ dim: v })} />
          <div className="flex items-center justify-between gap-3 text-sm">
            <div><div className="font-medium">Animierte Hintergründe bewegen</div><div className="text-xs text-muted">Pausiert automatisch in Hintergrund-Tabs und bei „Bewegung reduzieren“ im Betriebssystem.</div></div>
            <Toggle checked={p.motion !== 'off'} label="Animationen" onChange={(v) => set({ motion: v ? 'auto' : 'off' })} />
          </div>
        </div>
      </Section>

      <Section title="Akzentfarbe">
        <div className="flex flex-wrap items-center gap-2.5">
          {accents.map((a) => (
            <button key={a.id} onClick={() => set({ accent: a.id })} aria-label={a.label} title={a.label} aria-pressed={p.accent === a.id}
              className={cx('size-9 rounded-full ring-offset-2 ring-offset-[var(--bg)] transition', p.accent === a.id && 'ring-2 ring-[var(--fg)]')} style={{ background: a.color }} />
          ))}
          <label title="Eigene Farbe" className={cx('relative grid size-9 cursor-pointer place-items-center overflow-hidden rounded-full bg-[conic-gradient(#f43f5e,#f59e0b,#22c55e,#0ea5e9,#8b7cf6,#f43f5e)] ring-offset-2 ring-offset-[var(--bg)]', isHex && 'ring-2 ring-[var(--fg)]')}>
            <input type="color" value={accentColor(p.accent)} onChange={(e) => set({ accent: e.target.value })} className="absolute inset-0 cursor-pointer opacity-0" aria-label="Eigene Akzentfarbe" />
          </label>
        </div>
      </Section>

      <TaskbarSettings p={p} set={set} admin={admin} />
      <p className="text-xs text-muted">Diese Einstellungen gelten für dein Konto und werden auf allen Geräten übernommen.</p>
    </div>
  )
}

const DOCK_STYLES = [
  { id: 'tile', label: 'aspectra' },
  { id: 'raised', label: '3D' },
  { id: 'glass', label: 'Glas' },
  { id: 'flat', label: 'Schlicht' },
] as const

function TaskbarSettings({ p, set, admin }: { p: Prefs; set: (patch: Partial<Prefs>) => void; admin: boolean }) {
  const apps = DOCK_APPS.filter((d) => !d.admin || admin)
  const access = useAccess()
  return (
    <>
      <Section title="Taskleiste">
        <div className="space-y-5 rounded-2xl bg-chip p-4">
          <div>
            <div className="mb-2 text-sm font-medium">Stil</div>
            <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
              {DOCK_STYLES.map((st) => (
                <button key={st.id} onClick={() => set({ dockStyle: st.id })} aria-pressed={p.dockStyle === st.id}
                  className={cx('rounded-2xl border-2 p-3 text-center text-xs font-medium transition', p.dockStyle === st.id ? 'border-[var(--color-accent)]' : 'border-transparent bg-[var(--glass)] hover:border-[var(--line)]')}>
                  <div className="dock pointer-events-none mb-2 flex justify-center" data-dock-style={st.id} style={{ ['--dock-btn' as string]: '30px', ['--dock-icon' as string]: '15px', ['--dock-n' as string]: 3 }}>
                    <div className="flex gap-1.5">
                      {DOCK_APPS.slice(1, 4).map((a) => (
                        <span key={a.path} className={cx('dock-item', a.path === '/store' && 'is-on')}>
                          <span className="dock-btn" style={{ ['--t1' as string]: a.tint[0], ['--t2' as string]: a.tint[1] }}><a.icon className="dock-icon" strokeWidth={1.9} /></span>
                        </span>
                      ))}
                    </div>
                  </div>
                  {st.label}
                </button>
              ))}
            </div>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <div>
              <div className="mb-2 text-sm font-medium">Position</div>
              <Tabs value={p.dockPosition} onChange={(v) => set({ dockPosition: v })} items={[{ id: 'bottom', label: 'Unten' }, { id: 'left', label: 'Links' }, { id: 'right', label: 'Rechts' }]} />
              <p className="mt-1.5 text-xs text-muted">Auf dem Handy ist sie immer unten.</p>
            </div>
            <div>
              <div className="mb-2 text-sm font-medium">Größe</div>
              <Tabs value={p.dockSize} onChange={(v) => set({ dockSize: v })} items={[{ id: 'sm', label: 'Klein' }, { id: 'md', label: 'Mittel' }, { id: 'lg', label: 'Groß' }]} />
            </div>
          </div>
          <div className="flex items-center justify-between gap-3 text-sm">
            <div><div className="font-medium">Automatisch ausblenden</div><div className="text-xs text-muted">Erscheint, sobald die Maus an den Rand kommt (nicht auf Touch-Geräten).</div></div>
            <Toggle checked={p.dockAutoHide} label="Automatisch ausblenden" onChange={(v) => set({ dockAutoHide: v })} />
          </div>
          <div className="flex items-center justify-between gap-3 text-sm">
            <div><div className="font-medium">Namen anzeigen</div><div className="text-xs text-muted">Beschriftung unter jedem Symbol.</div></div>
            <Toggle checked={p.dockLabels} label="Namen anzeigen" onChange={(v) => set({ dockLabels: v })} />
          </div>
        </div>
      </Section>

      <Section title="Apps in der Taskleiste">
        <div className="divide-y divide-[var(--line)] overflow-hidden rounded-2xl bg-chip">
          {apps.map((a) => {
            const on = !p.dockHidden.includes(a.path)
            return (
              <div key={a.path} className="flex items-center gap-3 px-4 py-2.5 text-sm">
                <span className="grid size-8 place-items-center rounded-[10px] text-white" style={{ background: `linear-gradient(160deg, ${a.tint[0]}, ${a.tint[1]})` }}><a.icon className="size-4" /></span>
                <span className="min-w-0 flex-1 truncate font-medium">{a.label}</span>
                {!isReady(access, a.path) && <button onClick={() => navigate(a.path)} className="shrink-0 text-xs font-medium text-[var(--color-accent)]">Einrichten</button>}
                {a.fixed ? <span className="text-xs text-muted">immer da</span>
                  : <Toggle checked={on} label={`${a.label} in der Taskleiste`} onChange={(v) => set({ dockHidden: v ? p.dockHidden.filter((x) => x !== a.path) : [...p.dockHidden, a.path] })} />}
              </div>
            )
          })}
        </div>
        <p className="text-xs text-muted">Apps, die noch nicht eingerichtet sind, erscheinen erst danach in der Taskleiste. Ausgeblendete Apps bleiben installiert und über ihre Adresse erreichbar. Tipp: Rechtsklick auf die Taskleiste öffnet diese Einstellungen.</p>
      </Section>

      {admin && (
        <Section title="Homescreen">
          <div className="space-y-3 rounded-2xl bg-chip p-4 text-sm">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div><div className="font-medium">Container-Kacheln</div><div className="text-xs text-muted">Mit CPU und RAM oder nur als Knöpfe zum Öffnen, Starten und Stoppen.</div></div>
              <Tabs value={p.containerTiles} onChange={(v) => set({ containerTiles: v })} items={[{ id: 'full', label: 'Mit Werten' }, { id: 'buttons', label: 'Nur Knöpfe' }]} />
            </div>
            <p className="text-xs text-muted">Welche Server mit CPU, RAM und Speicher erscheinen, wählst du direkt auf dem Homescreen unter „Server wählen“.</p>
          </div>
        </Section>
      )}
    </>
  )
}

function Slider({ label, value, max, unit, onChange }: { label: string; value: number; max: number; unit: string; onChange: (v: number) => void }) {
  return (
    <label className="block text-sm">
      <div className="mb-1.5 flex justify-between"><span className="font-medium">{label}</span><span className="tabular-nums text-muted">{value}{unit}</span></div>
      <input type="range" min={0} max={max} value={value} onChange={(e) => onChange(+e.target.value)} className="w-full accent-[var(--color-accent)]" />
    </label>
  )
}
