// Timers and alarms on the wall tablet. The server keeps them, so every
// tablet shows the same timers and rings together; stopping on one tablet
// stops everywhere. The ringing overlay is mounted in the wall view.
import { AnimatePresence, motion } from 'framer-motion'
import { AlarmClock, BellOff, Pause, Play, Plus, Timer as TimerIcon, Trash2, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { post, put, get } from '../../lib/api'
import { toast } from '../../lib/live'
import { cx, Spinner } from '../../components/ui'

export type Timer = { id: string; label: string; seconds: number; ends: number; left: number; ringing: boolean; by: string }
export type Alarm = { id: string; label: string; at: string; days: number[]; enabled: boolean; sound: 'chime' | 'beep' | 'soft'; ringing: boolean; snooze: number }
type ClockState = { timers: Timer[]; alarms: Alarm[] }

const DAYS = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa']
const ORDER = [1, 2, 3, 4, 5, 6, 0]

export function useClock() {
  const [s, setS] = useState<ClockState | null>(null)
  const load = useCallback(() => get<ClockState>('/clock').then(setS).catch(() => setS({ timers: [], alarms: [] })), [])
  useEffect(() => {
    load()
    const f = (e: Event) => setS((e as CustomEvent).detail as ClockState)
    window.addEventListener('aspectra-clock', f)
    // after a lost connection the next event may be missing: reload now and then
    const t = setInterval(load, 60_000)
    return () => { window.removeEventListener('aspectra-clock', f); clearInterval(t) }
  }, [load])
  return { state: s, setState: setS, reload: load }
}

function useNow(ms = 250) {
  const [now, setNow] = useState(Date.now())
  useEffect(() => { const t = setInterval(() => setNow(Date.now()), ms); return () => clearInterval(t) }, [ms])
  return now
}

const leftOf = (t: Timer, now: number) => (t.ends > 0 ? Math.max(0, t.ends - now) : t.left)

export function fmtLeft(ms: number) {
  const s = Math.ceil(ms / 1000)
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${pad(m)}:${pad(sec)}` : `${m}:${pad(sec)}`
}

const act = (path: string) => post<ClockState>(path).catch((e) => toast('error', 'Timer', (e as Error).message))

const PRESETS = [1, 3, 5, 10, 15, 30, 60]

/** Wall widget: running timers, quick start, alarms. */
export function TimerWidget({ tall, editing }: { tall: boolean; editing: boolean }) {
  const { state, setState } = useClock()
  const now = useNow()
  const [tab, setTab] = useState<'timer' | 'alarm'>('timer')
  const [custom, setCustom] = useState(false)
  if (!state) return <div className="grid h-full place-items-center"><Spinner /></div>
  const start = (seconds: number, label = '') => post<{ id: string }>('/clock/timers', { seconds, label }).catch((e) => toast('error', 'Timer', (e as Error).message))
  const nextAlarm = state.alarms.filter((a) => a.enabled).sort((a, b) => a.at.localeCompare(b.at))[0]
  return (
    <div className={cx('flex h-full flex-col gap-2.5 p-4', editing && 'pointer-events-none')}>
      <div className="flex items-center gap-1">
        {(['timer', 'alarm'] as const).map((t) => (
          <button key={t} onClick={() => setTab(t)} className={cx('flex h-8 items-center gap-1.5 rounded-full px-3 text-sm font-medium transition', tab === t ? 'bg-chip text-[var(--fg)]' : 'text-muted')}>
            {t === 'timer' ? <><TimerIcon className="size-4" />Timer</> : <><AlarmClock className="size-4" />Wecker</>}
          </button>
        ))}
        {tab === 'alarm' && nextAlarm && <span className="ml-auto text-xs text-muted">nächster {nextAlarm.at}</span>}
      </div>
      {tab === 'timer' ? (
        <>
          <div className="scroll-thin min-h-0 flex-1 space-y-2 overflow-y-auto">
            {state.timers.length === 0 && <div className="py-2 text-sm text-muted">Kein Timer läuft.</div>}
            {state.timers.map((t) => {
              const left = leftOf(t, now)
              const pct = t.seconds > 0 ? 1 - left / (t.seconds * 1000) : 1
              return (
                <div key={t.id} className={cx('relative overflow-hidden rounded-2xl bg-chip px-3.5 py-2.5', t.ringing && 'ring-2 ring-[var(--color-accent)]')}>
                  <div className="absolute inset-y-0 left-0 bg-[color-mix(in_srgb,var(--color-accent)_18%,transparent)] transition-[width] duration-300" style={{ width: `${Math.min(100, pct * 100)}%` }} />
                  <div className="relative flex items-center gap-2">
                    <div className="min-w-0 flex-1">
                      <div className={cx('font-display tabular-nums leading-none', tall ? 'text-4xl' : 'text-2xl')}>{t.ringing ? '0:00' : fmtLeft(left)}</div>
                      {t.label && <div className="mt-1 truncate text-xs text-muted">{t.label}</div>}
                    </div>
                    <RoundBtn label="+1 min" onClick={() => act(`/clock/timers/${t.id}/add`)}><span className="text-xs font-semibold">+1</span></RoundBtn>
                    {!t.ringing && (t.ends > 0
                      ? <RoundBtn label="Anhalten" onClick={() => act(`/clock/timers/${t.id}/pause`)}><Pause className="size-4" /></RoundBtn>
                      : <RoundBtn label="Weiter" onClick={() => act(`/clock/timers/${t.id}/resume`)}><Play className="size-4" /></RoundBtn>)}
                    <RoundBtn label="Timer beenden" onClick={() => act(`/clock/timers/${t.id}/stop`)}><X className="size-4" /></RoundBtn>
                  </div>
                </div>
              )
            })}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {PRESETS.map((m) => (
              <button key={m} onClick={() => start(m * 60)} className="h-9 min-w-11 rounded-full bg-chip px-3 text-sm font-medium tabular-nums transition hover:shadow-[inset_0_0_0_1px_var(--color-accent)]">
                {m < 60 ? `${m} min` : '1 h'}
              </button>
            ))}
            <button onClick={() => setCustom(true)} aria-label="Eigener Timer" className="grid size-9 place-items-center rounded-full bg-chip transition hover:shadow-[inset_0_0_0_1px_var(--color-accent)]"><Plus className="size-4" /></button>
          </div>
          {custom && <CustomTimer onClose={() => setCustom(false)} onStart={(sec, label) => { start(sec, label); setCustom(false) }} />}
        </>
      ) : (
        <AlarmList alarms={state.alarms} onChange={(alarms) => {
          setState({ ...state, alarms })
          put<Alarm[]>('/clock/alarms', alarms).catch((e) => toast('error', 'Wecker', (e as Error).message))
        }} />
      )}
    </div>
  )
}

function RoundBtn({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return <button onClick={onClick} aria-label={label} title={label} className="grid size-9 shrink-0 place-items-center rounded-full bg-[var(--glass-strong)] transition hover:shadow-[inset_0_0_0_1px_var(--color-accent)]">{children}</button>
}

function CustomTimer({ onClose, onStart }: { onClose: () => void; onStart: (sec: number, label: string) => void }) {
  const [h, setH] = useState(0)
  const [m, setM] = useState(20)
  const [s, setS] = useState(0)
  const [label, setLabel] = useState('')
  const wheel = (v: number, set: (n: number) => void, maxV: number, unit: string) => (
    <div className="flex flex-col items-center gap-1">
      <button onClick={() => set((v + 1) % (maxV + 1))} className="h-9 w-16 rounded-xl bg-chip text-lg" aria-label={`${unit} mehr`}>+</button>
      <div className="font-display text-4xl tabular-nums">{String(v).padStart(2, '0')}</div>
      <div className="text-xs text-muted">{unit}</div>
      <button onClick={() => set((v + maxV) % (maxV + 1))} className="h-9 w-16 rounded-xl bg-chip text-lg" aria-label={`${unit} weniger`}>−</button>
    </div>
  )
  return (
    <div className="fixed inset-0 z-[85] grid place-items-center bg-black/60 p-4" onClick={onClose}>
      <div className="w-full max-w-sm space-y-4 rounded-3xl p-5 shadow-2xl [background:var(--panel)]" onClick={(e) => e.stopPropagation()}>
        <div className="font-display text-lg">Eigener Timer</div>
        <div className="flex justify-center gap-4">{wheel(h, setH, 23, 'Std')}{wheel(m, setM, 59, 'Min')}{wheel(s, setS, 59, 'Sek')}</div>
        <input value={label} onChange={(e) => setLabel(e.target.value)} maxLength={40} placeholder="Name, z. B. Nudeln"
          className="h-11 w-full rounded-xl border border-line bg-chip px-3.5 outline-none focus:border-[var(--color-accent)]" />
        <div className="flex gap-2">
          <button onClick={onClose} className="h-11 flex-1 rounded-xl bg-chip font-medium">Abbrechen</button>
          <button disabled={h + m + s === 0} onClick={() => onStart(h * 3600 + m * 60 + s, label)} className="h-11 flex-1 rounded-xl bg-[var(--color-accent)] font-medium text-white disabled:opacity-40">Starten</button>
        </div>
      </div>
    </div>
  )
}

function AlarmList({ alarms, onChange }: { alarms: Alarm[]; onChange: (a: Alarm[]) => void }) {
  const [edit, setEdit] = useState<Alarm | null>(null)
  const upd = (a: Alarm) => onChange(alarms.some((x) => x.id === a.id) ? alarms.map((x) => (x.id === a.id ? a : x)) : [...alarms, a])
  return (
    <>
      <div className="scroll-thin min-h-0 flex-1 space-y-1.5 overflow-y-auto">
        {alarms.length === 0 && <div className="py-2 text-sm text-muted">Noch kein Wecker.</div>}
        {alarms.map((a) => (
          <div key={a.id} className="flex items-center gap-3 rounded-2xl bg-chip px-3.5 py-2">
            <button onClick={() => setEdit(a)} className="min-w-0 flex-1 text-left">
              <div className={cx('font-display text-2xl tabular-nums leading-none', !a.enabled && 'text-muted')}>{a.at}</div>
              <div className="mt-1 truncate text-xs text-muted">{[a.label, a.days.length === 0 ? 'einmal' : a.days.length === 7 ? 'täglich' : ORDER.filter((d) => a.days.includes(d)).map((d) => DAYS[d]).join(' ')].filter(Boolean).join(' · ')}</div>
            </button>
            <Switch on={a.enabled} onChange={(v) => upd({ ...a, enabled: v })} label={`Wecker ${a.at}`} />
          </div>
        ))}
      </div>
      <button onClick={() => setEdit({ id: '', label: '', at: '07:00', days: [1, 2, 3, 4, 5], enabled: true, sound: 'chime', ringing: false, snooze: 0 })}
        className="flex h-9 items-center justify-center gap-1.5 rounded-full bg-chip text-sm font-medium"><Plus className="size-4" />Wecker</button>
      {edit && <AlarmEditor alarm={edit} onClose={() => setEdit(null)} onSave={(a) => { upd(a); setEdit(null) }}
        onDelete={edit.id ? () => { onChange(alarms.filter((x) => x.id !== edit.id)); setEdit(null) } : undefined} />}
    </>
  )
}

function Switch({ on, onChange, label }: { on: boolean; onChange: (v: boolean) => void; label: string }) {
  return (
    <button role="switch" aria-checked={on} aria-label={label} onClick={() => onChange(!on)}
      className={cx('relative h-7 w-12 shrink-0 rounded-full transition', on ? 'bg-[var(--color-accent)]' : 'bg-[var(--glass-strong)]')}>
      <span className={cx('absolute top-1 size-5 rounded-full bg-white shadow transition-all', on ? 'left-6' : 'left-1')} />
    </button>
  )
}

function AlarmEditor({ alarm, onClose, onSave, onDelete }: { alarm: Alarm; onClose: () => void; onSave: (a: Alarm) => void; onDelete?: () => void }) {
  const [a, setA] = useState(alarm)
  const toggleDay = (d: number) => setA({ ...a, days: a.days.includes(d) ? a.days.filter((x) => x !== d) : [...a.days, d] })
  return (
    <div className="fixed inset-0 z-[85] grid place-items-center bg-black/60 p-4" onClick={onClose}>
      <div className="w-full max-w-sm space-y-4 rounded-3xl p-5 shadow-2xl [background:var(--panel)]" onClick={(e) => e.stopPropagation()}>
        <div className="font-display text-lg">{alarm.id ? 'Wecker bearbeiten' : 'Neuer Wecker'}</div>
        <input type="time" value={a.at} onChange={(e) => setA({ ...a, at: e.target.value })} aria-label="Weckzeit"
          className="h-16 w-full rounded-2xl border border-line bg-chip px-4 text-center font-display text-4xl tabular-nums outline-none focus:border-[var(--color-accent)]" />
        <div className="flex justify-between gap-1">
          {ORDER.map((d) => (
            <button key={d} onClick={() => toggleDay(d)} aria-pressed={a.days.includes(d)}
              className={cx('size-10 rounded-full text-sm font-medium transition', a.days.includes(d) ? 'bg-[var(--color-accent)] text-white' : 'bg-chip text-muted')}>{DAYS[d]}</button>
          ))}
        </div>
        <div className="text-xs text-muted">{a.days.length === 0 ? 'Kein Tag gewählt: klingelt einmal und schaltet sich dann aus.' : 'Klingelt an den gewählten Tagen auf allen Wandtablets.'}</div>
        <input value={a.label} onChange={(e) => setA({ ...a, label: e.target.value })} maxLength={40} placeholder="Name, z. B. Schule"
          className="h-11 w-full rounded-xl border border-line bg-chip px-3.5 outline-none focus:border-[var(--color-accent)]" />
        <div className="flex gap-1.5">
          {(['chime', 'beep', 'soft'] as const).map((s) => (
            <button key={s} onClick={() => { setA({ ...a, sound: s }); playSound(s) }} aria-pressed={a.sound === s}
              className={cx('h-9 flex-1 rounded-full text-sm font-medium', a.sound === s ? 'bg-[var(--color-accent)] text-white' : 'bg-chip text-muted')}>
              {{ chime: 'Gong', beep: 'Piepen', soft: 'Sanft' }[s]}
            </button>
          ))}
        </div>
        <div className="flex gap-2">
          {onDelete && <button onClick={onDelete} aria-label="Wecker löschen" className="grid size-11 place-items-center rounded-xl bg-chip text-red-400"><Trash2 className="size-4" /></button>}
          <button onClick={onClose} className="h-11 flex-1 rounded-xl bg-chip font-medium">Abbrechen</button>
          <button onClick={() => onSave(a)} className="h-11 flex-1 rounded-xl bg-[var(--color-accent)] font-medium text-white">Speichern</button>
        </div>
      </div>
    </div>
  )
}

// ---------- sound ----------

let audio: AudioContext | null = null
export function playSound(kind: 'chime' | 'beep' | 'soft' = 'chime') {
  try {
    audio ??= new AudioContext()
    if (audio.state === 'suspended') audio.resume()
    const ctx = audio
    const notes: [number, number, number][] = kind === 'beep' ? [[1000, 0, 0.12], [1000, 0.2, 0.12], [1000, 0.4, 0.12], [1000, 0.6, 0.12]]
      : kind === 'soft' ? [[523, 0, 1.2], [659, 0.4, 1.2], [784, 0.8, 1.4]] : [[880, 0, 0.9], [660, 0.35, 0.9], [880, 0.9, 0.9]]
    const vol = kind === 'soft' ? 0.12 : 0.25
    for (const [f, at, len] of notes) {
      const o = ctx.createOscillator(), g = ctx.createGain()
      o.type = kind === 'beep' ? 'square' : 'sine'
      o.frequency.value = f
      g.gain.setValueAtTime(0.0001, ctx.currentTime + at)
      g.gain.exponentialRampToValueAtTime(kind === 'beep' ? vol / 3 : vol, ctx.currentTime + at + 0.02)
      g.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + at + len)
      o.connect(g).connect(ctx.destination)
      o.start(ctx.currentTime + at)
      o.stop(ctx.currentTime + at + len + 0.05)
    }
  } catch { /* no audio */ }
}

/** Full-screen ringing on the wall tablet for timers that ran out and alarms. */
export function ClockRinger() {
  const { state } = useClock()
  const ringing = [...(state?.timers.filter((t) => t.ringing).map((t) => ({ kind: 'timer' as const, id: t.id, title: t.label || 'Timer abgelaufen', sub: fmtLeft(t.seconds * 1000), sound: 'chime' as const })) ?? []),
    ...(state?.alarms.filter((a) => a.ringing).map((a) => ({ kind: 'alarm' as const, id: a.id, title: a.label || 'Wecker', sub: a.at, sound: a.sound })) ?? [])]
  const first = ringing[0]
  useEffect(() => {
    if (!first) return
    playSound(first.sound)
    const t = setInterval(() => playSound(first.sound), 2500)
    return () => clearInterval(t)
  }, [first?.id, first?.sound]) // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <AnimatePresence>
      {first && (
        <motion.div className="fixed inset-0 z-[95] grid place-items-center bg-black/80 p-6" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} role="alertdialog" aria-label={first.title}>
          <div className="flex flex-col items-center gap-6 text-center text-white">
            <motion.div animate={{ rotate: [0, -12, 12, -8, 8, 0] }} transition={{ repeat: Infinity, duration: 1.2 }}>
              {first.kind === 'timer' ? <TimerIcon className="size-16 text-[var(--color-accent)]" /> : <AlarmClock className="size-16 text-[var(--color-accent)]" />}
            </motion.div>
            <div>
              <div className="font-display text-5xl sm:text-6xl">{first.kind === 'alarm' ? first.sub : first.title}</div>
              <div className="mt-2 text-lg text-white/70">{first.kind === 'alarm' ? first.title : `Timer · ${first.sub}`}</div>
            </div>
            <div className="flex flex-wrap justify-center gap-3">
              {first.kind === 'timer'
                ? <button onClick={() => act(`/clock/timers/${first.id}/add`)} className="h-16 rounded-full bg-white/15 px-8 text-lg font-medium">+1 Minute</button>
                : <button onClick={() => act(`/clock/alarms/${first.id}/snooze`)} className="h-16 rounded-full bg-white/15 px-8 text-lg font-medium">Schlummern (9 min)</button>}
              <button onClick={() => act(first.kind === 'timer' ? `/clock/timers/${first.id}/stop` : `/clock/alarms/${first.id}/stop`)}
                className="flex h-16 items-center gap-2 rounded-full bg-[var(--color-accent)] px-10 text-lg font-semibold"><BellOff className="size-5" />Stopp</button>
            </div>
            {ringing.length > 1 && <div className="text-sm text-white/60">und {ringing.length - 1} weitere{ringing.length > 2 ? '' : 'r'}</div>}
          </div>
        </motion.div>
      )}
    </AnimatePresence>
  )
}
