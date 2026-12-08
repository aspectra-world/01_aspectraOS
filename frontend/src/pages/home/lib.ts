// aspectra Home: types, data and small helpers shared by the app and the home-screen board.
import { useCallback, useEffect, useMemo, useState } from 'react'
import { apiSrc, get, post, put } from '../../lib/api'
import { toast, useLive } from '../../lib/live'
import { ask } from '../../components/Ask'
import { LOC } from '../../lib/i18n'

export type Entity = { id: string; domain: string; name: string; state: string; attributes: Record<string, any>; changed?: string }
export type Device = {
  id: string; name: string; area: string; manufacturer?: string; model?: string
  kind: string; status: 'new' | 'added' | 'ignored'; entities: Entity[]; power?: string; energy?: string
  options: { readOnly: boolean; confirm: boolean }
}
export type Area = { id: string; name: string }
export type Status = { configured: boolean; connected: boolean; url: string; version: string; problem?: string }
export type Overview = { status: Status; areas: Area[]; devices: Device[] }

export const PROBLEM: Record<string, string> = {
  unreachable: 'Home Assistant ist unter dieser Adresse nicht erreichbar.',
  auth: 'Home Assistant lehnt den Token ab. Bitte einen neuen Long-Lived Access Token eintragen.',
  protocol: 'Home Assistant antwortet unerwartet. Ist die Adresse richtig?',
}

/** Devices and areas, kept current by the live channel (states, new devices, connection). */
export function useHome() {
  const [data, setData] = useState<Overview | null>(null)
  const [err, setErr] = useState('')
  const version = useLive((s) => s.homeVersion)
  const live = useLive((s) => s.homeStates) as Record<string, Entity>
  const load = useCallback(() => get<Overview>('/home/devices').then((d) => { setData(d); setErr('') }).catch((e) => setErr(e.message)), [])
  useEffect(() => { load() }, [load, version])
  // merge live states that are newer than the loaded ones
  const merged = useMemo(() => {
    if (!data) return null
    return { ...data, devices: data.devices.map((d) => ({ ...d, entities: d.entities.map((e) => { const l = live[e.id]; return l && (l.changed ?? '') >= (e.changed ?? '') ? l : e }) })) }
  }, [data, live])
  return { data: merged, err, reload: load }
}

/** Does this command switch something off (or close it)? */
function switchesOff(e: Entity, service: string, data?: Record<string, unknown>) {
  if (service === 'turn_off' || service === 'close_cover') return true
  if (service === 'toggle') return e.state === 'on'
  if (service === 'set_hvac_mode') return data?.hvac_mode === 'off'
  return false
}

/** Sends a command; with the device's "confirm" option, switching off asks first. */
export async function call(e: Entity, service: string, data?: Record<string, unknown>, d?: Device) {
  if (d?.options?.confirm && switchesOff(e, service, data)) {
    const ok = await ask({ title: `${d.name} ausschalten?`, body: 'Für dieses Gerät ist eine Bestätigung eingeschaltet, damit es nicht versehentlich ausgeht.', action: 'Ausschalten' })
    if (!ok) return false
  }
  try {
    await post(`/home/entities/${e.id}/call`, { service, data })
    return true
  } catch (x) {
    toast('error', e.name, (x as Error).message)
    return false
  }
}

export const setOptions = (id: string, o: Device['options']) => put(`/home/devices/${id}/options`, o)

export const decide = (ids: string[], status: 'added' | 'ignored' | '') => put('/home/devices', { ids, status })

export const cameraSrc = (entity: string, mode: 'snapshot' | 'stream', t = 0) => apiSrc(`/home/camera/${entity}/${mode}${mode === 'snapshot' ? `?t=${t}` : ''}`)

// ---------- pins (home screen) ----------
const PIN_EVENT = 'aspectra-home-pins'

export function useHomePins() {
  const [pins, setPins] = useState<string[] | null>(null)
  const load = useCallback(() => get<string[]>('/home/pins').then(setPins).catch(() => setPins([])), [])
  useEffect(() => {
    load()
    window.addEventListener(PIN_EVENT, load)
    return () => window.removeEventListener(PIN_EVENT, load)
  }, [load])
  const save = useCallback(async (next: string[]) => {
    setPins(next)
    try { await put('/home/pins', next) } catch (e) { toast('error', 'Homescreen', (e as Error).message) }
    window.dispatchEvent(new CustomEvent(PIN_EVENT))
  }, [])
  return { pins, save }
}

// ---------- reading entities ----------

export const isOn = (e: Entity) => e.state === 'on' || e.state === 'open' || e.state === 'heat' || e.state === 'cool' || e.state === 'heat_cool' || e.state === 'auto' || e.state === 'opening'
export const unavailable = (e: Entity) => e.state === 'unavailable' || e.state === 'unknown' && e.domain !== 'scene' && e.domain !== 'button'

const fmt = (n: number, digits = 1) => n.toLocaleString(LOC, { maximumFractionDigits: digits })

/** A sensor value with its unit; W and kWh normalized. */
export function sensorText(e: Entity | undefined) {
  if (!e) return ''
  const v = parseFloat(e.state)
  if (Number.isNaN(v)) return STATE[e.state] ?? e.state
  const u = e.attributes.unit_of_measurement ?? ''
  if (u === 'kW') return `${fmt(v * 1000, 0)} W`
  if (u === 'W') return `${fmt(v, v < 10 ? 1 : 0)} W`
  if (u === 'Wh') return `${fmt(v / 1000, 2)} kWh`
  if (u === 'MWh') return `${fmt(v * 1000, 0)} kWh`
  if (u === 'kWh') return `${fmt(v, v < 100 ? 2 : 1)} kWh`
  return `${fmt(v)}${u === '%' ? '' : ' '}${u}`
}

export const STATE: Record<string, string> = {
  on: 'An', off: 'Aus', open: 'Offen', closed: 'Geschlossen', opening: 'Öffnet', closing: 'Schließt', unavailable: 'Nicht erreichbar', unknown: 'Unbekannt',
  heat: 'Heizen', cool: 'Kühlen', heat_cool: 'Heizen/Kühlen', auto: 'Automatisch', dry: 'Entfeuchten', fan_only: 'Lüften', idle: 'Bereit',
  streaming: 'Live', recording: 'Nimmt auf', locked: 'Verriegelt', unlocked: 'Offen',
}

export const HVAC: Record<string, string> = { off: 'Aus', heat: 'Heizen', cool: 'Kühlen', heat_cool: 'Heizen/Kühlen', auto: 'Auto', dry: 'Entfeuchten', fan_only: 'Lüften' }

/** Binary sensors say what they mean ("Offen", "Bewegung") instead of on/off. */
export function binaryText(e: Entity) {
  const on = e.state === 'on'
  const t: Record<string, [string, string]> = {
    door: ['Offen', 'Zu'], window: ['Offen', 'Zu'], opening: ['Offen', 'Zu'], garage_door: ['Offen', 'Zu'],
    motion: ['Bewegung', 'Ruhig'], occupancy: ['Belegt', 'Frei'], presence: ['Anwesend', 'Weg'],
    moisture: ['Nass', 'Trocken'], smoke: ['Rauch!', 'OK'], battery: ['Schwach', 'OK'], battery_charging: ['Lädt', 'Lädt nicht'],
  }
  const p = t[e.attributes.device_class as string]
  if (unavailable(e)) return STATE[e.state]
  return p ? (on ? p[0] : p[1]) : on ? 'An' : 'Aus'
}

export function lightModes(e: Entity) {
  const modes: string[] = e.attributes.supported_color_modes ?? []
  return {
    dim: modes.some((m) => m !== 'onoff'),
    color: modes.some((m) => ['hs', 'xy', 'rgb', 'rgbw', 'rgbww'].includes(m)),
    temp: modes.includes('color_temp'),
  }
}

/** CSS colour of a lamp that is on (its colour, or a warm white). */
export function lampColor(e: Entity) {
  const hs = e.attributes.hs_color as [number, number] | undefined
  if (e.attributes.color_mode !== 'color_temp' && hs) return `hsl(${hs[0]} ${Math.max(45, hs[1])}% 62%)`
  const k = e.attributes.color_temp_kelvin as number | undefined
  if (k) return k < 3300 ? '#ffc56b' : k < 4500 ? '#ffe2a8' : '#e8f1ff'
  return '#ffd27a'
}

export const brightnessPct = (e: Entity) => (e.attributes.brightness == null ? 0 : Math.round((e.attributes.brightness / 255) * 100))

/** Main entity, power and energy of a device. */
export function parts(d: Device) {
  const main = d.entities[0]
  return { main, power: d.entities.find((e) => e.id === d.power), energy: d.entities.find((e) => e.id === d.energy) }
}
