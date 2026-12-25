// Maintenance: due after print hours or days; a ready-made plan per model with one click.
import { Check, ExternalLink, History, Pencil, Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { del, get, post, put } from '../../lib/api'
import { toast } from '../../lib/live'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Input, Modal, Spinner } from '../../components/ui'
import { dateOnly, P, problem, useData } from './lib'
import { LOC } from '../../lib/i18n'

type Task = { id: number; printerId: number; name: string; everyHours: number | null; everyDays: number | null; doneAt: number; notes: string; hoursSince: number; daysSince: number; used: number; state: 'ok' | 'soon' | 'due' }
type Data = { printers: { id: number; name: string; hours: number; plan: { model: string; wiki: string; tasks: { name: string }[] } | null }[]; tasks: Task[] }

export function MaintenanceView({ admin }: { admin: boolean }) {
  const { data, setData, reload } = useData<Data>(`${P}/maintenance`)
  const [edit, setEdit] = useState<Partial<Task> | null>(null)
  const [rm, setRm] = useState<Task | null>(null)
  const [log, setLog] = useState<Task | null>(null)
  if (!data) return <div className="grid h-40 place-items-center"><Spinner /></div>
  if (data.printers.length === 0) return <Empty title="Kein Drucker">Wartung gibt es, sobald ein Drucker eingerichtet ist.</Empty>
  const act = async (fn: () => Promise<{ tasks?: Task[] }>) => { try { const r = await fn(); if (r?.tasks) setData({ ...data, tasks: r.tasks }); else reload() } catch (e) { toast('error', 'Wartung', problem(e)) } }
  return (
    <div className="space-y-6">
      {data.printers.map((p) => {
        const tasks = data.tasks.filter((t) => t.printerId === p.id)
        const missingPlan = !!p.plan?.tasks.some((pt) => !tasks.some((t) => t.name === pt.name))
        return (
          <section key={p.id}>
            <div className="mb-3 flex flex-wrap items-center gap-2">
              <h3 className="text-[17px] font-semibold tracking-tight">{p.name}</h3>
              <span className="text-sm text-muted">{p.hours.toLocaleString(LOC)} Druckstunden</span>
              {admin && <div className="ml-auto flex gap-1.5">
                {missingPlan && <Button size="sm" onClick={() => act(() => post(`${P}/maintenance/plan`, { printerId: p.id }))}>{`Wartungsplan (${p.plan!.model}) übernehmen`}</Button>}
                <Button size="sm" variant="primary" onClick={() => setEdit({ printerId: p.id, everyDays: 30 })}><Plus className="size-3.5" />Aufgabe</Button>
              </div>}
            </div>
            {tasks.length === 0 ? <p className="rounded-2xl bg-chip px-4 py-3 text-sm text-muted">{p.plan ? 'Noch keine Wartungsaufgaben. Der fertige Plan für dieses Modell lässt sich mit einem Klick übernehmen.' : 'Noch keine Wartungsaufgaben. Für dieses Modell gibt es keinen fertigen Plan, eigene Aufgaben gehen trotzdem.'}</p> : (
              <div className="overflow-hidden rounded-2xl border border-line">
                {tasks.map((t) => (
                  <div key={t.id} className="flex flex-col gap-2 border-b border-line px-4 py-3 last:border-0 sm:flex-row sm:items-center">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2"><span className="font-medium">{t.name}</span>
                        <Badge tone={t.state === 'due' ? 'bad' : t.state === 'soon' ? 'warn' : 'ok'}>{t.state === 'due' ? 'fällig' : t.state === 'soon' ? 'bald' : 'ok'}</Badge></div>
                      <div className="text-xs text-muted">
                        {[t.everyHours && `alle ${t.everyHours} h (seit ${t.hoursSince} h)`, t.everyDays && `alle ${t.everyDays} Tage (seit ${t.daysSince})`].filter(Boolean).join(' · ')} · zuletzt {dateOnly(t.doneAt)}
                      </div>
                      {t.notes && <div className="mt-1 text-xs text-muted">{t.notes}</div>}
                      <div className="mt-1.5 h-1.5 max-w-sm rounded-full bg-chip"><div className={cx('h-full rounded-full', t.state === 'due' ? 'bg-red-400' : t.state === 'soon' ? 'bg-amber-400' : 'bg-emerald-400')} style={{ width: `${Math.min(100, t.used * 100)}%` }} /></div>
                    </div>
                    <div className="flex gap-1">
                      {admin && <Button size="sm" variant={t.state === 'ok' ? 'secondary' : 'primary'} onClick={() => act(() => post(`${P}/maintenance/${t.id}/done`))}><Check className="size-3.5" />Erledigt</Button>}
                      <Button size="sm" variant="ghost" onClick={() => setLog(t)} title="Verlauf"><History className="size-3.5" /></Button>
                      {admin && <Button size="sm" variant="ghost" onClick={() => setEdit(t)} title="Bearbeiten"><Pencil className="size-3.5" /></Button>}
                      {admin && <Button size="sm" variant="ghost" className="text-red-500" onClick={() => setRm(t)} title="Löschen"><Trash2 className="size-3.5" /></Button>}
                    </div>
                  </div>
                ))}
              </div>
            )}
            {p.plan && tasks.length > 0 && <a href={p.plan.wiki} target="_blank" rel="noreferrer" className="mt-2 inline-flex items-center gap-1 px-1 text-xs text-muted hover:text-[var(--fg)]">Anleitung von Bambu Lab mit Bildern <ExternalLink className="size-3" /></a>}
          </section>
        )
      })}
      <TaskDialog task={edit} onClose={() => setEdit(null)} onDone={(tasks) => { setEdit(null); setData({ ...data, tasks }) }} />
      <LogDialog task={log} onClose={() => setLog(null)} />
      <Confirm open={!!rm} onClose={() => setRm(null)} title="Aufgabe löschen?" action="Löschen" body={`„${rm?.name}“ und ihr Verlauf werden gelöscht.`} onConfirm={async () => { await del(`${P}/maintenance/${rm!.id}`); reload() }} />
    </div>
  )
}

const isoDay = (ms: number) => new Date(ms).toLocaleDateString('sv-SE') // YYYY-MM-DD in local time

function TaskDialog({ task, onClose, onDone }: { task: Partial<Task> | null; onClose: () => void; onDone: (t: Task[]) => void }) {
  const [f, setF] = useState<Partial<Task>>({})
  const [err, setErr] = useState('')
  const [done, setDone] = useState('')
  const today = isoDay(Date.now())
  useEffect(() => { if (task) { setF(task); setErr(''); setDone(isoDay(task.doneAt ?? Date.now())) } }, [task])
  return (
    <Modal open={!!task} onClose={onClose} title={task?.id ? 'Aufgabe bearbeiten' : 'Neue Wartungsaufgabe'}>
      <form className="space-y-3" onSubmit={async (e) => {
        e.preventDefault(); setErr('')
        const body = { printerId: f.printerId, name: f.name ?? '', everyHours: f.everyHours || null, everyDays: f.everyDays || null, notes: f.notes ?? '',
          // only when changed: the server knows the exact time and print hours otherwise
          ...(done && done !== isoDay(task?.doneAt ?? Date.now()) ? { doneAt: Math.min(new Date(`${done}T12:00`).getTime(), Date.now()) } : {}) }
        try { const r = await (task?.id ? put<{ tasks: Task[] }>(`${P}/maintenance/${task.id}`, body) : post<{ tasks: Task[] }>(`${P}/maintenance`, body)); onDone(r.tasks) } catch (er) { setErr(problem(er)) }
      }}>
        <Input label="Was ist zu tun?" value={f.name ?? ''} onChange={(e) => setF({ ...f, name: e.target.value })} placeholder="z. B. Druckplatte reinigen" />
        <div className="grid grid-cols-2 gap-3">
          <Input label="Alle … Druckstunden" type="number" value={f.everyHours ?? ''} onChange={(e) => setF({ ...f, everyHours: e.target.value ? +e.target.value : null })} />
          <Input label="Alle … Tage" type="number" value={f.everyDays ?? ''} onChange={(e) => setF({ ...f, everyDays: e.target.value ? +e.target.value : null })} />
        </div>
        <p className="text-xs text-muted">Fällig ist, was zuerst erreicht wird.</p>
        <Input label="Zuletzt erledigt" type="date" max={today} value={done} onChange={(e) => setDone(e.target.value)} hint="Schon vor aspectraOS gewartet? Dann hier das Datum eintragen." />
        <Input label="Notiz" value={f.notes ?? ''} onChange={(e) => setF({ ...f, notes: e.target.value })} />
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary">Speichern</Button></div>
      </form>
    </Modal>
  )
}

function LogDialog({ task, onClose }: { task: Task | null; onClose: () => void }) {
  const [rows, setRows] = useState<{ doneAt: number; hours: number }[] | null>(null)
  useEffect(() => { setRows(null); if (task) get<{ doneAt: number; hours: number }[]>(`${P}/maintenance/${task.id}/log`).then(setRows) }, [task])
  return (
    <Modal open={!!task} onClose={onClose} title={`Verlauf: ${task?.name ?? ''}`}>
      {!rows ? <Spinner /> : rows.length === 0 ? <p className="text-sm text-muted">Noch nie als erledigt markiert.</p> : (
        <ul className="divide-y divide-[var(--line)] text-sm">{rows.map((r) => <li key={r.doneAt} className="flex justify-between py-2"><span>{new Date(r.doneAt).toLocaleString(LOC)}</span><span className="text-muted">bei {r.hours} h</span></li>)}</ul>
      )}
    </Modal>
  )
}
