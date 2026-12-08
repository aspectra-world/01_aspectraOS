// Parcel tracking: paste a tracking number (or the whole shipping e-mail),
// aspectraOS finds the number and the carrier; the parcel shows up on the
// wall tablet with its status. Used as wall widget and in Settings → Home.
import { AnimatePresence, motion } from 'framer-motion'
import { ClipboardPaste, ExternalLink, Package, PackageCheck, Plus, RefreshCw, Trash2, Truck, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { del, get, patch, post } from '../../lib/api'
import { toast } from '../../lib/live'
import { dateTime } from '../../lib/format'
import { cx, Spinner } from '../../components/ui'
import { NovaEmpty } from '../../components/Nova'
import { LOC } from '../../lib/i18n'

export type Parcel = {
  id: string; code: string; carrier: string; name: string; added: number; status: string; text: string; location?: string
  expected?: string; updated: number; delivered?: number; events: { at: number; text: string; location?: string }[]; error?: string; source?: string; url: string
}
type ParcelsResp = { parcels: Parcel[]; carriers: Record<string, string>; keys: { dhl: boolean; track17: boolean } }

export const STATUS: Record<string, { label: string; tone: string }> = {
  unknown: { label: 'Angemeldet', tone: 'text-muted' },
  pending: { label: 'Angekündigt', tone: 'text-muted' },
  transit: { label: 'Unterwegs', tone: 'text-[var(--color-accent)]' },
  out: { label: 'Kommt heute', tone: 'text-emerald-400' },
  pickup: { label: 'Abholbereit', tone: 'text-amber-400' },
  delivered: { label: 'Zugestellt', tone: 'text-emerald-400' },
  problem: { label: 'Problem', tone: 'text-red-400' },
}

// carrier marks: plain letters on the carrier's colour (no logos)
const MARK: Record<string, [string, string]> = {
  dhl: ['DHL', '#ffcc00'], dpd: ['DPD', '#dc0032'], hermes: ['H', '#0091cd'], gls: ['GLS', '#061ab1'], ups: ['UPS', '#5a3d2b'],
  amazon: ['a', '#232f3e'], fedex: ['FX', '#4d148c'], other: ['?', '#4b5563'],
}

export function CarrierMark({ carrier, size = 'md' }: { carrier: string; size?: 'sm' | 'md' }) {
  const [t, bg] = MARK[carrier] ?? MARK.other
  return <span className={cx('grid shrink-0 place-items-center rounded-xl font-bold', size === 'sm' ? 'size-8 text-[10px]' : 'size-10 text-xs')}
    style={{ background: bg, color: carrier === 'dhl' ? '#d40511' : '#fff' }} aria-hidden>{t}</span>
}

export function useParcels() {
  const [d, setD] = useState<ParcelsResp | null>(null)
  const load = useCallback(() => get<ParcelsResp>('/parcels').then(setD).catch(() => setD({ parcels: [], carriers: {}, keys: { dhl: false, track17: false } })), [])
  useEffect(() => {
    load()
    const f = () => load()
    window.addEventListener('aspectra-parcels', f)
    const t = setInterval(load, 5 * 60_000)
    return () => { window.removeEventListener('aspectra-parcels', f); clearInterval(t) }
  }, [load])
  return { data: d, reload: load }
}

const expectedLabel = (e?: string) => {
  if (!e) return ''
  const d = new Date(e)
  if (Number.isNaN(d.getTime())) return e
  const today = new Date(); today.setHours(0, 0, 0, 0)
  const diff = Math.round((new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime() - today.getTime()) / 86400000)
  if (diff === 0) return 'heute'
  if (diff === 1) return 'morgen'
  return d.toLocaleDateString(LOC, { weekday: 'short', day: 'numeric', month: 'numeric' })
}

export function ParcelRow({ p, onOpen, compact }: { p: Parcel; onOpen: () => void; compact?: boolean }) {
  const st = STATUS[p.status] ?? STATUS.unknown
  const exp = p.status !== 'delivered' ? expectedLabel(p.expected) : ''
  return (
    <button onClick={onOpen} className="flex w-full items-center gap-3 rounded-2xl bg-chip px-3 py-2.5 text-left transition hover:shadow-[inset_0_0_0_1px_var(--color-accent)]">
      <CarrierMark carrier={p.carrier} size={compact ? 'sm' : 'md'} />
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">{p.name || p.code}</div>
        <div className="truncate text-xs text-muted"><span className={cx('font-medium', st.tone)}>{st.label}</span>{exp && ` · voraussichtlich ${exp}`}{!compact && p.text && ` · ${p.text}`}</div>
      </div>
      {p.status === 'out' && <Truck className="size-4 shrink-0 text-emerald-400" />}
      {p.status === 'delivered' && <PackageCheck className="size-4 shrink-0 text-emerald-400" />}
    </button>
  )
}

/** Wall widget. */
export function ParcelsWidget({ tall, editing }: { tall: boolean; editing: boolean }) {
  const { data, reload } = useParcels()
  const [open, setOpen] = useState<Parcel | null>(null)
  const [adding, setAdding] = useState(false)
  if (!data) return <div className="grid h-full place-items-center"><Spinner /></div>
  const active = data.parcels.filter((p) => p.status !== 'delivered')
  const today = data.parcels.filter((p) => p.status === 'out').length
  return (
    <div className={cx('flex h-full flex-col gap-2 p-4', editing && 'pointer-events-none')}>
      <div className="flex items-center gap-2 text-sm font-semibold">
        <Package className="size-4 text-[var(--color-accent)]" />
        <span className="flex-1">{active.length === 0 ? 'Pakete' : today > 0 ? `${today} ${today === 1 ? 'Paket kommt' : 'Pakete kommen'} heute` : `${active.length} ${active.length === 1 ? 'Paket' : 'Pakete'} unterwegs`}</span>
        <button onClick={() => setAdding(true)} aria-label="Paket hinzufügen" className="grid size-8 place-items-center rounded-full bg-chip"><Plus className="size-4" /></button>
      </div>
      {data.parcels.length === 0
        ? <NovaEmpty pose="think" title="Keine Pakete" small>Sendungsnummer oder Versandmail einfügen – mit dem Plus.</NovaEmpty>
        : <div className="scroll-thin min-h-0 flex-1 space-y-1.5 overflow-y-auto">{data.parcels.slice(0, tall ? 20 : 3).map((p) => <ParcelRow key={p.id} p={p} compact={!tall} onOpen={() => setOpen(p)} />)}</div>}
      <AddParcel open={adding} onClose={() => setAdding(false)} onAdded={reload} />
      <ParcelSheet parcel={open} carriers={data.carriers} onClose={() => setOpen(null)} onChanged={reload} />
    </div>
  )
}

/** Paste dialog: finds the numbers in the text, guesses the carrier. */
export function AddParcel({ open, onClose, onAdded }: { open: boolean; onClose: () => void; onAdded: () => void }) {
  const [text, setText] = useState('')
  const [found, setFound] = useState<{ code: string; carrier: string }[] | null>(null)
  const [pick, setPick] = useState(0)
  const [name, setName] = useState('')
  const [carrier, setCarrier] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (!open) { setText(''); setFound(null); setName(''); setCarrier(''); setPick(0) } }, [open])
  const find = async (t: string) => {
    setText(t)
    if (t.trim().length < 8) { setFound(null); return }
    const f = await post<{ code: string; carrier: string }[]>('/parcels/find', { text: t }).catch(() => [])
    setFound(f)
    setPick(0)
    setCarrier(f[0]?.carrier ?? '')
  }
  const paste = async () => {
    try { find(await navigator.clipboard.readText()) } catch { toast('info', 'Einfügen', 'Bitte lange in das Feld tippen und „Einfügen“ wählen.') }
  }
  const add = async () => {
    const c = found?.[pick]
    if (!c) return
    setBusy(true)
    try { await post('/parcels', { code: c.code, name, carrier }); onAdded(); onClose(); toast('success', 'Paket hinzugefügt', name || c.code) }
    catch (e) { toast('error', 'Paket', (e as Error).message) } finally { setBusy(false) }
  }
  return (
    <AnimatePresence>
      {open && (
        <motion.div className="fixed inset-0 z-[85] grid place-items-center bg-black/60 p-4" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onClick={onClose}>
          <motion.div initial={{ y: 12 }} animate={{ y: 0 }} className="w-full max-w-md space-y-3 rounded-3xl p-5 shadow-2xl [background:var(--panel)]" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Paket hinzufügen">
            <div className="flex items-center gap-2"><Package className="size-5 text-[var(--color-accent)]" /><span className="flex-1 font-display text-lg">Paket hinzufügen</span>
              <button onClick={onClose} aria-label="Schließen" className="grid size-9 place-items-center rounded-full bg-chip"><X className="size-4" /></button></div>
            <textarea value={text} onChange={(e) => find(e.target.value)} rows={4} autoFocus placeholder="Sendungsnummer oder die ganze Versandmail hier einfügen …"
              className="w-full resize-none rounded-2xl border border-line bg-chip p-3.5 text-[15px] outline-none focus:border-[var(--color-accent)]" />
            {'clipboard' in navigator && window.isSecureContext && (
              <button onClick={paste} className="flex h-10 w-full items-center justify-center gap-2 rounded-xl bg-chip text-sm font-medium"><ClipboardPaste className="size-4" />Aus der Zwischenablage einfügen</button>
            )}
            {found && found.length === 0 && <div className="text-sm text-muted">Keine Sendungsnummer gefunden.</div>}
            {found && found.length > 0 && (
              <div className="space-y-2">
                {found.length > 1 && <div className="text-xs text-muted">Mehrere Nummern gefunden – welche?</div>}
                {found.map((f, i) => (
                  <button key={f.code} onClick={() => { setPick(i); setCarrier(f.carrier) }} aria-pressed={pick === i}
                    className={cx('flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left', pick === i ? 'bg-[color-mix(in_srgb,var(--color-accent)_20%,transparent)] ring-1 ring-[var(--color-accent)]' : 'bg-chip')}>
                    <CarrierMark carrier={f.carrier} size="sm" /><span className="font-mono text-sm">{f.code}</span>
                  </button>
                ))}
                <div className="flex gap-2">
                  <select value={carrier} onChange={(e) => setCarrier(e.target.value)} aria-label="Paketdienst" className="h-11 rounded-xl border border-line bg-chip px-3 text-sm outline-none">
                    {Object.entries({ dhl: 'DHL', dpd: 'DPD', hermes: 'Hermes', gls: 'GLS', ups: 'UPS', amazon: 'Amazon', fedex: 'FedEx', other: 'Andere' }).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                  </select>
                  <input value={name} onChange={(e) => setName(e.target.value)} maxLength={40} placeholder="Was ist drin? (optional)"
                    className="h-11 min-w-0 flex-1 rounded-xl border border-line bg-chip px-3.5 text-[15px] outline-none focus:border-[var(--color-accent)]" />
                </div>
              </div>
            )}
            <button disabled={!found?.length || busy} onClick={add} className="h-11 w-full rounded-xl bg-[var(--color-accent)] font-medium text-white disabled:opacity-40">{busy ? 'Wird hinzugefügt …' : 'Hinzufügen'}</button>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  )
}

export function ParcelSheet({ parcel, carriers, onClose, onChanged }: { parcel: Parcel | null; carriers: Record<string, string>; onClose: () => void; onChanged: () => void }) {
  const [name, setName] = useState('')
  useEffect(() => setName(parcel?.name ?? ''), [parcel])
  if (!parcel) return null
  const st = STATUS[parcel.status] ?? STATUS.unknown
  const save = () => { if (name !== parcel.name) patch(`/parcels/${parcel.id}`, { name, carrier: parcel.carrier }).then(onChanged).catch(() => {}) }
  return (
    <div className="fixed inset-0 z-[85] grid place-items-center bg-black/60 p-4" onClick={() => { save(); onClose() }}>
      <div className="flex max-h-[85vh] w-full max-w-md flex-col gap-3 rounded-3xl p-5 shadow-2xl [background:var(--panel)]" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Paket">
        <div className="flex items-center gap-3">
          <CarrierMark carrier={parcel.carrier} />
          <div className="min-w-0 flex-1">
            <input value={name} onChange={(e) => setName(e.target.value)} onBlur={save} maxLength={40} placeholder="Name des Pakets" aria-label="Name des Pakets"
              className="w-full bg-transparent font-display text-lg outline-none placeholder:text-muted" />
            <div className="font-mono text-xs text-muted">{carriers[parcel.carrier] ?? parcel.carrier} · {parcel.code}</div>
          </div>
          <button onClick={() => { save(); onClose() }} aria-label="Schließen" className="grid size-9 place-items-center rounded-full bg-chip"><X className="size-4" /></button>
        </div>
        <div className="rounded-2xl bg-chip px-4 py-3">
          <div className={cx('font-medium', st.tone)}>{st.label}{parcel.expected && parcel.status !== 'delivered' ? ` · voraussichtlich ${expectedLabel(parcel.expected)}` : ''}</div>
          {parcel.text && <div className="mt-0.5 text-sm">{parcel.text}{parcel.location ? ` (${parcel.location})` : ''}</div>}
          {parcel.error && <div className="mt-1 text-xs text-amber-400">{parcel.error}</div>}
          {!parcel.source && !parcel.error && <div className="mt-1 text-xs text-muted">Ohne API-Schlüssel zeigt aspectraOS nur den Link zum Paketdienst. Schlüssel trägt ein Admin unter Einstellungen → Zuhause ein.</div>}
        </div>
        {parcel.events.length > 0 && (
          <ol className="scroll-thin min-h-0 flex-1 space-y-2.5 overflow-y-auto border-l border-line pl-4">
            {parcel.events.map((e, i) => (
              <li key={i} className="relative text-sm">
                <span className={cx('absolute -left-[21px] top-1.5 size-2.5 rounded-full', i === 0 ? 'bg-[var(--color-accent)]' : 'bg-[var(--line)]')} />
                <div>{e.text}</div>
                <div className="text-xs text-muted">{e.at ? dateTime(e.at) : ''}{e.location ? ` · ${e.location}` : ''}</div>
              </li>
            ))}
          </ol>
        )}
        <div className="flex gap-2">
          <a href={parcel.url} target="_blank" rel="noopener noreferrer" className="flex h-11 flex-1 items-center justify-center gap-2 rounded-xl bg-chip text-sm font-medium"><ExternalLink className="size-4" />Beim Paketdienst ansehen</a>
          <button onClick={() => post('/parcels/refresh').then(onChanged).catch(() => {})} aria-label="Status abfragen" title="Status abfragen" className="grid size-11 place-items-center rounded-xl bg-chip"><RefreshCw className="size-4" /></button>
          <button onClick={() => del(`/parcels/${parcel.id}`).then(() => { onChanged(); onClose() }).catch(() => {})} aria-label="Paket entfernen" title="Paket entfernen" className="grid size-11 place-items-center rounded-xl bg-chip text-red-400"><Trash2 className="size-4" /></button>
        </div>
        {parcel.updated > 0 && <div className="text-center text-[11px] text-muted">Zuletzt abgefragt {dateTime(parcel.updated)}</div>}
      </div>
    </div>
  )
}
