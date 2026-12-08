// Statistics: totals, timeline, materials, colours, failure reasons, calendar.
import { useState } from 'react'
import { Empty, Spinner, Tabs } from '../../components/ui'
import { euro, FAILURE_LABEL, grams, P, Stat, Swatch, useData } from './lib'
import { LOC } from '../../lib/i18n'

type Stats = {
  prints: number; finished: number; failed: number; stopped: number; successRate: number | null; hours: number; grams: number; costCents: number; pricedPrints: number
  energyKwh: number; energyCents: number; meteredPrints: number; good: number; reject: number
  materials: { material: string; grams: number; costCents: number }[]; colors: { material: string; color: string; grams: number }[]
  timeline: { bucket: string; finished: number; failed: number; stopped: number; grams: number }[]
  failureReasons: { reason: string; count: number }[]; unexplained: number; mostPrinted: { job: string; count: number; failed: number }[]
  estimate: { prints: number; median: number } | null; expensive: { id: number; job: string; costCents: number }[]
}
type Calendar = { from: string; days: { day: string; prints: number; finished: number; failed: number; hours: number }[]; total: number; activeDays: number; longestStreak: number; currentStreak: number }

export function StatsView({ onDay }: { onDay: (day: string) => void }) {
  const [range, setRange] = useState<'30' | '90' | '365' | 'all'>('30')
  const { data: s } = useData<Stats>(`${P}/stats?range=${range}`, [range])
  return (
    <div className="space-y-6">
      <Tabs value={range} onChange={setRange} items={[{ id: '30', label: '30 Tage' }, { id: '90', label: '90 Tage' }, { id: '365', label: '1 Jahr' }, { id: 'all', label: 'Gesamt' }]} />
      {!s ? <div className="grid h-40 place-items-center"><Spinner /></div> : s.prints === 0 ? <Empty title="Noch keine Drucke in diesem Zeitraum" /> : (
        <>
          <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
            <Stat label="Drucke" value={s.prints} sub={`${s.finished} fertig · ${s.failed} fehlgeschlagen · ${s.stopped} abgebrochen`} />
            <Stat label="Erfolgsquote" value={s.successRate == null ? '–' : `${Math.round(s.successRate * 100)} %`} sub={`${s.good} gut · ${s.reject} Ausschuss`} />
            <Stat label="Druckzeit" value={`${s.hours.toLocaleString(LOC)} h`} sub={s.estimate ? `Slicer-Schätzung: ${s.estimate.median > 1 ? '+' : ''}${Math.round((s.estimate.median - 1) * 100)} %` : undefined} />
            <Stat label="Kosten" value={euro(s.costCents + s.energyCents)} sub={`${grams(s.grams)} Filament · ${s.energyKwh.toLocaleString(LOC)} kWh`} />
          </div>
          <section>
            <h3 className="mb-2 text-sm font-semibold">Verlauf</h3>
            <Bars timeline={s.timeline} />
          </section>
          <div className="grid gap-5 md:grid-cols-2">
            <section>
              <h3 className="mb-2 text-sm font-semibold">Material</h3>
              <div className="space-y-1.5">{s.materials.map((m) => <Row key={m.material} label={m.material} value={grams(m.grams)} sub={euro(m.costCents)} share={m.grams / (s.materials[0]?.grams || 1)} />)}</div>
              {s.colors.length > 0 && <div className="mt-3 flex flex-wrap gap-2">{s.colors.map((c) => <span key={c.material + c.color} className="inline-flex items-center gap-1.5 rounded-full bg-chip px-2.5 py-1 text-xs"><Swatch color={c.color} className="size-3" />{c.material} {grams(c.grams)}</span>)}</div>}
            </section>
            <section>
              <h3 className="mb-2 text-sm font-semibold">Fehlergründe</h3>
              {s.failureReasons.length === 0 ? <p className="text-sm text-muted">Keine markiert.</p> : <div className="space-y-1.5">{s.failureReasons.map((r) => <Row key={r.reason} label={FAILURE_LABEL[r.reason] ?? r.reason} value={`${r.count}×`} share={r.count / s.failureReasons[0].count} tone="bad" />)}</div>}
              {s.unexplained > 0 && <p className="mt-2 text-xs text-muted">{s.unexplained} fehlgeschlagene Drucke ohne Grund – im Archiv markieren.</p>}
              {s.mostPrinted.length > 0 && <>
                <h3 className="mb-2 mt-5 text-sm font-semibold">Am häufigsten gedruckt</h3>
                <ul className="space-y-1 text-sm">{s.mostPrinted.map((m) => <li key={m.job} className="flex justify-between gap-2"><span className="truncate">{m.job}</span><span className="text-muted tabular-nums">{m.count}×{m.failed ? ` · ${m.failed} fehlgeschlagen` : ''}</span></li>)}</ul>
              </>}
            </section>
          </div>
        </>
      )}
      <CalendarView onDay={onDay} />
    </div>
  )
}

function Row({ label, value, sub, share, tone }: { label: string; value: string; sub?: string; share: number; tone?: 'bad' }) {
  return (
    <div>
      <div className="flex justify-between text-sm"><span>{label}</span><span className="tabular-nums">{value}{sub && <span className="ml-2 text-muted">{sub}</span>}</span></div>
      <div className="mt-1 h-1.5 rounded-full bg-chip"><div className={tone === 'bad' ? 'h-full rounded-full bg-red-400' : 'h-full rounded-full bg-gradient-to-r from-[#4e9bd6] to-[#b5a9eb]'} style={{ width: `${Math.max(3, share * 100)}%` }} /></div>
    </div>
  )
}

function Bars({ timeline }: { timeline: Stats['timeline'] }) {
  const max = Math.max(1, ...timeline.map((t) => t.finished + t.failed + t.stopped))
  return (
    <div className="rounded-2xl bg-chip p-3">
      <div className="flex h-32 items-end gap-[2px]">
        {timeline.map((t) => {
          const total = t.finished + t.failed + t.stopped
          return (
            <div key={t.bucket} className="flex h-full flex-1 flex-col justify-end" title={`${t.bucket}: ${t.finished} fertig, ${t.failed} fehlgeschlagen, ${t.stopped} abgebrochen`}>
              {total > 0 && <div className="flex flex-col overflow-hidden rounded-sm" style={{ height: `${(total / max) * 100}%` }}>
                <div className="bg-red-400" style={{ flex: t.failed }} /><div className="bg-amber-400" style={{ flex: t.stopped }} /><div className="bg-emerald-400" style={{ flex: t.finished }} />
              </div>}
            </div>
          )
        })}
      </div>
      <div className="mt-1 flex justify-between text-[10px] text-muted"><span>{timeline[0]?.bucket}</span><span>{timeline[timeline.length - 1]?.bucket}</span></div>
    </div>
  )
}

function CalendarView({ onDay }: { onDay: (day: string) => void }) {
  const { data } = useData<Calendar>(`${P}/stats/calendar`)
  if (!data) return null
  const max = Math.max(1, ...data.days.map((d) => d.prints))
  const weeks: Calendar['days'][] = []
  data.days.forEach((d, i) => { if (i % 7 === 0) weeks.push([]); weeks[weeks.length - 1].push(d) })
  return (
    <section>
      <div className="mb-2 flex flex-wrap items-baseline gap-x-4 text-sm">
        <h3 className="font-semibold">Letzte 12 Monate</h3>
        <span className="text-muted">{data.total} Drucke an {data.activeDays} Tagen · längste Serie {data.longestStreak} Tage{data.currentStreak > 0 && ` · aktuell ${data.currentStreak}`}</span>
      </div>
      <div className="overflow-x-auto rounded-2xl bg-chip p-3">
        <div className="flex gap-[3px]">
          {weeks.map((w, i) => (
            <div key={i} className="flex flex-col gap-[3px]">
              {w.map((d) => (
                <button key={d.day} disabled={!d.prints} onClick={() => onDay(d.day)} title={`${new Date(d.day).toLocaleDateString(LOC)}: ${d.prints} Drucke`}
                  className="size-3 rounded-[3px]" style={{ background: d.prints ? `color-mix(in srgb, #8b7cf6 ${25 + (d.prints / max) * 75}%, transparent)` : 'var(--line)' }} />
              ))}
            </div>
          ))}
        </div>
      </div>
    </section>
  )
}
