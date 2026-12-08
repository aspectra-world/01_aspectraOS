// aspectra Files: each user's own Nextcloud (or any WebDAV storage) –
// browse, preview, upload, folders, rename/move, delete and share links.
import { ArrowLeft, ChevronRight, Cloud, Download, File, FileArchive, FileAudio, FileText, FileVideo, Folder, FolderPlus, Image as ImageIcon, Link2, LogOut, MoreHorizontal, Pencil, RefreshCw, Search, Trash2, Upload, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError, apiSrc, csrf, get, post, put } from '../../lib/api'
import { bytes, dateTime } from '../../lib/format'
import { toast } from '../../lib/live'
import { navigate, usePath } from '../../lib/router'
import { ask } from '../../components/Ask'
import { NovaEmpty } from '../../components/Nova'
import { Button, cx, ErrorNote, Input, Modal, Spinner } from '../../components/ui'
import type { ShellCtx } from '../../components/Shell'

type Entry = { name: string; path: string; dir: boolean; size: number; modified: number; type?: string; fileId?: string; preview: boolean }
type Status = { connected: boolean; config: { kind: string; url: string; user: string }; quota?: { used: number; free: number }; problem?: string }
type Upload = { name: string; done: number; total: number; error?: string }

const pathFromURL = (p: string) => '/' + p.split('/').slice(2).filter(Boolean).map(decodeURIComponent).join('/')
const urlOf = (p: string) => '/files' + p.split('/').map(encodeURIComponent).join('/').replace(/\/$/, '')
const join = (dir: string, name: string) => (dir === '/' ? '' : dir) + '/' + name
const parent = (p: string) => p.slice(0, p.lastIndexOf('/')) || '/'
const INLINE = /^(image\/(?!svg)|video\/|audio\/|application\/pdf|text\/plain)/

function iconOf(e: Entry) {
  if (e.dir) return Folder
  const t = e.type ?? ''
  if (t.startsWith('image/')) return ImageIcon
  if (t.startsWith('video/')) return FileVideo
  if (t.startsWith('audio/')) return FileAudio
  if (t.startsWith('text/') || t.includes('pdf') || t.includes('document')) return FileText
  if (t.includes('zip') || t.includes('compressed') || t.includes('tar')) return FileArchive
  return File
}

export default function FilesPage(_: ShellCtx) {
  const [st, setSt] = useState<Status | null>(null)
  const [err, setErr] = useState('')
  const load = useCallback(() => get<Status>('/files/status').then(setSt).catch((e) => setErr(e.message)), [])
  useEffect(() => { load() }, [load])
  if (err) return <div className="p-6"><ErrorNote>{err}</ErrorNote></div>
  if (!st) return <div className="grid flex-1 place-items-center"><Spinner /></div>
  if (!st.connected) return <Connect onDone={load} />
  return <Browser st={st} onDisconnect={load} />
}

function Connect({ onDone }: { onDone: () => void }) {
  const [url, setUrl] = useState('')
  const [manual, setManual] = useState(false)
  const [kind, setKind] = useState<'nextcloud' | 'webdav'>('nextcloud')
  const [user, setUser] = useState('')
  const [pw, setPw] = useState('')
  const [waiting, setWaiting] = useState(false)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!waiting) return
    const t = setInterval(() => post<{ done: boolean }>('/files/login/poll').then((x) => { if (x.done) { setWaiting(false); toast('success', 'Mit Nextcloud verbunden'); onDone() } }).catch((e) => { setWaiting(false); setErr(e.message) }), 2000)
    return () => clearInterval(t)
  }, [waiting, onDone])
  const start = async () => {
    setErr(''); setBusy(true)
    const win = window.open('about:blank', '_blank')
    try { const x = await post<{ login: string }>('/files/login', { url }); if (win) win.location.href = x.login; else window.open(x.login, '_blank'); setWaiting(true) }
    catch (e) { win?.close(); setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <div className="scroll-thin flex-1 overflow-y-auto px-5 pb-24 sm:px-7">
      <div className="mx-auto max-w-md space-y-5 pt-6">
        <NovaEmpty pose="point" title="Deine Dateien aus der Nextcloud">Verbinde dein eigenes Nextcloud-Konto. Jeder im Haushalt sieht nur seine eigenen Dateien.</NovaEmpty>
        {!manual ? (
          <div className="space-y-3">
            <Input label="Adresse deiner Nextcloud" value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://cloud.example.de" autoCapitalize="off" />
            {waiting ? (
              <div className="flex items-center gap-3 rounded-2xl bg-chip p-4 text-sm"><Spinner />Bitte im neuen Fenster bei Nextcloud anmelden und „Zugriff gewähren“ wählen …
                <button className="ml-auto text-muted" onClick={() => setWaiting(false)} aria-label="Abbrechen"><X className="size-4" /></button></div>
            ) : <Button variant="primary" className="w-full" loading={busy} disabled={!url.trim()} onClick={start}><Cloud className="size-4" />Mit Nextcloud anmelden</Button>}
            <button className="w-full text-center text-xs text-muted" onClick={() => setManual(true)}>Mit App-Passwort oder anderem WebDAV-Speicher verbinden</button>
          </div>
        ) : (
          <div className="space-y-3">
            <div className="flex gap-2 text-sm">{(['nextcloud', 'webdav'] as const).map((k) => <button key={k} onClick={() => setKind(k)} className={cx('flex-1 rounded-xl border px-3 py-2', kind === k ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{k === 'nextcloud' ? 'Nextcloud' : 'Anderer WebDAV'}</button>)}</div>
            <Input label={kind === 'nextcloud' ? 'Adresse' : 'WebDAV-Adresse'} value={url} onChange={(e) => setUrl(e.target.value)} placeholder={kind === 'nextcloud' ? 'https://cloud.example.de' : 'https://nas.local/webdav'} autoCapitalize="off" />
            <Input label="Benutzer" value={user} onChange={(e) => setUser(e.target.value)} autoComplete="off" autoCapitalize="off" />
            <Input label="App-Passwort" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="new-password" hint={kind === 'nextcloud' ? 'Nextcloud → Einstellungen → Sicherheit → „Neues App-Passwort erstellen“' : undefined} />
            <Button variant="primary" className="w-full" loading={busy} disabled={!url || !user || !pw} onClick={async () => {
              setErr(''); setBusy(true)
              try { await put('/files/config', { kind, url, user, password: pw }); toast('success', 'Verbunden'); onDone() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
            }}>Verbinden</Button>
            <button className="w-full text-center text-xs text-muted" onClick={() => setManual(false)}>Zurück zur Anmeldung über Nextcloud</button>
          </div>
        )}
        <ErrorNote>{err}</ErrorNote>
      </div>
    </div>
  )
}

function uploadFile(path: string, f: File, overwrite: boolean, onProgress: (n: number) => void): Promise<void> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest()
    x.open('PUT', `/api/files/upload?path=${encodeURIComponent(path)}${overwrite ? '&overwrite=1' : ''}`)
    x.setRequestHeader('X-CSRF-Token', csrf())
    x.setRequestHeader('Content-Type', 'application/octet-stream')
    x.upload.onprogress = (e) => onProgress(e.loaded)
    x.onload = () => {
      if (x.status < 300) return resolve()
      let msg = `Fehler ${x.status}`
      try { msg = JSON.parse(x.responseText).error ?? msg } catch { /* plain text */ }
      reject(new ApiError(x.status, msg))
    }
    x.onerror = () => reject(new ApiError(0, 'Server nicht erreichbar'))
    x.send(f)
  })
}

function Browser({ st, onDisconnect }: { st: Status; onDisconnect: () => void }) {
  const route = usePath()
  const dir = pathFromURL(route)
  const [entries, setEntries] = useState<Entry[] | null>(null)
  const [err, setErr] = useState('')
  const [q, setQ] = useState('')
  const [sel, setSel] = useState<Set<string>>(new Set())
  const [menu, setMenu] = useState<Entry | null>(null)
  const [view, setView] = useState<Entry | null>(null)
  const [uploads, setUploads] = useState<Upload[]>([])
  const [drag, setDrag] = useState(false)
  const [dialog, setDialog] = useState<{ kind: 'mkdir' | 'rename'; entry?: Entry } | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const load = useCallback(() => {
    setErr('')
    return get<{ entries: Entry[] }>(`/files/list?path=${encodeURIComponent(dir)}`).then((x) => setEntries(x.entries)).catch((e) => { setEntries([]); setErr(e.message) })
  }, [dir])
  useEffect(() => { setEntries(null); setSel(new Set()); setQ(''); load() }, [load])

  const doUpload = async (files: FileList | File[]) => {
    const list = Array.from(files)
    const names = new Set(entries?.map((e) => e.name))
    for (const f of list) {
      let overwrite = false
      if (names.has(f.name)) {
        overwrite = await ask({ title: `„${f.name}“ ersetzen?`, body: 'In diesem Ordner gibt es schon eine Datei mit diesem Namen.', action: 'Ersetzen' })
        if (!overwrite) continue
      }
      setUploads((u) => [...u, { name: f.name, done: 0, total: f.size }])
      try {
        await uploadFile(join(dir, f.name), f, overwrite, (n) => setUploads((u) => u.map((x) => (x.name === f.name ? { ...x, done: n } : x))))
        setUploads((u) => u.filter((x) => x.name !== f.name))
      } catch (e) {
        setUploads((u) => u.map((x) => (x.name === f.name ? { ...x, error: (e as Error).message } : x)))
      }
    }
    load()
  }

  const remove = async (paths: string[]) => {
    if (!(await ask({ title: paths.length === 1 ? `„${paths[0].split('/').pop()}“ löschen?` : `${paths.length} Einträge löschen?`, body: st.config.kind === 'nextcloud' ? 'Gelöschtes landet im Papierkorb deiner Nextcloud.' : 'Das lässt sich nicht rückgängig machen.', action: 'Löschen' }))) return
    try { await post('/files/delete', { paths }); setSel(new Set()); load() } catch (e) { toast('error', 'Löschen', (e as Error).message) }
  }
  const share = async (e: Entry) => {
    try {
      const x = await post<{ url: string }>('/files/share', { path: e.path, days: 14 })
      await navigator.clipboard?.writeText(x.url).catch(() => {})
      toast('success', 'Link kopiert', `${x.url} · 14 Tage gültig`)
    } catch (er) { toast('error', 'Teilen', (er as Error).message) }
  }
  const open = (e: Entry) => {
    if (e.dir) return navigate(urlOf(e.path))
    if (INLINE.test(e.type ?? '')) return setView(e)
    window.location.href = `/api/files/download?path=${encodeURIComponent(e.path)}`
  }

  const crumbs = dir.split('/').filter(Boolean)
  const shown = (entries ?? []).filter((e) => !q || e.name.toLowerCase().includes(q.toLowerCase()))
  const q2 = st.quota
  return (
    <div className="flex min-h-0 flex-1 flex-col" onDragOver={(e) => { e.preventDefault(); setDrag(true) }} onDragLeave={() => setDrag(false)} onDrop={(e) => { e.preventDefault(); setDrag(false); if (e.dataTransfer.files.length) doUpload(e.dataTransfer.files) }}>
      <div className="flex flex-wrap items-center gap-2 px-5 pb-3 sm:px-7">
        {dir !== '/' && <button onClick={() => navigate(urlOf(parent(dir)))} aria-label="Zurück" className="grid size-9 place-items-center rounded-xl bg-chip"><ArrowLeft className="size-4" /></button>}
        <nav className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto text-sm" aria-label="Pfad">
          <button onClick={() => navigate('/files')} className={cx('shrink-0 rounded-lg px-2 py-1', crumbs.length === 0 ? 'font-semibold' : 'text-muted hover:text-[var(--fg)]')}>Dateien</button>
          {crumbs.map((c, i) => (
            <span key={i} className="flex shrink-0 items-center gap-1"><ChevronRight className="size-3.5 text-muted" />
              <button onClick={() => navigate(urlOf('/' + crumbs.slice(0, i + 1).join('/')))} className={cx('max-w-40 truncate rounded-lg px-2 py-1', i === crumbs.length - 1 ? 'font-semibold' : 'text-muted hover:text-[var(--fg)]')}>{c}</button></span>
          ))}
        </nav>
        <div className="flex items-center gap-2">
          <label className="relative hidden sm:block"><Search className="absolute left-2.5 top-2.5 size-4 text-muted" />
            <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="In diesem Ordner" className="h-9 w-44 rounded-xl border border-line bg-chip pl-8 pr-2 text-sm outline-none focus:border-[var(--color-accent)]" /></label>
          <Button size="sm" variant="ghost" onClick={() => setDialog({ kind: 'mkdir' })}><FolderPlus className="size-4" /><span className="hidden sm:inline">Ordner</span></Button>
          <Button size="sm" variant="primary" onClick={() => fileInput.current?.click()}><Upload className="size-4" /><span className="hidden sm:inline">Hochladen</span></Button>
          <input ref={fileInput} type="file" multiple hidden onChange={(e) => { if (e.target.files) doUpload(e.target.files); e.target.value = '' }} />
        </div>
      </div>
      {sel.size > 0 && (
        <div className="mx-5 mb-2 flex items-center gap-3 rounded-2xl bg-chip px-4 py-2 text-sm sm:mx-7">
          <span>{sel.size} ausgewählt</span>
          <button className="ml-auto flex items-center gap-1 text-red-500" onClick={() => remove([...sel])}><Trash2 className="size-4" />Löschen</button>
          <button onClick={() => setSel(new Set())} aria-label="Auswahl aufheben" className="text-muted"><X className="size-4" /></button>
        </div>
      )}
      <div className={cx('scroll-thin min-h-0 flex-1 overflow-y-auto px-3 pb-4 sm:px-5 sm:pb-6', drag && 'rounded-2xl ring-2 ring-[var(--color-accent)] ring-inset')}>
        {err && <div className="px-2"><ErrorNote>{err}</ErrorNote></div>}
        {entries === null ? <div className="grid place-items-center py-16"><Spinner /></div>
          : shown.length === 0 && !err ? <NovaEmpty pose={q ? 'think' : 'read'} title={q ? 'Nichts gefunden' : 'Dieser Ordner ist leer'}>{!q && 'Zieh Dateien hierher oder tippe auf „Hochladen“.'}</NovaEmpty>
          : shown.map((e) => {
            const Icon = iconOf(e)
            const checked = sel.has(e.path)
            return (
              <div key={e.path} className="group flex items-center gap-3 rounded-xl px-2 py-1.5 hover:bg-[var(--chip)]">
                <input type="checkbox" checked={checked} aria-label={`${e.name} auswählen`} onChange={() => { const n = new Set(sel); if (checked) n.delete(e.path); else n.add(e.path); setSel(n) }} className={cx('size-4 shrink-0', !checked && sel.size === 0 && 'opacity-0 group-hover:opacity-100 [@media(hover:none)]:hidden')} />
                <button onClick={() => open(e)} className="flex min-w-0 flex-1 items-center gap-3 text-left">
                  {e.preview && e.fileId
                    ? <img src={apiSrc(`/files/preview?id=${e.fileId}&size=96`)} alt="" loading="lazy" className="size-10 shrink-0 rounded-lg object-cover" />
                    : <span className={cx('grid size-10 shrink-0 place-items-center rounded-lg', e.dir ? 'text-[var(--color-accent)]' : 'bg-chip text-muted')}><Icon className={e.dir ? 'size-7' : 'size-5'} strokeWidth={e.dir ? 1.5 : 2} /></span>}
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[15px]">{e.name}</span>
                    <span className="block truncate text-xs text-muted">{e.modified ? dateTime(e.modified) : ''}{e.size > 0 ? ` · ${bytes(e.size)}` : ''}</span>
                  </span>
                </button>
                <button onClick={() => setMenu(e)} aria-label={`Aktionen für ${e.name}`} className="grid size-9 shrink-0 place-items-center rounded-lg text-muted hover:text-[var(--fg)]"><MoreHorizontal className="size-5" /></button>
              </div>
            )
          })}
      </div>
      <div className="mb-24 flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-5 py-2 text-xs text-muted sm:mb-0 sm:flex-nowrap sm:px-7">
        <span className="truncate">{st.config.user} · {st.config.url.replace(/^https?:\/\//, '')}</span>
        {q2 && q2.used > 0 && <span className="shrink-0">{bytes(q2.used)} belegt{q2.free >= 0 ? ` · ${bytes(q2.free)} frei` : ''}</span>}
        {st.problem && <span className="shrink-0 text-amber-500">{st.problem}</span>}
        <button className="ml-auto flex shrink-0 items-center gap-1" onClick={() => load()} aria-label="Neu laden"><RefreshCw className="size-3.5" /></button>
        <button className="flex shrink-0 items-center gap-1 hover:text-red-500" onClick={async () => {
          if (await ask({ title: 'Verbindung trennen?', body: 'aspectraOS vergisst die Anmeldung. Deine Dateien in der Cloud bleiben unverändert.', action: 'Trennen' })) { await fetch('/api/files/config', { method: 'DELETE', headers: { 'X-CSRF-Token': csrf() } }); onDisconnect() }
        }}><LogOut className="size-3.5" />Trennen</button>
      </div>

      {uploads.length > 0 && (
        <div className="fixed bottom-24 right-4 z-40 w-72 space-y-2 rounded-2xl border border-line [background:var(--panel)] p-3 text-sm shadow-lg sm:bottom-6">
          {uploads.map((u) => (
            <div key={u.name}>
              <div className="flex justify-between gap-2"><span className="truncate">{u.name}</span>{u.error && <button onClick={() => setUploads((x) => x.filter((y) => y.name !== u.name))} aria-label="Schließen"><X className="size-3.5" /></button>}</div>
              {u.error ? <div className="text-xs text-red-500">{u.error}</div> : <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-chip"><div className="h-full bg-[var(--color-accent)]" style={{ width: `${u.total ? (u.done / u.total) * 100 : 100}%` }} /></div>}
            </div>
          ))}
        </div>
      )}

      <Modal open={!!menu} onClose={() => setMenu(null)} title={menu?.name ?? ''}>
        {menu && <div className="grid gap-1 text-sm">
          {!menu.dir && <a href={`/api/files/download?path=${encodeURIComponent(menu.path)}`} onClick={() => setMenu(null)} className="flex items-center gap-3 rounded-xl px-3 py-2.5 hover:bg-chip"><Download className="size-4" />Herunterladen</a>}
          {st.config.kind === 'nextcloud' && <button onClick={() => { const e = menu; setMenu(null); share(e) }} className="flex items-center gap-3 rounded-xl px-3 py-2.5 text-left hover:bg-chip"><Link2 className="size-4" />Link teilen (14 Tage)</button>}
          <button onClick={() => { const e = menu; setMenu(null); setDialog({ kind: 'rename', entry: e }) }} className="flex items-center gap-3 rounded-xl px-3 py-2.5 text-left hover:bg-chip"><Pencil className="size-4" />Umbenennen oder verschieben</button>
          <button onClick={() => { const e = menu; setMenu(null); remove([e.path]) }} className="flex items-center gap-3 rounded-xl px-3 py-2.5 text-left text-red-500 hover:bg-chip"><Trash2 className="size-4" />Löschen</button>
        </div>}
      </Modal>
      <NameDialog d={dialog} dir={dir} onClose={() => setDialog(null)} onDone={() => { setDialog(null); load() }} />
      <Viewer e={view} onClose={() => setView(null)} />
    </div>
  )
}

function NameDialog({ d, dir, onClose, onDone }: { d: { kind: 'mkdir' | 'rename'; entry?: Entry } | null; dir: string; onClose: () => void; onDone: () => void }) {
  const [v, setV] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { setErr(''); setV(d?.kind === 'rename' ? d.entry!.path : '') }, [d])
  const submit = async () => {
    setBusy(true); setErr('')
    try {
      if (d?.kind === 'mkdir') await post('/files/mkdir', { path: join(dir, v.trim()) })
      else await post('/files/move', { from: d!.entry!.path, to: v.trim().startsWith('/') ? v.trim() : join(dir, v.trim()) })
      onDone()
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <Modal open={!!d} onClose={onClose} title={d?.kind === 'mkdir' ? 'Neuer Ordner' : 'Umbenennen oder verschieben'}>
      <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); if (v.trim()) submit() }}>
        <Input autoFocus label={d?.kind === 'mkdir' ? 'Name' : 'Neuer Pfad'} value={v} onChange={(e) => setV(e.target.value)} hint={d?.kind === 'rename' ? 'Nur den Namen ändern oder einen anderen Ordner davor schreiben, z. B. /Archiv/…' : undefined} />
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button variant="ghost" type="button" onClick={onClose}>Abbrechen</Button><Button variant="primary" type="submit" loading={busy} disabled={!v.trim()}>{d?.kind === 'mkdir' ? 'Anlegen' : 'Speichern'}</Button></div>
      </form>
    </Modal>
  )
}

function Viewer({ e, onClose }: { e: Entry | null; onClose: () => void }) {
  if (!e) return null
  const src = `/api/files/download?path=${encodeURIComponent(e.path)}&inline=1`
  const t = e.type ?? ''
  return (
    <div className="fixed inset-0 z-50 flex flex-col bg-black/90 text-white" role="dialog" aria-label={e.name}>
      <div className="flex items-center gap-3 p-3">
        <span className="min-w-0 flex-1 truncate text-sm">{e.name}</span>
        <a href={`/api/files/download?path=${encodeURIComponent(e.path)}`} aria-label="Herunterladen" className="grid size-9 place-items-center rounded-full bg-white/10"><Download className="size-4" /></a>
        <button onClick={onClose} aria-label="Schließen" className="grid size-9 place-items-center rounded-full bg-white/10"><X className="size-4" /></button>
      </div>
      <div className="grid min-h-0 flex-1 place-items-center p-3" onClick={(ev) => { if (ev.target === ev.currentTarget) onClose() }}>
        {t.startsWith('image/') && <img src={src} alt={e.name} className="max-h-full max-w-full object-contain" />}
        {t.startsWith('video/') && <video src={src} controls autoPlay playsInline className="max-h-full max-w-full" />}
        {t.startsWith('audio/') && <audio src={src} controls autoPlay />}
        {(t === 'application/pdf' || t.startsWith('text/plain')) && <iframe src={src} title={e.name} sandbox="" className="h-full w-full rounded-lg bg-white" />}
      </div>
    </div>
  )
}
