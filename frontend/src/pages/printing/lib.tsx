// aspectra Printing: types, data access and small shared pieces.
import { useCallback, useEffect, useState } from 'react'
import { apiSrc, get } from '../../lib/api'
import { cx } from '../../components/ui'
import { LOC } from '../../lib/i18n'

export const P = '/printing'

export type Tray = { slot: string; empty: boolean; material: string; color: string; brand: string; remain: number | null; uuid: string | null; tagUid: string | null; weightG: number | null }
export type Status = {
  state: string; progress: number | null; remainingMinutes: number | null; job: string; file: string; layer: number | null; totalLayers: number | null
  nozzle: number | null; nozzleTarget: number | null; bed: number | null; bedTarget: number | null; speed: number | null; light: boolean | null; fan: number | null; wifi: string; errors: string[]
  chamber?: number | null; camera?: '' | 'rtsp' | 'disabled'
}
export type Live = { connection: 'connecting' | 'online' | 'error'; error: string; lastReport: number; status: Status | null; trays: Tray[]; firmware: string }
export type ErrorText = { code: string; text: string | null; help: string | null }
export type Printer = { id: number; name: string; host: string; serial: string; source: 'lan' | 'cloud'; live: Live | null; messages: ErrorText[] }

export type Filament = { material: string; color: string; grams: number; slot: string | null; spoolId: number | null; spoolName: string; costCents: number | null }
export type Print = {
  id: number; printerId: number | null; job: string; startedAt: number; endedAt: number | null; result: 'finished' | 'failed' | 'stopped' | null
  progress: number | null; layers: number | null; estimatedMinutes: number | null; predictedSeconds: number | null; weightGrams: number | null
  outcome: 'good' | 'reject' | null; notes: string; fileState: 'pending' | 'stored' | 'missing' | 'none'; hasThumbnail: boolean; grams: number
  costCents: number | null; energyKwh: number | null; energyCents: number | null; tags: string[]; failureReason: string | null; runs: number; photos: number; filaments: Filament[]
}
export type Plate = { index: number; predictionSeconds: number | null; weightGrams: number | null; filaments: { type: string; color: string; grams: number }[] }
export type LibraryFile = { id: number; name: string; size: number; plates: Plate[]; createdAt: number }
export type QueueItem = { id: number; position: number; source: 'library' | 'archive'; refId: number; plate: number; name: string; state: 'waiting' | 'started' | 'failed'; error: string | null; createdAt: number; startedAt: number | null }
export type Spool = { id: number; material: string; color: string; colorName: string; brand: string; weightG: number; remainingG: number; priceCents: number | null; status: 'active' | 'empty' | 'archived'; amsSlot: string | null; tagUid: string | null; notes: string; createdAt: number }
export type Supply = { material: string; color: string; colorName: string | null; needG: number; haveG: number; missingG: number }

// ---------- data ----------

export function useData<T>(path: string | null, deps: unknown[] = []) {
  const [data, setData] = useState<T | null>(null)
  const [err, setErr] = useState('')
  const load = useCallback(() => {
    if (!path) return
    get<T>(path).then((d) => { setData(d); setErr('') }).catch((e) => setErr(e.message))
  }, [path]) // eslint-disable-line
  useEffect(load, [load, ...deps]) // eslint-disable-line
  return { data, err, reload: load, setData }
}

export const media = (path: string) => apiSrc(P + path)

// ---------- formatting ----------

export const STATE_LABEL: Record<string, string> = {
  IDLE: 'Bereit', PREPARE: 'Bereitet vor', RUNNING: 'Druckt', PAUSE: 'Pausiert', FINISH: 'Fertig', FAILED: 'Abgebrochen', SLICING: 'Slict', UNKNOWN: 'Unbekannt',
}
export const RESULT_LABEL: Record<string, string> = { finished: 'Fertig', failed: 'Fehlgeschlagen', stopped: 'Abgebrochen' }
export const FAILURE_LABEL: Record<string, string> = {
  adhesion: 'Haftung', spaghetti: 'Spaghetti', clog: 'Verstopfung', 'layer-shift': 'Layer-Versatz', warping: 'Warping', filament: 'Filament', power: 'Stromausfall', cancelled: 'Abgebrochen', other: 'Sonstiges',
}
export const SPEED_LABEL = ['', 'Leise', 'Standard', 'Sport', 'Ludicrous']

export const PROBLEM: Record<string, string> = {
  'printer-offline': 'Der Drucker ist nicht verbunden.', busy: 'Der Drucker ist gerade beschäftigt.', upload: 'Die Datei kam nicht auf den Drucker (FTPS).',
  'cloud-readonly': 'Über das Bambu-Konto nimmt der Drucker keine Aufträge von anderen Programmen an – am Display oder in Bambu Handy starten.',
  'no-address': 'Der Drucker hat keine Adresse im Heimnetz. Unter Einstellungen → Drucker die IP-Adresse eintragen (wird sonst automatisch erkannt, sobald der Drucker im selben Netz ist).', 'queue-empty': 'Die Warteschlange ist leer.',
  'not-3mf': 'Das ist keine geslicte 3MF-Datei. Bitte im Slicer „Plate slicen“ und als 3MF exportieren.', gone: 'Die Datei gibt es nicht mehr.',
  'cloud-rejected': 'Bambu lehnt die Anmeldung ab – E-Mail, Passwort oder Code prüfen.', 'cloud-unreachable': 'Bambu ist nicht erreichbar.',
  'cloud-expired': 'Die Anmeldung beim Bambu-Konto ist abgelaufen – bitte neu anmelden.', 'cloud-no-sign-in': 'Keine Anmeldung offen – bitte neu beginnen.', 'cloud-signed-out': 'Nicht beim Bambu-Konto angemeldet.',
  'no-account': 'Nicht beim Bambu-Konto angemeldet', 'no-switch': 'Kein Schalter eingerichtet',
}
export const problem = (e: unknown) => { const m = (e as Error)?.message ?? String(e); return PROBLEM[m] ?? m }

export const euro = (cents: number | null | undefined) => (cents == null ? '–' : (cents / 100).toLocaleString(LOC, { style: 'currency', currency: 'EUR' }))
export const grams = (g: number | null | undefined) => (g == null ? '–' : g >= 1000 ? `${(g / 1000).toLocaleString(LOC, { maximumFractionDigits: 2 })} kg` : `${Math.round(g)} g`)
export function hm(minutes: number | null | undefined) {
  if (minutes == null) return '–'
  const m = Math.round(minutes)
  return m >= 60 ? `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, '0')} min` : `${m} min`
}
export const dateTime = (ms: number) => new Date(ms).toLocaleString(LOC, { day: '2-digit', month: '2-digit', year: '2-digit', hour: '2-digit', minute: '2-digit' })
export const dateOnly = (ms: number) => new Date(ms).toLocaleDateString(LOC, { day: 'numeric', month: 'short', year: 'numeric' })

export const slotLabel = (slot: string | null) => {
  if (!slot) return ''
  if (slot === 'ext') return 'Externe Spule'
  const [u, t] = slot.split('-').map(Number)
  return u >= 128 ? `AMS HT ${u - 127}` : `AMS ${u + 1} · Fach ${t + 1}`
}

/** Model from the serial (Bambu's prefixes), as the backend guesses it. */
export function modelOf(serial: string) {
  const p = (x: string) => serial.startsWith(x)
  if (p('22E')) return 'P2S'
  if (['093', '094', '31B', '239'].some(p)) return 'H2'
  if (p('039')) return 'A1'
  if (p('030')) return 'A1 mini'
  if (p('01P') || p('01S')) return 'P1'
  if (p('00M') || p('03W')) return 'X1'
  return ''
}

// ---------- small components ----------

export function Swatch({ color, className, ring }: { color: string; className?: string; ring?: boolean }) {
  return <span className={cx('inline-block shrink-0 rounded-full shadow-inner', ring && 'ring-2 ring-white/40', className ?? 'size-4')} style={{ background: color }} />
}

export function Ring({ value, size = 120, stroke = 10, children }: { value: number; size?: number; stroke?: number; children?: React.ReactNode }) {
  const r = (size - stroke) / 2, c = 2 * Math.PI * r
  return (
    <div className="relative grid place-items-center" style={{ width: size, height: size }}>
      <svg width={size} height={size} className="-rotate-90">
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--chip)" strokeWidth={stroke} />
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="url(#pg)" strokeWidth={stroke} strokeLinecap="round"
          strokeDasharray={c} strokeDashoffset={c * (1 - Math.min(100, Math.max(0, value)) / 100)} style={{ transition: 'stroke-dashoffset .6s ease' }} />
        <defs><linearGradient id="pg" x1="0" x2="1"><stop offset="0" stopColor="#4e9bd6" /><stop offset="1" stopColor="#b5a9eb" /></linearGradient></defs>
      </svg>
      <div className="absolute inset-0 grid place-items-center text-center">{children}</div>
    </div>
  )
}

export function Stat({ label, value, sub }: { label: string; value: React.ReactNode; sub?: React.ReactNode }) {
  return (
    <div className="rounded-2xl bg-chip px-4 py-3">
      <div className="text-xs text-muted">{label}</div>
      <div className="mt-1 text-lg font-semibold tabular-nums tracking-tight">{value}</div>
      {sub && <div className="text-xs text-muted tabular-nums">{sub}</div>}
    </div>
  )
}

/** A file picker drop zone. */
export function Drop({ accept, onFile, children, className }: { accept: string; onFile: (f: File) => void; children: React.ReactNode; className?: string }) {
  const [over, setOver] = useState(false)
  return (
    <label onDragOver={(e) => { e.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)}
      onDrop={(e) => { e.preventDefault(); setOver(false); const f = e.dataTransfer.files[0]; if (f) onFile(f) }}
      className={cx('flex cursor-pointer flex-col items-center justify-center gap-2 rounded-2xl border-2 border-dashed p-6 text-center text-sm transition', over ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line text-muted hover:bg-chip', className)}>
      <input type="file" accept={accept} className="hidden" onChange={(e) => { const f = e.target.files?.[0]; if (f) onFile(f); e.target.value = '' }} />
      {children}
    </label>
  )
}
