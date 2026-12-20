// Settings → Automationen: "when … if … then …" rules, with templates.
import { ArrowDown, ArrowUp, Clock, Pencil, Play, Plus, Trash2, Zap } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { get, post, put } from '../lib/api'
import { toast } from '../lib/live'
import { Button, cx, ErrorNote, Input, Modal, Spinner, Toggle } from '../components/ui'
import { EVENT_LABEL } from './NotifySettings'
import { NovaEmpty } from '../components/Nova'
import { LOC } from '../lib/i18n'

type Trigger = { type: 'time' | 'event' | 'state'; at?: string; days?: number[]; event?: string; key?: string; entity?: string; to?: string }
type Condition = { type: 'state' | 'time' | 'anyone_home' | 'nobody_home' | 'price_below'; entity?: string; state?: string; after?: string; before?: string; ct?: number }
type Action = { type: 'home' | 'notify' | 'container' | 'wall' | 'wait' | 'updates_check' | 'containers_update'; entity?: string; service?: string; data?: Record<string, unknown>; title?: string; body?: string; container?: string; op?: string; wall?: string; seconds?: number; all?: boolean; targets?: string[] }
type Rule = { id: string; name: string; enabled: boolean; trigger: Trigger; conditions: Condition[]; actions: Action[] }
type Run = { at: number; result: string }
type Entity = { id: string; label: string; domain: string }

const rid = () => Math.random().toString(36).slice(2, 10)
const DAYS = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa']
const TRIGGER_EVENTS = { ...EVENT_LABEL, 'print.cooled': 'Druck fertig und Düse abgekühlt (< 50 °C)' } as Record<string, string>
const SERVICES: Record<string, { id: string; label: string }[]> = {
  light: [{ id: 'turn_on', label: 'einschalten' }, { id: 'turn_off', label: 'ausschalten' }, { id: 'toggle', label: 'umschalten' }],
  switch: [{ id: 'turn_on', label: 'einschalten' }, { id: 'turn_off', label: 'ausschalten' }, { id: 'toggle', label: 'umschalten' }],
  input_boolean: [{ id: 'turn_on', label: 'einschalten' }, { id: 'turn_off', label: 'ausschalten' }],
  fan: [{ id: 'turn_on', label: 'einschalten' }, { id: 'turn_off', label: 'ausschalten' }],
  cover: [{ id: 'open_cover', label: 'öffnen' }, { id: 'close_cover', label: 'schließen' }],
  climate: [{ id: 'turn_on', label: 'einschalten' }, { id: 'turn_off', label: 'ausschalten' }],
  scene: [{ id: 'turn_on', label: 'aktivieren' }], script: [{ id: 'turn_on', label: 'starten' }],
}

const TEMPLATES: { label: string; rule: Omit<Rule, 'id'> }[] = [
  { label: 'Drucker ausschalten, wenn der Druck fertig und abgekühlt ist', rule: { name: 'Drucker nach dem Druck aus', enabled: true, trigger: { type: 'event', event: 'print.cooled' }, conditions: [],
    actions: [{ type: 'home', entity: '', service: 'turn_off' }, { type: 'notify', title: 'Drucker ausgeschaltet', body: '{body}' }] } },
  { label: 'Container nachts aktualisieren (3 Uhr)', rule: { name: 'Container nachts aktualisieren', enabled: true, trigger: { type: 'time', at: '03:00', days: [] }, conditions: [],
    actions: [{ type: 'containers_update', all: false, targets: [] }] } },
  { label: 'Wandtablet um 23 Uhr abdunkeln', rule: { name: 'Wandtablet nachts', enabled: true, trigger: { type: 'time', at: '23:00', days: [] }, conditions: [], actions: [{ type: 'wall', wall: 'dim' }] } },
  { label: 'Abgestürzten Container neu starten', rule: { name: 'Container neu starten', enabled: true, trigger: { type: 'event', event: 'container.died', key: '' }, conditions: [],
    actions: [{ type: 'wait', seconds: 10 }, { type: 'container', container: '', op: 'restart' }, { type: 'notify', title: 'Container neu gestartet', body: '{title}' }] } },
  { label: 'Licht bei Bewegung (abends)', rule: { name: 'Licht bei Bewegung', enabled: true, trigger: { type: 'state', entity: '', to: 'on' }, conditions: [{ type: 'time', after: '18:00', before: '23:30' }],
    actions: [{ type: 'home', entity: '', service: 'turn_on' }] } },
]

export function AutomationSettings() {
  const [rules, setRules] = useState<Rule[] | null>(null)
  const [runs, setRuns] = useState<Record<string, Run>>({})
  const [edit, setEdit] = useState<Rule | null>(null)
  const [entities, setEntities] = useState<Entity[]>([])
  const [err, setErr] = useState('')
  const load = () => get<{ rules: Rule[]; runs: Record<string, Run> }>('/automations').then((x) => { setRules(x.rules); setRuns(x.runs) }).catch((e) => setErr(e.message))
  useEffect(() => {
    load()
    get<{ devices: { name: string; status: string; entities: { id: string; domain: string; name: string }[] }[] }>('/home/devices')
      .then((o) => setEntities(o.devices.filter((d) => d.status === 'added').flatMap((d) => d.entities.map((e) => ({ id: e.id, domain: e.domain, label: e.name === d.name ? d.name : `${d.name} · ${e.name}` })))))
      .catch(() => {})
  }, [])
  if (!rules) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const save = async (next: Rule[]) => {
    try { const x = await put<{ rules: Rule[]; runs: Record<string, Run> }>('/automations', next); setRules(x.rules); setRuns(x.runs); return true }
    catch (e) { toast('error', 'Automationen', (e as Error).message); return false }
  }
  return (
    <div className="max-w-2xl space-y-6">
      <p className="text-sm text-muted">Wenn etwas passiert, macht aspectraOS etwas – ganz ohne Home Assistant zu öffnen. Die Automationen laufen auf dem Server, auch wenn kein Browser offen ist.</p>
      <div className="flex flex-wrap gap-2">
        <Button variant="primary" size="sm" onClick={() => setEdit({ id: rid(), name: 'Neue Automation', enabled: true, trigger: { type: 'time', at: '07:00', days: [] }, conditions: [], actions: [] })}><Plus className="size-4" />Neue Automation</Button>
        <select value="" onChange={(e) => { const t = TEMPLATES[+e.target.value]; if (t) setEdit({ ...structuredClone(t.rule), id: rid() }) }} className="h-8 rounded-xl border border-line bg-chip px-2 text-sm" aria-label="Vorlage">
          <option value="">Vorlage wählen …</option>{TEMPLATES.map((t, i) => <option key={i} value={i}>{t.label}</option>)}
        </select>
      </div>
      {rules.length === 0 && <div className="rounded-2xl bg-chip"><NovaEmpty pose="think" title="Noch keine Automation">Starte mit einer Vorlage, z. B. „Drucker ausschalten, wenn der Druck fertig ist“.</NovaEmpty></div>}
      <div className="space-y-2">
        {rules.map((r) => {
          const run = runs[r.id]
          return (
            <div key={r.id} className="flex items-center gap-3 rounded-2xl bg-chip p-3.5">
              <span className="grid size-9 shrink-0 place-items-center rounded-xl text-[var(--color-accent)]" style={{ background: 'var(--app-tile)', boxShadow: 'var(--app-tile-edge)' }}>{r.trigger.type === 'time' ? <Clock className="size-4" /> : <Zap className="size-4" />}</span>
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium">{r.name}</div>
                <div className="truncate text-xs text-muted">{summary(r, entities)}</div>
                {run && <div className={cx('truncate text-[11px]', run.result === 'ok' ? 'text-emerald-500' : 'text-amber-500')}>Zuletzt {new Date(run.at * 1000).toLocaleString(LOC)}: {run.result === 'ok' ? 'ausgeführt' : run.result}</div>}
              </div>
              <Toggle label="Aktiv" checked={r.enabled} onChange={(v) => save(rules.map((x) => (x.id === r.id ? { ...x, enabled: v } : x)))} />
              <button title="Jetzt ausführen" aria-label="Jetzt ausführen" onClick={async () => { try { await post(`/automations/${r.id}/run`); toast('success', r.name, 'Wird ausgeführt'); setTimeout(load, 1500) } catch (e) { toast('error', r.name, (e as Error).message) } }} className="text-muted hover:text-[var(--fg)]"><Play className="size-4" /></button>
              <button title="Bearbeiten" aria-label="Bearbeiten" onClick={() => setEdit(structuredClone(r))} className="text-muted hover:text-[var(--fg)]"><Pencil className="size-4" /></button>
            </div>
          )
        })}
      </div>
      <RuleEditor rule={edit} entities={entities} onClose={() => setEdit(null)}
        onDelete={async (id) => { if (await save(rules.filter((x) => x.id !== id))) setEdit(null) }}
        onSave={async (r) => { const exists = rules.some((x) => x.id === r.id); if (await save(exists ? rules.map((x) => (x.id === r.id ? r : x)) : [...rules, r])) { setEdit(null); toast('success', 'Automation gespeichert', r.name) } }} />
    </div>
  )
}

type Host = { id: string; name: string; online: boolean }
type Ctr = { id: string; name: string; image: string }

/** Which containers a nightly update may touch: all with a new image, or the ones ticked here. */
function ContainerTargets({ all, targets, onChange }: { all: boolean; targets: string[]; onChange: (all: boolean, targets: string[]) => void }) {
  const [hosts, setHosts] = useState<{ key: string; name: string; containers: Ctr[] | null; error?: string }[]>([])
  useEffect(() => {
    if (all) return
    get<Host[]>('/docker/hosts').catch(() => [] as Host[]).then((hs) => {
      const list = [{ id: '', name: 'Dieser Server', online: true }, ...hs]
      setHosts(list.map((h) => ({ key: h.id || 'local', name: h.name, containers: null, error: h.online ? undefined : 'nicht erreichbar' })))
      list.filter((h) => h.online).forEach((h) =>
        get<Ctr[]>(`/docker/containers${h.id ? `?host=${encodeURIComponent(h.id)}` : ''}`)
          // apps from the App Store update under Updates → Apps (versions, migrations)
          .then((cs) => setHosts((x) => x.map((y) => (y.key === (h.id || 'local') ? { ...y, containers: cs.filter((c) => !c.name.startsWith('aspectra-app-')) } : y))))
          .catch((e) => setHosts((x) => x.map((y) => (y.key === (h.id || 'local') ? { ...y, error: (e as Error).message } : y)))))
    })
  }, [all])
  const toggle = (t: string) => onChange(false, targets.includes(t) ? targets.filter((x) => x !== t) : [...targets, t])
  // chosen once, but no longer there (renamed, removed): shown so they can be unticked
  const loaded = hosts.length > 0 && hosts.every((h) => h.containers || h.error)
  const known = new Set(hosts.flatMap((h) => (h.containers ?? []).map((c) => `${h.key}/${c.name}`)))
  const gone = loaded ? targets.filter((t) => !known.has(t) && !hosts.some((h) => h.error && t.startsWith(h.key + '/'))) : []
  return (
    <div className="min-w-0 basis-full space-y-2 sm:basis-auto sm:flex-1">
      <select value={all ? 'all' : 'some'} onChange={(e) => onChange(e.target.value === 'all', targets)} className="h-10 w-full rounded-xl border border-line bg-chip px-2" aria-label="Welche Container">
        <option value="some">Nur ausgewählte Container</option><option value="all">Alle Container mit Update</option>
      </select>
      {all ? <p className="text-xs text-muted">Prüft zuerst und aktualisiert dann jeden Container mit neuem Image, einen nach dem anderen. Apps aus dem App Store gehören zu Updates → Apps.</p> : (
        <div className="max-h-64 space-y-3 overflow-y-auto rounded-xl bg-chip p-2">
          {hosts.length === 0 && <Spinner />}
          {hosts.map((h) => (
            <div key={h.key}>
              <div className="px-1 pb-1 text-xs font-medium text-muted">{h.name}</div>
              {h.error ? <p className="px-1 text-xs text-muted">{h.error}</p> : !h.containers ? <Spinner /> : h.containers.length === 0 ? <p className="px-1 text-xs text-muted">Keine Container</p> : (
                <div className="space-y-0.5">
                  {h.containers.map((c) => {
                    const t = `${h.key}/${c.name}`
                    return (
                      <label key={t} className="flex cursor-pointer items-center gap-2.5 rounded-lg px-1.5 py-1.5 text-sm hover:bg-[var(--glass)]">
                        <input type="checkbox" checked={targets.includes(t)} onChange={() => toggle(t)} className="size-4 accent-[var(--color-accent)]" />
                        <span className="min-w-0 flex-1 truncate">{c.name}</span>
                        <span className="hidden max-w-[45%] truncate text-xs text-muted sm:inline">{c.image}</span>
                      </label>
                    )
                  })}
                </div>
              )}
            </div>
          ))}
          {gone.length > 0 && (
            <div>
              <div className="px-1 pb-1 text-xs font-medium text-muted">Nicht mehr vorhanden</div>
              {gone.map((t) => (
                <label key={t} className="flex cursor-pointer items-center gap-2.5 rounded-lg px-1.5 py-1.5 text-sm text-muted hover:bg-[var(--glass)]">
                  <input type="checkbox" checked onChange={() => toggle(t)} className="size-4 accent-[var(--color-accent)]" />
                  <span className="min-w-0 flex-1 truncate">{t.split('/').slice(1).join('/')}</span>
                </label>
              ))}
            </div>
          )}
        </div>
      )}
      {!all && <p className="text-xs text-muted">{targets.length === 0 ? 'Noch kein Container gewählt.' : `${targets.length} ausgewählt – nur die mit neuem Image werden aktualisiert.`}</p>}
    </div>
  )
}

function entityLabel(entities: Entity[], id?: string) { return entities.find((e) => e.id === id)?.label ?? id ?? '?' }

function summary(r: Rule, entities: Entity[]) {
  const t = r.trigger
  const when = t.type === 'time' ? `Um ${t.at}${t.days?.length ? ` (${t.days.map((d) => DAYS[d]).join(', ')})` : ' täglich'}`
    : t.type === 'event' ? `Bei „${TRIGGER_EVENTS[t.event ?? ''] ?? t.event}“${t.key ? ` (${t.key})` : ''}`
    : `Wenn ${entityLabel(entities, t.entity)}${t.to ? ` → ${t.to}` : ' sich ändert'}`
  return `${when} · ${r.actions.length} Aktion${r.actions.length === 1 ? '' : 'en'}`
}

function EntityPick({ value, onChange, entities, domains, label }: { value?: string; onChange: (v: string) => void; entities: Entity[]; domains?: string[]; label: string }) {
  const list = domains ? entities.filter((e) => domains.includes(e.domain)) : entities
  return (
    <select value={value ?? ''} onChange={(e) => onChange(e.target.value)} aria-label={label} className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-chip px-2 text-sm">
      <option value="">{label} …</option>{list.map((e) => <option key={e.id} value={e.id}>{e.label}</option>)}
    </select>
  )
}

function RuleEditor({ rule, entities, onClose, onSave, onDelete }: { rule: Rule | null; entities: Entity[]; onClose: () => void; onSave: (r: Rule) => void; onDelete: (id: string) => void }) {
  const [r, setR] = useState<Rule | null>(rule)
  useEffect(() => setR(rule), [rule])
  const controllable = useMemo(() => Object.keys(SERVICES), [])
  if (!r) return <Modal open={false} onClose={onClose} title="">{null}</Modal>
  const t = r.trigger
  const setT = (p: Partial<Trigger>) => setR({ ...r, trigger: { ...t, ...p } })
  const setA = (i: number, p: Partial<Action>) => setR({ ...r, actions: r.actions.map((a, j) => (j === i ? { ...a, ...p } : a)) })
  const setC = (i: number, p: Partial<Condition>) => setR({ ...r, conditions: r.conditions.map((c, j) => (j === i ? { ...c, ...p } : c)) })
  const moveA = (i: number, d: number) => { const a = [...r.actions]; [a[i], a[i + d]] = [a[i + d], a[i]]; setR({ ...r, actions: a }) }
  return (
    <Modal open onClose={onClose} title="Automation" wide>
      <div className="space-y-5 text-sm">
        <Input label="Name" value={r.name} maxLength={60} onChange={(e) => setR({ ...r, name: e.target.value })} />

        <div className="space-y-2 rounded-2xl bg-chip p-3">
          <div className="kicker">Wenn</div>
          <select value={t.type} onChange={(e) => setT({ type: e.target.value as Trigger['type'] })} className="h-10 w-full rounded-xl border border-line bg-[var(--glass)] px-2">
            <option value="time">eine Uhrzeit erreicht ist</option><option value="event">ein Ereignis eintritt</option><option value="state">sich ein Gerät ändert</option>
          </select>
          {t.type === 'time' && <div className="flex flex-wrap items-center gap-2">
            <input type="time" value={t.at ?? '07:00'} onChange={(e) => setT({ at: e.target.value })} className="h-10 rounded-xl border border-line bg-[var(--glass)] px-2" />
            {DAYS.map((d, i) => { const on = t.days?.includes(i); return <button key={d} onClick={() => setT({ days: on ? t.days!.filter((x) => x !== i) : [...(t.days ?? []), i] })} className={cx('size-9 rounded-full text-xs', on ? 'bg-[var(--color-accent)] text-white' : 'bg-[var(--glass)]')}>{d}</button> })}
            <span className="text-xs text-muted">{t.days?.length ? '' : 'jeden Tag'}</span>
          </div>}
          {t.type === 'event' && <div className="flex flex-wrap gap-2">
            <select value={t.event ?? ''} onChange={(e) => setT({ event: e.target.value })} className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-[var(--glass)] px-2">
              <option value="">Ereignis …</option>{Object.entries(TRIGGER_EVENTS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </select>
            <input value={t.key ?? ''} onChange={(e) => setT({ key: e.target.value })} placeholder="nur für … (Drucker-/Containername, optional)" className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-[var(--glass)] px-2" />
          </div>}
          {t.type === 'state' && <div className="flex flex-wrap gap-2">
            <EntityPick value={t.entity} onChange={(v) => setT({ entity: v })} entities={entities} label="Gerät" />
            <input value={t.to ?? ''} onChange={(e) => setT({ to: e.target.value })} placeholder="neuer Zustand, z. B. on (leer = jede Änderung)" className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-[var(--glass)] px-2" />
          </div>}
        </div>

        <div className="space-y-2 rounded-2xl bg-chip p-3">
          <div className="flex items-center justify-between"><span className="kicker">Nur wenn (optional)</span>
            <Button size="sm" variant="ghost" onClick={() => setR({ ...r, conditions: [...r.conditions, { type: 'time', after: '18:00', before: '23:00' }] })}><Plus className="size-3.5" />Bedingung</Button></div>
          {r.conditions.map((c, i) => (
            <div key={i} className="flex flex-wrap items-center gap-2">
              <select value={c.type} onChange={(e) => setC(i, { type: e.target.value as Condition['type'] })} className="h-10 rounded-xl border border-line bg-[var(--glass)] px-2">
                <option value="time">Uhrzeit zwischen</option><option value="state">Gerät ist</option>
                <option value="anyone_home">jemand ist zu Hause</option><option value="nobody_home">niemand ist zu Hause</option><option value="price_below">Strompreis unter</option>
              </select>
              {c.type === 'price_below' ? <><input inputMode="decimal" value={String(c.ct ?? '')} onChange={(e) => setC(i, { ct: parseFloat(e.target.value.replace(',', '.')) || 0 })} className="h-10 w-20 rounded-xl border border-line bg-[var(--glass)] px-2 text-center" /> ct/kWh</>
                : c.type === 'anyone_home' || c.type === 'nobody_home' ? <span className="text-xs text-muted">(Personen aus Home Assistant)</span>
                : c.type === 'time' ? <>
                <input type="time" value={c.after ?? ''} onChange={(e) => setC(i, { after: e.target.value })} className="h-10 rounded-xl border border-line bg-[var(--glass)] px-2" />und
                <input type="time" value={c.before ?? ''} onChange={(e) => setC(i, { before: e.target.value })} className="h-10 rounded-xl border border-line bg-[var(--glass)] px-2" />
              </> : <>
                <EntityPick value={c.entity} onChange={(v) => setC(i, { entity: v })} entities={entities} label="Gerät" />
                <input value={c.state ?? ''} onChange={(e) => setC(i, { state: e.target.value })} placeholder="Zustand, z. B. off" className="h-10 w-36 rounded-xl border border-line bg-[var(--glass)] px-2" />
              </>}
              <button onClick={() => setR({ ...r, conditions: r.conditions.filter((_, j) => j !== i) })} aria-label="Entfernen" className="text-muted"><Trash2 className="size-4" /></button>
            </div>
          ))}
        </div>

        <div className="space-y-2 rounded-2xl bg-chip p-3">
          <div className="flex items-center justify-between"><span className="kicker">Dann</span>
            <select value="" onChange={(e) => e.target.value && setR({ ...r, actions: [...r.actions, { type: e.target.value as Action['type'], ...(e.target.value === 'wait' ? { seconds: 60 } : e.target.value === 'wall' ? { wall: 'dim' } : e.target.value === 'container' ? { op: 'restart' } : e.target.value === 'containers_update' ? { all: false, targets: [] } : {}) }] })}
              className="h-8 rounded-full border border-line bg-[var(--glass)] px-3 text-xs" aria-label="Aktion hinzufügen">
              <option value="">+ Aktion</option><option value="home">Gerät schalten</option><option value="notify">Benachrichtigung senden</option>
              <option value="container">Container starten/stoppen</option><option value="updates_check">Nach Updates suchen</option><option value="containers_update">Container aktualisieren</option>
              <option value="wall">Wandtablet abdunkeln/wecken</option><option value="wait">Warten</option>
            </select></div>
          {r.actions.length === 0 && <p className="text-xs text-muted">Noch keine Aktion.</p>}
          {r.actions.map((a, i) => (
            <div key={i} className="flex flex-wrap items-center gap-2 rounded-xl bg-[var(--glass)] p-2">
              <span className="w-5 text-center text-xs text-muted">{i + 1}.</span>
              {a.type === 'home' && <>
                <EntityPick value={a.entity} onChange={(v) => { const ok = SERVICES[v.split('.')[0]] ?? SERVICES.switch; setA(i, { entity: v, service: ok.some((x) => x.id === a.service) ? a.service : ok[0].id }) }} entities={entities} domains={controllable} label="Gerät" />
                <select value={a.service ?? ''} onChange={(e) => setA(i, { service: e.target.value })} className="h-10 rounded-xl border border-line bg-chip px-2">
                  {(SERVICES[(a.entity ?? '').split('.')[0]] ?? SERVICES.switch).map((s) => <option key={s.id} value={s.id}>{s.label}</option>)}
                </select>
              </>}
              {a.type === 'notify' && <div className="grid min-w-0 flex-1 gap-2">
                <input value={a.title ?? ''} onChange={(e) => setA(i, { title: e.target.value })} placeholder="Titel" className="h-10 rounded-xl border border-line bg-chip px-2" />
                <input value={a.body ?? ''} onChange={(e) => setA(i, { body: e.target.value })} placeholder="Text – {title}, {body}, {key} werden ersetzt" className="h-10 rounded-xl border border-line bg-chip px-2" />
              </div>}
              {a.type === 'container' && <>
                <input value={a.container ?? ''} onChange={(e) => setA(i, { container: e.target.value })} placeholder="Containername" className="h-10 min-w-0 flex-1 rounded-xl border border-line bg-chip px-2" />
                <select value={a.op} onChange={(e) => setA(i, { op: e.target.value })} className="h-10 rounded-xl border border-line bg-chip px-2"><option value="restart">neu starten</option><option value="start">starten</option><option value="stop">stoppen</option></select>
              </>}
              {a.type === 'updates_check' && <span className="min-w-0 flex-1 text-sm">Nach neuen Versionen suchen <span className="text-muted">(Apps, System, Container)</span></span>}
              {a.type === 'containers_update' && <ContainerTargets all={!!a.all} targets={a.targets ?? []} onChange={(all, targets) => setA(i, { all, targets })} />}
              {a.type === 'wall' && <select value={a.wall} onChange={(e) => setA(i, { wall: e.target.value })} className="h-10 rounded-xl border border-line bg-chip px-2"><option value="dim">Wandtablets abdunkeln</option><option value="wake">Wandtablets wecken</option></select>}
              {a.type === 'wait' && <span className="flex items-center gap-2">warte <input inputMode="numeric" value={String(a.seconds ?? 60)} onChange={(e) => setA(i, { seconds: +e.target.value.replace(/\D/g, '') })} className="h-10 w-20 rounded-xl border border-line bg-chip px-2 text-center" /> Sekunden</span>}
              <span className="ml-auto flex gap-1">
                <button disabled={i === 0} onClick={() => moveA(i, -1)} aria-label="Nach oben" className="text-muted disabled:opacity-30"><ArrowUp className="size-4" /></button>
                <button disabled={i === r.actions.length - 1} onClick={() => moveA(i, 1)} aria-label="Nach unten" className="text-muted disabled:opacity-30"><ArrowDown className="size-4" /></button>
                <button onClick={() => setR({ ...r, actions: r.actions.filter((_, j) => j !== i) })} aria-label="Entfernen" className="text-muted"><Trash2 className="size-4" /></button>
              </span>
            </div>
          ))}
        </div>

        <div className="flex items-center justify-between gap-2">
          <Button variant="ghost" className="text-red-500" onClick={() => onDelete(r.id)}><Trash2 className="size-4" />Löschen</Button>
          <div className="flex items-center gap-3">
            <label className="flex items-center gap-2"><Toggle label="Aktiv" checked={r.enabled} onChange={(v) => setR({ ...r, enabled: v })} />Aktiv</label>
            <Button variant="primary" onClick={() => onSave(r)}>Speichern</Button>
          </div>
        </div>
      </div>
    </Modal>
  )
}
