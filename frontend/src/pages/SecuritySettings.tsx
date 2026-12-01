// Settings → Konto (two-factor, passkeys) and Settings → Gastzugang (guest links).
import { Copy, Fingerprint, KeyRound, Plus, ShieldCheck, Trash2, UserRound } from 'lucide-react'
import { useEffect, useState } from 'react'
import { del, get, post } from '../lib/api'
import { dateTime } from '../lib/format'
import { toast } from '../lib/live'
import { addPasskey, passkeysSupported } from '../lib/webauthn'
import { ask } from '../components/Ask'
import { NovaEmpty } from '../components/Nova'
import { Badge, Button, cx, ErrorNote, Input, Modal, Section, Spinner } from '../components/ui'

type Passkey = { id: string; name: string; created: number; lastUsed: number }
type Sec = { totp: boolean; recoveryLeft: number; passkeys: Passkey[] }

export function AccountSecurity() {
  const [s, setS] = useState<Sec | null>(null)
  const [setup, setSetup] = useState<{ secret: string; qr: string } | null>(null)
  const [codes, setCodes] = useState<string[] | null>(null)
  const [pw, setPw] = useState<'disable' | 'recovery' | null>(null)
  const load = () => get<Sec>('/auth/security').then(setS).catch(() => {})
  useEffect(() => { load() }, [])
  if (!s) return <Spinner />
  return (
    <>
      <Section title="Bestätigung in zwei Schritten">
        <div className="space-y-3 rounded-2xl bg-chip p-4 text-sm">
          <div className="flex items-center gap-3">
            <ShieldCheck className={cx('size-5', s.totp ? 'text-emerald-500' : 'text-muted')} />
            <div className="min-w-0 flex-1">
              <div className="font-medium">{s.totp ? 'Eingeschaltet' : 'Aus'}</div>
              <div className="text-xs text-muted">{s.totp ? `Nach dem Passwort fragt aspectraOS nach einem Code aus deiner App. ${s.recoveryLeft} Wiederherstellungscodes übrig.` : 'Schützt dein Konto, falls jemand dein Passwort kennt. Du brauchst eine App wie Aegis, 2FAS, Google oder Microsoft Authenticator.'}</div>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            {!s.totp && <Button size="sm" variant="primary" onClick={async () => { try { setSetup(await post('/auth/totp/setup')) } catch (e) { toast('error', '2FA', (e as Error).message) } }}>Einschalten</Button>}
            {s.totp && <Button size="sm" variant="ghost" onClick={() => setPw('recovery')}>Neue Wiederherstellungscodes</Button>}
            {s.totp && <Button size="sm" variant="ghost" className="text-red-500" onClick={() => setPw('disable')}>Ausschalten</Button>}
          </div>
        </div>
      </Section>

      <Section title="Passkeys" action={passkeysSupported() ? <Button size="sm" variant="ghost" onClick={async () => {
        const name = /iPhone|iPad/.test(navigator.userAgent) ? 'iPhone/iPad' : /Android/.test(navigator.userAgent) ? 'Android' : /Mac/.test(navigator.userAgent) ? 'Mac' : 'Dieses Gerät'
        try { await addPasskey(name); toast('success', 'Passkey eingerichtet', 'Ab jetzt reicht Face ID, Fingerabdruck oder die Geräte-PIN.'); load() } catch (e) { toast('error', 'Passkey', (e as Error).message) }
      }}><Plus className="size-4" />Passkey</Button> : undefined}>
        <p className="text-sm text-muted">Anmelden ohne Passwort – mit Face ID, Fingerabdruck oder einem Sicherheitsschlüssel. {!passkeysSupported() && 'Passkeys gehen nur über HTTPS mit einem Namen (Einstellungen → System → HTTPS).'}</p>
        {s.passkeys.length > 0 && (
          <div className="overflow-hidden rounded-2xl border border-line">
            {s.passkeys.map((p) => (
              <div key={p.id} className="flex items-center gap-3 border-b border-line px-4 py-3 text-sm last:border-0">
                <Fingerprint className="size-5 text-muted" />
                <div className="min-w-0 flex-1"><div className="font-medium">{p.name}</div><div className="text-xs text-muted">eingerichtet {dateTime(p.created)}{p.lastUsed ? ` · zuletzt ${dateTime(p.lastUsed)}` : ''}</div></div>
                <button aria-label="Entfernen" className="text-muted hover:text-red-500" onClick={async () => {
                  if (await ask({ title: `Passkey „${p.name}“ entfernen?`, body: 'Auf diesem Gerät meldest du dich dann wieder mit Passwort an.', action: 'Entfernen' })) { await del(`/auth/passkeys/${encodeURIComponent(p.id)}`); load() }
                }}><Trash2 className="size-4" /></button>
              </div>
            ))}
          </div>
        )}
      </Section>

      <TotpSetup setup={setup} onClose={() => setSetup(null)} onDone={(c) => { setSetup(null); setCodes(c); load() }} />
      <Codes codes={codes} onClose={() => setCodes(null)} />
      <PasswordAsk open={!!pw} title={pw === 'disable' ? 'Bestätigung in zwei Schritten ausschalten' : 'Neue Wiederherstellungscodes'} onClose={() => setPw(null)} onOk={async (password) => {
        if (pw === 'disable') { await post('/auth/totp/disable', { password }); toast('success', 'Ausgeschaltet') } else { setCodes((await post<{ codes: string[] }>('/auth/totp/recovery', { password })).codes) }
        setPw(null); load()
      }} />
    </>
  )
}

function TotpSetup({ setup, onClose, onDone }: { setup: { secret: string; qr: string } | null; onClose: () => void; onDone: (codes: string[]) => void }) {
  const [code, setCode] = useState('')
  const [err, setErr] = useState('')
  useEffect(() => { setCode(''); setErr('') }, [setup])
  return (
    <Modal open={!!setup} onClose={onClose} title="Authenticator-App verbinden">
      {setup && <form className="space-y-4 text-sm" onSubmit={async (e) => {
        e.preventDefault(); setErr('')
        try { onDone((await post<{ codes: string[] }>('/auth/totp/enable', { code })).codes) } catch (er) { setErr((er as Error).message) }
      }}>
        <p className="text-muted">1. Scanne den Code mit deiner Authenticator-App.</p>
        <img src={setup.qr} alt="QR-Code für die Authenticator-App" className="mx-auto size-52 rounded-xl bg-white p-2" />
        <p className="text-xs text-muted">Kein Scannen möglich? Schlüssel von Hand eingeben: <code className="select-all break-all font-mono text-[var(--fg)]">{setup.secret.match(/.{1,4}/g)?.join(' ')}</code></p>
        <p className="text-muted">2. Gib den 6-stelligen Code aus der App ein.</p>
        <Input autoFocus inputMode="numeric" autoComplete="one-time-code" placeholder="123 456" value={code} onChange={(e) => setCode(e.target.value)} className="text-center text-xl tracking-[0.3em]" />
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" disabled={code.replace(/\s/g, '').length !== 6}>Einschalten</Button></div>
      </form>}
    </Modal>
  )
}

function Codes({ codes, onClose }: { codes: string[] | null; onClose: () => void }) {
  return (
    <Modal open={!!codes} onClose={onClose} title="Wiederherstellungscodes">
      {codes && <div className="space-y-4 text-sm">
        <p className="text-muted">Falls dein Handy weg ist, meldest du dich mit einem dieser Codes an. Jeder gilt nur einmal. <b className="text-[var(--fg)]">Bewahre sie jetzt sicher auf – sie werden nicht noch einmal angezeigt.</b></p>
        <div className="grid grid-cols-2 gap-2 rounded-2xl bg-chip p-4 font-mono text-[15px]">{codes.map((c) => <span key={c}>{c}</span>)}</div>
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={() => { navigator.clipboard?.writeText(codes.join('\n')); toast('success', 'Kopiert') }}><Copy className="size-4" />Kopieren</Button>
          <a className="inline-flex h-9 items-center rounded-xl px-3 text-sm hover:bg-chip" download="aspectra-wiederherstellungscodes.txt" href={`data:text/plain;charset=utf-8,${encodeURIComponent('aspectraOS – Wiederherstellungscodes\n\n' + codes.join('\n') + '\n')}`}>Herunterladen</a>
          <Button variant="primary" onClick={onClose}>Gespeichert</Button>
        </div>
      </div>}
    </Modal>
  )
}

function PasswordAsk({ open, title, onClose, onOk }: { open: boolean; title: string; onClose: () => void; onOk: (pw: string) => Promise<void> }) {
  const [pw, setPw] = useState('')
  const [err, setErr] = useState('')
  useEffect(() => { setPw(''); setErr('') }, [open])
  return (
    <Modal open={open} onClose={onClose} title={title}>
      <form className="space-y-3" onSubmit={async (e) => { e.preventDefault(); try { await onOk(pw) } catch (er) { setErr((er as Error).message) } }}>
        <Input autoFocus type="password" placeholder="Dein Passwort" autoComplete="current-password" value={pw} onChange={(e) => setPw(e.target.value)} />
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" disabled={!pw}>Weiter</Button></div>
      </form>
    </Modal>
  )
}

// ---------- guest links ----------

type Guest = { id: string; name: string; scope: { kind: 'wall' | 'devices'; board?: string; devices?: string[] }; expires: number; created: number; createdBy: string; lastUsed: number }
const DURATIONS = [[4, '4 Stunden'], [12, '12 Stunden'], [24, '1 Tag'], [72, '3 Tage'], [168, '1 Woche'], [720, '30 Tage']] as const

export function GuestSettings() {
  const [list, setList] = useState<Guest[] | null>(null)
  const [create, setCreate] = useState(false)
  const [link, setLink] = useState<{ url: string; qr: string; name: string } | null>(null)
  const load = () => get<{ guests: Guest[] }>('/guests').then((x) => setList(x.guests)).catch(() => setList([]))
  useEffect(() => { load() }, [])
  if (!list) return <Spinner />
  return (
    <div className="max-w-2xl space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="max-w-md text-sm text-muted">Ein Link für Babysitter, Gäste oder die Putzhilfe: nur das Wandtablet oder ausgewählte Geräte, und nur bis zum Ablauf. Keine Einstellungen, keine Server, keine Dateien.</p>
        <Button variant="primary" onClick={() => setCreate(true)}><Plus className="size-4" />Gastzugang</Button>
      </div>
      {list.length === 0 ? <div className="rounded-2xl bg-chip"><NovaEmpty pose="wave" title="Kein Gastzugang aktiv" /></div> : (
        <div className="overflow-hidden rounded-2xl border border-line">
          {list.map((g) => (
            <div key={g.id} className="flex items-center gap-3 border-b border-line px-4 py-3 text-sm last:border-0">
              <UserRound className="size-5 text-muted" />
              <div className="min-w-0 flex-1">
                <div className="font-medium">{g.name} <Badge tone="neutral">{g.scope.kind === 'wall' ? 'Wandtablet' : `${g.scope.devices?.length} Geräte`}</Badge></div>
                <div className="text-xs text-muted">bis {dateTime(g.expires)}{g.lastUsed ? ` · zuletzt benutzt ${dateTime(g.lastUsed)}` : ' · noch nicht benutzt'}</div>
              </div>
              <Button size="sm" variant="ghost" className="text-red-500" onClick={async () => {
                if (await ask({ title: `Gastzugang „${g.name}“ beenden?`, body: 'Der Link funktioniert sofort nicht mehr, auch auf schon geöffneten Geräten.', action: 'Beenden' })) { await del(`/guests/${g.id}`); load() }
              }}>Beenden</Button>
            </div>
          ))}
        </div>
      )}
      <CreateGuest open={create} onClose={() => setCreate(false)} onDone={(l) => { setCreate(false); setLink(l); load() }} />
      <Modal open={!!link} onClose={() => setLink(null)} title={`Gastzugang für ${link?.name ?? ''}`}>
        {link && <div className="space-y-4 text-sm">
          <p className="text-muted">Schick den Link oder lass den Code scannen. Er wird nur jetzt angezeigt.</p>
          <img src={link.qr} alt="QR-Code des Gastlinks" className="mx-auto size-52 rounded-xl bg-white p-2" />
          <div className="flex items-center gap-2 rounded-xl bg-chip p-2"><code className="min-w-0 flex-1 break-all font-mono text-xs">{link.url}</code>
            <button aria-label="Kopieren" className="text-muted" onClick={() => { navigator.clipboard?.writeText(link.url); toast('success', 'Link kopiert') }}><Copy className="size-4" /></button></div>
          {navigator.share && <Button variant="ghost" onClick={() => navigator.share({ title: 'aspectraOS Gastzugang', url: link.url }).catch(() => {})}>Teilen …</Button>}
          <div className="flex justify-end"><Button variant="primary" onClick={() => setLink(null)}>Fertig</Button></div>
        </div>}
      </Modal>
    </div>
  )
}

function CreateGuest({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: (l: { url: string; qr: string; name: string }) => void }) {
  const [name, setName] = useState('')
  const [kind, setKind] = useState<'wall' | 'devices'>('wall')
  const [board, setBoard] = useState('')
  const [devices, setDevices] = useState<string[]>([])
  const [hours, setHours] = useState(12)
  const [boards, setBoards] = useState<{ id: string; name: string }[]>([])
  const [all, setAll] = useState<{ id: string; name: string }[]>([])
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!open) return
    setName(''); setErr(''); setDevices([])
    get<{ id: string; name: string }[]>('/profile/wall').then((b) => { setBoards(b); setBoard(b[0]?.id ?? '') }).catch(() => {})
    get<{ devices: { id: string; name: string; status: string; kind: string }[] }>('/home/devices').then((o) => setAll(o.devices.filter((d) => d.status === 'added' && d.kind !== 'sensor' && d.kind !== 'binary_sensor'))).catch(() => {})
  }, [open])
  return (
    <Modal open={open} onClose={onClose} title="Gastzugang anlegen">
      <form className="space-y-4 text-sm" onSubmit={async (e) => {
        e.preventDefault(); setErr('')
        try { const x = await post<{ link: string; qr: string }>('/guests', { name, kind, board, devices, hours }); onDone({ url: x.link, qr: x.qr, name }) } catch (er) { setErr((er as Error).message) }
      }}>
        <Input autoFocus label="Für wen?" placeholder="z. B. Babysitter Lena" maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
        <div className="grid grid-cols-2 gap-2">
          {(['wall', 'devices'] as const).map((k) => <button type="button" key={k} onClick={() => setKind(k)} className={cx('rounded-2xl border p-3 text-left', kind === k ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>
            <div className="font-medium">{k === 'wall' ? 'Wandtablet' : 'Einzelne Geräte'}</div><div className="text-xs text-muted">{k === 'wall' ? 'Eine Ansicht mit allem, was darauf ist' : 'Nur diese Lampen, Steckdosen …'}</div></button>)}
        </div>
        {kind === 'wall' && (boards.length === 0 ? <p className="text-muted">Noch keine Wandtablet-Ansicht – lege zuerst eine im Wandtablet-Modus an.</p> : (
          <select value={board} onChange={(e) => setBoard(e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3" aria-label="Ansicht">{boards.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}</select>
        ))}
        {kind === 'devices' && <div className="flex max-h-48 flex-wrap gap-2 overflow-y-auto">
          {all.length === 0 && <p className="text-muted">Keine Geräte in aspectra Home.</p>}
          {all.map((d) => { const on = devices.includes(d.id); return <button type="button" key={d.id} onClick={() => setDevices(on ? devices.filter((x) => x !== d.id) : [...devices, d.id])} className={cx('rounded-full border px-3 py-1.5', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{d.name}</button> })}
        </div>}
        <label className="block"><span className="mb-1.5 block text-[13px] font-medium text-muted">Gültig für</span>
          <select value={hours} onChange={(e) => setHours(+e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3">{DURATIONS.map(([h, l]) => <option key={h} value={h}>{l}</option>)}</select></label>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" disabled={!name.trim() || (kind === 'wall' ? !board : devices.length === 0)}><KeyRound className="size-4" />Link erstellen</Button></div>
      </form>
    </Modal>
  )
}
