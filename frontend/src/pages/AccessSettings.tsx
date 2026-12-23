// Settings → Apps & Freigaben: who sees Photos, Printing and aspectra Home,
// and whether Photos uses one shared Immich or everyone's own account.
import { FolderOpen, Check, HousePlug, Image, Printer } from 'lucide-react'
import { useEffect, useState } from 'react'
import { apiSrc, get, put, type App, type User } from '../lib/api'
import { loadAccess } from '../lib/access'
import { toast } from '../lib/live'
import { Button, cx, ErrorNote, Section, Spinner, Tabs } from '../components/ui'
import { Avatar } from '../components/Avatar'

type Rule = { who: 'all' | 'admins' | 'users'; users: number[] }
type Rules = { apps: Record<string, Rule>; photosMode: 'shared' | 'personal' }

const APPS = [
  { id: 'photos', label: 'aspectra Photos', icon: Image, tint: 'from-amber-400 to-rose-500' },
  { id: 'printing', label: 'aspectra Printing', icon: Printer, tint: 'from-orange-400 to-orange-600' },
  { id: 'smarthome', label: 'aspectra Home', icon: HousePlug, tint: 'from-teal-400 to-teal-700' },
  { id: 'files', label: 'Dateien', icon: FolderOpen, tint: 'from-sky-400 to-blue-600' },
]

export function AccessSettings() {
  const [r, setR] = useState<Rules | null>(null)
  const [saved, setSaved] = useState('')
  const [users, setUsers] = useState<User[]>([])
  const [store, setStore] = useState<App[]>([])
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => {
    get<Rules>('/access').then((x) => { setR(x); setSaved(JSON.stringify(x)) }).catch((e) => setErr(e.message))
    get<{ apps: App[] }>('/apps').then((x) => setStore(x.apps.filter((a) => a.installed))).catch(() => {})
    get<User[]>('/users').then((u) => setUsers(u.filter((x) => x.role !== 'admin'))).catch(() => {})
  }, [])
  if (!r) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const set = (app: string, patch: Partial<Rule>) => setR({ ...r, apps: { ...r.apps, [app]: { ...r.apps[app], ...patch } } })
  const dirty = JSON.stringify(r) !== saved
  return (
    <div className="max-w-2xl space-y-8">
      <p className="text-sm text-muted">Lege fest, wer welche App sieht. Administratoren sehen immer alles. Die Freigabe gilt auch für die Live-Daten und den Homescreen – nicht nur für die Taskleiste.</p>
      {APPS.map((a) => {
        const rule = r.apps[a.id] ?? { who: 'all', users: [] }
        return (
          <Section key={a.id} title={a.label}>
            <div className="space-y-4 rounded-2xl bg-chip p-4">
              <div className="flex flex-wrap items-center gap-3">
                <span className={cx('grid size-9 place-items-center rounded-xl bg-gradient-to-br text-white', a.tint)}><a.icon className="size-[18px]" /></span>
                <Tabs value={rule.who} onChange={(v) => set(a.id, { who: v })} items={[{ id: 'all', label: 'Alle Benutzer' }, { id: 'users', label: 'Ausgewählte' }, { id: 'admins', label: 'Nur Administratoren' }]} />
              </div>
              {rule.who === 'users' && <People users={users} chosen={rule.users} onChange={(x) => set(a.id, { users: x })} />}
              {a.id === 'photos' && (
                <div className="border-t border-line pt-4">
                  <div className="mb-2 text-sm font-medium">Verbindung zu Immich</div>
                  <Tabs value={r.photosMode} onChange={(v) => setR({ ...r, photosMode: v })} items={[{ id: 'shared', label: 'Gemeinsam' }, { id: 'personal', label: 'Jeder sein eigenes Immich' }]} />
                  <p className="mt-2 text-xs text-muted">{r.photosMode === 'personal'
                    ? 'Jeder Benutzer verbindet in aspectra Photos sein eigenes Immich-Konto (eigener API-Schlüssel). Niemand sieht die Fotos der anderen – auch du nicht. Die Adresse der Immich-App auf diesem Server ist vorausgefüllt. Deine bisherige Verbindung bleibt deine.'
                    : 'Alle sehen die Fotos des Immich-Kontos, das du in aspectra Photos verbunden hast.'}</p>
                </div>
              )}
            </div>
          </Section>
        )
      })}
      {store.length > 0 && (
        <Section title="Apps aus dem Store">
          <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4">
            {store.map((a) => {
              const rule = r.apps['app:' + a.id] ?? { who: 'all', users: [] }
              return (
                <div key={a.id} className="space-y-3 py-3">
                  <div className="flex items-center gap-3">
                    <img src={apiSrc(`/apps/${a.id}/icon`)} alt="" className="size-8 shrink-0 rounded-[9px]" />
                    <span className="min-w-0 flex-1 truncate text-sm" data-no-i18n>{a.name}</span>
                    <select aria-label={`Freigabe für ${a.name}`} value={rule.who} onChange={(e) => set('app:' + a.id, { users: rule.users, who: e.target.value as Rule['who'] })} className="h-9 max-w-[11rem] rounded-xl border border-line bg-[var(--panel)] px-2 text-sm">
                      <option value="all">Alle Benutzer</option><option value="users">Ausgewählte</option><option value="admins">Nur Administratoren</option>
                    </select>
                  </div>
                  {rule.who === 'users' && <People users={users} chosen={rule.users} onChange={(x) => set('app:' + a.id, { who: 'users', users: x })} />}
                </div>
              )
            })}
          </div>
          <p className="text-xs text-muted">Wer eine App nicht sehen darf, findet sie in aspectraOS nicht mehr. Unter ihrer eigenen Adresse bleibt sie im Heimnetz erreichbar, dort schützt die Anmeldung der App.</p>
        </Section>
      )}
      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-end">
        <Button variant="primary" loading={busy} disabled={!dirty} onClick={async () => {
          setBusy(true); setErr('')
          try { const x = await put<Rules>('/access', r); setR(x); setSaved(JSON.stringify(x)); loadAccess(); toast('success', 'Freigaben gespeichert') }
          catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
        }}>Speichern</Button>
      </div>
    </div>
  )
}

function People({ users, chosen, onChange }: { users: User[]; chosen: number[]; onChange: (ids: number[]) => void }) {
  if (users.length === 0) return <p className="text-sm text-muted">Es gibt noch keine Benutzer ohne Administratorrechte (Einstellungen → Benutzer).</p>
  return (
    <div className="flex flex-wrap gap-2">
      {users.map((u) => {
        const on = chosen.includes(u.id)
        return (
          <button key={u.id} onClick={() => onChange(on ? chosen.filter((x) => x !== u.id) : [...chosen, u.id])} aria-pressed={on}
            className={cx('flex items-center gap-2 rounded-full border py-1 pl-1 pr-3 text-sm transition', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>
            <Avatar user={u} className="size-6 text-[10px]" />{u.displayName}{on && <Check className="size-3.5 text-[var(--color-accent)]" />}
          </button>
        )
      })}
    </div>
  )
}
