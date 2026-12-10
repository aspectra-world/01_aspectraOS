// Settings → Sicherungen: scheduled restic backups (USB/NAS, S3, REST server, WebDAV/Nextcloud),
// restore test, snapshots and restoring single apps or virtual machines.
import { Check, Copy, Download, FlaskConical, HardDrive, History, Play, RotateCcw, ShieldCheck } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, post, put, type Job } from '../lib/api'
import { toast, trackJob, useLive } from '../lib/live'
import { bytes, dateTime } from '../lib/format'
import { ask } from '../components/Ask'
import { Badge, Button, cx, ErrorNote, Input, Modal, Section, Spinner, Toggle } from '../components/ui'
import { LOC } from '../lib/i18n'

type Target = { type: '' | 'local' | 's3' | 'rest' | 'webdav'; path: string; url: string; bucket: string; user: string; secret: string; vendor: string }
type Config = {
  target: Target; schedule: { enabled: boolean; at: string; days: number[] }; keep: { daily: number; weekly: number; monthly: number }
  apps: string[]; vms: string[] | null; skipVms: boolean; stopApps: boolean; autoCheck: boolean; keySaved: boolean
}
type State = { lastRun: number; lastOk: number; lastError: string; warning: string; lastAdded: number; lastTotal: number; lastCheck: number; checkOk: boolean; checkError: string }
type Ref = { id: string; name: string }
type Snapshot = { id: string; short_id: string; time: string; apps: string[] | null; vms: Ref[] | null }

const TARGETS = [
  { id: 'local', label: 'USB-Platte / NAS', hint: 'Eingehängter Ordner' },
  { id: 'webdav', label: 'WebDAV / Nextcloud', hint: 'Über rclone' },
  { id: 's3', label: 'S3', hint: 'AWS, Backblaze, MinIO …' },
  { id: 'rest', label: 'restic REST-Server', hint: 'z. B. auf dem NAS' },
] as const
const DAYS = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa']

export function ResticBackups() {
  const [d, setD] = useState<{ config: Config; state: State; installed: boolean; managed: boolean } | null>(null)
  const [c, setC] = useState<Config | null>(null)
  const [saved, setSaved] = useState('')
  const [apps, setApps] = useState<string[]>([])
  const [vms, setVms] = useState<Ref[]>([])
  const [snaps, setSnaps] = useState<Snapshot[] | null>(null)
  const [snapErr, setSnapErr] = useState('')
  const [key, setKey] = useState('')
  const [restore, setRestore] = useState<Snapshot | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const jobVersion = useLive((s) => s.jobVersion)
  const load = () => get<{ config: Config; state: State; installed: boolean; managed: boolean }>('/backup').then((x) => {
    setD(x); setC((cur) => cur && JSON.stringify(cur) !== saved ? cur : x.config); setSaved(JSON.stringify(x.config))
  }).catch((e) => setErr(e.message))
  useEffect(() => {
    load(); get<{ apps: { id: string; installed: boolean }[] }>('/apps').then((x) => setApps(x.apps.filter((a) => a.installed).map((a) => a.id))).catch(() => {})
    get<{ vms: Ref[] }>('/vms').then((x) => setVms(x.vms.map((v) => ({ id: v.id, name: v.name })))).catch(() => {})
  }, []) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (d) load() }, [jobVersion]) // eslint-disable-line react-hooks/exhaustive-deps
  if (!d || !c) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const t = c.target
  const setT = (p: Partial<Target>) => setC({ ...c, target: { ...t, ...p } })
  const dirty = JSON.stringify(c) !== saved
  const ready = !!d.config.target.type && !dirty
  const save = async () => {
    setBusy(true); setErr('')
    try { const x = await put<Config>('/backup', c); setC(x); setSaved(JSON.stringify(x)); toast('success', 'Sicherung gespeichert') }
    catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const job = async (path: string) => { try { trackJob(await post<Job>(path)) } catch (e) { toast('error', 'Sicherung', (e as Error).message) } }
  const st = d.state

  if (!d.installed) return (
    <div className="max-w-2xl space-y-3 rounded-2xl bg-chip p-5 text-sm">
      <div className="flex items-center gap-2 font-medium"><HardDrive className="size-4" />restic fehlt</div>
      <p className="text-muted">Für Sicherungen braucht aspectraOS die Programme restic und rclone. Neue Installationen haben sie schon.</p>
      {d.managed ? <Button variant="primary" size="sm" onClick={() => job('/system/restic')}>restic installieren</Button>
        : <p className="text-xs text-muted">In der Entwicklungsumgebung bitte das Backend-Image neu bauen.</p>}
    </div>
  )

  return (
    <div className="max-w-2xl space-y-8">
      <div className="grid gap-3 sm:grid-cols-3">
        <div className="rounded-2xl bg-chip p-4">
          <div className="text-xs text-muted">Letzte Sicherung</div>
          <div className={cx('mt-1 font-semibold', st.lastError && 'text-red-500')}>{st.lastOk ? dateTime(st.lastOk) : 'noch keine'}</div>
          {st.lastError ? <div className="mt-1 line-clamp-2 text-xs text-red-500">{st.lastError}</div> : st.lastOk > 0 && <div className="text-xs text-muted">{bytes(st.lastAdded)} neu · {bytes(st.lastTotal)} gesamt</div>}
          {!st.lastError && st.warning && <div className="mt-1 line-clamp-2 text-xs text-amber-500">{st.warning}</div>}
        </div>
        <div className="rounded-2xl bg-chip p-4">
          <div className="text-xs text-muted">Wiederherstellungstest</div>
          <div className={cx('mt-1 font-semibold', st.lastCheck > 0 && !st.checkOk && 'text-red-500')}>{st.lastCheck ? (st.checkOk ? 'bestanden' : 'fehlgeschlagen') : 'noch nicht'}</div>
          <div className="text-xs text-muted">{st.lastCheck ? dateTime(st.lastCheck) : ''}</div>
        </div>
        <div className="rounded-2xl bg-chip p-4">
          <div className="text-xs text-muted">Zeitplan</div>
          <div className="mt-1 font-semibold">{d.config.schedule.enabled ? `${d.config.schedule.at} Uhr` : 'aus'}</div>
          <div className="text-xs text-muted">{d.config.schedule.enabled ? (d.config.schedule.days.length ? d.config.schedule.days.map((x) => DAYS[x]).join(', ') : 'täglich') : 'nur von Hand'}</div>
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button variant="primary" disabled={!ready} title={!ready ? 'Zuerst Ziel einrichten und speichern' : ''} onClick={() => job('/backup/run')}><Play className="size-4" />Jetzt sichern</Button>
        <Button disabled={!ready || !st.lastOk} onClick={() => job('/backup/check')}><FlaskConical className="size-4" />Wiederherstellung testen</Button>
        <Button variant="ghost" disabled={!ready} onClick={() => { setSnapErr(''); setSnaps(null); get<{ snapshots: Snapshot[] }>('/backup/snapshots').then((x) => setSnaps(x.snapshots)).catch((e) => setSnapErr(e.message)) }}><History className="size-4" />Snapshots anzeigen</Button>
      </div>
      {snapErr && <ErrorNote>{snapErr}</ErrorNote>}
      {snaps && (
        <div className="overflow-hidden rounded-2xl border border-line">
          {snaps.length === 0 && <p className="p-4 text-sm text-muted">Noch keine Snapshots.</p>}
          {snaps.map((s) => (
            <div key={s.id} className="flex items-center gap-3 border-b border-line px-4 py-3 text-sm last:border-0">
              <span className="font-mono text-xs text-muted">{s.short_id}</span>
              <div className="min-w-0 flex-1"><div>{new Date(s.time).toLocaleString(LOC)}</div><div className="truncate text-xs text-muted">{[...(s.apps ?? []), ...(s.vms ?? []).map((v) => 'VM ' + v.name)].join(', ') || 'nur aspectraOS'}</div></div>
              <Button size="sm" variant="ghost" disabled={!s.apps?.length && !s.vms?.length} onClick={() => setRestore(s)}><RotateCcw className="size-4" />Wiederherstellen</Button>
            </div>
          ))}
        </div>
      )}

      <Section title="Ziel">
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          {TARGETS.map((x) => (
            <button key={x.id} onClick={() => setT({ type: x.id })} className={cx('rounded-2xl border p-3 text-left text-sm', t.type === x.id ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line bg-chip hover:border-[var(--color-accent)]/50')}>
              <div className="font-medium">{x.label}</div><div className="text-xs text-muted">{x.hint}</div>
            </button>
          ))}
        </div>
        {t.type === 'local' && <Input label="Ordner" value={t.path} onChange={(e) => setT({ path: e.target.value })} placeholder="/mnt/usb/aspectra-backup" hint="Die Platte oder Freigabe muss eingehängt sein (Einstellungen → Speicher)." />}
        {t.type === 'webdav' && <div className="grid gap-3 sm:grid-cols-2">
          <div className="sm:col-span-2"><Input label="WebDAV-Adresse" value={t.url} onChange={(e) => setT({ url: e.target.value })} placeholder="https://cloud.example.de/remote.php/dav/files/BENUTZER" hint="Nextcloud: Dateien → Einstellungen unten links → WebDAV" /></div>
          <Input label="Benutzer" value={t.user} onChange={(e) => setT({ user: e.target.value })} autoComplete="off" />
          <Input label="App-Passwort" type="password" value={t.secret} onChange={(e) => setT({ secret: e.target.value })} autoComplete="new-password" hint="Nextcloud: Einstellungen → Sicherheit → App-Passwort" />
          <Input label="Ordner" value={t.path} onChange={(e) => setT({ path: e.target.value })} placeholder="aspectra-backup" />
          <label className="block text-sm"><span className="mb-1.5 block text-muted">Anbieter</span>
            <select value={t.vendor} onChange={(e) => setT({ vendor: e.target.value })} className="h-10 w-full rounded-xl border border-line bg-chip px-2"><option value="nextcloud">Nextcloud</option><option value="owncloud">ownCloud</option><option value="other">Anderer</option></select></label>
        </div>}
        {t.type === 's3' && <div className="grid gap-3 sm:grid-cols-2">
          <Input label="Endpunkt" value={t.url} onChange={(e) => setT({ url: e.target.value })} placeholder="https://s3.eu-central-1.amazonaws.com" />
          <Input label="Bucket" value={t.bucket} onChange={(e) => setT({ bucket: e.target.value })} />
          <Input label="Zugangsschlüssel" value={t.user} onChange={(e) => setT({ user: e.target.value })} autoComplete="off" />
          <Input label="Geheimer Schlüssel" type="password" value={t.secret} onChange={(e) => setT({ secret: e.target.value })} autoComplete="new-password" />
          <Input label="Pfad im Bucket (optional)" value={t.path} onChange={(e) => setT({ path: e.target.value })} />
        </div>}
        {t.type === 'rest' && <div className="grid gap-3 sm:grid-cols-2">
          <div className="sm:col-span-2"><Input label="Adresse" value={t.url} onChange={(e) => setT({ url: e.target.value })} placeholder="http://192.168.1.5:8000" /></div>
          <Input label="Benutzer (optional)" value={t.user} onChange={(e) => setT({ user: e.target.value })} autoComplete="off" />
          <Input label="Passwort" type="password" value={t.secret} onChange={(e) => setT({ secret: e.target.value })} autoComplete="new-password" />
          <Input label="Pfad (optional)" value={t.path} onChange={(e) => setT({ path: e.target.value })} />
        </div>}
      </Section>

      <Section title="Was wird gesichert">
        <p className="text-sm text-muted">Immer: Einstellungen, Benutzer und Datenbank von aspectraOS. Dazu die Daten der Apps:</p>
        <div className="flex flex-wrap gap-2">
          <button onClick={() => setC({ ...c, apps: [] })} className={cx('rounded-full border px-3 py-1.5 text-sm', c.apps.length === 0 ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>Alle Apps</button>
          {apps.map((a) => { const on = c.apps.includes(a); return (
            <button key={a} onClick={() => setC({ ...c, apps: on ? c.apps.filter((x) => x !== a) : [...c.apps, a] })} className={cx('rounded-full border px-3 py-1.5 text-sm', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{a}</button>
          ) })}
        </div>
        {(vms.length > 0 || !!c.vms?.length) && <>
          <p className="text-sm text-muted">Virtuelle Maschinen (Festplatte, Einstellungen und UEFI-Variablen). Sie laufen während der Sicherung weiter; mit dem QEMU-Gast-Agent in der VM ist der Stand so sauber wie nach dem Herunterfahren.</p>
          <div className="flex flex-wrap gap-2">
            <button onClick={() => setC({ ...c, vms: [], skipVms: false })} className={cx('rounded-full border px-3 py-1.5 text-sm', !c.skipVms && !c.vms?.length ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>Alle VMs</button>
            {vms.map((v) => { const on = !c.skipVms && !!c.vms?.includes(v.id); return (
              <button key={v.id} onClick={() => { const cur = c.vms ?? []; setC({ ...c, skipVms: false, vms: on ? cur.filter((x) => x !== v.id) : [...cur, v.id] }) }} className={cx('rounded-full border px-3 py-1.5 text-sm', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{v.name}</button>
            ) })}
            <button onClick={() => setC({ ...c, vms: [], skipVms: true })} className={cx('rounded-full border px-3 py-1.5 text-sm', c.skipVms ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>Keine VMs</button>
          </div>
        </>}
        <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4 text-sm">
          <div className="flex items-center justify-between gap-3 py-3"><div><div>Apps während der Sicherung anhalten</div><div className="text-xs text-muted">Sorgt für saubere Datenbanken, die Apps sind dafür kurz nicht erreichbar.</div></div><Toggle label="Apps anhalten" checked={c.stopApps} onChange={(v) => setC({ ...c, stopApps: v })} /></div>
          <div className="flex items-center justify-between gap-3 py-3"><div><div>Wöchentlicher Wiederherstellungstest</div><div className="text-xs text-muted">Sonntags nach der Sicherung: Stichprobe prüfen und Datenbank probeweise zurückholen.</div></div><Toggle label="Test" checked={c.autoCheck} onChange={(v) => setC({ ...c, autoCheck: v })} /></div>
        </div>
      </Section>

      <Section title="Zeitplan und Aufbewahrung">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <Toggle label="Zeitplan" checked={c.schedule.enabled} onChange={(v) => setC({ ...c, schedule: { ...c.schedule, enabled: v } })} />
          <span>automatisch um</span>
          <input type="time" value={c.schedule.at} onChange={(e) => setC({ ...c, schedule: { ...c.schedule, at: e.target.value } })} className="h-9 rounded-xl border border-line bg-chip px-2" />
          {DAYS.map((x, i) => { const on = c.schedule.days.includes(i); return <button key={x} onClick={() => setC({ ...c, schedule: { ...c.schedule, days: on ? c.schedule.days.filter((y) => y !== i) : [...c.schedule.days, i] } })} className={cx('size-9 rounded-full text-xs', on ? 'bg-[var(--color-accent)] text-white' : 'bg-chip')}>{x}</button> })}
          {c.schedule.days.length === 0 && <span className="text-xs text-muted">täglich</span>}
        </div>
        <div className="grid grid-cols-3 gap-3 sm:max-w-md">
          {(['daily', 'weekly', 'monthly'] as const).map((k) => (
            <Input key={k} label={{ daily: 'Tage', weekly: 'Wochen', monthly: 'Monate' }[k]} inputMode="numeric" value={String(c.keep[k])} onChange={(e) => setC({ ...c, keep: { ...c.keep, [k]: +e.target.value.replace(/\D/g, '') } })} />
          ))}
        </div>
        <p className="text-xs text-muted">So viele tägliche, wöchentliche und monatliche Stände bleiben erhalten. Gleiche Daten werden nur einmal gespeichert.</p>
      </Section>

      <Section title="Schlüssel">
        <div className={cx('space-y-3 rounded-2xl p-4 text-sm', c.keySaved ? 'bg-chip' : 'border border-amber-500/40 bg-amber-500/10')}>
          <p>Alle Sicherungen sind mit diesem Schlüssel verschlüsselt. <b>Ohne ihn lässt sich nichts wiederherstellen</b> – auch nicht von dir, wenn dieser Server kaputtgeht. Bewahre ihn im Passwortmanager oder ausgedruckt auf.</p>
          {key ? <div className="flex items-center gap-2"><code className="min-w-0 flex-1 break-all rounded-xl bg-[var(--glass)] px-3 py-2 font-mono text-xs">{key}</code>
            <button aria-label="Kopieren" onClick={() => { navigator.clipboard.writeText(key); toast('success', 'Schlüssel kopiert') }} className="text-muted"><Copy className="size-4" /></button>
            <a aria-label="Herunterladen" download="aspectra-backup-schluessel.txt" href={`data:text/plain;charset=utf-8,${encodeURIComponent(`aspectraOS Backup-Schlüssel (restic)\n\n${key}\n\nWiederherstellen: restic -r <Ziel> restore latest --target /\n`)}`} className="text-muted"><Download className="size-4" /></a></div>
            : <Button size="sm" onClick={async () => { if (await ask({ title: 'Schlüssel anzeigen?', body: 'Der Schlüssel wird angezeigt und im Protokoll vermerkt.', action: 'Anzeigen', danger: false })) post<{ key: string }>('/backup/key').then((x) => setKey(x.key)).catch((e) => toast('error', 'Schlüssel', e.message)) }}><ShieldCheck className="size-4" />Schlüssel anzeigen</Button>}
          <label className="flex items-center gap-2"><input type="checkbox" checked={c.keySaved} onChange={(e) => setC({ ...c, keySaved: e.target.checked })} />Ich habe den Schlüssel sicher aufbewahrt</label>
        </div>
      </Section>

      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-end"><Button variant="primary" loading={busy} disabled={!dirty} onClick={save}><Check className="size-4" />Speichern</Button></div>

      <Modal open={!!restore} onClose={() => setRestore(null)} title="Wiederherstellen">
        {restore && <div className="space-y-4 text-sm">
          <p className="text-muted">Stand vom {new Date(restore.time).toLocaleString(LOC)}. Eine App wird angehalten, ihre Daten werden ersetzt; die bisherigen bleiben daneben als Kopie liegen. Eine VM muss ausgeschaltet sein und wird komplett ersetzt – eine gelöschte VM kommt zurück.</p>
          <div className="flex flex-wrap gap-2">
            {restore.apps?.map((a) => <Button key={a} onClick={async () => {
              if (!(await ask({ title: `${a} wiederherstellen?`, body: `Die aktuellen Daten von ${a} werden durch den Stand vom ${new Date(restore.time).toLocaleString(LOC)} ersetzt.`, action: 'Wiederherstellen' }))) return
              setRestore(null)
              try { trackJob(await post<Job>('/backup/restore', { snapshot: restore.id, app: a })) } catch (e) { toast('error', a, (e as Error).message) }
            }}><Badge tone="accent">{a}</Badge></Button>)}
            {restore.vms?.map((v) => <Button key={v.id} onClick={async () => {
              const exists = vms.some((x) => x.id === v.id)
              if (!(await ask({ title: `VM „${v.name}“ wiederherstellen?`, danger: exists, action: 'Wiederherstellen',
                body: exists ? `Festplatte und Einstellungen der VM werden durch den Stand vom ${new Date(restore.time).toLocaleString(LOC)} ersetzt. Was seitdem in der VM passiert ist, geht verloren.` : `Die VM kommt mit dem Stand vom ${new Date(restore.time).toLocaleString(LOC)} zurück.` }))) return
              setRestore(null)
              try { trackJob(await post<Job>('/backup/restore', { snapshot: restore.id, vm: v.id })) } catch (e) { toast('error', v.name, (e as Error).message) }
            }}><Badge tone="accent">VM {v.name}</Badge></Button>)}
          </div>
        </div>}
      </Modal>
    </div>
  )
}
