// Settings → Sicherungen: status on top, then restoring and setting up.
import { Check, Copy, Download, HardDrive, Play, ShieldAlert, ShieldCheck, ShieldQuestion } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, post, put } from '../lib/api'
import { toast, useLive } from '../lib/live'
import { bytes, dateTime } from '../lib/format'
import { ask } from '../components/Ask'
import { Button, cx, ErrorNote, Input, Section, Spinner, Tabs, Toggle } from '../components/ui'
import { Restore } from './backup/Restore'
import { TargetForm } from './backup/TargetForm'
import { What } from './backup/What'
import { chip, DAYS, startJob, type Config, type Data, type Ref, type Target } from './backup/types'

const PLACE = (t: Target) => ({ smb: `${t.host}/${t.share}`, nfs: `${t.host}${t.share}`, local: t.path, webdav: t.url.replace(/^https?:\/\//, '').split('/')[0], s3: t.bucket, rest: t.url.replace(/^https?:\/\//, ''), '': '' })[t.type]

export function ResticBackups() {
  const [d, setD] = useState<Data | null>(null)
  const [c, setC] = useState<Config | null>(null)
  const [saved, setSaved] = useState('')
  const [tab, setTab] = useState<'restore' | 'setup'>('restore')
  const [apps, setApps] = useState<Ref[]>([])
  const [vms, setVms] = useState<Ref[]>([])
  const [hosts, setHosts] = useState<Ref[]>([])
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const jobVersion = useLive((s) => s.jobVersion)
  const load = (first = false) => get<Data>('/backup').then((x) => {
    setD(x); setC((cur) => cur && JSON.stringify(cur) !== saved ? cur : x.config); setSaved(JSON.stringify(x.config))
    if (first && !x.config.target.type) setTab('setup')
  }).catch((e) => setErr(e.message))
  useEffect(() => {
    load(true)
    get<{ apps: { id: string; name: string; installed: boolean }[] }>('/apps').then((x) => setApps(x.apps.filter((a) => a.installed).map((a) => ({ id: a.id, name: a.name || a.id })))).catch(() => {})
    get<{ vms: Ref[] }>('/vms').then((x) => setVms(x.vms.map((v) => ({ id: v.id, name: v.name })))).catch(() => {})
    get<Ref[]>('/docker/hosts').then((x) => setHosts(x.map((h) => ({ id: h.id, name: h.name })))).catch(() => {})
  }, []) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (d) load() }, [jobVersion]) // eslint-disable-line react-hooks/exhaustive-deps
  if (!d || !c) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />

  if (!d.installed) return (
    <div className="max-w-2xl space-y-3 rounded-2xl bg-chip p-5 text-sm">
      <div className="flex items-center gap-2 font-medium"><HardDrive className="size-4" />restic fehlt</div>
      <p className="text-muted">Für Sicherungen braucht aspectraOS die Programme restic und rclone. Neue Installationen haben sie schon.</p>
      {d.managed ? <Button variant="primary" size="sm" onClick={() => startJob('/system/restic')}>restic installieren</Button>
        : <p className="text-xs text-muted">In der Entwicklungsumgebung bitte das Backend-Image neu bauen.</p>}
    </div>
  )

  const set = (p: Partial<Config>) => setC({ ...c, ...p })
  const dirty = JSON.stringify(c) !== saved
  const st = d.state, cfg = d.config
  const ready = !!cfg.target.type
  const save = async () => {
    setBusy(true); setErr('')
    try { const x = await put<Config>('/backup', c); setC(x); setSaved(JSON.stringify(x)); setD({ ...d, config: x }); toast('success', 'Sicherung gespeichert') }
    catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const bad = !!st.lastError || (st.lastCheck > 0 && !st.checkOk)
  const Icon = bad ? ShieldAlert : st.lastOk ? ShieldCheck : ShieldQuestion
  const plan = cfg.schedule.enabled ? `${cfg.schedule.days.length ? cfg.schedule.days.map((x) => DAYS[x]).join(', ') : 'täglich'} um ${cfg.schedule.at} Uhr` : 'nur von Hand'

  return (
    <div className="max-w-2xl space-y-6">
      <div className="flex flex-wrap items-center gap-4 rounded-3xl bg-chip p-5">
        <span className={cx('grid size-11 shrink-0 place-items-center rounded-2xl', bad ? 'bg-red-500/15 text-red-500' : st.warning ? 'bg-amber-500/15 text-amber-500' : st.lastOk ? 'bg-emerald-500/15 text-emerald-500' : 'bg-[var(--glass)] text-muted')}><Icon className="size-5" /></span>
        <div className="min-w-0 flex-1 basis-56">
          <div className="font-display text-[17px]">{st.lastError ? 'Letzte Sicherung fehlgeschlagen' : !ready ? 'Noch nicht eingerichtet' : st.lastOk ? 'Gesichert' : 'Noch keine Sicherung'}</div>
          <div className="text-sm text-muted">{st.lastOk > 0 ? <span>Zuletzt {dateTime(st.lastOk)}</span> : <span>{ready ? 'Starte die erste von Hand.' : 'Wähle, wohin gesichert wird.'}</span>}</div>
          {ready && <div className="truncate text-xs text-muted"><span data-no-i18n>{PLACE(cfg.target)}</span><span> · </span><span>{plan}</span></div>}
        </div>
        {ready && <Button variant="primary" disabled={dirty} title={dirty ? 'Erst speichern' : ''} onClick={() => startJob('/backup/run')}><Play className="size-4" />Jetzt sichern</Button>}
        {st.lastError ? <p className="w-full text-sm text-red-500">{st.lastError}</p> : st.warning && <p className="w-full text-sm text-amber-600 dark:text-amber-300">{st.warning}</p>}
        {cfg.copy.enabled && st.copyError && <p className="w-full text-sm text-amber-600 dark:text-amber-300"><span>Kopie auf das zweite Ziel fehlgeschlagen: </span><span>{st.copyError}</span></p>}
        {st.lastCheck > 0 && !st.checkOk && <p className="w-full text-sm text-red-500">{st.checkError}</p>}
      </div>
      {ready && !cfg.keySaved && <button onClick={() => setTab('setup')} className="w-full rounded-2xl border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-left text-sm">Bewahre den Schlüssel auf. Ohne ihn ist die Sicherung nach einem Defekt des Servers wertlos.</button>}

      <Tabs value={tab} onChange={setTab} items={[{ id: 'restore', label: 'Wiederherstellen' }, { id: 'setup', label: 'Einrichten' }]} />

      {tab === 'restore' ? <Restore d={d} apps={apps} vms={vms} reload={load} /> : <div className="space-y-8">
        <Section title="Wohin"><TargetForm t={c.target} set={(p) => set({ target: { ...c.target, ...p } })} nasReady={d.nasReady} managed={d.managed} />
          {c.target.type && <Second c={c} set={set} d={d} dirty={dirty} />}
        </Section>
        <Section title="Was"><What c={c} set={set} apps={apps} vms={vms} folders={d.folders} hosts={hosts} /></Section>
        <Section title="Wann">
          <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4 text-sm">
            <div className="space-y-3 py-4">
              <div className="flex items-center justify-between gap-3"><div><div className="font-medium">Automatisch sichern</div><div className="text-xs text-muted">War der Server zu der Zeit aus, wird die Sicherung nachgeholt.</div></div><Toggle label="Automatisch sichern" checked={c.schedule.enabled} onChange={(v) => set({ schedule: { ...c.schedule, enabled: v } })} /></div>
              {c.schedule.enabled && <div className="flex flex-wrap items-center gap-1.5">
                <input type="time" aria-label="Uhrzeit" value={c.schedule.at} onChange={(e) => set({ schedule: { ...c.schedule, at: e.target.value } })} className="mr-2 h-9 rounded-xl border border-line bg-transparent px-2" />
                {[1, 2, 3, 4, 5, 6, 0].map((i) => { const on = !c.schedule.days.length || c.schedule.days.includes(i); return <button key={i} aria-pressed={on} onClick={() => { const cur = c.schedule.days.length ? c.schedule.days : [0, 1, 2, 3, 4, 5, 6]; const next = on ? cur.filter((y) => y !== i) : [...cur, i]; if (next.length) set({ schedule: { ...c.schedule, days: next.length === 7 ? [] : next.sort() } }) }} className={cx('size-9 rounded-full text-xs transition', on ? 'bg-[var(--color-accent)] text-white' : 'border border-line text-muted')}>{DAYS[i]}</button> })}
              </div>}
            </div>
            <div className="space-y-3 py-4">
              <div><div className="font-medium">Aufbewahren</div><div className="text-xs text-muted">So viele Tage, Wochen und Monate kannst du zurück. Gleiche Daten belegen nur einmal Platz.</div></div>
              <div className="grid max-w-sm grid-cols-3 gap-2 [&_label>span]:first-letter:uppercase">
                {(['daily', 'weekly', 'monthly'] as const).map((k) => (
                  <Input key={k} label={{ daily: 'Tage', weekly: 'Wochen', monthly: 'Monate' }[k]} inputMode="numeric" value={String(c.keep[k])} onChange={(e) => set({ keep: { ...c.keep, [k]: +e.target.value.replace(/\D/g, '') } })} />
                ))}
              </div>
            </div>
            <div className="flex items-center justify-between gap-3 py-4"><div><div className="font-medium">Sonntags probeweise wiederherstellen</div><div className="text-xs text-muted">{st.lastCheck > 0 && st.checkOk ? <span>Zuletzt bestanden: {dateTime(st.lastCheck)}</span> : <span>Prüft, ob die Sicherung wirklich lesbar ist.</span>}</div>
              {ready && st.lastOk > 0 && <button className="mt-1 text-xs text-[var(--color-accent)]" onClick={() => startJob('/backup/check')}>Jetzt prüfen</button>}</div><Toggle label="Sonntags probeweise wiederherstellen" checked={c.autoCheck} onChange={(v) => set({ autoCheck: v })} /></div>
          </div>
          {st.lastTotal > 0 && <p className="text-xs text-muted">Letzte Sicherung: {bytes(st.lastTotal)} gelesen, davon {bytes(st.lastAdded)} neu gespeichert.</p>}
        </Section>
        <Section title="Schlüssel">
          <div className={cx('space-y-3 rounded-2xl p-4 text-sm', c.keySaved ? 'bg-chip' : 'border border-amber-500/40 bg-amber-500/10')}>
            <p>Alles wird vor dem Speichern verschlüsselt. <b>Ohne diesen Schlüssel lässt sich nichts wiederherstellen</b>, wenn der Server kaputtgeht. Bewahre ihn im Passwortmanager oder ausgedruckt auf.</p>
            {key ? <div className="flex items-center gap-2"><code className="min-w-0 flex-1 break-all rounded-xl bg-[var(--glass)] px-3 py-2 font-mono text-xs">{key}</code>
              <button aria-label="Kopieren" onClick={() => { navigator.clipboard.writeText(key); toast('success', 'Schlüssel kopiert') }} className="text-muted"><Copy className="size-4" /></button>
              <a aria-label="Herunterladen" download="aspectra-backup-schluessel.txt" href={`data:text/plain;charset=utf-8,${encodeURIComponent(`aspectraOS Backup-Schlüssel (restic)\n\n${key}\n\nNeuer Server: Einstellungen → Sicherungen → Ziel einrichten → Wiederherstellen → Vorhandene Sicherung verbinden\nVon Hand: restic -r <Ziel> restore latest --target /\n`)}`} className="text-muted"><Download className="size-4" /></a></div>
              : <Button size="sm" onClick={async () => { if (await ask({ title: 'Schlüssel anzeigen?', body: 'Der Schlüssel wird angezeigt und im Protokoll vermerkt.', action: 'Anzeigen', danger: false })) post<{ key: string }>('/backup/key').then((x) => setKey(x.key)).catch((e) => toast('error', 'Schlüssel', e.message)) }}><ShieldCheck className="size-4" />Schlüssel anzeigen</Button>}
            <label className="flex items-center gap-2"><input type="checkbox" className="size-4 accent-[var(--color-accent)]" checked={c.keySaved} onChange={(e) => set({ keySaved: e.target.checked })} />Ich habe den Schlüssel sicher aufbewahrt</label>
          </div>
        </Section>
        <ErrorNote>{err}</ErrorNote>
        {dirty && <div className="sticky bottom-3 z-10 flex items-center justify-between gap-3 rounded-2xl border border-line bg-[var(--glass-strong)] px-4 py-3 text-sm shadow-lg backdrop-blur-xl">
          <span className="text-muted">Nicht gespeichert</span>
          <div className="flex gap-2"><Button size="sm" variant="ghost" onClick={() => { setC(JSON.parse(saved)); setErr('') }}>Verwerfen</Button><Button size="sm" variant="primary" loading={busy} onClick={save}><Check className="size-4" />Speichern</Button></div>
        </div>}
      </div>}
    </div>
  )
}

/** A copy in another place: quiet until switched on. */
function Second({ c, set, d, dirty }: { c: Config; set: (p: Partial<Config>) => void; d: Data; dirty: boolean }) {
  const x = c.copy
  const up = (p: Partial<Config['copy']>) => set({ copy: { ...x, ...p } })
  return (
    <div className="space-y-4 rounded-2xl bg-chip p-4 text-sm">
      <div className="flex items-center justify-between gap-3">
        <div><div className="font-medium">Zusätzlich an einen zweiten Ort kopieren</div><div className="text-xs text-muted">Etwa vom NAS in die Cloud. Hilft, wenn NAS und Server zusammen ausfallen.</div></div>
        <Toggle label="Zusätzlich an einen zweiten Ort kopieren" checked={x.enabled} onChange={(enabled) => up({ enabled })} />
      </div>
      {x.enabled && <>
        <TargetForm t={x.target} set={(p) => up({ target: { ...x.target, ...p } })} nasReady={d.nasReady} managed={d.managed} />
        <div className="flex flex-wrap gap-2">
          {[true, false].map((w) => <button key={String(w)} aria-pressed={x.weekly === w} className={chip(x.weekly === w)} onClick={() => up({ weekly: w, keep: w ? { daily: 0, weekly: 4, monthly: 12 } : { daily: 7, weekly: 4, monthly: 12 } })}>{w ? 'Einmal pro Woche' : 'Nach jeder Sicherung'}</button>)}
        </div>
        <p className="text-xs text-muted">Hebt {x.weekly ? '4 Wochen und 12 Monate' : '7 Tage, 4 Wochen und 12 Monate'} auf. Derselbe Schlüssel öffnet beide Ziele.</p>
        {d.config.copy.enabled && <div className="flex flex-wrap items-center gap-3">
          <Button size="sm" disabled={dirty || !d.state.lastOk} onClick={() => startJob('/backup/copy')}>Jetzt kopieren</Button>
          {d.state.copyOk > 0 && <span className="text-xs text-muted">Zuletzt kopiert: {dateTime(d.state.copyOk)}</span>}
        </div>}
      </>}
    </div>
  )
}
