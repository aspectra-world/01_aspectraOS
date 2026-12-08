// Settings → Verlauf: the server's resources over 1 h … 30 days, the busiest
// containers, and (under Speicher) the Docker clean-up.
import { Eraser } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { get, post, put, type Job } from '../lib/api'
import { bytes, dateTime } from '../lib/format'
import { toast, trackJob, useLive } from '../lib/live'
import { Button, cx, ErrorNote, Section, Spinner, Tabs, Toggle } from '../components/ui'
import { LOC } from '../lib/i18n'

type Point = { ts: number; cpu: number; mem: number; memTotal: number; disk: number; temp: number; rx: number; tx: number }
type Series = { name: string; avgCpu: number; avgMem: number }
const RANGES = [{ id: '1h', label: '1 Stunde' }, { id: '24h', label: '24 Stunden' }, { id: '7d', label: '7 Tage' }, { id: '30d', label: '30 Tage' }]

/** One measure over time: 2px line, soft area, recessive grid, crosshair + tooltip. */
function LineChart({ points, value, format, max, label, range }: { points: Point[]; value: (p: Point) => number; format: (v: number) => string; max?: number; label: string; range: string }) {
  const ref = useRef<SVGSVGElement>(null)
  const [hover, setHover] = useState<number | null>(null)
  const W = 600, H = 124, pad = { l: 0, r: 0, t: 8, b: 2 }
  const vals = points.map(value)
  const top = max ?? Math.max(1e-9, ...vals) * 1.15
  const x = (i: number) => pad.l + (points.length < 2 ? 0 : (i / (points.length - 1)) * (W - pad.l - pad.r))
  const y = (v: number) => pad.t + (1 - Math.min(v, top) / top) * (H - pad.t - pad.b)
  const line = vals.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join('')
  const area = points.length ? `${line}L${x(points.length - 1)},${H - pad.b}L${x(0)},${H - pad.b}Z` : ''
  const tick = (ts: number) => new Date(ts * 1000).toLocaleString(LOC, range === '1h' || range === '24h' ? { hour: '2-digit', minute: '2-digit' } : { day: 'numeric', month: 'numeric' })
  const ticks = points.length > 1 ? [0, Math.floor((points.length - 1) / 2), points.length - 1] : []
  const cur = hover != null ? points[hover] : points[points.length - 1]
  return (
    <div className="rounded-2xl bg-chip p-4">
      <div className="mb-2 flex items-baseline justify-between gap-2">
        <span className="text-sm text-muted">{label}</span>
        <span className="text-sm font-medium tabular-nums">{cur ? format(value(cur)) : '–'}{hover != null && cur && <span className="ml-2 text-xs font-normal text-muted">{dateTime(cur.ts)}</span>}</span>
      </div>
      {points.length === 0 ? <div className="grid h-[140px] place-items-center text-xs text-muted">Noch keine Daten – der Verlauf füllt sich ab jetzt jede Minute.</div> : (
        <svg ref={ref} viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="h-[124px] w-full touch-none" role="img" aria-label={`${label}, ${RANGES.find((r) => r.id === range)?.label}`}
          onPointerMove={(e) => { const r = ref.current!.getBoundingClientRect(); const i = Math.round(((e.clientX - r.left) / r.width) * (points.length - 1)); setHover(Math.max(0, Math.min(points.length - 1, i))) }}
          onPointerLeave={() => setHover(null)}>
          {[0.25, 0.5, 0.75].map((f) => <line key={f} x1={0} x2={W} y1={pad.t + f * (H - pad.t - pad.b)} y2={pad.t + f * (H - pad.t - pad.b)} stroke="var(--line)" strokeWidth={1} vectorEffect="non-scaling-stroke" />)}
          <path d={area} fill="var(--color-accent)" opacity={0.12} />
          <path d={line} fill="none" stroke="var(--color-accent)" strokeWidth={2} vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
          {hover != null && <>
            <line x1={x(hover)} x2={x(hover)} y1={pad.t} y2={H - pad.b} stroke="var(--fg)" strokeOpacity={0.35} strokeWidth={1} vectorEffect="non-scaling-stroke" />
            <circle cx={x(hover)} cy={y(vals[hover])} r={4} fill="var(--color-accent)" stroke="var(--panel)" strokeWidth={2} vectorEffect="non-scaling-stroke" />
          </>}
        </svg>
      )}
      {ticks.length > 0 && <div className="mt-1 flex justify-between text-[11px] tabular-nums text-muted">{ticks.map((i) => <span key={i}>{tick(points[i].ts)}</span>)}</div>}
    </div>
  )
}

export function HistorySection() {
  const [range, setRange] = useState('24h')
  const [pts, setPts] = useState<Point[] | null>(null)
  const [cs, setCs] = useState<Series[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    setPts(null)
    const load = () => {
      get<{ points: Point[] }>(`/system/history?range=${range}`).then((x) => setPts(x.points)).catch((e) => setErr(e.message))
      get<{ containers: Series[] }>(`/docker/history?range=${range === '30d' ? '7d' : range}`).then((x) => setCs(x.containers)).catch(() => setCs([]))
    }
    load()
    const t = setInterval(load, 60_000)
    return () => clearInterval(t)
  }, [range])
  const memTotal = pts?.find((p) => p.memTotal)?.memTotal
  const maxCpu = useMemo(() => Math.max(1, ...(cs ?? []).map((c) => c.avgCpu)), [cs])
  return (
    <div className="max-w-3xl space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted">Wie stark der Server ausgelastet war. Gespeichert wird ein Mittelwert pro Minute, 30 Tage lang.</p>
        <Tabs value={range} onChange={setRange} items={RANGES} />
      </div>
      <ErrorNote>{err}</ErrorNote>
      {!pts ? <Spinner /> : (
        <div className="grid gap-3 md:grid-cols-2">
          <LineChart label="CPU" points={pts} value={(p) => p.cpu} max={100} format={(v) => `${v.toFixed(0)} %`} range={range} />
          <LineChart label="Arbeitsspeicher" points={pts} value={(p) => p.mem} max={memTotal} format={(v) => bytes(v)} range={range} />
          {pts.some((p) => p.temp > 0) && <LineChart label="Temperatur" points={pts} value={(p) => p.temp} format={(v) => `${v.toFixed(0)} °C`} range={range} />}
          <LineChart label="Speicher belegt" points={pts} value={(p) => p.disk} format={(v) => bytes(v)} range={range} />
          <LineChart label="Netzwerk empfangen" points={pts} value={(p) => p.rx} format={(v) => `${bytes(v)}/s`} range={range} />
          <LineChart label="Netzwerk gesendet" points={pts} value={(p) => p.tx} format={(v) => `${bytes(v)}/s`} range={range} />
        </div>
      )}
      <Section title={`Container mit der meisten Last${range === '30d' ? ' (letzte 7 Tage)' : ''}`}>
        {!cs ? <Spinner /> : cs.length === 0 ? <p className="text-sm text-muted">Noch keine Daten.</p> : (
          <div className="space-y-2.5 rounded-2xl bg-chip p-4">
            {cs.map((c) => (
              <div key={c.name} className="grid grid-cols-[minmax(0,10rem)_1fr_auto] items-center gap-3 text-sm" title={`${c.name}: CPU ${c.avgCpu.toFixed(1)} %, RAM ${bytes(c.avgMem)} im Mittel`}>
                <span className="truncate">{c.name}</span>
                <span className="h-2 rounded-[4px] bg-[var(--line)]"><span className="block h-2 rounded-[4px] bg-[var(--color-accent)]" style={{ width: `${Math.max(2, (c.avgCpu / maxCpu) * 100)}%` }} /></span>
                <span className="w-32 text-right text-xs tabular-nums text-muted">{c.avgCpu.toFixed(1)} % · {bytes(c.avgMem)}</span>
              </div>
            ))}
            <p className="pt-1 text-xs text-muted">Mittlere CPU-Last und RAM im gewählten Zeitraum.</p>
          </div>
        )}
      </Section>
    </div>
  )
}

// ---------- Docker clean-up (Settings → Speicher) ----------

type Item = { name: string; size: number }
type CleanCfg = { images: 'unused' | 'dangling' | 'off'; volumes: boolean; buildCache: boolean; schedule: { enabled: boolean; day: number; at: string }; lastRun: number; lastFreed: number }
const DAYS = ['Sonntag', 'Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag']

export function CleanupSection() {
  const [d, setD] = useState<{ config: CleanCfg; preview: { images: Item[]; dangling: Item[]; volumes: Item[]; buildCache: number }; error?: string } | null>(null)
  const [c, setC] = useState<CleanCfg | null>(null)
  const [open, setOpen] = useState(false)
  const jobVersion = useLive((x) => x.jobVersion)
  useEffect(() => { get<typeof d>('/docker/cleanup').then((x) => { setD(x); setC((cur) => cur ?? x!.config) }).catch(() => {}) }, [jobVersion])
  if (!d || !c) return <Spinner />
  const p = d.preview
  const imgs = c.images === 'unused' ? p.images : c.images === 'dangling' ? p.dangling : []
  const sum = (l: Item[]) => l.reduce((a, x) => a + x.size, 0)
  const total = sum(imgs) + (c.volumes ? sum(p.volumes) : 0) + (c.buildCache ? p.buildCache : 0)
  const save = async (next: CleanCfg) => { setC(next); try { await put('/docker/cleanup', next) } catch (e) { toast('error', 'Aufräumen', (e as Error).message) } }
  return (
    <Section title="Docker aufräumen">
      <div className="space-y-3 rounded-2xl bg-chip p-4 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-muted">Images</span>
          <select value={c.images} onChange={(e) => save({ ...c, images: e.target.value as CleanCfg['images'] })} className="h-9 rounded-xl border border-line bg-[var(--glass)] px-2">
            <option value="unused">alle ungenutzten ({p.images.length}, {bytes(sum(p.images))})</option>
            <option value="dangling">nur ohne Namen ({p.dangling.length}, {bytes(sum(p.dangling))})</option>
            <option value="off">nicht anfassen</option>
          </select>
        </div>
        <label className="flex items-center gap-2"><Toggle label="Volumes" checked={c.volumes} onChange={(v) => save({ ...c, volumes: v })} />Volumes ohne Container löschen ({p.volumes.length}, {bytes(sum(p.volumes))}) <span className="text-xs text-amber-500">– darin können Daten deinstallierter Apps liegen</span></label>
        <label className="flex items-center gap-2"><Toggle label="Build-Cache" checked={c.buildCache} onChange={(v) => save({ ...c, buildCache: v })} />Build-Cache leeren ({bytes(p.buildCache)})</label>
        <button className="text-xs text-muted underline" onClick={() => setOpen((v) => !v)}>{open ? 'Liste ausblenden' : 'Was genau gelöscht wird'}</button>
        {open && <ul className="max-h-48 space-y-0.5 overflow-y-auto font-mono text-xs text-muted">
          {imgs.map((x) => <li key={x.name}>Image {x.name} · {bytes(x.size)}</li>)}
          {c.volumes && p.volumes.map((x) => <li key={x.name}>Volume {x.name} · {bytes(x.size)}</li>)}
        </ul>}
        <div className="flex flex-wrap items-center gap-2 border-t border-line pt-3">
          <Toggle label="Zeitplan" checked={c.schedule.enabled} onChange={(v) => save({ ...c, schedule: { ...c.schedule, enabled: v } })} />
          <span>jeden</span>
          <select value={c.schedule.day} onChange={(e) => save({ ...c, schedule: { ...c.schedule, day: +e.target.value } })} className="h-9 rounded-xl border border-line bg-[var(--glass)] px-2">{DAYS.map((x, i) => <option key={x} value={i}>{x}</option>)}</select>
          <input type="time" value={c.schedule.at} onChange={(e) => save({ ...c, schedule: { ...c.schedule, at: e.target.value } })} className="h-9 rounded-xl border border-line bg-[var(--glass)] px-2" />
          <Button size="sm" variant="primary" className="ml-auto" disabled={total === 0} onClick={async () => { try { trackJob(await post<Job>('/docker/cleanup/run', c)) } catch (e) { toast('error', 'Aufräumen', (e as Error).message) } }}><Eraser className="size-4" />Jetzt {bytes(total)} freigeben</Button>
        </div>
        {d.config.lastRun > 0 && <p className={cx('text-xs text-muted')}>Zuletzt {dateTime(d.config.lastRun)}: {bytes(d.config.lastFreed)} freigegeben</p>}
        {d.error && <ErrorNote>{d.error}</ErrorNote>}
      </div>
    </Section>
  )
}
