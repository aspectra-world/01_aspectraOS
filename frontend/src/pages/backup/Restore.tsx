// Going back: every backup as one entry in time, with everything in it, plus
// local restore points for aspectraOS' own settings.
import { ChevronRight, History, RotateCcw, ShieldCheck } from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { get, post } from '../../lib/api'
import { bytes, dateTime } from '../../lib/format'
import { LOC } from '../../lib/i18n'
import { toast, useLive } from '../../lib/live'
import { ask } from '../../components/Ask'
import { Button, cx, ErrorNote, Input, Modal, Section, Spinner, Tabs } from '../../components/ui'
import { Files, fileUrl, type Browse } from './Files'
import { startJob, type Data, type Point, type Ref, type Snapshot } from './types'

type Moment = { key: string; time: string; safety: boolean; main: Snapshot | null; containers: Snapshot[] }

function moments(list: Snapshot[]): Moment[] {
  const by = new Map<string, Moment>()
  for (const s of list) {
    const key = !s.safety && s.run ? s.run : s.id
    const m = by.get(key) ?? { key, time: s.time, safety: s.safety, main: null, containers: [] }
    if (s.host) m.containers.push(s); else m.main = s
    if (s.time < m.time) m.time = s.time
    by.set(key, m)
  }
  return [...by.values()].sort((a, b) => b.time.localeCompare(a.time))
}

const n = (x: number, one: string, many: string) => `${x} ${x === 1 ? one : many}`

function summary(m: Moment) {
  const s = m.main
  if (m.safety) return [...(s?.apps ?? []), ...(s?.vms ?? []).map((v) => 'VM ' + v.name), ...(s?.folders ?? []), ...m.containers.map((c) => `${c.host!.name}: ${c.container}`)].join(', ')
  return [s?.system && 'aspectraOS', s?.apps?.length && n(s.apps.length, 'App', 'Apps'), s?.vms?.length && n(s.vms.length, 'VM', 'VMs'), s?.folders?.length && n(s.folders.length, 'Ordner', 'Ordner'),
    m.containers.length && `${m.containers.length} Container`].filter(Boolean).join(' · ')
}

const REASON: Record<Point['reason'], string> = { daily: 'Täglich', manual: 'Von Hand', update: 'Vor einem Update', 'before-restore': 'Vor einer Wiederherstellung' }

export function Restore({ d, apps, vms, reload }: { d: Data; apps: Ref[]; vms: Ref[]; reload: () => void }) {
  const [snaps, setSnaps] = useState<Snapshot[] | null>(null)
  const [err, setErr] = useState('')
  const [sel, setSel] = useState<Moment | null>(null)
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(false)
  const [second, setSecond] = useState(false)
  const two = d.config.copy.enabled
  const jobVersion = useLive((s) => s.jobVersion)
  const has = !!d.config.target.type
  const load = () => { if (has) { setErr(''); get<{ snapshots: Snapshot[] }>('/backup/snapshots' + (two && second ? '?copy=1' : '')).then((x) => setSnaps(x.snapshots)).catch((e) => { setErr(e.message); setSnaps([]) }) } }
  useEffect(load, [has, d.state.lastOk, jobVersion, two, second]) // eslint-disable-line react-hooks/exhaustive-deps
  const list = useMemo(() => moments(snaps ?? []), [snaps])
  const rollback = async (p: Point) => {
    if (!(await ask({ title: 'Einstellungen zurücksetzen?', body: `aspectraOS kehrt zu den Einstellungen vom ${dateTime(p.time)} zurück und startet neu. Das dauert etwa zehn Sekunden. Apps, ihre Daten, VMs und das Backup-Ziel bleiben, wie sie sind. Der jetzige Stand wird vorher gemerkt.`, action: 'Zurücksetzen' }))) return
    startJob(`/backup/points/${p.id}/rollback`)
  }
  const picker = <Tabs value={second ? '2' : '1'} onChange={(v) => { setSnaps(null); setSecond(v === '2') }} items={[{ id: '1', label: 'Erstes Ziel' }, { id: '2', label: 'Zweites Ziel' }]} />
  return (
    <div className="space-y-8">
      <Section title="Aus einer Sicherung">
        {!has ? <p className="rounded-2xl bg-chip p-4 text-sm text-muted">Richte zuerst unter „Einrichten“ ein, wohin gesichert wird. Liegt dort schon eine ältere Sicherung, erscheint sie hier.</p>
          : !snaps ? <>{two && picker}<div className="flex items-center gap-2 text-sm text-muted"><Spinner className="size-4" />Sicherungen werden gelesen …</div></>
          : <>
            {two && picker}
            <ErrorNote>{err}</ErrorNote>
            {!err && list.length === 0 && <p className="rounded-2xl bg-chip p-4 text-sm text-muted">Noch keine Sicherung an diesem Ziel.</p>}
            {list.length > 0 && <div className="overflow-hidden rounded-2xl border border-line">
              {(more ? list : list.slice(0, 8)).map((m) => (
                <button key={m.key} onClick={() => setSel(m)} className="flex w-full items-center gap-3 border-b border-line px-4 py-3 text-left text-sm transition last:border-0 hover:bg-chip">
                  {m.safety ? <RotateCcw className="size-4 shrink-0 text-muted" /> : <History className="size-4 shrink-0 text-muted" />}
                  <span className="min-w-0 flex-1"><span className="block">{new Date(m.time).toLocaleString(LOC, { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' })}</span>
                    <span className="block truncate text-xs text-muted">{m.safety && <span>Vor einer Wiederherstellung: </span>}<span>{summary(m)}</span></span></span>
                  <ChevronRight className="size-4 shrink-0 text-muted" />
                </button>
              ))}
              {!more && list.length > 8 && <button onClick={() => setMore(true)} className="w-full px-4 py-2.5 text-sm text-[var(--color-accent)]">Ältere anzeigen</button>}
            </div>}
          </>}
        {has && <Connect onDone={() => { reload(); setSnaps(null); load() }} />}
      </Section>

      <Section title="Einstellungen schnell zurücksetzen" action={<Button size="sm" variant="ghost" loading={busy} onClick={async () => { setBusy(true); try { await post('/backup/points'); reload(); toast('success', 'Stand gemerkt') } catch (e) { toast('error', 'Sicherung', (e as Error).message) } finally { setBusy(false) } }}>Jetzigen Stand merken</Button>}>
        <p className="text-sm text-muted">aspectraOS merkt sich seine Einstellungen täglich und vor jedem Update auf dem Server selbst. Zurück geht es in Sekunden, auch ohne NAS.</p>
        {d.points.length === 0 ? <p className="rounded-2xl bg-chip p-4 text-sm text-muted">Noch kein Stand gemerkt.</p> : <div className="overflow-hidden rounded-2xl border border-line">
          {d.points.map((p) => (
            <div key={p.id} className="flex items-center gap-3 border-b border-line px-4 py-2.5 text-sm last:border-0">
              <div className="min-w-0 flex-1"><div>{dateTime(p.time)}</div><div className="truncate text-xs text-muted"><span>{REASON[p.reason] ?? p.reason}</span><span> · {p.version} · {bytes(p.size)}</span></div></div>
              <Button size="sm" variant="ghost" disabled={!d.managed} onClick={() => rollback(p)}><RotateCcw className="size-4" />Zurück</Button>
            </div>
          ))}
        </div>}
      </Section>
      <Details m={sel} apps={apps} vms={vms} managed={d.managed} onClose={() => setSel(null)} />
    </div>
  )
}

function Details({ m, apps, vms, managed, onClose }: { m: Moment | null; apps: Ref[]; vms: Ref[]; managed: boolean; onClose: () => void }) {
  const when = m ? new Date(m.time).toLocaleString(LOC, { dateStyle: 'medium', timeStyle: 'short' }) : ''
  const s = m?.main
  const [files, setFiles] = useState<Browse | null>(null)
  const go = async (title: string, body: string, req: Record<string, unknown>) => {
    if (!(await ask({ title, body, action: 'Wiederherstellen' }))) return
    onClose()
    startJob('/backup/restore', req)
  }
  const Item = ({ name, hint, onClick, off, look, href }: { name: string; hint?: ReactNode; onClick: () => void; off?: boolean; look?: () => void; href?: string }) => (
    <div className="flex items-center gap-3 border-b border-line py-2.5 last:border-0">
      <div className="min-w-0 flex-1"><div className="truncate" data-no-i18n>{name}</div>{hint && <div className="text-xs text-muted">{hint}</div>}</div>
      {look && <button className="shrink-0 px-1 text-[var(--color-accent)]" onClick={look}>Dateien</button>}
      {href && <a className="shrink-0 px-1 text-[var(--color-accent)]" download href={href} title="Alle Daten des Containers als TAR-Archiv">Laden</a>}
      <Button size="sm" disabled={off} onClick={onClick}>Wiederherstellen</Button>
    </div>
  )
  const hosts = new Map<string, Snapshot[]>()
  m?.containers.forEach((c) => hosts.set(c.host!.name, [...(hosts.get(c.host!.name) ?? []), c]))
  const Group = ({ title, children }: { title: string; children: ReactNode }) => <div><div className="mb-1 text-xs font-medium text-muted">{title}</div>{children}</div>
  return <>
    <Modal open={!!m && !files} onClose={onClose} title={`Stand vom ${when}`}>
      {m && <div className="space-y-5 text-sm">
        <p className="flex gap-2 rounded-xl bg-chip px-3 py-2.5 text-muted"><ShieldCheck className="mt-0.5 size-4 shrink-0" /><span>Der jetzige Stand wird vorher gesichert. Gefällt dir das Ergebnis nicht, kommst du genauso wieder zurück.</span></p>
        {s?.system && <Group title="Dieser Server">
          <Item name="aspectraOS" hint="Einstellungen, Benutzer, Automationen. Startet kurz neu." off={!managed} onClick={() => go('aspectraOS zurücksetzen?', `Einstellungen, Benutzer und Automationen kehren zum Stand vom ${when} zurück. aspectraOS startet dafür neu, das dauert etwa zehn Sekunden. Apps und VMs bleiben, wie sie sind.`, { snapshot: s.id, system: true })} />
        </Group>}
        {!!s?.apps?.length && <Group title="Apps">{s.apps.map((id) => ({ id, a: apps.find((x) => x.id === id)?.name ?? id })).map(({ id, a }) => <Item key={id} name={a} look={() => setFiles({ snapshot: s.id, name: a, app: id })} onClick={() => go(`${a} wiederherstellen?`, `Die Daten von ${a} kehren zum Stand vom ${when} zurück. Die App ist währenddessen nicht erreichbar.`, { snapshot: s.id, app: id })} />)}</Group>}
        {!!s?.vms?.length && <Group title="Virtuelle Maschinen">{s.vms.map((v) => <Item key={v.id} name={v.name} hint={!vms.some((x) => x.id === v.id) && 'Gibt es nicht mehr, wird neu angelegt'} onClick={() => go(`VM „${v.name}“ wiederherstellen?`, `Festplatte und Einstellungen der VM kehren zum Stand vom ${when} zurück. Läuft sie, wird sie heruntergefahren und danach wieder gestartet.`, { snapshot: s.id, vm: v.id })} />)}</Group>}
        {!!s?.folders?.length && <Group title="Ordner">{s.folders.map((f) => <Item key={f} name={f} look={() => setFiles({ snapshot: s.id, name: f, folder: f })} onClick={() => go('Ordner wiederherstellen?', `Alle Dateien in ${f} kehren zum Stand vom ${when} zurück, gelöschte kommen wieder. Dateien, die seitdem dazugekommen sind, bleiben.`, { snapshot: s.id, folder: f })} />)}</Group>}
        {[...hosts].map(([name, cs]) => <Group key={name} title={cs[0].host!.id === 'local' ? 'Eigene Container' : `Docker-Host ${name}`}>{cs.map((c) => <Item key={c.id} name={c.container} href={fileUrl(c.id, '/')} onClick={() => go(`${c.container} wiederherstellen?`, `Die Daten des Containers kehren zum Stand vom ${when} zurück. Er wird dafür kurz angehalten. Gibt es ihn nicht mehr, wird er neu angelegt.`, { snapshot: c.id, host: c.host!.id, container: c.container })} />)}</Group>)}
        {s?.system && !m.safety && <div className={cx('rounded-2xl border border-line p-4')}>
          <div className="font-medium">Neuer oder kaputter Server?</div>
          <p className="mb-3 mt-1 text-xs text-muted">Holt aspectraOS, alle Apps, VMs, Ordner und eigenen Container aus dieser Sicherung auf einmal zurück. Container auf anderen Docker-Hosts stellst du danach einzeln wieder her.</p>
          <Button size="sm" disabled={!managed} onClick={() => go('Alles wiederherstellen?', `aspectraOS, alle Apps, VMs und Ordner werden durch den Stand vom ${when} ersetzt. Das kann lange dauern, am Ende startet aspectraOS neu. Danach meldest du dich mit den Zugangsdaten aus der Sicherung an.`, { snapshot: s.id, all: true })}>Alles wiederherstellen</Button>
        </div>}
      </div>}
    </Modal>
    <Files b={files} when={when} onClose={() => setFiles(null)} />
  </>
}

/** Take over a backup made with another key (new or reinstalled server). */
function Connect({ onDone }: { onDone: () => void }) {
  const [open, setOpen] = useState(false)
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  return <>
    <button className="text-sm text-[var(--color-accent)]" onClick={() => { setOpen(true); setKey(''); setErr('') }}>Vorhandene Sicherung verbinden</button>
    <Modal open={open} onClose={() => setOpen(false)} title="Vorhandene Sicherung verbinden">
      <form className="space-y-4 text-sm" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try { await post('/backup/connect', { key }); setOpen(false); toast('success', 'Sicherung verbunden'); onDone() } catch (x) { setErr((x as Error).message) } finally { setBusy(false) }
      }}>
        <p className="text-muted">Nach einer Neuinstallation oder auf einem neuen Server: Gib den Schlüssel ein, den du damals aufbewahrt hast. aspectraOS liest dann die alten Sicherungen und setzt sie fort.</p>
        <Input label="Schlüssel der Sicherung" value={key} onChange={(e) => setKey(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} />
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={() => setOpen(false)}>Abbrechen</Button><Button type="submit" variant="primary" loading={busy} disabled={key.trim().length < 8}>Verbinden</Button></div>
      </form>
    </Modal>
  </>
}
