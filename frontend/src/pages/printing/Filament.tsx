// Filament spools: what is left, what it cost, which AMS slot; quick add from the AMS.
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { del, post, put } from '../../lib/api'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Input, Modal, Spinner } from '../../components/ui'
import { euro, grams, P, type Printer, problem, slotLabel, type Spool, Swatch, type Tray, useData } from './lib'

const MATERIALS = ['PLA', 'PETG', 'ABS', 'ASA', 'TPU', 'PA', 'PC', 'PVA', 'PLA-CF', 'PETG-CF']

export function FilamentView({ admin, printers }: { admin: boolean; printers: Printer[] }) {
  const { data, err, reload } = useData<Spool[]>(`${P}/spools`)
  const [edit, setEdit] = useState<Partial<Spool> | null>(null)
  const [rm, setRm] = useState<Spool | null>(null)
  const trays = printers.flatMap((p) => p.live?.trays ?? []).filter((t) => !t.empty)
  const unknown = trays.filter((t) => !data?.some((s) => s.status === 'active' && (s.amsSlot === t.slot || (t.tagUid && s.tagUid === t.tagUid))))
  const active = data?.filter((s) => s.status === 'active') ?? []
  const rest = data?.filter((s) => s.status !== 'active') ?? []
  const fromTray = (t: Tray): Partial<Spool> => ({
    material: t.material.toUpperCase(), color: t.color, brand: t.brand, weightG: t.weightG ?? 1000,
    remainingG: Math.round((t.weightG ?? 1000) * (t.remain ?? 100) / 100), amsSlot: t.slot, tagUid: t.tagUid, status: 'active',
  })
  return (
    <div className="space-y-6">
      {admin && unknown.length > 0 && (
        <div className="rounded-2xl bg-[var(--color-accent)]/10 p-4 text-sm">
          <div className="mb-2 font-medium">Im Drucker, aber noch nicht erfasst</div>
          <div className="flex flex-wrap gap-2">
            {unknown.map((t) => <Button key={t.slot} size="sm" onClick={() => setEdit(fromTray(t))}><Swatch color={t.color} className="size-3" />{t.material} · {slotLabel(t.slot)}</Button>)}
          </div>
        </div>
      )}
      <div className="flex items-center justify-between">
        <h3 className="text-[17px] font-semibold tracking-tight">Spulen</h3>
        {admin && <Button size="sm" variant="primary" onClick={() => setEdit({ material: 'PLA', color: '#ffffff', weightG: 1000, remainingG: 1000, status: 'active' })}><Plus className="size-3.5" />Spule</Button>}
      </div>
      {err && <ErrorNote>{err}</ErrorNote>}
      {!data ? <div className="grid h-32 place-items-center"><Spinner /></div> : data.length === 0 ? <Empty title="Noch keine Spulen">Mit Spulen kennt aspectra Printing die Kosten jedes Drucks, zieht verbrauchtes Filament ab und warnt, wenn es für die Warteschlange nicht reicht.</Empty> : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">{active.map((s) => <SpoolCard key={s.id} s={s} admin={admin} onEdit={() => setEdit(s)} onRemove={() => setRm(s)} />)}</div>
          {rest.length > 0 && <details><summary className="cursor-pointer text-sm text-muted">Leer und archiviert ({rest.length})</summary>
            <div className="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">{rest.map((s) => <SpoolCard key={s.id} s={s} admin={admin} onEdit={() => setEdit(s)} onRemove={() => setRm(s)} />)}</div></details>}
        </>
      )}
      <SpoolDialog spool={edit} onClose={() => setEdit(null)} onDone={() => { setEdit(null); reload() }} />
      <Confirm open={!!rm} onClose={() => setRm(null)} title="Spule löschen?" action="Löschen" body="Frühere Drucke behalten ihre Kosten." onConfirm={async () => { await del(`${P}/spools/${rm!.id}`); reload() }} />
    </div>
  )
}

function SpoolCard({ s, admin, onEdit, onRemove }: { s: Spool; admin: boolean; onEdit: () => void; onRemove: () => void }) {
  const pct = s.weightG ? (s.remainingG / s.weightG) * 100 : 0
  return (
    <div className={cx('rounded-2xl bg-chip p-4', s.status !== 'active' && 'opacity-60')}>
      <div className="flex items-start gap-3">
        <Swatch color={s.color} className="size-10" ring />
        <div className="min-w-0 flex-1">
          <div className="truncate font-medium">{s.material} {s.colorName || s.color}</div>
          <div className="truncate text-xs text-muted">{s.brand || 'ohne Hersteller'}{s.priceCents != null && ` · ${euro(s.priceCents)}`}{s.tagUid && ' · RFID'}</div>
          <div className="mt-1">{s.amsSlot ? <Badge tone="accent">{slotLabel(s.amsSlot)}</Badge> : s.status !== 'active' ? <Badge>{s.status === 'empty' ? 'leer' : 'archiviert'}</Badge> : <span className="text-xs text-muted">nicht im Drucker</span>}</div>
        </div>
      </div>
      <div className="mt-3 flex justify-between text-xs tabular-nums"><span>{grams(s.remainingG)} übrig</span><span className="text-muted">von {grams(s.weightG)}</span></div>
      <div className="mt-1 h-2 overflow-hidden rounded-full bg-[var(--line)]"><div className={cx('h-full rounded-full', pct < 15 ? 'bg-red-400' : 'bg-gradient-to-r from-[#4e9bd6] to-[#b5a9eb]')} style={{ width: `${Math.min(100, pct)}%` }} /></div>
      {admin && <div className="mt-3 flex justify-end gap-1"><Button size="sm" variant="ghost" onClick={onEdit}><Pencil className="size-3.5" /></Button><Button size="sm" variant="ghost" className="text-red-500" onClick={onRemove}><Trash2 className="size-3.5" /></Button></div>}
    </div>
  )
}

const SLOTS = ['', ...Array.from({ length: 16 }, (_, i) => `${Math.floor(i / 4)}-${i % 4}`), 'ext']

function SpoolDialog({ spool, onClose, onDone }: { spool: Partial<Spool> | null; onClose: () => void; onDone: () => void }) {
  const [f, setF] = useState<Partial<Spool>>({})
  const [price, setPrice] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (spool) { setF(spool); setPrice(spool.priceCents != null ? (spool.priceCents / 100).toFixed(2).replace('.', ',') : ''); setErr('') } }, [spool])
  const set = (k: keyof Spool, v: unknown) => setF((x) => ({ ...x, [k]: v }))
  return (
    <Modal open={!!spool} onClose={onClose} title={spool?.id ? 'Spule bearbeiten' : 'Neue Spule'}>
      <form className="space-y-3" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        const cents = price.trim() ? Math.round(parseFloat(price.replace(',', '.')) * 100) : null
        const body = { ...f, priceCents: Number.isFinite(cents) ? cents : null, amsSlot: f.amsSlot || null }
        try { if (spool?.id) await put(`${P}/spools/${spool.id}`, body); else await post(`${P}/spools`, body); onDone() } catch (er) { setErr(problem(er)) } finally { setBusy(false) }
      }}>
        <div className="grid grid-cols-[1fr_auto] gap-3">
          <div><label className="mb-1 block text-xs text-muted">Material</label>
            <input list="materials" value={f.material ?? ''} onChange={(e) => set('material', e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-sm" />
            <datalist id="materials">{MATERIALS.map((m) => <option key={m} value={m} />)}</datalist></div>
          <div><label className="mb-1 block text-xs text-muted">Farbe</label><input type="color" value={f.color ?? '#ffffff'} onChange={(e) => set('color', e.target.value)} className="h-11 w-16 cursor-pointer rounded-xl border border-line bg-chip p-1" /></div>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <Input label="Farbname" value={f.colorName ?? ''} onChange={(e) => set('colorName', e.target.value)} placeholder="z. B. Bambu Grün" />
          <Input label="Hersteller" value={f.brand ?? ''} onChange={(e) => set('brand', e.target.value)} />
          <Input label="Spulengewicht (g)" type="number" value={f.weightG ?? ''} onChange={(e) => set('weightG', +e.target.value)} />
          <Input label="Übrig (g)" type="number" value={f.remainingG ?? ''} onChange={(e) => set('remainingG', +e.target.value)} />
          <Input label="Preis (€)" value={price} onChange={(e) => setPrice(e.target.value)} placeholder="z. B. 19,99" inputMode="decimal" />
          <div><label className="mb-1 block text-xs text-muted">AMS-Platz</label>
            <select value={f.amsSlot ?? ''} onChange={(e) => set('amsSlot', e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-sm">
              {SLOTS.map((s) => <option key={s} value={s}>{s ? slotLabel(s) : 'nicht im Drucker'}</option>)}
            </select></div>
        </div>
        <div><label className="mb-1 block text-xs text-muted">Status</label>
          <select value={f.status ?? 'active'} onChange={(e) => set('status', e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-sm">
            <option value="active">In Gebrauch</option><option value="empty">Leer</option><option value="archived">Archiviert</option>
          </select></div>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" loading={busy}>Speichern</Button></div>
      </form>
    </Modal>
  )
}
