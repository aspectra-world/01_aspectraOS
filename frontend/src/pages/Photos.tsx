import { AnimatePresence, motion } from 'framer-motion'
import { ArrowLeft, ChevronLeft, ChevronRight, Download, Heart, ImageOff, MapPin, Play, Search, Settings2, Users, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { apiSrc, del, get, post, put } from '../lib/api'
import { navigate } from '../lib/router'
import type { ShellCtx } from '../components/Shell'
import { Badge, Button, cx, Empty, ErrorNote, Input, Modal, Spinner, Tabs } from '../components/ui'

type Status = { configured: boolean; reachable: boolean; authorized: boolean; url: string; version: string; user: string; immichInstalled: boolean; error?: string }
type Asset = { id: string; type: 'IMAGE' | 'VIDEO'; originalFileName: string; fileCreatedAt: string; localDateTime?: string; isFavorite: boolean; duration?: string | number | null; exifInfo?: { city?: string; country?: string; make?: string; model?: string; exifImageWidth?: number; exifImageHeight?: number } }
type Album = { id: string; albumName: string; assetCount: number; albumThumbnailAssetId: string | null; startDate?: string; endDate?: string }
type Person = { id: string; name: string; isHidden: boolean }

const thumb = (id: string) => apiSrc(`/photos/media/thumbnail/${id}`)
// Immich ≥ 3 sends the duration in milliseconds (4000), older versions as
// "HH:MM:SS.ffffff". Anything else shows nothing instead of breaking the page.
function fmtDuration(d: unknown): string {
  let sec: number
  if (typeof d === 'number') sec = d / 1000
  else if (typeof d === 'string' && d.includes(':')) sec = d.split(':').reduce((acc, x) => acc * 60 + (parseFloat(x) || 0), 0)
  else return ''
  if (!Number.isFinite(sec) || sec < 0) return ''
  sec = Math.round(sec)
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), ss = String(sec % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`
}
const preview = (id: string) => apiSrc(`/photos/media/preview/${id}`)

export default function PhotosPage({ user }: ShellCtx) {
  const [st, setSt] = useState<Status | null>(null)
  const [setup, setSetup] = useState(false)
  const load = useCallback(() => get<Status>('/photos/status').then(setSt).catch(() => setSt(null)), [])
  useEffect(() => { load() }, [load])
  if (!st) return <div className="grid h-60 place-items-center"><Spinner /></div>
  const admin = user.role === 'admin'
  if (!st.authorized) {
    return (
      <div className="mx-auto max-w-lg py-10 text-center">
        <div className="mx-auto mb-5 grid size-20 place-items-center rounded-[24px] bg-gradient-to-br from-amber-400 to-rose-500 text-white shadow-xl"><ImageOff className="size-9" /></div>
        <h2 className="text-2xl font-semibold tracking-tight">aspectra Photos einrichten</h2>
        <p className="mt-2 text-muted">
          {!st.immichInstalled && !st.url ? 'aspectra Photos nutzt Immich als Speicher für deine Fotos und Videos. Installiere zuerst Immich aus dem App Store.'
            : !st.reachable ? `Immich ist unter ${st.url} nicht erreichbar. Läuft die App?`
            : 'Immich läuft. Verbinde aspectra Photos jetzt mit einem API-Schlüssel aus deinem Immich-Konto.'}
        </p>
        {st.error && <div className="mt-4 text-left"><ErrorNote>{st.error}</ErrorNote></div>}
        <div className="mt-6 flex justify-center gap-2">
          {!st.immichInstalled && <Button variant="primary" onClick={() => navigate('/store/immich')}>Immich im App Store</Button>}
          {admin ? <Button variant={st.immichInstalled ? 'primary' : 'secondary'} onClick={() => setSetup(true)}>Verbinden</Button>
            : <p className="text-sm text-muted">Ein Administrator muss die Verbindung einrichten.</p>}
        </div>
        <SetupDialog open={setup} status={st} onClose={() => setSetup(false)} onDone={() => { setSetup(false); load() }} />
      </div>
    )
  }
  return <Library status={st} admin={admin} onSettings={() => setSetup(true)} setupDialog={<SetupDialog open={setup} status={st} onClose={() => setSetup(false)} onDone={() => { setSetup(false); load() }} />} />
}

function SetupDialog({ open, status, onClose, onDone }: { open: boolean; status: Status; onClose: () => void; onDone: () => void }) {
  const [url, setUrl] = useState(status.url || '')
  const [key, setKey] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (open) { setUrl(status.url || `http://${location.hostname}:2283`); setKey(''); setErr('') } }, [open, status.url])
  return (
    <Modal open={open} onClose={onClose} title="Immich verbinden">
      <form className="space-y-4" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try { await put('/photos/config', { url, apiKey: key }); onDone() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
      }}>
        <Input label="Immich-Serveradresse" value={url} onChange={(e) => setUrl(e.target.value)} hint="Bei der Immich-App auf diesem Server: http://127.0.0.1:2283" />
        <Input label="API-Schlüssel" type="password" value={key} onChange={(e) => setKey(e.target.value)} autoComplete="off"
          hint={status.authorized ? 'Leer lassen, um den gespeicherten Schlüssel zu behalten' : 'In Immich: Konto → Kontoeinstellungen → API-Schlüssel → Neuer Schlüssel'} />
        <p className="text-xs text-muted">Der Schlüssel wird nur auf dem Server gespeichert und nie an den Browser übertragen.</p>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-between gap-2">
          {status.authorized ? <Button type="button" variant="ghost" className="text-red-500" onClick={async () => { await del('/photos/config'); onDone() }}>Trennen</Button> : <span />}
          <div className="flex gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" loading={busy} disabled={!url || (!key && !status.authorized)}>Speichern</Button></div>
        </div>
      </form>
    </Modal>
  )
}

type View = { kind: 'timeline' } | { kind: 'albums' } | { kind: 'album'; album: Album } | { kind: 'people' } | { kind: 'person'; person: Person } | { kind: 'places' } | { kind: 'place'; city: string } | { kind: 'search'; q: string } | { kind: 'favorites' }

function Library({ status, admin, onSettings, setupDialog }: { status: Status; admin: boolean; onSettings: () => void; setupDialog: React.ReactNode }) {
  const [view, setView] = useState<View>({ kind: 'timeline' })
  const [q, setQ] = useState('')
  const tab = view.kind === 'album' ? 'albums' : view.kind === 'person' ? 'people' : view.kind === 'place' ? 'places' : view.kind === 'search' ? 'timeline' : view.kind
  return (
    <div className="space-y-5">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center">
        <Tabs value={tab as 'timeline'} onChange={(v) => setView({ kind: v } as View)} items={[
          { id: 'timeline', label: 'Fotos' }, { id: 'albums' as 'timeline', label: 'Alben' }, { id: 'people' as 'timeline', label: 'Personen' },
          { id: 'places' as 'timeline', label: 'Orte' }, { id: 'favorites' as 'timeline', label: 'Favoriten' },
        ]} />
        <form className="relative flex-1" onSubmit={(e) => { e.preventDefault(); setView(q.trim() ? { kind: 'search', q: q.trim() } : { kind: 'timeline' }) }}>
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Suchen: „Strand im Sommer“, Dateiname …" className="h-10 w-full rounded-xl border border-line bg-chip pl-9 pr-3 text-sm outline-none focus:border-[var(--color-accent)]" />
        </form>
        <div className="flex items-center gap-2 text-xs text-muted">
          <Badge>Immich {status.version}</Badge>
          {admin && <button onClick={onSettings} className="grid size-8 place-items-center rounded-lg hover:bg-chip" aria-label="Verbindung"><Settings2 className="size-4" /></button>}
        </div>
      </div>
      {view.kind === 'timeline' && <AssetStream key="t" query={{}} grouped />}
      {view.kind === 'favorites' && <AssetStream key="f" query={{ favorite: true }} grouped />}
      {view.kind === 'search' && <AssetStream key={'s' + view.q} query={{ query: view.q }} title={`Suche: ${view.q}`} />}
      {view.kind === 'albums' && <Albums onOpen={(album) => setView({ kind: 'album', album })} />}
      {view.kind === 'album' && <AlbumView album={view.album} onBack={() => setView({ kind: 'albums' })} />}
      {view.kind === 'people' && <People onOpen={(person) => setView({ kind: 'person', person })} />}
      {view.kind === 'person' && <><Back onClick={() => setView({ kind: 'people' })}>{view.person.name || 'Unbenannt'}</Back><AssetStream key={view.person.id} query={{ personIds: [view.person.id] }} grouped /></>}
      {view.kind === 'places' && <Places onOpen={(city) => setView({ kind: 'place', city })} />}
      {view.kind === 'place' && <><Back onClick={() => setView({ kind: 'places' })}>{view.city}</Back><AssetStream key={view.city} query={{ city: view.city }} grouped /></>}
      {setupDialog}
    </div>
  )
}

function Back({ onClick, children }: { onClick: () => void; children: React.ReactNode }) {
  return <button onClick={onClick} className="flex items-center gap-2 text-lg font-semibold tracking-tight"><ArrowLeft className="size-5 text-muted" />{children}</button>
}

function monthLabel(d: string) {
  return new Date(d).toLocaleDateString('de-DE', { month: 'long', year: 'numeric' })
}

function AssetStream({ query, grouped, title }: { query: Record<string, unknown>; grouped?: boolean; title?: string }) {
  const [assets, setAssets] = useState<Asset[]>([])
  const [page, setPage] = useState(1)
  const [more, setMore] = useState(true)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')
  const [open, setOpen] = useState<number | null>(null)
  const sentinel = useRef<HTMLDivElement>(null)
  const qs = JSON.stringify(query)

  const loadPage = useCallback(async (p: number) => {
    setLoading(true)
    try {
      const r = await post<{ assets: { items: Asset[]; nextPage: string | null } }>('/photos/search', { ...JSON.parse(qs), page: p, size: 150 })
      setAssets((a) => (p === 1 ? r.assets.items : [...a, ...r.assets.items]))
      setMore(!!r.assets.nextPage)
      setPage(p)
    } catch (e) { setErr((e as Error).message); setMore(false) } finally { setLoading(false) }
  }, [qs])
  useEffect(() => { setAssets([]); loadPage(1) }, [loadPage])
  useEffect(() => {
    const el = sentinel.current
    if (!el) return
    const io = new IntersectionObserver((e) => { if (e[0].isIntersecting && more && !loading) loadPage(page + 1) }, { rootMargin: '600px' })
    io.observe(el)
    return () => io.disconnect()
  }, [more, loading, page, loadPage])

  const groups = useMemo(() => {
    if (!grouped) return [{ label: title ?? '', items: assets.map((a, i) => ({ a, i })) }]
    const g: { label: string; items: { a: Asset; i: number }[] }[] = []
    assets.forEach((a, i) => {
      const l = monthLabel(a.localDateTime ?? a.fileCreatedAt)
      if (!g.length || g[g.length - 1].label !== l) g.push({ label: l, items: [] })
      g[g.length - 1].items.push({ a, i })
    })
    return g
  }, [assets, grouped, title])

  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!loading && assets.length === 0) return <Empty icon={<ImageOff className="size-6" />} title="Keine Fotos gefunden">{query.query ? 'Die intelligente Suche benötigt in Immich aktiviertes maschinelles Lernen.' : 'Lade Fotos über die Immich-App auf deinem Smartphone hoch.'}</Empty>
  return (
    <div className="space-y-6">
      {groups.map((g) => (
        <section key={g.label}>
          {g.label && <h3 className="sticky top-0 z-10 -mx-1 mb-2 bg-[var(--glass-strong)] px-1 py-1.5 text-[15px] font-semibold tracking-tight backdrop-blur">{g.label}</h3>}
          <div className="grid grid-cols-3 gap-1 sm:grid-cols-5 lg:grid-cols-7">
            {g.items.map(({ a, i }) => (
              <motion.button key={a.id} onClick={() => setOpen(i)} initial={{ opacity: 0 }} animate={{ opacity: 1 }} className="group relative aspect-square overflow-hidden rounded-md bg-chip">
                <img src={thumb(a.id)} loading="lazy" alt={a.originalFileName} className="size-full object-cover transition duration-300 group-hover:scale-[1.04]" />
                {a.type === 'VIDEO' && <span className="absolute right-1.5 top-1.5 flex items-center gap-1 rounded-full bg-black/50 px-1.5 py-0.5 text-[10px] text-white"><Play className="size-2.5 fill-white" />{fmtDuration(a.duration)}</span>}
                {a.isFavorite && <Heart className="absolute bottom-1.5 left-1.5 size-3.5 fill-white text-white drop-shadow" />}
              </motion.button>
            ))}
          </div>
        </section>
      ))}
      <div ref={sentinel} className="grid h-16 place-items-center">{loading && <Spinner />}</div>
      <Lightbox assets={assets} index={open} onIndex={setOpen} />
    </div>
  )
}

// Rendered into <body>: the app sheet is a transformed, clipped container that
// would otherwise trap this fullscreen view inside itself (black screen, close
// button out of reach).
function Lightbox({ assets, index, onIndex }: { assets: Asset[]; index: number | null; onIndex: (i: number | null) => void }) {
  const a = index !== null ? assets[index] : null
  const [failed, setFailed] = useState(false)
  useEffect(() => setFailed(false), [a?.id])
  useEffect(() => {
    if (index === null) return
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => { document.body.style.overflow = prev }
  }, [index === null]) // eslint-disable-line
  useEffect(() => {
    if (index === null) return
    const k = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onIndex(null)
      if (e.key === 'ArrowRight' && index < assets.length - 1) onIndex(index + 1)
      if (e.key === 'ArrowLeft' && index > 0) onIndex(index - 1)
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [index, assets.length, onIndex])
  return createPortal(
    <AnimatePresence>
      {a && index !== null && (
        <motion.div role="dialog" aria-modal="true" aria-label={a.originalFileName} className="fixed inset-0 z-[85] flex flex-col bg-black/95" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}>
          <div className="flex items-center gap-3 p-4 text-white">
            <button onClick={() => onIndex(null)} className="grid size-9 place-items-center rounded-full bg-white/10" aria-label="Schließen"><X className="size-5" /></button>
            <div className="min-w-0 flex-1">
              <div className="truncate text-sm font-medium">{a.originalFileName}</div>
              <div className="text-xs text-white/60">{new Date(a.localDateTime ?? a.fileCreatedAt).toLocaleString('de-DE', { dateStyle: 'full', timeStyle: 'short' })}{a.exifInfo?.city && ` · ${a.exifInfo.city}`}{a.exifInfo?.model && ` · ${a.exifInfo.model}`}</div>
            </div>
            <a href={`/api/photos/media/original/${a.id}`} download className="grid size-9 place-items-center rounded-full bg-white/10" aria-label="Original herunterladen"><Download className="size-4" /></a>
          </div>
          <div className="relative flex min-h-0 flex-1 items-center justify-center px-2 pb-6" onClick={(e) => { if (e.target === e.currentTarget) onIndex(null) }}>
            {failed && <div className="pointer-events-none absolute inset-0 grid place-items-center text-sm text-white/60"><div className="flex flex-col items-center gap-2"><ImageOff className="size-8" />Vorschau konnte nicht geladen werden</div></div>}
            {index > 0 && <button onClick={() => onIndex(index - 1)} className="absolute left-3 z-10 grid size-11 place-items-center rounded-full bg-white/10 text-white" aria-label="Zurück"><ChevronLeft /></button>}
            <AnimatePresence mode="popLayout">
              {a.type === 'VIDEO'
                ? <motion.video key={a.id} src={apiSrc(`/photos/media/video/${a.id}`)} poster={preview(a.id)} onError={() => setFailed(true)} controls autoPlay playsInline className="max-h-full max-w-full rounded-lg" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} />
                : <motion.img key={a.id} src={preview(a.id)} alt="" onError={() => setFailed(true)} className="max-h-full max-w-full rounded-lg object-contain" initial={{ opacity: 0, scale: 0.98 }} animate={{ opacity: 1, scale: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.2 }}
                  drag="x" dragConstraints={{ left: 0, right: 0 }} onDragEnd={(_, info) => { if (info.offset.x < -80 && index < assets.length - 1) onIndex(index + 1); if (info.offset.x > 80 && index > 0) onIndex(index - 1) }} />}
            </AnimatePresence>
            {index < assets.length - 1 && <button onClick={() => onIndex(index + 1)} className="absolute right-3 z-10 grid size-11 place-items-center rounded-full bg-white/10 text-white" aria-label="Weiter"><ChevronRight /></button>}
          </div>
        </motion.div>
      )}
    </AnimatePresence>,
    document.body,
  )
}

function Albums({ onOpen }: { onOpen: (a: Album) => void }) {
  const [albums, setAlbums] = useState<Album[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => { get<Album[]>('/photos/albums').then(setAlbums).catch((e) => setErr(e.message)) }, [])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!albums) return <div className="grid h-40 place-items-center"><Spinner /></div>
  if (albums.length === 0) return <Empty title="Noch keine Alben">Alben erstellst du in der Immich-App.</Empty>
  return (
    <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
      {albums.map((al) => (
        <button key={al.id} onClick={() => onOpen(al)} className="group text-left">
          <div className="aspect-square overflow-hidden rounded-2xl bg-chip">
            {al.albumThumbnailAssetId ? <img src={thumb(al.albumThumbnailAssetId)} alt="" loading="lazy" className="size-full object-cover transition duration-300 group-hover:scale-[1.04]" /> : <div className="grid size-full place-items-center text-muted"><ImageOff /></div>}
          </div>
          <div className="mt-2 truncate text-sm font-medium">{al.albumName}</div>
          <div className="text-xs text-muted">{al.assetCount} Objekte</div>
        </button>
      ))}
    </div>
  )
}

function AlbumView({ album, onBack }: { album: Album; onBack: () => void }) {
  return (
    <div className="space-y-4">
      <Back onClick={onBack}>{album.albumName}</Back>
      <AssetStream key={album.id} query={{ albumIds: [album.id] }} />
    </div>
  )
}

function People({ onOpen }: { onOpen: (p: Person) => void }) {
  const [people, setPeople] = useState<Person[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => { get<{ people: Person[] }>('/photos/people').then((r) => setPeople(r.people.filter((p) => !p.isHidden))).catch((e) => setErr(e.message)) }, [])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!people) return <div className="grid h-40 place-items-center"><Spinner /></div>
  if (people.length === 0) return <Empty icon={<Users className="size-6" />} title="Noch keine Personen erkannt">Die Gesichtserkennung läuft in Immich im Hintergrund, sobald maschinelles Lernen aktiv ist.</Empty>
  return (
    <div className="grid grid-cols-3 gap-4 sm:grid-cols-5 lg:grid-cols-8">
      {people.map((p) => (
        <button key={p.id} onClick={() => onOpen(p)} className="group flex flex-col items-center gap-2">
          <img src={apiSrc(`/photos/media/person/${p.id}`)} alt="" loading="lazy" className="aspect-square w-full rounded-full bg-chip object-cover transition group-hover:scale-[1.04]" />
          <span className={cx('max-w-full truncate text-sm', !p.name && 'text-muted')}>{p.name || 'Unbenannt'}</span>
        </button>
      ))}
    </div>
  )
}

function Places({ onOpen }: { onOpen: (city: string) => void }) {
  const [places, setPlaces] = useState<Asset[] | null>(null)
  const [err, setErr] = useState('')
  // Immich also lists assets without a resolved city here – keep only real places
  useEffect(() => { get<Asset[]>('/photos/cities').then((l) => setPlaces((l ?? []).filter((p) => p.exifInfo?.city))).catch((e) => setErr(e.message)) }, [])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!places) return <div className="grid h-40 place-items-center"><Spinner /></div>
  if (places.length === 0) return <Empty icon={<MapPin className="size-6" />} title="Keine Orte">Orte erscheinen, wenn Fotos GPS-Daten enthalten und die Ortsbestimmung in Immich aktiv ist.</Empty>
  return (
    <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
      {places.map((p) => (
        <button key={p.id} onClick={() => onOpen(p.exifInfo!.city!)} className="group relative aspect-square overflow-hidden rounded-2xl bg-chip text-left">
          <img src={thumb(p.id)} alt="" loading="lazy" className="size-full object-cover transition duration-300 group-hover:scale-[1.04]" />
          <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/70 to-transparent p-3 text-sm font-medium text-white">{p.exifInfo!.city}<div className="text-xs font-normal text-white/70">{p.exifInfo?.country}</div></div>
        </button>
      ))}
    </div>
  )
}
