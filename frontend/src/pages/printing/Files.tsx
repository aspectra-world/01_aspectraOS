// Files: sliced 3MF library, print now or queue; the queue with "plate is free".
import { ArrowDown, ArrowUp, CheckCircle2, Download, FileBox, ListPlus, Pencil, Play, RotateCcw, Trash2, Upload, X } from 'lucide-react'
import { useState } from 'react'
import { del, post, put, upload } from '../../lib/api'
import { toast } from '../../lib/live'
import { Badge, Button, Confirm, cx, Empty, ErrorNote, Input, Modal, Spinner } from '../../components/ui'
import { bytes } from '../../lib/format'
import { dateOnly, Drop, grams, hm, type LibraryFile, media, P, problem, type QueueItem, type Supply, Swatch, useData } from './lib'

export function Files({ admin, slicer, cloud }: { admin: boolean; slicer: string; cloud: boolean }) {
  const lib = useData<LibraryFile[]>(`${P}/library`)
  const queue = useData<{ items: QueueItem[]; printerFree: boolean }>(`${P}/queue`)
  const [uploading, setUploading] = useState('')
  const [printFile, setPrintFile] = useState<{ file: LibraryFile; plate: number } | null>(null)
  const [rename, setRename] = useState<LibraryFile | null>(null)
  const [rm, setRm] = useState<LibraryFile | null>(null)

  const add = async (f: File) => {
    if (!/\.3mf$/i.test(f.name)) return toast('error', f.name, 'Bitte eine geslicte .3mf-Datei wählen.')
    setUploading(f.name)
    try { await upload(`${P}/library?name=${encodeURIComponent(f.name)}`, f, 'application/octet-stream'); lib.reload(); toast('success', 'Hochgeladen', f.name) }
    catch (e) { toast('error', f.name, problem(e)) } finally { setUploading('') }
  }
  const enqueue = async (file: LibraryFile, plate: number) => {
    try { queue.setData(await post(`${P}/queue`, { source: 'library', id: file.id, plate })); toast('success', 'In der Warteschlange', file.name) } catch (e) { toast('error', file.name, problem(e)) }
  }

  return (
    <div className="space-y-8">
      <Queue admin={admin} data={queue.data} setData={queue.setData} reload={queue.reload} />

      <section>
        <div className="mb-3 flex items-center justify-between gap-2">
          <h3 className="text-[17px] font-semibold tracking-tight">Dateien</h3>
          {slicer && <a href={slicer} target="_blank" rel="noreferrer"><Button size="sm" variant="ghost">Slicer öffnen</Button></a>}
        </div>
        {admin && (
          <Drop accept=".3mf" onFile={add} className="mb-4">
            {uploading ? <><Spinner />{uploading} wird hochgeladen …</> : <><Upload className="size-5" />Geslicte 3MF-Datei hierher ziehen oder auswählen<span className="text-xs">(aus Bambu Studio / OrcaSlicer: „Plate slicen“ → Exportieren)</span></>}
          </Drop>
        )}
        {lib.err && <ErrorNote>{lib.err}</ErrorNote>}
        {!lib.data ? <div className="grid h-32 place-items-center"><Spinner /></div> : lib.data.length === 0 ? <Empty icon={<FileBox className="size-6" />} title="Noch keine Dateien" /> : (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {lib.data.map((f) => (
              <div key={f.id} className="flex gap-3 rounded-2xl bg-chip p-3">
                <img src={media(`/library/${f.id}/thumbnail?plate=${f.plates[0]?.index ?? 1}`)} alt="" className="size-20 shrink-0 rounded-xl bg-[var(--line)] object-contain" onError={(e) => (e.currentTarget.style.visibility = 'hidden')} />
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium" title={f.name}>{f.name}</div>
                  <div className="text-xs text-muted">{f.plates.length > 1 ? `${f.plates.length} Platten · ` : ''}{hm((f.plates[0]?.predictionSeconds ?? 0) / 60)} · {grams(f.plates[0]?.weightGrams)} · {bytes(f.size)}</div>
                  <div className="mt-1.5 flex flex-wrap gap-1">{f.plates[0]?.filaments.map((fl, i) => <span key={i} className="inline-flex items-center gap-1 rounded-full bg-[var(--line)] px-1.5 py-0.5 text-[11px]"><Swatch color={fl.color} className="size-2.5" />{fl.type} {Math.round(fl.grams)} g</span>)}</div>
                  <div className="mt-2 flex flex-wrap gap-1">
                    {admin && <Button size="sm" variant="primary" onClick={() => setPrintFile({ file: f, plate: f.plates[0]?.index ?? 1 })}><Play className="size-3.5" />Drucken</Button>}
                    {admin && <Button size="sm" onClick={() => enqueue(f, f.plates[0]?.index ?? 1)} title="In die Warteschlange"><ListPlus className="size-3.5" /></Button>}
                    <a href={media(`/library/${f.id}/file`)}><Button size="sm" variant="ghost" title="Herunterladen"><Download className="size-3.5" /></Button></a>
                    {admin && <Button size="sm" variant="ghost" onClick={() => setRename(f)} title="Umbenennen"><Pencil className="size-3.5" /></Button>}
                    {admin && <Button size="sm" variant="ghost" className="text-red-500" onClick={() => setRm(f)} title="Löschen"><Trash2 className="size-3.5" /></Button>}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      <PrintDialog target={printFile} cloud={cloud} onClose={() => setPrintFile(null)} onQueue={enqueue} />
      <RenameDialog file={rename} onClose={() => setRename(null)} onDone={() => { setRename(null); lib.reload() }} />
      <Confirm open={!!rm} onClose={() => setRm(null)} title="Datei löschen?" action="Löschen" body={`„${rm?.name}“ wird aus der Bibliothek gelöscht. Wartende Einträge davon verschwinden aus der Warteschlange.`}
        onConfirm={async () => { await del(`${P}/library/${rm!.id}`); lib.reload(); queue.reload() }} />
    </div>
  )
}

function PrintDialog({ target, cloud, onClose, onQueue }: { target: { file: LibraryFile; plate: number } | null; cloud: boolean; onClose: () => void; onQueue: (f: LibraryFile, plate: number) => void }) {
  const [plate, setPlate] = useState(1)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const f = target?.file
  const p = f?.plates.find((x) => x.index === (target ? plate || target.plate : 1)) ?? f?.plates[0]
  return (
    <Modal open={!!target} onClose={() => { onClose(); setErr(''); setPlate(1) }} title={`${f?.name ?? ''} drucken`}>
      {f && p && (
        <div className="space-y-4">
          {f.plates.length > 1 && (
            <div className="flex flex-wrap gap-1.5">{f.plates.map((x) => <button key={x.index} onClick={() => setPlate(x.index)} className={cx('rounded-full px-3 py-1 text-sm', p.index === x.index ? 'bg-[var(--fg)] text-[var(--bg)]' : 'bg-chip')}>Platte {x.index}</button>)}</div>
          )}
          <div className="flex gap-4">
            <img src={media(`/library/${f.id}/thumbnail?plate=${p.index}`)} alt="" className="size-28 rounded-xl bg-chip object-contain" />
            <div className="text-sm">
              <div>Dauer laut Slicer: <b>{hm((p.predictionSeconds ?? 0) / 60)}</b></div>
              <div>Gewicht: <b>{grams(p.weightGrams)}</b></div>
              <div className="mt-2 space-y-1">{p.filaments.map((fl, i) => <div key={i} className="flex items-center gap-2"><Swatch color={fl.color} />{fl.type} · {Math.round(fl.grams)} g</div>)}</div>
            </div>
          </div>
          <p className="text-xs text-muted">{cloud
            ? 'Der Drucker ist über das Bambu-Konto verbunden – darüber nimmt er keine Druckaufträge von anderen Programmen an. Die Datei wird deshalb per FTPS auf den Drucker kopiert; starten am Display des Druckers (Dateien) oder in Bambu Handy.'
            : 'Die Datei geht per FTPS auf den Drucker und startet sofort. Das AMS wird automatisch nach Material und Farbe zugeordnet. Ist das Druckbett frei?'}</p>
          <ErrorNote>{err}</ErrorNote>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => { onQueue(f, p.index); onClose() }}><ListPlus className="size-4" />Später (Warteschlange)</Button>
            <Button variant="primary" loading={busy} onClick={async () => {
              setBusy(true); setErr('')
              try {
                const r = await post<{ copied?: boolean }>(`${P}/library/${f.id}/print`, { plate: p.index })
                toast('success', r?.copied ? 'Auf den Drucker kopiert' : 'Druck gestartet', r?.copied ? `${f.name} – am Drucker starten` : f.name); onClose()
              } catch (e) { setErr(problem(e)) } finally { setBusy(false) }
            }}>{cloud ? <><Upload className="size-4" />Auf den Drucker kopieren</> : <><Play className="size-4" />Jetzt drucken</>}</Button>
          </div>
        </div>
      )}
    </Modal>
  )
}

function RenameDialog({ file, onClose, onDone }: { file: LibraryFile | null; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState('')
  return (
    <Modal open={!!file} onClose={onClose} title="Umbenennen">
      <form className="space-y-4" onSubmit={async (e) => { e.preventDefault(); try { await put(`${P}/library/${file!.id}`, { name }); onDone() } catch (er) { toast('error', 'Umbenennen', problem(er)) } }}>
        <Input value={name || file?.name || ''} onChange={(e) => setName(e.target.value)} autoFocus />
        <div className="flex justify-end"><Button variant="primary">Speichern</Button></div>
      </form>
    </Modal>
  )
}

function Queue({ admin, data, setData, reload }: { admin: boolean; data: { items: QueueItem[]; printerFree: boolean } | null; setData: (d: { items: QueueItem[]; printerFree: boolean }) => void; reload: () => void }) {
  const supply = useData<{ state: string; supplies: Supply[] }>(`${P}/queue/supply`, [data?.items.length])
  const [confirm, setConfirm] = useState(false)
  if (!data) return null
  const waiting = data.items.filter((i) => i.state !== 'started')
  const started = data.items.filter((i) => i.state === 'started')
  const act = async (fn: () => Promise<unknown>) => { try { const r = await fn(); if (r && typeof r === 'object' && 'items' in r) setData(r as never); else reload() } catch (e) { toast('error', 'Warteschlange', problem(e)) } }
  const move = (i: number, d: -1 | 1) => {
    const ids = waiting.map((x) => x.id)
    ;[ids[i], ids[i + d]] = [ids[i + d], ids[i]]
    act(() => put(`${P}/queue/order`, { ids }))
  }
  const missing = supply.data?.supplies.filter((s) => s.missingG > 0) ?? []
  return (
    <section>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <h3 className="text-[17px] font-semibold tracking-tight">Warteschlange</h3>
        {waiting.length > 0 && <Badge>{waiting.length} wartend</Badge>}
        {admin && waiting.some((w) => w.state === 'waiting') && (
          <Button size="sm" variant="primary" className="ml-auto" disabled={!data.printerFree} onClick={() => setConfirm(true)} title={data.printerFree ? '' : 'Der Drucker ist nicht frei'}>
            <CheckCircle2 className="size-3.5" />Druckbett frei – nächsten starten
          </Button>
        )}
      </div>
      {waiting.length === 0 && started.length === 0 ? <p className="rounded-2xl bg-chip px-4 py-3 text-sm text-muted">Nichts in der Warteschlange. Dateien und frühere Drucke lassen sich hier einreihen.</p> : (
        <div className="overflow-hidden rounded-2xl border border-line">
          {waiting.map((q, i) => (
            <div key={q.id} className="flex items-center gap-3 border-b border-line px-4 py-2.5 last:border-0">
              <span className="w-5 text-center text-xs text-muted tabular-nums">{i + 1}</span>
              <img src={media(q.source === 'library' ? `/library/${q.refId}/thumbnail?plate=${q.plate}` : `/prints/${q.refId}/thumbnail`)} alt="" className="size-10 rounded-lg bg-chip object-contain" onError={(e) => (e.currentTarget.style.visibility = 'hidden')} />
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{q.name}</div>
                <div className="text-xs text-muted">{q.source === 'archive' ? 'Aus dem Archiv' : 'Datei'}{q.plate > 1 && ` · Platte ${q.plate}`}{q.error && <span className="text-red-500"> · {q.error}</span>}</div>
              </div>
              {q.state === 'failed' && <Badge tone="bad">Fehler</Badge>}
              {admin && <div className="flex gap-0.5">
                {q.state === 'failed' && <Button size="sm" variant="ghost" onClick={() => act(() => post(`${P}/queue/${q.id}/retry`))} title="Erneut"><RotateCcw className="size-3.5" /></Button>}
                <Button size="sm" variant="ghost" disabled={i === 0} onClick={() => move(i, -1)} title="Nach oben"><ArrowUp className="size-3.5" /></Button>
                <Button size="sm" variant="ghost" disabled={i === waiting.length - 1} onClick={() => move(i, 1)} title="Nach unten"><ArrowDown className="size-3.5" /></Button>
                <Button size="sm" variant="ghost" onClick={() => act(() => del(`${P}/queue/${q.id}`))} title="Entfernen"><X className="size-3.5" /></Button>
              </div>}
            </div>
          ))}
          {started.map((q) => (
            <div key={q.id} className="flex items-center gap-3 border-b border-line px-4 py-2 text-sm text-muted last:border-0">
              <CheckCircle2 className="size-4 text-emerald-500" />{q.name}<span className="ml-auto text-xs">gestartet {q.startedAt && dateOnly(q.startedAt)}</span>
            </div>
          ))}
        </div>
      )}
      {missing.length > 0 && (
        <div className="mt-3 rounded-2xl bg-amber-500/12 px-4 py-3 text-sm">
          <div className="font-medium">Filament reicht nicht für alles in der Warteschlange</div>
          <ul className="mt-1 space-y-0.5 text-muted">{missing.map((s, i) => <li key={i} className="flex items-center gap-2"><Swatch color={s.color} className="size-3" />{s.material} {s.colorName ?? s.color}: braucht {s.needG} g, vorhanden {s.haveG} g – es fehlen {s.missingG} g</li>)}</ul>
        </div>
      )}
      <Confirm open={confirm} onClose={() => setConfirm(false)} danger={false} title="Nächsten Druck starten?" action="Starten"
        body={`„${waiting.find((w) => w.state === 'waiting')?.name}“ wird auf den Drucker geladen und gestartet. Bitte vorher prüfen, dass das Druckbett leer ist.`}
        onConfirm={() => act(() => post(`${P}/queue/next`, { plateCleared: true }))} />
    </section>
  )
}
