// aspectra Home: device tiles and the detail sheet with the controls.
import { motion } from 'framer-motion'
import {
  Activity, Blinds, Camera, ChevronDown, ChevronUp, DoorOpen, Droplets, EyeOff, Fan, Lightbulb, Minus, Pause, Pin, PinOff, Play, Plug, Plus,
  Power, Sparkles, Thermometer, Zap,
} from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { Button, cx, Modal, Toggle } from '../../components/ui'
import { toast } from '../../lib/live'
import {
  binaryText, brightnessPct, call, cameraSrc, decide, setOptions, type Device, type Entity, HVAC, isOn, lampColor, lightModes, parts, sensorText, STATE, unavailable,
} from './lib'
import { LOC } from '../../lib/i18n'

export const KIND_ICON: Record<string, typeof Lightbulb> = {
  light: Lightbulb, switch: Plug, fan: Fan, cover: Blinds, climate: Thermometer, camera: Camera, sensor: Activity,
  binary_sensor: DoorOpen, scene: Sparkles, script: Play,
}

export const KIND_LABEL: Record<string, string> = {
  light: 'Lampe', switch: 'Steckdose / Schalter', fan: 'Ventilator', cover: 'Rollladen', climate: 'Klima', camera: 'Kamera', sensor: 'Sensor',
  binary_sensor: 'Melder', scene: 'Szene', script: 'Skript',
}

function sensorIcon(e: Entity) {
  switch (e.attributes.device_class) {
    case 'temperature': return Thermometer
    case 'humidity': case 'moisture': return Droplets
    case 'power': case 'energy': return Zap
    default: return Activity
  }
}

/** Short state line of a device for its tile. */
export function summary(d: Device): string {
  const { main, power, energy } = parts(d)
  // read-only meters show the power large on the tile; the line below carries the energy
  if (d.options?.readOnly && (power || energy)) return energy ? `${sensorText(energy)} gesamt` : 'Messwert'
  if (unavailable(main)) return STATE[main.state] ?? main.state
  switch (main.domain) {
    case 'light': return isOn(main) ? (main.attributes.brightness != null ? `${brightnessPct(main)} %` : 'An') : 'Aus'
    case 'switch': case 'input_boolean': return (main.state === 'on' ? 'An' : 'Aus') + (power && main.state === 'on' ? ` · ${sensorText(power)}` : '')
    case 'fan': return main.state === 'on' ? (main.attributes.percentage ? `${main.attributes.percentage} %` : 'An') : 'Aus'
    case 'cover': return main.attributes.current_position != null && main.state === 'open' ? `${main.attributes.current_position} % offen` : STATE[main.state] ?? main.state
    case 'climate': {
      const cur = main.attributes.current_temperature, target = main.attributes.temperature
      return [cur != null ? `${cur.toLocaleString(LOC)} °C` : '', main.state === 'off' ? 'Aus' : target != null ? `→ ${target.toLocaleString(LOC)} °C` : HVAC[main.state] ?? main.state].filter(Boolean).join(' ')
    }
    case 'sensor': {
      const t = d.entities.find((e) => e.attributes.device_class === 'temperature'), h = d.entities.find((e) => e.attributes.device_class === 'humidity')
      if (t || h) return [sensorText(t), sensorText(h)].filter(Boolean).join(' · ')
      return sensorText(main)
    }
    case 'binary_sensor': return binaryText(main)
    case 'scene': case 'script': return main.domain === 'scene' ? 'Szene' : main.state === 'on' ? 'Läuft' : 'Skript'
    case 'camera': return STATE[main.state] ?? main.state
  }
  return main.state
}

/** What a tap on the tile's icon does; null: nothing (opens the sheet). */
function quick(d: Device): (() => void) | null {
  const { main } = parts(d)
  if (unavailable(main)) return null
  switch (main.domain) {
    case 'light': case 'switch': case 'input_boolean': case 'fan': return () => call(main, 'toggle', undefined, d)
    case 'scene': case 'script': return () => call(main, 'turn_on', undefined, d)
    case 'cover': return () => call(main, main.state === 'closed' ? 'open_cover' : 'close_cover', undefined, d)
  }
  return null
}

export function DeviceTile({ d, admin, onOpen, index = 0, compact }: { d: Device; admin: boolean; onOpen: () => void; index?: number; compact?: boolean }) {
  const { main } = parts(d)
  const on = isOn(main) && main.domain !== 'sensor'
  const off = unavailable(main)
  const Icon = main.domain === 'sensor' ? sensorIcon(d.entities.find((e) => e.attributes.device_class === 'temperature') ?? main)
    : d.options?.readOnly && d.power ? Zap : KIND_ICON[d.kind] ?? Activity
  const readOnly = !!d.options?.readOnly
  const act = admin && !readOnly ? quick(d) : null
  const { power } = parts(d)
  const tint = on && main.domain === 'light' ? lampColor(main) : on ? 'var(--color-accent)' : undefined
  if (d.kind === 'camera' && !compact) return <CameraTile d={d} onOpen={onOpen} index={index} />
  return (
    <motion.div initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: Math.min(index, 12) * 0.025, type: 'spring', stiffness: 380, damping: 30 }}
      className={cx('group relative flex min-h-[104px] flex-col justify-between gap-3 rounded-3xl p-3.5 text-left text-[var(--fg)] transition [--fg:var(--theme-fg)] [--muted:var(--theme-muted)] sm:p-4',
        on ? 'bg-[var(--glass-strong)] shadow-[0_8px_24px_-12px_rgba(0,0,0,0.35)]' : 'glass', off && 'opacity-60')}>
      <button onClick={onOpen} className="absolute inset-0 rounded-3xl" aria-label={`${d.name} öffnen`} />
      <div className="relative flex items-start justify-between gap-2">
        <button type="button" disabled={!act} onClick={(e) => { e.stopPropagation(); act?.() }}
          aria-label={act ? `${d.name} schalten` : undefined} aria-pressed={act && main.domain !== 'scene' && main.domain !== 'script' ? on : undefined}
          className={cx('grid size-10 shrink-0 place-items-center rounded-2xl transition', act ? 'active:scale-90' : 'pointer-events-none', !on && 'bg-chip text-muted')}
          style={tint ? { background: tint, color: '#1b1b1f' } : undefined}>
          <Icon className="size-[19px]" strokeWidth={2} />
        </button>
      </div>
      {readOnly && power && <div className="pointer-events-none absolute right-4 top-4 text-right text-[20px] font-semibold tabular-nums tracking-tight">{sensorText(power)}</div>}
      <div className="pointer-events-none relative min-w-0">
        <div className="truncate text-[14px] font-semibold leading-tight">{d.name}</div>
        <div className="mt-0.5 truncate text-[12.5px] tabular-nums text-muted">{summary(d)}</div>
      </div>
    </motion.div>
  )
}

function CameraTile({ d, onOpen, index }: { d: Device; onOpen: () => void; index: number }) {
  const [t, setT] = useState(() => Date.now())
  const [failed, setFailed] = useState(false)
  useEffect(() => { const i = setInterval(() => setT(Date.now()), 10000); return () => clearInterval(i) }, [])
  return (
    <motion.button onClick={onOpen} initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: Math.min(index, 12) * 0.025 }}
      className="glass relative col-span-2 aspect-video overflow-hidden rounded-3xl text-left">
      {!failed ? <img src={cameraSrc(d.entities[0].id, 'snapshot', t)} alt="" className="absolute inset-0 size-full object-cover" onError={() => setFailed(true)} onLoad={() => setFailed(false)} />
        : <div className="absolute inset-0 grid place-items-center text-sm text-muted"><Camera className="size-6" /></div>}
      <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/70 to-transparent p-3.5 pt-8 text-white">
        <div className="truncate text-[14px] font-semibold">{d.name}</div>
        <div className="text-[12px] opacity-80">{summary(d)}</div>
      </div>
    </motion.button>
  )
}

// ---------- detail sheet ----------

/** Range input that sends its value when let go, not on every pixel. */
function Slider({ value, min, max, step = 1, onCommit, disabled, label, style }: {
  value: number; min: number; max: number; step?: number; onCommit: (v: number) => void; disabled?: boolean; label: string; style?: React.CSSProperties
}) {
  const [v, setV] = useState(value)
  const [drag, setDrag] = useState(false)
  useEffect(() => { if (!drag) setV(value) }, [value, drag])
  const commit = () => { setDrag(false); if (v !== value) onCommit(v) }
  return (
    <input type="range" aria-label={label} min={min} max={max} step={step} value={v} disabled={disabled}
      onChange={(e) => { setDrag(true); setV(+e.target.value) }} onPointerUp={commit} onKeyUp={commit} onBlur={() => drag && commit()}
      className="home-range h-9 w-full disabled:opacity-40" style={style} />
  )
}

function Row({ label, children }: { label: ReactNode; children: ReactNode }) {
  return <div className="flex items-center justify-between gap-3 py-2 text-sm"><span className="min-w-0 truncate text-muted">{label}</span><span className="shrink-0 font-medium tabular-nums">{children}</span></div>
}

const SWATCHES: [number, number][] = [[32, 70], [0, 85], [28, 95], [50, 90], [120, 70], [190, 80], [230, 85], [280, 70], [320, 75]]

function LightControls({ e, admin, d }: { e: Entity; admin: boolean; d: Device }) {
  const m = lightModes(e)
  const on = e.state === 'on'
  const lo = e.attributes.min_color_temp_kelvin ?? 2000, hi = e.attributes.max_color_temp_kelvin ?? 6500
  return (
    <div className="space-y-4">
      {m.dim && (
        <div>
          <div className="mb-1 flex justify-between text-sm"><span className="text-muted">Helligkeit</span><span className="tabular-nums">{on ? `${brightnessPct(e)} %` : 'Aus'}</span></div>
          <Slider label="Helligkeit" value={on ? brightnessPct(e) : 0} min={0} max={100} disabled={!admin}
            onCommit={(v) => (v === 0 ? call(e, 'turn_off', undefined, d) : call(e, 'turn_on', { brightness_pct: v }, d))} />
        </div>
      )}
      {m.temp && (
        <div>
          <div className="mb-1 flex justify-between text-sm"><span className="text-muted">Farbtemperatur</span><span className="tabular-nums">{e.attributes.color_temp_kelvin ? `${e.attributes.color_temp_kelvin} K` : '–'}</span></div>
          <Slider label="Farbtemperatur" value={e.attributes.color_temp_kelvin ?? Math.round((lo + hi) / 2)} min={lo} max={hi} step={50} disabled={!admin}
            onCommit={(v) => call(e, 'turn_on', { color_temp_kelvin: v }, d)} style={{ background: 'linear-gradient(90deg,#ffb35c,#fff4e0,#cfe3ff)' }} />
        </div>
      )}
      {m.color && (
        <div>
          <div className="mb-2 text-sm text-muted">Farbe</div>
          <div className="flex flex-wrap gap-2">
            {SWATCHES.map(([h, s]) => (
              <button key={h} disabled={!admin} aria-label={`Farbe ${h}°`} onClick={() => call(e, 'turn_on', { hs_color: [h, s] }, d)}
                className="size-9 rounded-full ring-1 ring-black/10 transition active:scale-90 disabled:opacity-40" style={{ background: `hsl(${h} ${s}% 60%)` }} />
            ))}
          </div>
          <div className="mt-2">
            <Slider label="Farbton" value={(e.attributes.hs_color as number[] | undefined)?.[0] ?? 0} min={0} max={360} disabled={!admin}
              onCommit={(v) => call(e, 'turn_on', { hs_color: [v, Math.max(60, (e.attributes.hs_color as number[] | undefined)?.[1] ?? 80)] }, d)}
              style={{ background: 'linear-gradient(90deg,#f33,#fd3,#3f6,#3df,#36f,#d3f,#f33)' }} />
          </div>
        </div>
      )}
    </div>
  )
}

function CoverControls({ e, admin, d }: { e: Entity; admin: boolean; d: Device }) {
  const pos = e.attributes.current_position as number | undefined
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-3 gap-2">
        <Button disabled={!admin} onClick={() => call(e, 'open_cover', undefined, d)}><ChevronUp className="size-4" />Öffnen</Button>
        <Button disabled={!admin} onClick={() => call(e, 'stop_cover', undefined, d)}><Pause className="size-4" />Stopp</Button>
        <Button disabled={!admin} onClick={() => call(e, 'close_cover', undefined, d)}><ChevronDown className="size-4" />Schließen</Button>
      </div>
      {pos != null && (
        <div>
          <div className="mb-1 flex justify-between text-sm"><span className="text-muted">Position</span><span className="tabular-nums">{pos} % offen</span></div>
          <Slider label="Position" value={pos} min={0} max={100} disabled={!admin} onCommit={(v) => call(e, 'set_cover_position', { position: v }, d)} />
        </div>
      )}
    </div>
  )
}

function ClimateControls({ e, admin, d }: { e: Entity; admin: boolean; d: Device }) {
  const a = e.attributes
  const step = a.target_temp_step ?? 0.5
  const target = a.temperature as number | undefined
  const set = (t: number) => call(e, 'set_temperature', { temperature: Math.min(a.max_temp ?? 30, Math.max(a.min_temp ?? 7, Math.round(t / step) * step)) }, d)
  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-4 rounded-2xl bg-chip p-4">
        <div>
          <div className="text-xs text-muted">Aktuell</div>
          <div className="text-2xl font-semibold tabular-nums">{a.current_temperature != null ? `${a.current_temperature.toLocaleString(LOC)} °C` : '–'}</div>
          {a.hvac_action && <div className="text-xs text-muted">{{ heating: 'heizt', cooling: 'kühlt', idle: 'wartet', off: 'aus' }[a.hvac_action as string] ?? a.hvac_action}</div>}
        </div>
        {target != null && (
          <div className="flex items-center gap-2">
            <button disabled={!admin} onClick={() => set(target - step)} aria-label="Kälter" className="grid size-10 place-items-center rounded-full bg-[var(--glass-strong)] disabled:opacity-40"><Minus className="size-4" /></button>
            <div className="w-20 text-center"><div className="text-xs text-muted">Ziel</div><div className="text-xl font-semibold tabular-nums">{target.toLocaleString(LOC)} °C</div></div>
            <button disabled={!admin} onClick={() => set(target + step)} aria-label="Wärmer" className="grid size-10 place-items-center rounded-full bg-[var(--glass-strong)] disabled:opacity-40"><Plus className="size-4" /></button>
          </div>
        )}
      </div>
      {(a.hvac_modes as string[] | undefined)?.length ? (
        <div className="flex flex-wrap gap-1.5">
          {(a.hvac_modes as string[]).map((m) => (
            <button key={m} disabled={!admin} onClick={() => call(e, 'set_hvac_mode', { hvac_mode: m }, d)}
              className={cx('rounded-full px-3 py-1.5 text-sm transition disabled:opacity-50', e.state === m ? 'bg-[var(--fg)] text-[var(--bg)]' : 'bg-chip')}>{HVAC[m] ?? m}</button>
          ))}
        </div>
      ) : null}
    </div>
  )
}

function FanControls({ e, admin, d }: { e: Entity; admin: boolean; d: Device }) {
  const a = e.attributes
  return (
    <div className="space-y-3">
      {a.percentage != null && (
        <div>
          <div className="mb-1 flex justify-between text-sm"><span className="text-muted">Stufe</span><span className="tabular-nums">{e.state === 'on' ? `${a.percentage} %` : 'Aus'}</span></div>
          <Slider label="Stufe" value={e.state === 'on' ? a.percentage : 0} min={0} max={100} step={a.percentage_step ?? 1} disabled={!admin}
            onCommit={(v) => (v === 0 ? call(e, 'turn_off', undefined, d) : call(e, 'set_percentage', { percentage: v }, d))} />
        </div>
      )}
      {a.oscillating != null && <Row label="Schwenken"><Toggle label="Schwenken" checked={!!a.oscillating} disabled={!admin} onChange={(v) => call(e, 'oscillate', { oscillating: v }, d)} /></Row>}
    </div>
  )
}

function CameraLive({ e }: { e: Entity }) {
  const [mode, setMode] = useState<'stream' | 'snapshot'>('stream')
  const [t, setT] = useState(Date.now())
  useEffect(() => {
    if (mode !== 'snapshot') return
    const i = setInterval(() => setT(Date.now()), 3000)
    return () => clearInterval(i)
  }, [mode])
  // the <img> holds the MJPEG connection; unmounting it ends the stream on the server
  return (
    <div className="overflow-hidden rounded-2xl bg-black">
      <img src={cameraSrc(e.id, mode, t)} alt={e.name} className="aspect-video w-full object-contain" onError={() => mode === 'stream' && setMode('snapshot')} />
    </div>
  )
}

function OptionRow({ label, hint, checked, onChange }: { label: string; hint: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <div className="flex items-center justify-between gap-3 py-2.5 text-sm">
      <div className="min-w-0"><div className="font-medium">{label}</div><div className="text-xs text-muted">{hint}</div></div>
      <Toggle label={label} checked={checked} onChange={onChange} />
    </div>
  )
}

const controllable = new Set(['light', 'switch', 'input_boolean', 'fan', 'cover', 'climate', 'scene', 'script'])

/** One entity's line in the "values" list, switches with their own toggle. */
function EntityRow({ e, admin, d }: { e: Entity; admin: boolean; d: Device }) {
  if (e.domain === 'switch' || e.domain === 'input_boolean' || e.domain === 'light' || e.domain === 'fan')
    return <Row label={e.name}><Toggle label={e.name} checked={e.state === 'on'} disabled={!admin || unavailable(e)} onChange={(v) => call(e, v ? 'turn_on' : 'turn_off', undefined, d)} /></Row>
  if (e.domain === 'binary_sensor') return <Row label={e.name}>{binaryText(e)}</Row>
  if (e.domain === 'sensor') return <Row label={e.name}>{sensorText(e)}</Row>
  return <Row label={e.name}>{STATE[e.state] ?? e.state}</Row>
}

export function DeviceSheet({ d, admin: isAdmin, pinned, onPin, onClose, guest }: { d: Device | null; admin: boolean; pinned: boolean; onPin: (on: boolean) => void; onClose: () => void; guest?: boolean }) {
  if (!d) return <Modal open={false} onClose={onClose} title="">{null}</Modal>
  const admin = (isAdmin || !!guest) && !d.options?.readOnly // guests may switch the devices of their link
  const opt = (patch: Partial<Device['options']>) => setOptions(d.id, { ...{ readOnly: false, confirm: false }, ...d.options, ...patch }).catch((e) => toast('error', d.name, (e as Error).message))
  const { main, power, energy } = parts(d)
  const togglable = ['light', 'switch', 'input_boolean', 'fan'].includes(main.domain)
  const rest = d.entities.slice(1).filter((e) => e.id !== d.power && e.id !== d.energy)
  const values = main.domain === 'sensor' || main.domain === 'binary_sensor' ? [main, ...rest] : rest
  return (
    <Modal open onClose={onClose} title={d.name}>
      <div className="-mt-3 mb-4 text-sm text-muted">{[KIND_LABEL[d.kind], d.manufacturer, d.model].filter(Boolean).join(' · ')}</div>
      <div className="space-y-5">
        {togglable && (
          <div className="flex items-center justify-between gap-3 rounded-2xl bg-chip px-4 py-3">
            <div className="flex items-center gap-2.5 text-sm font-medium"><Power className="size-4 text-muted" />{STATE[main.state] ?? main.state}</div>
            <Toggle label={`${d.name} ein/aus`} checked={main.state === 'on'} disabled={!admin || unavailable(main)} onChange={(v) => call(main, v ? 'turn_on' : 'turn_off', undefined, d)} />
          </div>
        )}
        {main.domain === 'light' && <LightControls e={main} admin={admin} d={d} />}
        {main.domain === 'cover' && <CoverControls e={main} admin={admin} d={d} />}
        {main.domain === 'climate' && <ClimateControls e={main} admin={admin} d={d} />}
        {main.domain === 'fan' && <FanControls e={main} admin={admin} d={d} />}
        {main.domain === 'camera' && <CameraLive e={main} />}
        {(main.domain === 'scene' || main.domain === 'script') && (
          <Button variant="primary" className="w-full" disabled={!admin} onClick={() => call(main, 'turn_on', undefined, d)}>{main.domain === 'scene' ? <><Sparkles className="size-4" />Szene aktivieren</> : <><Play className="size-4" />Skript starten</>}</Button>
        )}
        {(power || energy) && (
          <div className="grid grid-cols-2 gap-2">
            <div className="rounded-2xl bg-chip px-4 py-3"><div className="text-xs text-muted">Leistung</div><div className="mt-0.5 text-lg font-semibold tabular-nums">{power ? sensorText(power) : '–'}</div></div>
            <div className="rounded-2xl bg-chip px-4 py-3"><div className="text-xs text-muted">Energie</div><div className="mt-0.5 text-lg font-semibold tabular-nums">{energy ? sensorText(energy) : '–'}</div></div>
          </div>
        )}
        {values.length > 0 && (
          <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4 py-1">
            {values.map((e) => <EntityRow key={e.id} e={e} admin={admin} d={d} />)}
          </div>
        )}
        {!isAdmin && !guest && controllable.has(main.domain) && <p className="text-xs text-muted">Steuern können nur Administratoren.</p>}
        {isAdmin && controllable.has(main.domain) && main.domain !== 'scene' && main.domain !== 'script' && (
          <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4 py-1">
            <OptionRow label="Nur Wert anzeigen" hint="Keine Schalter, nur Leistung und Werte – z. B. für eine Steckdose, die nur misst." checked={!!d.options?.readOnly} onChange={(v) => opt({ readOnly: v })} />
            <OptionRow label="Ausschalten bestätigen" hint="Fragt vor dem Ausschalten nach, damit nichts versehentlich ausgeht." checked={!!d.options?.confirm} onChange={(v) => opt({ confirm: v })} />
          </div>
        )}
        {!guest && <div className="flex flex-wrap justify-between gap-2 border-t border-line pt-4">
          <Button size="sm" variant="ghost" onClick={() => onPin(!pinned)}>{pinned ? <><PinOff className="size-4" />Vom Homescreen nehmen</> : <><Pin className="size-4" />Auf den Homescreen</>}</Button>
          {isAdmin && <Button size="sm" variant="ghost" onClick={async () => { await decide([d.id], 'ignored'); onClose() }}><EyeOff className="size-4" />Ausblenden</Button>}
        </div>}
      </div>
    </Modal>
  )
}
