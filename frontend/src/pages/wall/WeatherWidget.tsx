// Weather widget (Open-Meteo through aspectrad): now, the next hours, the next days.
import { Cloud, CloudDrizzle, CloudFog, CloudLightning, CloudMoon, CloudRain, CloudSnow, CloudSun, Droplets, MapPin, Moon, Sun, Wind } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get } from '../../lib/api'
import { cx, Input, Spinner } from '../../components/ui'
import { LOC } from '../../lib/i18n'

type Forecast = {
  current: { temperature_2m: number; apparent_temperature: number; relative_humidity_2m: number; weather_code: number; wind_speed_10m: number; is_day: number }
  hourly: { time: string[]; temperature_2m: number[]; weather_code: number[]; precipitation_probability: number[]; is_day: number[] }
  daily: { time: string[]; weather_code: number[]; temperature_2m_max: number[]; temperature_2m_min: number[]; precipitation_probability_max: number[] }
}

/** WMO weather codes → icon and German words. */
export function weatherOf(code: number, day = true): { icon: typeof Sun; text: string } {
  if (code === 0) return { icon: day ? Sun : Moon, text: 'Klar' }
  if (code <= 2) return { icon: day ? CloudSun : CloudMoon, text: code === 1 ? 'Überwiegend klar' : 'Teilweise bewölkt' }
  if (code === 3) return { icon: Cloud, text: 'Bedeckt' }
  if (code === 45 || code === 48) return { icon: CloudFog, text: 'Nebel' }
  if (code >= 51 && code <= 57) return { icon: CloudDrizzle, text: 'Nieselregen' }
  if ((code >= 61 && code <= 67) || (code >= 80 && code <= 82)) return { icon: CloudRain, text: code >= 80 ? 'Regenschauer' : 'Regen' }
  if ((code >= 71 && code <= 77) || code === 85 || code === 86) return { icon: CloudSnow, text: 'Schnee' }
  if (code >= 95) return { icon: CloudLightning, text: 'Gewitter' }
  return { icon: Cloud, text: 'Bewölkt' }
}

const deg = (n: number) => `${Math.round(n)}°`

export function WeatherWidget({ lat, lon, place, wide, tall }: { lat?: string; lon?: string; place?: string; wide: boolean; tall: boolean }) {
  const [f, setF] = useState<Forecast | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!lat || !lon) return
    const load = () => get<Forecast>(`/weather?lat=${lat}&lon=${lon}`).then((x) => { setF(x); setErr('') }).catch((e) => setErr(e.message))
    load()
    const t = setInterval(load, 15 * 60_000)
    return () => clearInterval(t)
  }, [lat, lon])
  if (!lat || !lon) return <div className="grid h-full place-items-center p-4 text-center text-sm text-muted">Ort wählen</div>
  if (err) return <div className="grid h-full place-items-center p-4 text-center text-sm text-muted">{err}</div>
  if (!f) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  const c = f.current
  const now = weatherOf(c.weather_code, c.is_day === 1)
  const start = Math.max(0, f.hourly.time.findIndex((t) => new Date(t).getTime() > Date.now() - 3600_000))
  const hours = f.hourly.time.slice(start, start + (wide ? 8 : 4)).map((t, i) => ({ t, i: i + start }))
  return (
    <div className="flex h-full flex-col gap-3 p-4 @md:p-5">
      <div className="flex items-start gap-3">
        <now.icon className="size-12 shrink-0 text-[var(--color-accent)]" strokeWidth={1.5} />
        <div className="min-w-0 flex-1">
          <div className="font-display text-4xl tabular-nums leading-none">{deg(c.temperature_2m)}</div>
          <div className="mt-1 truncate text-sm">{now.text}</div>
          {place && <div className="flex items-center gap-1 truncate text-xs text-muted"><MapPin className="size-3" />{place}</div>}
        </div>
        <div className="hidden shrink-0 space-y-0.5 text-right text-xs tabular-nums text-muted @xs:block">
          <div>gefühlt {deg(c.apparent_temperature)}</div>
          <div className="flex items-center justify-end gap-1"><Droplets className="size-3" />{c.relative_humidity_2m} %</div>
          <div className="flex items-center justify-end gap-1"><Wind className="size-3" />{Math.round(c.wind_speed_10m)} km/h</div>
        </div>
      </div>
      <div className="grid gap-1 text-center text-xs tabular-nums" style={{ gridTemplateColumns: `repeat(${hours.length}, minmax(0, 1fr))` }}>
        {hours.map(({ t, i }) => {
          const w = weatherOf(f.hourly.weather_code[i], f.hourly.is_day[i] === 1)
          return (
            <div key={t} className="flex flex-col items-center gap-1 rounded-xl py-1.5">
              <span className="text-muted">{new Date(t).getHours()} Uhr</span>
              <w.icon className="size-4" />
              <span className="font-medium">{deg(f.hourly.temperature_2m[i])}</span>
              {f.hourly.precipitation_probability[i] > 20 && <span className="text-[10px] text-[var(--color-accent)]">{f.hourly.precipitation_probability[i]} %</span>}
            </div>
          )
        })}
      </div>
      {tall && (
        <div className="space-y-1 border-t border-line pt-2 text-sm">
          {f.daily.time.slice(1, 6).map((d, i) => {
            const w = weatherOf(f.daily.weather_code[i + 1])
            return (
              <div key={d} className="flex items-center gap-3">
                <span className="w-9 text-muted">{new Date(d).toLocaleDateString(LOC, { weekday: 'short' })}</span>
                <w.icon className="size-4" />
                <span className={cx('w-10 text-xs', f.daily.precipitation_probability_max[i + 1] > 30 ? 'text-[var(--color-accent)]' : 'text-transparent')}>{f.daily.precipitation_probability_max[i + 1]} %</span>
                <span className="ml-auto tabular-nums text-muted">{deg(f.daily.temperature_2m_min[i + 1])}</span>
                <span className="w-9 text-right font-medium tabular-nums">{deg(f.daily.temperature_2m_max[i + 1])}</span>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

type Place = { name: string; region?: string; country?: string; lat: number; lon: number }

/** Place search for the widget settings. */
export function WeatherSettings({ place, onPick }: { place?: string; onPick: (p: Place) => void }) {
  const [q, setQ] = useState('')
  const [res, setRes] = useState<Place[]>([])
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (q.trim().length < 2) { setRes([]); return }
    setBusy(true)
    const t = setTimeout(() => get<Place[]>(`/weather/search?q=${encodeURIComponent(q)}`).then(setRes).catch(() => setRes([])).finally(() => setBusy(false)), 350)
    return () => clearTimeout(t)
  }, [q])
  return (
    <div className="space-y-2">
      <Input label={place ? `Ort: ${place}` : 'Ort suchen'} placeholder="z. B. Köln" value={q} onChange={(e) => setQ(e.target.value)} />
      {busy && <Spinner />}
      {res.map((p) => (
        <button key={`${p.lat},${p.lon}`} onClick={() => { onPick(p); setQ(''); setRes([]) }} className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-left text-sm hover:bg-chip">
          <MapPin className="size-4 text-muted" /><span className="font-medium">{p.name}</span><span className="truncate text-muted">{[p.region, p.country].filter(Boolean).join(', ')}</span>
        </button>
      ))}
      <p className="text-xs text-muted">Wetterdaten von Open-Meteo. aspectraOS fragt sie ab; übermittelt werden nur der Suchbegriff bzw. die auf etwa 1 km gerundeten Koordinaten.</p>
    </div>
  )
}
