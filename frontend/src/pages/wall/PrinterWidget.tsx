// 3D printer widget: live state of a printer from aspectra Printing – progress,
// remaining time, file and layer, temperatures, AMS colours, optionally the
// camera picture and the statistics of the last 30 days. Adapts to its size.
import { Box, Clock, Flame, Layers, Printer as PrinterIcon, Thermometer } from 'lucide-react'
import { useEffect, useState } from 'react'
import { apiSrc, get } from '../../lib/api'
import { useLive } from '../../lib/live'
import { cx, Spinner } from '../../components/ui'
import { hm, type Live, type Printer, Ring, STATE_LABEL, Swatch } from '../printing/lib'
import { LOC } from '../../lib/i18n'

type Stats = { prints: number; finished: number; successRate: number | null; hours: number; grams: number }

const fmt = (n: number | null | undefined, d = 0) => (n == null ? '–' : n.toLocaleString(LOC, { maximumFractionDigits: d }))

export function PrinterWidget({ id, stats: showStats, camera, big }: { id?: string; stats: boolean; camera: boolean; big: boolean }) {
  const [list, setList] = useState<Printer[] | null>(null)
  const [st, setSt] = useState<Stats | null>(null)
  const [t, setT] = useState(Date.now())
  const live = useLive((s) => s.printers) as Record<number, Live>
  useEffect(() => {
    get<Printer[]>('/printing/printers').then(setList).catch(() => setList([]))
    if (showStats) get<Stats>('/printing/stats?range=30').then(setSt).catch(() => {})
  }, [showStats])
  useEffect(() => {
    if (!camera) return
    const i = setInterval(() => setT(Date.now()), 10000)
    return () => clearInterval(i)
  }, [camera])
  if (!list) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  const p = list.find((x) => String(x.id) === id) ?? list[0]
  if (!p) return <div className="grid h-full place-items-center p-4 text-center text-sm text-muted">Kein Drucker in aspectra Printing</div>
  const l = live[p.id] ?? p.live
  const s = l?.status
  const online = l?.connection === 'online'
  const busy = !!s && ['RUNNING', 'PAUSE', 'PREPARE'].includes(s.state)
  const progress = s?.progress ?? 0
  const eta = busy && s?.remainingMinutes ? new Date(Date.now() + s.remainingMinutes * 60000).toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' }) : ''
  const trays = (l?.trays ?? []).filter((x) => !x.empty).slice(0, 8)
  const temps = [
    { icon: Flame, label: 'Düse', v: s?.nozzle, target: s?.nozzleTarget },
    { icon: Layers, label: 'Bett', v: s?.bed, target: s?.bedTarget },
    ...(s?.chamber != null ? [{ icon: Thermometer, label: 'Kammer', v: s.chamber, target: null }] : []),
  ]
  return (
    <div className="flex h-full flex-col gap-3 p-4 @md:p-5">
      <div className="flex items-center gap-2">
        <span className="grid size-8 shrink-0 place-items-center rounded-xl bg-chip text-[#ff9d4d]"><PrinterIcon className="size-4" /></span>
        <span className="min-w-0 flex-1 truncate font-display text-[15px]">{p.name}</span>
        <span className={cx('shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium', !online ? 'bg-chip text-muted' : busy ? 'bg-[var(--color-accent)]/15 text-[var(--color-accent)]' : s?.state === 'FAILED' ? 'bg-red-500/15 text-red-500' : 'bg-emerald-500/15 text-emerald-500')}>
          {!online ? 'Offline' : STATE_LABEL[s?.state ?? ''] ?? s?.state ?? 'Verbinde …'}
        </span>
      </div>

      <div className="flex min-h-0 flex-1 items-center gap-4">
        {camera && online && (
          <img src={apiSrc(`/printing/printers/${p.id}/camera.jpg?t=${t}`)} alt="" className="hidden aspect-video h-full max-h-40 rounded-xl bg-black object-cover @lg:block" />
        )}
        {busy ? (
          <>
            <Ring value={progress} size={big ? 120 : 92} stroke={big ? 10 : 8}>
              <div><div className="font-display text-2xl tabular-nums">{Math.round(progress)}%</div>{s?.state === 'PAUSE' && <div className="text-[11px] text-muted">pausiert</div>}</div>
            </Ring>
            <div className="min-w-0 flex-1 space-y-1.5 text-sm">
              <div className="truncate font-medium" title={s?.file}>{s?.job || s?.file || 'Druck'}</div>
              {s?.layer != null && <div className="flex items-center gap-1.5 text-xs text-muted"><Box className="size-3.5" />Schicht {s.layer}{s.totalLayers ? ` / ${s.totalLayers}` : ''}</div>}
              <div className="flex items-center gap-1.5 text-xs text-muted"><Clock className="size-3.5" />noch {hm(s?.remainingMinutes)}{eta && ` · fertig um ${eta}`}</div>
            </div>
          </>
        ) : (
          <div className="min-w-0 flex-1 text-sm text-muted">{!online ? 'Der Drucker ist gerade nicht verbunden.' : s?.state === 'FINISH' ? `Fertig: ${s.job || s.file}` : 'Bereit für den nächsten Druck.'}</div>
        )}
      </div>

      {online && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs tabular-nums">
          {temps.map((x) => (
            <span key={x.label} className="flex items-center gap-1.5" title={x.label}>
              <x.icon className={cx('size-3.5', x.target ? 'text-[#ff9d4d]' : 'text-muted')} />
              <span className="font-medium">{fmt(x.v)} °C</span>{x.target ? <span className="text-muted">/ {fmt(x.target)}</span> : null}
            </span>
          ))}
          {trays.length > 0 && (
            <span className="ml-auto flex items-center gap-1" title="AMS">{trays.map((tr) => <Swatch key={tr.slot} color={tr.color} className={cx('size-3.5', tr.slot === s?.file ? '' : '')} />)}</span>
          )}
        </div>
      )}

      {showStats && st && (
        <div className="grid grid-cols-2 gap-2 border-t border-line pt-3 text-center @md:grid-cols-4">
          {[
            ['Drucke', fmt(st.prints)], ['Erfolg', st.successRate == null ? '–' : `${Math.round(st.successRate * 100)} %`],
            ['Druckzeit', `${fmt(st.hours, 1)} h`], ['Filament', st.grams >= 1000 ? `${fmt(st.grams / 1000, 2)} kg` : `${fmt(st.grams)} g`],
          ].map(([k, v]) => (
            <div key={k}><div className="font-display text-lg tabular-nums">{v}</div><div className="text-[11px] text-muted">{k} · 30 Tage</div></div>
          ))}
        </div>
      )}
    </div>
  )
}
