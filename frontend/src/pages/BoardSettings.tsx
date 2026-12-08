// Settings → Kalender & Dienste: iCal subscriptions (calendar, waste collection)
// and the services the uptime widget checks.
import { CalendarDays, HeartPulse, Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, put } from '../lib/api'
import { toast } from '../lib/live'
import { Button, cx, ErrorNote, Input, Section, Spinner } from '../components/ui'

type Source = { id: string; name: string; kind: 'calendar' | 'waste'; url: string; user?: string; password?: string; color?: string }
type Monitor = { id: string; name: string; target: string; insecure: boolean }
const rid = () => Math.random().toString(36).slice(2, 10)
const COLORS = ['#4e9bd6', '#b5a9eb', '#3f9e6f', '#e0b92e', '#d9534f', '#8a6a43']

export function BoardSettings() {
  return (
    <div className="max-w-2xl space-y-10">
      <CalendarSources />
      <UptimeMonitors />
    </div>
  )
}

function CalendarSources() {
  const [list, setList] = useState<Source[] | null>(null)
  const [saved, setSaved] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { get<{ sources: Source[] }>('/calendar/sources').then((x) => { setList(x.sources); setSaved(JSON.stringify(x.sources)) }).catch((e) => setErr(e.message)) }, [])
  if (!list) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const set = (i: number, p: Partial<Source>) => setList(list.map((x, j) => (j === i ? { ...x, ...p } : x)))
  const dirty = JSON.stringify(list) !== saved
  return (
    <Section title="Kalender" action={<Button size="sm" variant="ghost" onClick={() => setList([...list, { id: rid(), name: '', kind: 'calendar', url: '', color: COLORS[list.length % COLORS.length] }])}><Plus className="size-4" />Kalender</Button>}>
      <p className="text-sm text-muted">Kalender-Abos im iCal-Format für die Widgets Kalender, Müllabfuhr und Nova. Die Adressen bleiben auf dem Server.</p>
      <details className="rounded-2xl bg-chip p-3 text-sm">
        <summary className="cursor-pointer">Wo finde ich die Adresse?</summary>
        <ul className="mt-2 list-disc space-y-1 pl-5 text-muted">
          <li><b className="text-[var(--fg)]">Nextcloud:</b> Kalender → „…“ am Kalender → „Link kopieren“ (abonnieren) oder als privater Kalender: https://cloud/remote.php/dav/calendars/BENUTZER/personal?export mit Benutzer und App-Passwort – dann lassen sich am Wandtablet über „+“ auch Termine eintragen.</li>
          <li><b className="text-[var(--fg)]">Google:</b> Kalendereinstellungen → „Privatadresse im iCal-Format“.</li>
          <li><b className="text-[var(--fg)]">Müllabfuhr:</b> Auf der Seite deiner Stadt oder des Entsorgers gibt es fast immer einen iCal- oder „Kalender abonnieren“-Link. Bio, Rest, Papier, Gelb und Glas werden am Titel erkannt.</li>
        </ul>
      </details>
      {list.length === 0 && <div className="rounded-2xl bg-chip p-4 text-sm text-muted"><CalendarDays className="mb-2 size-5" />Noch kein Kalender.</div>}
      {list.map((s, i) => (
        <div key={s.id} className="space-y-3 rounded-2xl bg-chip p-4">
          <div className="flex items-center gap-2">
            <input value={s.name} maxLength={40} onChange={(e) => set(i, { name: e.target.value })} placeholder="Name, z. B. Familie" aria-label="Name" className="min-w-0 flex-1 bg-transparent font-medium outline-none" />
            <select value={s.kind} onChange={(e) => set(i, { kind: e.target.value as Source['kind'] })} className="h-8 rounded-full border border-line bg-[var(--glass)] px-3 text-xs" aria-label="Art">
              <option value="calendar">Termine</option><option value="waste">Müllabfuhr</option>
            </select>
            <button onClick={() => setList(list.filter((_, j) => j !== i))} aria-label="Entfernen" className="text-muted hover:text-red-500"><Trash2 className="size-4" /></button>
          </div>
          <Input label="iCal-Adresse" value={s.url} onChange={(e) => set(i, { url: e.target.value })} placeholder="https://… oder webcal://…" />
          <div className="grid gap-3 sm:grid-cols-2">
            <Input label="Benutzer (optional)" value={s.user ?? ''} onChange={(e) => set(i, { user: e.target.value })} autoComplete="off" />
            <Input label="Passwort (optional)" type="password" value={s.password ?? ''} onChange={(e) => set(i, { password: e.target.value })} autoComplete="new-password" />
          </div>
          {s.kind === 'calendar' && <div className="flex items-center gap-2 text-sm"><span className="text-muted">Farbe</span>
            {COLORS.map((c) => <button key={c} aria-label={c} onClick={() => set(i, { color: c })} className={cx('size-6 rounded-full', s.color === c && 'ring-2 ring-offset-2 ring-offset-[var(--panel)]')} style={{ background: c, ['--tw-ring-color' as string]: c }} />)}
          </div>}
        </div>
      ))}
      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-end"><Button variant="primary" loading={busy} disabled={!dirty} onClick={async () => {
        setBusy(true); setErr('')
        try { const x = await put<{ sources: Source[] }>('/calendar/sources', list); setList(x.sources); setSaved(JSON.stringify(x.sources)); toast('success', 'Kalender gespeichert') }
        catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
      }}>Speichern</Button></div>
    </Section>
  )
}

function UptimeMonitors() {
  const [list, setList] = useState<Monitor[] | null>(null)
  const [saved, setSaved] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { get<{ monitors: Monitor[] }>('/uptime/monitors').then((x) => { setList(x.monitors); setSaved(JSON.stringify(x.monitors)) }).catch((e) => setErr(e.message)) }, [])
  if (!list) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const set = (i: number, p: Partial<Monitor>) => setList(list.map((x, j) => (j === i ? { ...x, ...p } : x)))
  const dirty = JSON.stringify(list) !== saved
  return (
    <Section title="Erreichbarkeit" action={<Button size="sm" variant="ghost" onClick={() => setList([...list, { id: rid(), name: '', target: '', insecure: false }])}><Plus className="size-4" />Dienst</Button>}>
      <p className="text-sm text-muted">aspectraOS prüft diese Dienste jede Minute. Fällt einer zweimal hintereinander aus, kommt eine Meldung (Einstellungen → Benachrichtigungen).</p>
      {list.length === 0 && <div className="rounded-2xl bg-chip p-4 text-sm text-muted"><HeartPulse className="mb-2 size-5" />Noch kein Dienst. Beispiele: Router (tcp://192.168.1.1:80), Nextcloud (https://cloud.example.de), Home Assistant.</div>}
      <div className="space-y-2">
        {list.map((m, i) => (
          <div key={m.id} className="flex flex-wrap items-center gap-2 rounded-2xl bg-chip p-3">
            <input value={m.name} maxLength={40} onChange={(e) => set(i, { name: e.target.value })} placeholder="Name" aria-label="Name" className="h-10 w-36 rounded-xl border border-line bg-[var(--glass)] px-3 text-sm" />
            <input value={m.target} onChange={(e) => set(i, { target: e.target.value })} placeholder="https://… oder tcp://host:port" aria-label="Adresse" className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-[var(--glass)] px-3 text-sm" />
            <label className="flex items-center gap-1.5 text-xs text-muted" title="Für eigene Zertifikate"><input type="checkbox" checked={m.insecure} onChange={(e) => set(i, { insecure: e.target.checked })} />Zertifikat nicht prüfen</label>
            <button onClick={() => setList(list.filter((_, j) => j !== i))} aria-label="Entfernen" className="text-muted hover:text-red-500"><Trash2 className="size-4" /></button>
          </div>
        ))}
      </div>
      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-end"><Button variant="primary" loading={busy} disabled={!dirty} onClick={async () => {
        setBusy(true); setErr('')
        try { const x = await put<{ monitors: Monitor[] }>('/uptime/monitors', list); setList(x.monitors); setSaved(JSON.stringify(x.monitors)); toast('success', 'Dienste gespeichert') }
        catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
      }}>Speichern</Button></div>
    </Section>
  )
}
