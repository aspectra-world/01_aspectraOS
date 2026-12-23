// Settings → Speicher: disks joined so that one may fail.
import { ShieldAlert, ShieldCheck } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, post, type Job } from '../lib/api'
import { trackJob, useLive } from '../lib/live'
import { bytes, pct } from '../lib/format'
import { Button, Confirm, cx, Input, Modal, Progress, Section } from '../components/ui'

type Free = { name: string; model: string; size: number; formattable?: boolean }
type Array_ = { dev: string; name: string; level: string; mount: string; size: number; used: number; disks: number; missing: number; tolerates: number; state: 'ok' | 'syncing' | 'degraded' | 'failed'; percent: number; members: { part: string; disk: string; state: 'ok' | 'faulty' | 'spare' }[] }

const chip = (on: boolean) => cx('rounded-2xl border px-3 py-2 text-left text-sm transition', on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line hover:border-[var(--color-accent)]/50')

export function Arrays({ disks }: { disks: Free[] }) {
  const [d, setD] = useState<{ arrays: Array_[]; installed: boolean; managed: boolean } | null>(null)
  const [create, setCreate] = useState(false)
  const [swap, setSwap] = useState<Array_ | null>(null)
  const [end, setEnd] = useState<Array_ | null>(null)
  const jobVersion = useLive((x) => x.jobVersion)
  const load = () => get<typeof d>('/storage/arrays').then(setD).catch(() => {})
  useEffect(() => { load() }, [jobVersion])
  const busy = d?.arrays.some((a) => a.state === 'syncing')
  useEffect(() => { if (busy) { const t = setInterval(load, 5000); return () => clearInterval(t) } }, [busy])
  const free = disks.filter((x) => x.formattable)
  if (!d?.managed || (!d.arrays.length && free.length < 2)) return null
  return (
    <Section title="Speicherverbund" action={d.installed && free.length >= 2 ? <Button size="sm" variant="ghost" onClick={() => setCreate(true)}>Laufwerke verbinden</Button> : undefined}>
      {!d.arrays.length && <div className="space-y-3 rounded-2xl bg-chip p-4 text-sm"><p className="text-muted">Verbinde zwei oder mehr Laufwerke, und deine Daten überstehen den Ausfall eines davon. Eine Sicherung ersetzt das nicht: Gelöschtes ist auf allen Laufwerken gelöscht.</p>
        {!d.installed && <Button size="sm" onClick={async () => trackJob(await post<Job>('/system/packages/raid'))}>mdadm installieren</Button>}</div>}
      {d.arrays.map((a) => { const bad = a.state === 'degraded' || a.state === 'failed'; return (
        <div key={a.dev} className="space-y-3 rounded-2xl bg-chip p-4 text-sm">
          <div className="flex items-center gap-3">
            {bad ? <ShieldAlert className="size-5 shrink-0 text-red-500" /> : <ShieldCheck className={cx('size-5 shrink-0', a.state === 'ok' ? 'text-emerald-500' : 'text-amber-500')} />}
            <div className="min-w-0 flex-1"><div className="truncate font-medium" data-no-i18n>{a.name}</div>
              <div className={cx('text-xs', bad ? 'text-red-500' : 'text-muted')}>{
                a.state === 'failed' ? 'Ausgefallen, zu viele Laufwerke fehlen' : a.state === 'degraded' ? 'Ein Laufwerk fehlt. Deine Daten sind noch da, bitte bald ersetzen.'
                  : a.state === 'syncing' ? `Gleicht Daten ab … ${a.percent} %` : a.tolerates > 1 ? 'Geschützt, zwei Laufwerke dürfen ausfallen' : 'Geschützt, ein Laufwerk darf ausfallen'}</div></div>
            <span className="shrink-0 text-xs text-muted">{bytes(a.used)} / {bytes(a.size)}</span>
          </div>
          {a.state === 'syncing' ? <Progress value={a.percent} /> : a.size > 0 && <Progress value={pct(a.used, a.size)} />}
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            {a.members.map((m) => <span key={m.part} className={cx('rounded-full border px-2.5 py-1', m.state === 'faulty' ? 'border-red-500/40 text-red-500' : 'border-line text-muted')}><span data-no-i18n>{m.disk || m.part}</span>{m.state === 'faulty' && <span> defekt</span>}{m.state === 'spare' && <span> wird gefüllt</span>}</span>)}
            <span className="flex-1" />
            {a.state !== 'failed' && <Button size="sm" variant={bad ? 'primary' : 'ghost'} disabled={a.state === 'syncing'} onClick={() => setSwap(a)}>Laufwerk ersetzen</Button>}
            <Button size="sm" variant="ghost" onClick={() => setEnd(a)}>Auflösen</Button>
          </div>
        </div>
      ) })}
      <Create open={create} free={free} onClose={() => setCreate(false)} />
      <Swap a={swap} free={free} onClose={() => setSwap(null)} />
      <Confirm open={!!end} onClose={() => setEnd(null)} title={`Verbund „${end?.name ?? ''}“ auflösen?`} action="Auflösen" typeToConfirm={end?.name}
        body={<>Alle Daten auf dem Verbund werden <b className="text-[var(--fg)]">endgültig gelöscht</b>. Danach sind die Laufwerke wieder einzeln nutzbar.</>}
        onConfirm={async () => { trackJob(await post<Job>(`/storage/arrays/${end!.dev}/dissolve`, { confirm: end!.name })) }} />
    </Section>
  )
}

function Create({ open, free, onClose }: { open: boolean; free: Free[]; onClose: () => void }) {
  const [sel, setSel] = useState<string[]>([])
  const [two, setTwo] = useState(false)
  const [name, setName] = useState('verbund')
  const [sure, setSure] = useState(false)
  useEffect(() => { if (open) { setSel([]); setTwo(false); setSure(false) } }, [open])
  const n = sel.length, lose = two && n >= 4 ? 2 : 1
  const smallest = Math.min(...free.filter((x) => sel.includes(x.name)).map((x) => x.size))
  const names = free.filter((x) => sel.includes(x.name)).map((x) => x.name)
  return <>
    <Modal open={open && !sure} onClose={onClose} title="Laufwerke verbinden">
      <div className="space-y-5 text-sm">
        <div className="grid gap-2">{free.map((x) => { const on = sel.includes(x.name); return (
          <button key={x.name} aria-pressed={on} className={chip(on)} onClick={() => setSel(on ? sel.filter((y) => y !== x.name) : [...sel, x.name])}><span className="font-medium" data-no-i18n>{x.name}</span> <span className="text-muted" data-no-i18n>{x.model} · {bytes(x.size)}</span></button>
        ) })}</div>
        {n >= 4 && <div className="flex flex-wrap gap-2"><button aria-pressed={!two} className={chip(!two)} onClick={() => setTwo(false)}>Eines darf ausfallen</button><button aria-pressed={two} className={chip(two)} onClick={() => setTwo(true)}>Zwei dürfen ausfallen</button></div>}
        {n >= 2 && <p className="rounded-xl bg-chip px-3 py-2.5"><span>Nutzbar sind etwa </span><b>{bytes(smallest * (n - lose))}</b><span>. Das kleinste Laufwerk bestimmt, wie viel von jedem zählt.</span></p>}
        <Input label="Name im System" value={name} maxLength={16} onChange={(e) => setName(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ''))} hint="a–z, 0–9 und -; wird zu /mnt/aspectra/<Name>" />
        <div className="flex justify-end gap-2"><Button variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" disabled={n < 2 || !name} onClick={() => setSure(true)}>Weiter</Button></div>
      </div>
    </Modal>
    <Confirm open={open && sure} onClose={onClose} title="Laufwerke löschen und verbinden?" action="Verbinden" typeToConfirm={names.join(' ')}
      body={<>Alle Daten auf <b className="text-[var(--fg)]" data-no-i18n>{names.join(', ')}</b> werden <b className="text-[var(--fg)]">endgültig gelöscht</b>. Der Verbund ist sofort nutzbar, der erste Abgleich läuft im Hintergrund und kann Stunden dauern.</>}
      onConfirm={async () => { trackJob(await post<Job>('/storage/arrays', { disks: names, name, tolerate: lose, confirm: names.join(' ') })) }} />
  </>
}

function Swap({ a, free, onClose }: { a: Array_ | null; free: Free[]; onClose: () => void }) {
  const [disk, setDisk] = useState('')
  const [old, setOld] = useState('')
  const [sure, setSure] = useState(false)
  useEffect(() => { if (a) { setDisk(''); setOld(''); setSure(false) } }, [a])
  const whole = !!a && a.missing === 0
  return <>
    <Modal open={!!a && !sure} onClose={onClose} title="Laufwerk ersetzen">
      {a && <div className="space-y-5 text-sm">
        {free.length === 0 ? <p className="text-muted">Es ist kein freies Laufwerk angeschlossen. Baue das neue ein, es erscheint dann hier.</p> : <>
          {whole && <div className="space-y-2"><div className="font-medium">Welches soll gehen?</div><div className="flex flex-wrap gap-2">{a.members.filter((m) => m.state === 'ok').map((m) => <button key={m.part} aria-pressed={old === m.disk} className={chip(old === m.disk)} onClick={() => setOld(m.disk)} data-no-i18n>{m.disk}</button>)}</div></div>}
          <div className="space-y-2"><div className="font-medium">Neues Laufwerk</div><div className="grid gap-2">{free.map((x) => <button key={x.name} aria-pressed={disk === x.name} className={chip(disk === x.name)} onClick={() => setDisk(x.name)} data-no-i18n><span className="font-medium">{x.name}</span> <span className="text-muted">{x.model} · {bytes(x.size)}</span></button>)}</div></div>
        </>}
        <div className="flex justify-end gap-2"><Button variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" disabled={!disk || (whole && !old)} onClick={() => setSure(true)}>Weiter</Button></div>
      </div>}
    </Modal>
    <Confirm open={!!a && sure} onClose={onClose} title={`${disk} aufnehmen?`} action="Aufnehmen" typeToConfirm={disk}
      body={<>Alle Daten auf <b className="text-[var(--fg)]" data-no-i18n>{disk}</b> werden <b className="text-[var(--fg)]">endgültig gelöscht</b>. Die Daten des Verbunds bleiben und werden im Hintergrund auf das neue Laufwerk kopiert.</>}
      onConfirm={async () => { trackJob(await post<Job>(`/storage/arrays/${a!.dev}/replace`, { disk, old, confirm: disk })) }} />
  </>
}
