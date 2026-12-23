// Looking into a backup: open folders, fetch single files.
import { Download, File, Folder } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get } from '../../lib/api'
import { bytes } from '../../lib/format'
import { ErrorNote, Modal, Spinner } from '../../components/ui'

type Entry = { name: string; path: string; dir: boolean; size: number; time: string }
export type Browse = { snapshot: string; name: string; folder?: string; app?: string }

export const fileUrl = (snapshot: string, path: string, dir = false) => `/api/backup/download?snapshot=${encodeURIComponent(snapshot)}&path=${encodeURIComponent(path)}${dir ? '&dir=1' : ''}`

export function Files({ b, when, onClose }: { b: Browse | null; when: string; onClose: () => void }) {
  const [root, setRoot] = useState('')
  const [path, setPath] = useState('')
  const [list, setList] = useState<Entry[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    setPath(''); setRoot(''); setErr('')
    if (!b) return
    if (b.folder) { setRoot(b.folder); setPath(b.folder); return }
    let on = true
    get<{ roots: { path: string; app?: string }[] }>(`/backup/files?snapshot=${encodeURIComponent(b.snapshot)}`).then((x) => {
      const r = x.roots.find((y) => y.app === b.app)?.path
      if (!on) return
      if (r) { setRoot(r); setPath(r) } else setErr('Keine Dateien gefunden.')
    }).catch((e) => on && setErr(e.message))
    return () => { on = false }
  }, [b])
  useEffect(() => {
    setList(null)
    if (!b || !path) return
    let on = true
    get<{ entries: Entry[] }>(`/backup/files?snapshot=${encodeURIComponent(b.snapshot)}&path=${encodeURIComponent(path)}`).then((x) => { if (on) { setErr(''); setList(x.entries) } }).catch((e) => on && setErr(e.message))
    return () => { on = false }
  }, [b, path])
  const parts = path.slice(root.length).split('/').filter(Boolean)
  return (
    <Modal open={!!b} onClose={onClose} title={b?.name ?? ''}>
      {b && <div className="space-y-3 text-sm">
        <p className="text-xs text-muted">Stand vom {when}. Heruntergeladene Dateien ändern nichts auf dem Server.</p>
        {root && <nav className="flex flex-wrap items-center gap-1 text-muted" aria-label="Ordner">
          <button className="hover:text-[var(--color-accent)]" onClick={() => setPath(root)}>Anfang</button>
          {parts.map((p, i) => <span key={i} className="flex items-center gap-1" data-no-i18n><span>/</span><button className="max-w-40 truncate hover:text-[var(--color-accent)]" onClick={() => setPath(root + '/' + parts.slice(0, i + 1).join('/'))}>{p}</button></span>)}
        </nav>}
        <ErrorNote>{err}</ErrorNote>
        {!list && !err && <div className="flex items-center gap-2 text-muted"><Spinner className="size-4" />Sicherung wird gelesen …</div>}
        {list && <div className="max-h-[50vh] overflow-y-auto rounded-2xl border border-line">
          {list.length === 0 && <p className="px-4 py-3 text-muted">Dieser Ordner ist leer.</p>}
          {list.map((e) => (
            <div key={e.path} className="flex items-center gap-2 border-b border-line pr-1.5 last:border-0">
              {e.dir ? <button className="flex min-w-0 flex-1 items-center gap-2.5 py-2.5 pl-3.5 text-left" onClick={() => setPath(e.path)}><Folder className="size-4 shrink-0 text-[var(--color-accent)]" /><span className="truncate" data-no-i18n>{e.name}</span></button>
                : <span className="flex min-w-0 flex-1 items-center gap-2.5 py-2.5 pl-3.5"><File className="size-4 shrink-0 text-muted" /><span className="min-w-0 flex-1 truncate" data-no-i18n>{e.name}</span><span className="shrink-0 text-xs text-muted">{bytes(e.size)}</span></span>}
              <a className="grid size-9 shrink-0 place-items-center rounded-lg text-muted hover:bg-chip" download title={e.dir ? 'Als ZIP herunterladen' : 'Herunterladen'} aria-label={e.dir ? 'Als ZIP herunterladen' : 'Herunterladen'} href={fileUrl(b.snapshot, e.path, e.dir)}><Download className="size-4" /></a>
            </div>
          ))}
        </div>}
      </div>}
    </Modal>
  )
}
