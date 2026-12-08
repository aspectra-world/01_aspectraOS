// The archive: every print with file, photos, time-lapse, costs; rate, tag, reprint, export.
import { Camera, Download, FileDown, ImagePlus, ListPlus, RotateCcw, Search, ThumbsDown, ThumbsUp, Trash2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { del, post, put, upload } from '../../lib/api'
import { toast } from '../../lib/live'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Input, Modal, Spinner } from '../../components/ui'
import { dateTime, euro, FAILURE_LABEL, grams, hm, media, P, type Print, problem, RESULT_LABEL, slotLabel, Swatch, useData } from './lib'
import { LOC } from '../../lib/i18n'

const resultTone = (r: Print['result']) => (r === 'finished' ? 'ok' : r === 'failed' ? 'bad' : r === 'stopped' ? 'warn' : 'neutral')

export function Archive({ admin, day, onDay }: { admin: boolean; day: string; onDay: (d: string) => void }) {
  const [q, setQ] = useState('')
  const [result, setResult] = useState('')
  const [tag, setTag] = useState('')
  const [reason, setReason] = useState('')
  const [page, setPage] = useState(0)
  const [open, setOpen] = useState<number | null>(null)
  const qs = new URLSearchParams({ limit: '30', offset: String(page * 30) })
  if (q.trim()) qs.set('q', q.trim())
  if (result) qs.set('result', result)
  if (tag) qs.set('tag', tag)
  if (reason) qs.set('failureReason', reason)
  if (day) qs.set('day', day)
  const list = useData<{ total: number; prints: Print[] }>(`${P}/prints?${qs}`, [qs.toString()])
  const tags = useData<{ tag: string; count: number }[]>(`${P}/tags`)
  useEffect(() => setPage(0), [q, result, tag, reason, day])
  const csv = `${P}/prints.csv?${new URLSearchParams([...qs].filter(([k]) => !['limit', 'offset'].includes(k)))}`

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-48 flex-1">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Druck suchen" className="h-10 w-full rounded-xl border border-line bg-chip pl-9 pr-3 text-sm outline-none focus:border-[var(--color-accent)]" />
        </div>
        <Select value={result} onChange={setResult} options={[['', 'Jedes Ergebnis'], ...Object.entries(RESULT_LABEL)]} />
        <Select value={reason} onChange={setReason} options={[['', 'Jeder Fehlergrund'], ...Object.entries(FAILURE_LABEL)]} />
        {(tags.data?.length ?? 0) > 0 && <Select value={tag} onChange={setTag} options={[['', 'Alle Schlagwörter'], ...tags.data!.map((t) => [t.tag, `${t.tag} (${t.count})`] as [string, string])]} />}
        <a href={media(csv.slice(P.length))}><Button size="sm" variant="ghost"><FileDown className="size-3.5" />CSV</Button></a>
      </div>
      {day && <div className="flex items-center gap-2 text-sm">Tag: <b>{new Date(day).toLocaleDateString(LOC, { dateStyle: 'full' })}</b><button onClick={() => onDay('')} className="text-muted hover:text-[var(--fg)]"><X className="size-4" /></button></div>}
      {list.err && <ErrorNote>{list.err}</ErrorNote>}
      {!list.data ? <div className="grid h-40 place-items-center"><Spinner /></div> : list.data.prints.length === 0 ? <Empty title="Keine Drucke">Drucke erscheinen hier automatisch, sobald der Drucker einen beginnt.</Empty> : (
        <>
          <div className="overflow-hidden rounded-2xl border border-line">
            {list.data.prints.map((p) => (
              <button key={p.id} onClick={() => setOpen(p.id)} className="flex w-full items-center gap-3 border-b border-line px-3 py-2.5 text-left last:border-0 hover:bg-chip">
                <span className="grid size-12 shrink-0 place-items-center overflow-hidden rounded-xl bg-chip">{p.hasThumbnail ? <img src={media(`/prints/${p.id}/thumbnail`)} alt="" className="size-full object-contain" /> : null}</span>
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2"><span className="truncate font-medium">{p.job}</span>{p.runs > 1 && <span className="text-xs text-muted">×{p.runs}</span>}</div>
                  <div className="truncate text-xs text-muted">{dateTime(p.startedAt)} · {p.endedAt ? hm((p.endedAt - p.startedAt) / 60000) : 'läuft'}{p.grams ? ` · ${grams(p.grams)}` : ''}{p.costCents != null && ` · ${euro(p.costCents + (p.energyCents ?? 0))}`}</div>
                </div>
                {p.outcome === 'good' && <ThumbsUp className="size-4 text-emerald-500" />}
                {p.outcome === 'reject' && <ThumbsDown className="size-4 text-red-500" />}
                <Badge tone={resultTone(p.result)}>{p.result ? RESULT_LABEL[p.result] : 'läuft'}</Badge>
              </button>
            ))}
          </div>
          {list.data.total > 30 && (
            <div className="flex items-center justify-center gap-3 text-sm">
              <Button size="sm" variant="ghost" disabled={page === 0} onClick={() => setPage(page - 1)}>Zurück</Button>
              <span className="text-muted">{page * 30 + 1}–{Math.min(list.data.total, page * 30 + 30)} von {list.data.total}</span>
              <Button size="sm" variant="ghost" disabled={(page + 1) * 30 >= list.data.total} onClick={() => setPage(page + 1)}>Weiter</Button>
            </div>
          )}
        </>
      )}
      <PrintDetail id={open} admin={admin} onClose={() => setOpen(null)} onChanged={list.reload} />
    </div>
  )
}

function Select({ value, onChange, options }: { value: string; onChange: (v: string) => void; options: [string, string][] }) {
  return <select value={value} onChange={(e) => onChange(e.target.value)} className="h-10 rounded-xl border border-line bg-chip px-3 text-sm">{options.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select>
}

type Photo = { id: number; type: string; source: 'camera' | 'upload'; createdAt: number }

function PrintDetail({ id, admin, onClose, onChanged }: { id: number | null; admin: boolean; onClose: () => void; onChanged: () => void }) {
  const { data: p, setData, err } = useData<Print>(id ? `${P}/prints/${id}` : null, [id])
  const photos = useData<Photo[]>(id ? `${P}/prints/${id}/photos` : null, [id])
  const tl = useData<{ video: { name: string; size: number; printerId: number } | null; unreachable?: boolean }>(id ? `${P}/prints/${id}/timelapse` : null, [id])
  const [notes, setNotes] = useState('')
  const [tagText, setTagText] = useState('')
  const [busy, setBusy] = useState('')
  const [rm, setRm] = useState(false)
  useEffect(() => { if (p) { setNotes(p.notes); setTagText(p.tags.join(', ')) } }, [p?.id]) // eslint-disable-line

  const save = async (body: object) => {
    try { setData(await put<Print>(`${P}/prints/${id}`, body)); onChanged() } catch (e) { toast('error', 'Archiv', problem(e)) }
  }
  const act = async (key: string, fn: () => Promise<unknown>, ok: string) => {
    setBusy(key)
    try { const r = await fn() as { copied?: boolean } | undefined; toast('success', r?.copied ? 'Auf den Drucker kopiert – am Drucker starten' : ok, p?.job ?? '') } catch (e) { toast('error', p?.job ?? 'Druck', problem(e)) } finally { setBusy('') }
  }
  const addPhoto = async (f: File) => {
    try { await upload(`${P}/prints/${id}/photos`, f, f.type); photos.reload(); onChanged() } catch (e) { toast('error', 'Foto', problem(e)) }
  }

  return (
    <Modal open={!!id} onClose={onClose} title={p?.job ?? 'Druck'} wide>
      {err && <ErrorNote>{err}</ErrorNote>}
      {!p ? <div className="grid h-40 place-items-center"><Spinner /></div> : (
        <div className="space-y-5">
          <div className="flex flex-col gap-4 sm:flex-row">
            <div className="grid size-40 shrink-0 place-items-center overflow-hidden rounded-2xl bg-chip">{p.hasThumbnail ? <img src={media(`/prints/${p.id}/thumbnail`)} alt="" className="size-full object-contain" /> : <span className="text-xs text-muted">kein Vorschaubild</span>}</div>
            <div className="grid flex-1 grid-cols-2 content-start gap-x-4 gap-y-2 text-sm">
              <Field k="Ergebnis"><Badge tone={resultTone(p.result)}>{p.result ? RESULT_LABEL[p.result] : 'läuft'}</Badge>{p.progress != null && p.result !== 'finished' && <span className="ml-1 text-muted">bei {p.progress} %</span>}</Field>
              <Field k="Gestartet">{dateTime(p.startedAt)}</Field>
              <Field k="Dauer">{p.endedAt ? hm((p.endedAt - p.startedAt) / 60000) : '–'}{p.predictedSeconds ? <span className="text-muted"> (Slicer {hm(p.predictedSeconds / 60)})</span> : null}</Field>
              <Field k="Filament">{grams(p.grams)} · {euro(p.costCents)}</Field>
              <Field k="Strom">{p.energyKwh != null ? `${p.energyKwh.toLocaleString(LOC)} kWh · ${euro(p.energyCents)}` : '–'}</Field>
              <Field k="Datei">{p.fileState === 'stored' ? '3MF gespeichert' : p.fileState === 'pending' ? 'wird geholt …' : 'nicht vom Drucker'}</Field>
            </div>
          </div>
          {p.filaments.length > 0 && (
            <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4 text-sm">
              {p.filaments.map((f, i) => (
                <div key={i} className="flex items-center gap-3 py-2"><Swatch color={f.color} /><span className="flex-1">{f.spoolName || f.material}{f.slot && <span className="text-muted"> · {slotLabel(f.slot)}</span>}</span><span className="tabular-nums">{grams(f.grams)}</span><span className="w-16 text-right tabular-nums text-muted">{euro(f.costCents)}</span></div>
              ))}
            </div>
          )}

          {admin && (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm text-muted">Ergebnis:</span>
                <button onClick={() => save({ outcome: p.outcome === 'good' ? null : 'good' })} className={cx('inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-sm', p.outcome === 'good' ? 'bg-emerald-500 text-white' : 'bg-chip')}><ThumbsUp className="size-3.5" />Gut</button>
                <button onClick={() => save({ outcome: p.outcome === 'reject' ? null : 'reject' })} className={cx('inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-sm', p.outcome === 'reject' ? 'bg-red-500 text-white' : 'bg-chip')}><ThumbsDown className="size-3.5" />Ausschuss</button>
                {(p.result !== 'finished' || p.outcome === 'reject') && (
                  <select value={p.failureReason ?? ''} onChange={(e) => save({ failureReason: e.target.value || null })} className="h-8 rounded-full border border-line bg-chip px-3 text-sm">
                    <option value="">Fehlergrund …</option>{Object.entries(FAILURE_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                  </select>
                )}
              </div>
              <Input value={tagText} onChange={(e) => setTagText(e.target.value)} onBlur={() => save({ tags: tagText.split(',').map((t) => t.trim()).filter(Boolean) })} placeholder="Schlagwörter, durch Komma getrennt" />
              <textarea value={notes} onChange={(e) => setNotes(e.target.value)} onBlur={() => notes !== p.notes && save({ notes })} placeholder="Notiz" rows={2}
                className="w-full rounded-xl border border-line bg-chip px-3 py-2 text-sm outline-none focus:border-[var(--color-accent)]" />
            </div>
          )}

          <section>
            <div className="mb-2 flex items-center justify-between"><h4 className="text-sm font-semibold">Fotos</h4>
              {admin && <label className="inline-flex cursor-pointer items-center gap-1.5 text-sm text-[var(--color-accent)]"><ImagePlus className="size-4" />Hinzufügen<input type="file" accept="image/jpeg,image/png,image/webp" className="hidden" onChange={(e) => { const f = e.target.files?.[0]; if (f) addPhoto(f); e.target.value = '' }} /></label>}
            </div>
            {(photos.data?.length ?? 0) === 0 ? <p className="text-sm text-muted">Keine Fotos. Am Ende jedes Drucks speichert aspectra Printing ein Kamerabild.</p> : (
              <div className="flex gap-2 overflow-x-auto pb-1">
                {photos.data!.map((ph) => (
                  <div key={ph.id} className="group relative shrink-0">
                    <a href={media(`/photos/${ph.id}`)} target="_blank" rel="noreferrer"><img src={media(`/photos/${ph.id}`)} alt="" className="h-28 rounded-xl object-cover" /></a>
                    {ph.source === 'camera' && <Camera className="absolute left-1.5 top-1.5 size-4 text-white drop-shadow" />}
                    {admin && <button onClick={async () => { await del(`${P}/photos/${ph.id}`); photos.reload() }} className="absolute right-1.5 top-1.5 hidden size-6 place-items-center rounded-full bg-black/60 text-white group-hover:grid" aria-label="Foto löschen"><X className="size-3.5" /></button>}
                  </div>
                ))}
              </div>
            )}
          </section>

          {tl.data?.video && (
            <section>
              <h4 className="mb-2 text-sm font-semibold">Zeitraffer</h4>
              <video src={media(`/printers/${tl.data.video.printerId}/timelapses/${encodeURIComponent(tl.data.video.name)}`)} controls preload="none" className="w-full rounded-2xl bg-black" />
            </section>
          )}

          <div className="flex flex-wrap justify-end gap-2 border-t border-line pt-4">
            {p.fileState === 'stored' && <a href={media(`/prints/${p.id}/file`)}><Button size="sm" variant="ghost"><Download className="size-3.5" />3MF</Button></a>}
            {admin && p.fileState === 'stored' && <Button size="sm" onClick={() => act('queue', () => post(`${P}/queue`, { source: 'archive', id: p.id }), 'In der Warteschlange')}><ListPlus className="size-3.5" />Warteschlange</Button>}
            {admin && p.fileState === 'stored' && <Button size="sm" variant="primary" loading={busy === 'reprint'} onClick={() => act('reprint', () => post(`${P}/prints/${p.id}/reprint`), 'Druck gestartet')}><RotateCcw className="size-3.5" />Nochmal drucken</Button>}
            {admin && <Button size="sm" variant="ghost" className="text-red-500" onClick={() => setRm(true)}><Trash2 className="size-3.5" /></Button>}
          </div>
          <Confirm open={rm} onClose={() => setRm(false)} title="Druck aus dem Archiv löschen?" action="Löschen" body="Datei, Vorschaubild und Fotos dieses Drucks werden gelöscht." onConfirm={async () => { await del(`${P}/prints/${p.id}`); onChanged(); onClose() }} />
        </div>
      )}
    </Modal>
  )
}

function Field({ k, children }: { k: string; children: React.ReactNode }) {
  return <div><div className="text-xs text-muted">{k}</div><div>{children}</div></div>
}
