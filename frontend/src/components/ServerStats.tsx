// Home screen resources: this server (live over the hub) and, for
// administrators, any connected Docker host read through its aspectra-agent.
import { motion } from 'framer-motion'
import { Check, Cpu, HardDrive, MemoryStick, Network, Server, SlidersHorizontal, Thermometer } from 'lucide-react'
import { useEffect, useState } from 'react'
import { ApiError, get, type Stats, type User } from '../lib/api'
import { bytes, duration, pct, rate } from '../lib/format'
import { toast, useLive } from '../lib/live'
import { updatePrefs, usePrefs } from '../lib/prefs'
import { navigate } from '../lib/router'
import { useEditMode } from '../lib/edit'
import { Button, cx, Modal, Progress, Spinner, StatusDot } from './ui'

const LOCAL = 'local'
type HostStatus = { id: string; name: string; online: boolean; error?: string }
type Remote = { stats: Stats; network: boolean; cores?: number; host: string }

export function ServerStats({ user }: { user: User }) {
  const p = usePrefs()
  const admin = user.role === 'admin'
  // remote hosts are an administrator's business; everyone else sees this server
  const sel = admin ? p.servers : p.servers.includes(LOCAL) ? [LOCAL] : []
  const [picker, setPicker] = useState(false)
  const onlyLocal = sel.length === 1 && sel[0] === LOCAL
  const editing = useEditMode()
  if (sel.length === 0 && !editing) return null
  return (
    <section className="mt-8">
      {(sel.length > 0 || (admin && editing)) && (
        <div className="mb-3 flex h-8 items-center gap-2">
          <h2 className="kicker">{onlyLocal ? 'Dieser Server' : 'Server'}</h2>
          {admin && editing && <button onClick={() => setPicker(true)} className="glass ml-auto inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-xs font-medium">
            <SlidersHorizontal className="size-3.5" />Server wählen
          </button>}
        </div>
      )}
      {sel.length === 0 ? (admin && (
        <button onClick={() => setPicker(true)} className="glass flex w-full items-center gap-3 rounded-3xl p-4 text-left text-sm text-muted ring-hover">
          <span className="grid size-10 place-items-center rounded-2xl bg-chip"><Server className="size-5" /></span>
          Wähle die Server, deren CPU, Arbeitsspeicher und Speicher du hier sehen möchtest.
        </button>
      )) : onlyLocal ? <LocalWidgets /> : (
        <div className={cx('grid grid-cols-1 gap-3 sm:grid-cols-2', sel.length >= 3 && 'lg:grid-cols-3')}>
          {sel.map((id, i) => id === LOCAL ? <LocalCard key={id} index={i} /> : <RemoteCard key={id} id={id} index={i} />)}
        </div>
      )}
      {admin && <Picker open={picker} selected={sel} onClose={() => setPicker(false)} />}
    </section>
  )
}

// ---------- this server, large ----------

function LocalWidgets() {
  const s = useLive((x) => x.stats)
  const history = useLive((x) => x.history)
  if (!s) return <div className="grid h-28 place-items-center"><Spinner /></div>
  const items = [
    { icon: Cpu, label: 'CPU', value: `${Math.round(s.cpu)}%`, sub: s.tempC ? `${Math.round(s.tempC)} °C` : `Last ${s.load[0].toFixed(2)}`, p: s.cpu, spark: history.map((h) => h.cpu) },
    { icon: MemoryStick, label: 'Arbeitsspeicher', value: bytes(s.memUsed), sub: `von ${bytes(s.memTotal)}`, p: pct(s.memUsed, s.memTotal) },
    { icon: HardDrive, label: 'Speicher', value: bytes(s.diskUsed), sub: `von ${bytes(s.diskTotal)}`, p: pct(s.diskUsed, s.diskTotal) },
    { icon: Network, label: 'Netzwerk', value: rate(s.netRx), sub: `↑ ${rate(s.netTx)} · läuft ${duration(s.uptime)}`, spark: history.map((h) => h.netRx + h.netTx) },
  ]
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      {items.map((w, i) => (
        <motion.button key={w.label} onClick={() => navigate('/settings/system')}
          initial={{ opacity: 0, y: 14 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: 0.05 + i * 0.05, type: 'spring', stiffness: 300, damping: 30 }}
          className="glass relative overflow-hidden rounded-3xl p-4 text-left ring-hover sm:p-5">
          <div className="flex items-center gap-2 text-[13px] text-muted"><w.icon className="size-4" />{w.label}</div>
          <div className="mt-3 text-[22px] font-medium tabular-nums sm:text-2xl">{w.value}</div>
          <div className="mt-0.5 truncate text-xs text-muted tabular-nums">{w.sub}</div>
          {w.p !== undefined && <div className="mt-3"><Progress value={w.p} tone={tone(w.p)} /></div>}
          {w.spark && <Spark points={w.spark} />}
        </motion.button>
      ))}
    </div>
  )
}

const tone = (p: number) => (p > 90 ? 'bad' : p > 75 ? 'warn' : 'accent')

export function Spark({ points, className }: { points: number[]; className?: string }) {
  // no history yet: a quiet baseline of the same height, so sibling cards stay aligned
  if (points.length < 2) return (
    <svg viewBox="0 0 100 30" preserveAspectRatio="none" className={cx('mt-2 h-6 w-full', className)}>
      <line x1="0" x2="100" y1="28" y2="28" stroke="var(--line)" strokeWidth="1" vectorEffect="non-scaling-stroke" strokeDasharray="3 4" />
    </svg>
  )
  const max = Math.max(...points, 1)
  const d = points.map((p, i) => `${(i / (points.length - 1)) * 100},${28 - (p / max) * 26}`).join(' ')
  return (
    <svg viewBox="0 0 100 30" preserveAspectRatio="none" className={cx('mt-2 h-6 w-full', className)}>
      <polyline points={d} fill="none" stroke="var(--color-accent)" strokeWidth="1.6" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  )
}

// ---------- compact cards for several servers ----------

function LocalCard({ index }: { index: number }) {
  const s = useLive((x) => x.stats)
  const history = useLive((x) => x.history)
  return <Card index={index} name="Dieser Server" state={s ? 'running' : 'starting'} stats={s} network cpuHistory={history.map((h) => h.cpu)} onClick={() => navigate('/settings/system')} />
}

function RemoteCard({ id, index }: { id: string; index: number }) {
  const [r, setR] = useState<Remote | null>(null)
  const [err, setErr] = useState('')
  const [history, setHistory] = useState<number[]>([])
  useEffect(() => {
    let alive = true
    const load = () => get<Remote>(`/desktop/servers/${id}/stats`).then((x) => {
      if (!alive) return
      setR(x); setErr('')
      setHistory((h) => [...h, x.stats.cpu].slice(-40))
    }).catch((e) => alive && setErr(e instanceof ApiError && e.status === 404 ? 'Host wurde entfernt' : (e as Error).message))
    load()
    const t = setInterval(() => { if (!document.hidden) load() }, 5000)
    return () => { alive = false; clearInterval(t) }
  }, [id])
  return <Card index={index} name={r?.host ?? '…'} state={err ? 'error' : r ? 'running' : 'starting'} stats={r?.stats ?? null} network={!!r?.network}
    cores={r?.cores} error={err} cpuHistory={history} onClick={() => navigate('/docker')} />
}

function Card({ name, state, stats: s, network, cores, error, cpuHistory, index, onClick }: {
  name: string; state: string; stats: Stats | null; network: boolean; cores?: number; error?: string; cpuHistory: number[]; index: number; onClick: () => void
}) {
  return (
    <motion.button onClick={onClick} initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: index * 0.05, type: 'spring', stiffness: 300, damping: 30 }}
      className="glass flex flex-col rounded-3xl p-4 text-left ring-hover sm:p-5">
      <div className="flex items-center gap-2.5">
        <StatusDot state={state} />
        <div className="min-w-0 flex-1 truncate font-medium">{name}</div>
        {s && !error && <span className="flex shrink-0 items-center gap-1 text-xs tabular-nums text-muted">
          {s.tempC ? <><Thermometer className="size-3.5" />{Math.round(s.tempC)} °C · </> : null}{duration(s.uptime)}
        </span>}
      </div>
      {error ? <p className="mt-3 text-xs text-red-500 dark:text-red-300">{error}{/zu alt/.test(error) && <> – <span className="underline" onClick={(e) => { e.stopPropagation(); navigate('/updates') }}>Befehl zum Aktualisieren</span></>}</p> : !s ? <div className="grid h-24 place-items-center"><Spinner /></div> : (
        <div className="mt-3 space-y-2.5 text-xs tabular-nums">
          <div>
            <div className="flex justify-between text-muted"><span>CPU{cores ? ` · ${cores} Kerne` : ''}</span><span className="font-medium text-[var(--fg)]">{Math.round(s.cpu)} %</span></div>
            <Spark points={cpuHistory} className="mt-1 h-5" />
          </div>
          <Bar label="RAM" used={s.memUsed} total={s.memTotal} />
          <Bar label="Speicher" used={s.diskUsed} total={s.diskTotal} />
          {network && <div className="flex justify-between text-muted"><span>Netzwerk</span><span>↓ {rate(s.netRx)} · ↑ {rate(s.netTx)}</span></div>}
        </div>
      )}
    </motion.button>
  )
}

function Bar({ label, used, total }: { label: string; used: number; total: number }) {
  const p = pct(used, total)
  return (
    <div className="space-y-1">
      <div className="flex justify-between text-muted"><span>{label}</span><span>{bytes(used)} / {bytes(total)}</span></div>
      <Progress value={p} tone={tone(p)} />
    </div>
  )
}

// ---------- choosing ----------

function Picker({ open, selected, onClose }: { open: boolean; selected: string[]; onClose: () => void }) {
  const [hosts, setHosts] = useState<HostStatus[] | null>(null)
  const [sel, setSel] = useState<string[]>(selected)
  useEffect(() => {
    if (!open) return
    setSel(selected)
    setHosts(null)
    get<HostStatus[]>('/docker/hosts').then(setHosts).catch(() => setHosts([]))
  }, [open]) // eslint-disable-line
  const all = [{ id: LOCAL, name: 'Dieser Server', online: true } as HostStatus, ...(hosts ?? [])]
  const toggle = (id: string) => setSel((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]))
  return (
    <Modal open={open} onClose={onClose} title="Server auf dem Homescreen">
      <div className="space-y-4">
        <p className="text-sm text-muted">CPU, Arbeitsspeicher und Speicher. Docker-Hosts liefern ihre Werte über den aspectra-agent (ab Version 0.6.0).</p>
        <div className="overflow-hidden rounded-2xl border border-line">
          {all.map((h) => {
            const on = sel.includes(h.id)
            return (
              <button key={h.id} onClick={() => toggle(h.id)} className="flex w-full items-center gap-3 border-b border-line px-4 py-3 text-left last:border-0 hover:bg-chip">
                <StatusDot state={h.online ? 'running' : 'error'} />
                <div className="min-w-0 flex-1"><div className="truncate text-sm font-medium">{h.name}</div>{!h.online && <div className="truncate text-xs text-muted">nicht erreichbar</div>}</div>
                <span className={cx('grid size-5 place-items-center rounded-md border', on ? 'border-transparent bg-[var(--color-accent)] text-white' : 'border-line')}>{on && <Check className="size-3.5" />}</span>
              </button>
            )
          })}
          {hosts === null && <div className="grid h-12 place-items-center"><Spinner /></div>}
        </div>
        {hosts?.length === 0 && <p className="text-xs text-muted">Weitere Server bindest du unter <button className="underline" onClick={() => { onClose(); navigate('/docker') }}>Docker → Docker-Host einbinden</button> ein.</p>}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant="primary" onClick={() => { updatePrefs({ servers: sel }, (m) => toast('error', 'Homescreen', m)); onClose() }}>Übernehmen</Button>
        </div>
      </div>
    </Modal>
  )
}

/** One server card (wall tablet): "local" or a Docker host id. */
export function ServerCard({ id }: { id: string }) {
  return id === LOCAL ? <LocalCard index={0} /> : <RemoteCard id={id} index={0} />
}
