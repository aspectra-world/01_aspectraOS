// Settings → Benachrichtigungen: channels (ntfy, Gotify, e-mail, webhook), events, motion sensors, quiet hours.
import { Plus, Send, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, post, put } from '../lib/api'
import { toast } from '../lib/live'
import { NovaEmpty } from '../components/Nova'
import { Badge, Button, cx, ErrorNote, Input, Section, Spinner, Toggle } from '../components/ui'
import { PushSettings } from '../components/PushSettings'

type Channel = {
  id: string; type: 'ntfy' | 'gotify' | 'email' | 'webhook'; name: string; enabled: boolean
  url?: string; topic?: string; token?: string; host?: string; port?: number; user?: string; password?: string; from?: string; to?: string
}
type Config = { channels: Channel[]; events: Record<string, boolean>; motion: string[]; quiet: { from: string; to: string } }

export const EVENT_LABEL: Record<string, string> = {
  'update.failed': 'Update fehlgeschlagen', 'update.succeeded': 'Update erfolgreich', 'container.died': 'Container abgestürzt',
  'container.unhealthy': 'Container ungesund', 'disk.full': 'Speicher über 90 %', 'print.finished': 'Druck fertig', 'print.failed': 'Druck fehlgeschlagen', 'print.maintenance': 'Drucker-Wartung fällig',
  'host.offline': 'Docker-Host nicht erreichbar', 'host.online': 'Docker-Host wieder erreichbar', 'backup.failed': 'Backup fehlgeschlagen',
  'backup.succeeded': 'Backup erfolgreich', 'vm.problem': 'VM hat ein Problem', 'monitor.down': 'Dienst nicht erreichbar (Uptime)', 'monitor.up': 'Dienst wieder erreichbar (Uptime)',
  'home.motion': 'Bewegung erkannt (gewählte Melder)',
  'disk.health': 'Festplatte meldet Probleme (SMART)', 'ups.onbattery': 'Stromausfall (USV auf Batterie)', 'ups.lowbattery': 'USV: Server fährt herunter',
  'ups.online': 'Strom wieder da', 'home.doorbell': 'Es hat geklingelt', 'presence.arrived': 'Jemand ist nach Hause gekommen',
  'presence.left': 'Alle sind weg', 'price.cheapest': 'Günstigste Stromstunde beginnt', 'docker.cleanup': 'Docker aufgeräumt',
  'clock.timer': 'Timer abgelaufen', 'clock.alarm': 'Wecker klingelt', 'parcel.out': 'Paket wird heute zugestellt', 'parcel.delivered': 'Paket zugestellt',
}
const TYPES = [{ id: 'ntfy', label: 'ntfy (Handy-App)' }, { id: 'gotify', label: 'Gotify' }, { id: 'email', label: 'E-Mail' }, { id: 'webhook', label: 'Webhook' }] as const
const rid = () => Math.random().toString(36).slice(2, 10)

type HADevice = { id: string; name: string; status: string; entities: { id: string; domain: string; name: string; attributes: Record<string, unknown> }[] }

export function NotifySettings() {
  const [c, setC] = useState<Config | null>(null)
  const [saved, setSaved] = useState('')
  const [sensors, setSensors] = useState<{ id: string; name: string }[]>([])
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => {
    get<Config>('/notify').then((x) => { setC(x); setSaved(JSON.stringify(x)) }).catch((e) => setErr(e.message))
    get<{ devices: HADevice[] }>('/home/devices').then((o) => setSensors(o.devices.filter((d) => d.status === 'added').flatMap((d) => d.entities
      .filter((e) => e.domain === 'binary_sensor' && ['motion', 'occupancy', 'presence'].includes(String(e.attributes.device_class)))
      .map((e) => ({ id: e.id, name: `${d.name}${e.name !== d.name ? ` · ${e.name}` : ''}` }))))).catch(() => {})
  }, [])
  if (!c) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const setCh = (i: number, p: Partial<Channel>) => setC({ ...c, channels: c.channels.map((x, j) => (j === i ? { ...x, ...p } : x)) })
  const dirty = JSON.stringify(c) !== saved
  const save = async () => {
    setBusy(true); setErr('')
    try { const x = await put<Config>('/notify', c); setC(x); setSaved(JSON.stringify(x)); toast('success', 'Benachrichtigungen gespeichert') }
    catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <div className="max-w-2xl space-y-8">
      <PushSettings admin />
      <p className="text-sm text-muted">Zusätzlich oder statt Push: aspectraOS meldet wichtige Ereignisse auf dein Handy oder per E-Mail. Am einfachsten mit der App <b className="text-[var(--fg)]">ntfy</b>: Thema ausdenken, in der App abonnieren, hier eintragen.</p>
      <Section title="Kanäle" action={
        <select value="" onChange={(e) => e.target.value && setC({ ...c, channels: [...c.channels, { id: rid(), type: e.target.value as Channel['type'], name: TYPES.find((t) => t.id === e.target.value)!.label.split(' ')[0], enabled: true, url: e.target.value === 'ntfy' ? 'https://ntfy.sh' : '', port: 587 }] })}
          className="h-8 rounded-full border border-line bg-chip px-3 text-xs" aria-label="Kanal hinzufügen">
          <option value="">+ Kanal hinzufügen</option>{TYPES.map((t) => <option key={t.id} value={t.id}>{t.label}</option>)}
        </select>}>
        {c.channels.length === 0 && <div className="rounded-2xl bg-chip"><NovaEmpty pose="point" title="Noch kein Kanal">Füge oben einen hinzu – am einfachsten ntfy.</NovaEmpty></div>}
        {c.channels.map((ch, i) => (
          <div key={ch.id} className="space-y-3 rounded-2xl bg-chip p-4">
            <div className="flex items-center gap-2">
              <Badge tone="accent">{TYPES.find((t) => t.id === ch.type)?.label}</Badge>
              <input value={ch.name} onChange={(e) => setCh(i, { name: e.target.value })} aria-label="Name" className="min-w-0 flex-1 bg-transparent font-medium outline-none" />
              <Toggle label="Aktiv" checked={ch.enabled} onChange={(v) => setCh(i, { enabled: v })} />
              <button onClick={() => setC({ ...c, channels: c.channels.filter((_, j) => j !== i) })} aria-label="Entfernen" className="text-muted hover:text-red-500"><Trash2 className="size-4" /></button>
            </div>
            {ch.type === 'ntfy' && <div className="grid gap-3 sm:grid-cols-2">
              <Input label="Server" value={ch.url ?? ''} onChange={(e) => setCh(i, { url: e.target.value })} placeholder="https://ntfy.sh" />
              <Input label="Thema" value={ch.topic ?? ''} onChange={(e) => setCh(i, { topic: e.target.value })} placeholder="z. B. haus-mueller-7f3k" hint="Ein schwer zu erratendes Thema wählen" />
              <Input label="Zugangstoken (optional)" type="password" value={ch.token ?? ''} onChange={(e) => setCh(i, { token: e.target.value })} />
            </div>}
            {ch.type === 'gotify' && <div className="grid gap-3 sm:grid-cols-2">
              <Input label="Gotify-Adresse" value={ch.url ?? ''} onChange={(e) => setCh(i, { url: e.target.value })} placeholder="http://192.168.1.20:8070" />
              <Input label="App-Token" type="password" value={ch.token ?? ''} onChange={(e) => setCh(i, { token: e.target.value })} />
            </div>}
            {ch.type === 'webhook' && <div className="grid gap-3 sm:grid-cols-2">
              <Input label="Adresse" value={ch.url ?? ''} onChange={(e) => setCh(i, { url: e.target.value })} placeholder="https://…" />
              <Input label="Geheimnis zum Signieren (optional)" type="password" value={ch.token ?? ''} onChange={(e) => setCh(i, { token: e.target.value })} hint="Header X-Aspectra-Signature (HMAC-SHA256)" />
            </div>}
            {ch.type === 'email' && <div className="grid gap-3 sm:grid-cols-2">
              <Input label="SMTP-Server" value={ch.host ?? ''} onChange={(e) => setCh(i, { host: e.target.value })} placeholder="smtp.example.de" />
              <Input label="Port" inputMode="numeric" value={String(ch.port ?? 587)} onChange={(e) => setCh(i, { port: +e.target.value.replace(/\D/g, '') })} hint="587 (STARTTLS) oder 465 (TLS)" />
              <Input label="Benutzer" value={ch.user ?? ''} onChange={(e) => setCh(i, { user: e.target.value })} autoComplete="off" />
              <Input label="Passwort" type="password" value={ch.password ?? ''} onChange={(e) => setCh(i, { password: e.target.value })} autoComplete="off" />
              <Input label="Absender" value={ch.from ?? ''} onChange={(e) => setCh(i, { from: e.target.value })} placeholder="server@example.de" />
              <Input label="Empfänger (mit Komma)" value={ch.to ?? ''} onChange={(e) => setCh(i, { to: e.target.value })} />
            </div>}
            <Button size="sm" variant="ghost" disabled={dirty} title={dirty ? 'Zuerst speichern' : ''} onClick={async () => {
              try { await post(`/notify/test/${ch.id}`); toast('success', 'Testnachricht gesendet', ch.name) } catch (e) { toast('error', ch.name, (e as Error).message) }
            }}><Send className="size-4" />Testnachricht</Button>
          </div>
        ))}
      </Section>

      <Section title="Ereignisse">
        <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4">
          {Object.keys(EVENT_LABEL).map((k) => (
            <div key={k} className="flex items-center justify-between gap-3 py-2.5 text-sm">
              <span>{EVENT_LABEL[k]}</span>
              <Toggle label={EVENT_LABEL[k]} checked={!!c.events[k]} onChange={(v) => setC({ ...c, events: { ...c.events, [k]: v } })} />
            </div>
          ))}
        </div>
      </Section>

      <Section title="Bewegungsmelder">
        {sensors.length === 0 ? <p className="text-sm text-muted">Keine Bewegungsmelder in aspectra Home hinzugefügt.</p> : (
          <div className="flex flex-wrap gap-2">
            {sensors.map((s) => {
              const on = c.motion.includes(s.id)
              return <button key={s.id} onClick={() => setC({ ...c, motion: on ? c.motion.filter((x) => x !== s.id) : [...c.motion, s.id] })}
                className={cx('rounded-full border px-3 py-1.5 text-sm', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{s.name}</button>
            })}
          </div>
        )}
        <p className="text-xs text-muted">Hat das Gerät eine Kamera, hängt ntfy das aktuelle Bild an. Höchstens eine Meldung alle 2 Minuten je Melder.</p>
      </Section>

      <Section title="Ruhezeit">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          von <input type="time" value={c.quiet.from} onChange={(e) => setC({ ...c, quiet: { ...c.quiet, from: e.target.value } })} className="h-9 rounded-xl border border-line bg-chip px-2" />
          bis <input type="time" value={c.quiet.to} onChange={(e) => setC({ ...c, quiet: { ...c.quiet, to: e.target.value } })} className="h-9 rounded-xl border border-line bg-chip px-2" />
          {c.quiet.from && <Button size="sm" variant="ghost" onClick={() => setC({ ...c, quiet: { from: '', to: '' } })}>Keine</Button>}
        </div>
        <p className="text-xs text-muted">In der Ruhezeit kommen nur Fehler durch (z. B. Container abgestürzt, Backup fehlgeschlagen). Gleiche Meldungen höchstens alle 10 Minuten.</p>
      </Section>

      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-end"><Button variant="primary" loading={busy} disabled={!dirty} onClick={save}><Plus className="hidden" />Speichern</Button></div>
    </div>
  )
}
