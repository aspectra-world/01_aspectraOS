// aspectra Photos: a gallery for the Immich library on this server.
import { Album, Film, Globe2, Heart, Image as ImageIcon, ImageOff, Images, MapPin, Minus, Plus, Search, Settings2, Users, X } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ShellCtx } from '../../components/Shell'
import { Button, cx, Empty, ErrorNote, Input, Modal, Spinner, Toggle } from '../../components/ui'
import { del, get, put } from '../../lib/api'
import { navigate, usePath } from '../../lib/router'
import { AlbumHeader, Albums, People, PersonHeader, Places } from './Collections'
import { Library, type LibraryCtx, Stream, Timeline } from './Grid'
import type { Item, Status } from './lib'
import { Viewer } from './Viewer'

// brings the map library along: only when it is opened
const Globe = lazy(() => import('./Globe'))

export default function PhotosPage({ user }: ShellCtx) {
  const [st, setSt] = useState<Status | null>(null)
  const [setup, setSetup] = useState(false)
  const load = useCallback(() => get<Status>('/photos/status').then(setSt).catch(() => setSt(null)), [])
  useEffect(() => { load() }, [load])
  // in personal mode everyone manages their own connection
  const admin = user.role === 'admin' || st?.mode === 'personal'
  const own = st?.mode === 'personal'
  const dialog = st && <SetupDialog open={setup} status={st} owner={user.role === 'admin'} onClose={() => setSetup(false)} onDone={() => { setSetup(false); load() }} />
  if (!st) return <div className="grid h-60 place-items-center"><Spinner /></div>
  if (!st.authorized) {
    return (
      <div className="mx-auto max-w-lg px-5 py-12 text-center">
        <div className="mx-auto mb-5 grid size-20 place-items-center rounded-[24px] bg-gradient-to-br from-amber-400 to-rose-500 text-white shadow-xl"><ImageOff className="size-9" /></div>
        <h2 className="text-2xl font-semibold tracking-tight">aspectra Photos einrichten</h2>
        <p className="mt-2 text-muted">
          {!st.immichInstalled && !st.url ? 'aspectra Photos nutzt Immich als Speicher für deine Fotos und Videos. Installiere zuerst Immich aus dem App Store.'
            : !st.reachable ? `Immich ist unter ${st.url} nicht erreichbar. Läuft die App?`
            : own ? 'Jeder verbindet hier sein eigenes Immich-Konto – du siehst nur deine Fotos, die anderen nur ihre. Lege dafür in deinem Immich-Konto einen API-Schlüssel an.'
            : 'Immich läuft. Verbinde aspectra Photos jetzt mit einem API-Schlüssel aus deinem Immich-Konto.'}
        </p>
        {st.error && <div className="mt-4 text-left"><ErrorNote>{st.error}</ErrorNote></div>}
        <div className="mt-6 flex justify-center gap-2">
          {!st.immichInstalled && <Button variant="primary" onClick={() => navigate('/store/immich')}>Immich im App Store</Button>}
          {admin ? <Button variant={st.immichInstalled ? 'primary' : 'secondary'} onClick={() => setSetup(true)}>{own ? 'Mein Immich verbinden' : 'Verbinden'}</Button>
            : <p className="text-sm text-muted">Ein Administrator muss die Verbindung einrichten.</p>}
        </div>
        {dialog}
      </div>
    )
  }
  return <>{<Gallery who={`${user.id} ${st.url} ${st.user}`} status={st} admin={admin} onSettings={() => setSetup(true)} />}{dialog}</>
}

// ---------- navigation ----------

type Section = 'all' | 'favorites' | 'photos' | 'videos' | 'albums' | 'people' | 'places' | 'map' | 'search'

const NAV: { id: Section; label: string; icon: typeof Images; group: 0 | 1 }[] = [
  { id: 'all', label: 'Mediathek', icon: Images, group: 0 },
  { id: 'favorites', label: 'Favoriten', icon: Heart, group: 0 },
  { id: 'photos', label: 'Fotos', icon: ImageIcon, group: 0 },
  { id: 'videos', label: 'Videos', icon: Film, group: 0 },
  { id: 'albums', label: 'Alben', icon: Album, group: 1 },
  { id: 'people', label: 'Personen', icon: Users, group: 1 },
  { id: 'places', label: 'Orte', icon: MapPin, group: 1 },
  { id: 'map', label: 'Weltkugel', icon: Globe2, group: 1 },
]

function useRoute() {
  const path = usePath()
  const [, , sec = 'all', arg] = path.split('/') // /photos/<section>/<arg>
  return { section: (NAV.some((n) => n.id === sec) || sec === 'search' ? sec : 'all') as Section, arg: arg ? decodeURIComponent(arg) : '' }
}

const go = (s: Section, arg = '') => navigate(`/photos${s === 'all' ? '' : `/${s}`}${arg ? `/${encodeURIComponent(arg)}` : ''}`)

function Gallery({ who, status, admin, onSettings }: { who: string; status: Status; admin: boolean; onSettings: () => void }) {
  const { section, arg } = useRoute()
  const scroller = useRef<HTMLDivElement>(null)
  const [scrollEl, setScrollEl] = useState<HTMLElement | null>(null)
  const [zoom, setZoom] = useState(() => Math.min(2, Math.max(0, +(localStorage.getItem('aspectra-photos-zoom') ?? 1))))
  const [favs, setFavs] = useState<Record<string, boolean>>({})
  const [viewer, setViewer] = useState<{ items: Item[]; index: number; more?: () => Promise<Item[] | null> } | null>(null)
  const [q, setQ] = useState(section === 'search' ? arg : '')
  const [searchOpen, setSearchOpen] = useState(false)

  useEffect(() => setScrollEl(scroller.current), [])
  // the globe is big: get it in a quiet moment, so that it is there when it is opened
  useEffect(() => {
    if ((navigator as { connection?: { saveData?: boolean } }).connection?.saveData) return
    const t = window.setTimeout(() => { import('./Globe').then((g) => g.prepare(who)).catch(() => undefined) }, section === 'map' ? 0 : 400)
    return () => clearTimeout(t)
  }, [who]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { localStorage.setItem('aspectra-photos-zoom', String(zoom)) }, [zoom])
  useEffect(() => { scroller.current?.scrollTo({ top: 0 }) }, [section, arg])

  const ctx: LibraryCtx = useMemo(() => ({
    scroller: scrollEl, zoom, favs,
    open: (items, index, more) => setViewer({ items, index, more }),
  }), [scrollEl, zoom, favs])

  const title = section === 'search' ? `Suche: ${arg}` : NAV.find((n) => n.id === section)?.label ?? ''
  const detail = arg && ['albums', 'people', 'places'].includes(section)
  const submit = (e: React.FormEvent) => { e.preventDefault(); if (q.trim()) go('search', q.trim()); else go('all') }

  return (
    <Library.Provider value={ctx}>
      <div className="flex h-full min-h-0 flex-col md:flex-row">
        {/* sidebar (desktop) / chip bar (mobile) */}
        <nav aria-label="Fotos-Bereiche" className="shrink-0 border-line md:w-52 md:border-r md:py-4 md:pl-4 md:pr-3 lg:w-56">
          <div className="scroll-thin flex gap-1.5 overflow-x-auto px-4 pb-3 md:flex-col md:gap-0.5 md:overflow-visible md:p-0">
            {NAV.map((n, i) => {
              const active = section === n.id
              return (
                <div key={n.id} className="contents">
                  {i > 0 && NAV[i - 1].group !== n.group && <div className="hidden px-2 pb-1 pt-5 text-[11px] font-semibold uppercase text-muted md:block">Sammlungen</div>}
                  <button ref={active ? (el) => el?.scrollIntoView({ block: 'nearest', inline: 'nearest' }) : undefined} onClick={() => go(n.id)} aria-current={active ? 'page' : undefined}
                    className={cx('flex shrink-0 items-center gap-2.5 rounded-full px-3.5 py-2 text-sm transition md:rounded-lg md:px-2.5 md:py-1.5',
                      active ? 'bg-[var(--fg)] text-[var(--bg)] md:bg-chip md:font-medium md:text-[var(--fg)]' : 'bg-chip text-[var(--fg)] hover:bg-chip md:bg-transparent md:text-muted md:hover:text-[var(--fg)]')}>
                    <n.icon className={cx('size-4', active && 'md:text-[var(--color-accent)]')} strokeWidth={1.9} />{n.label}
                  </button>
                </div>
              )
            })}
          </div>
          <div className="mt-6 hidden px-2.5 text-xs text-muted md:block">
            <div className="truncate">Immich {status.version}{status.user && ` · ${status.user}`}</div>
            {admin && <button onClick={onSettings} className="mt-1 inline-flex items-center gap-1.5 hover:text-[var(--fg)]"><Settings2 className="size-3.5" />Verbindung</button>}
          </div>
        </nav>

        {/* content */}
        <div ref={scroller} className={cx(section === 'map' && 'hidden', 'scroll-thin relative min-h-0 flex-1 overflow-y-auto px-4 pb-28 sm:px-6 md:pb-8 md:pt-4')}>
          <header className="mb-4 flex items-center gap-3">
            {detail ? (
              <button onClick={() => go(section)} className="text-sm text-muted hover:text-[var(--fg)]">← {NAV.find((n) => n.id === section)?.label}</button>
            ) : (
              <h2 className="min-w-0 truncate text-2xl font-semibold tracking-tight">{title}</h2>
            )}
            <div className="ml-auto flex items-center gap-1.5">
              <form onSubmit={submit} className={cx('relative', searchOpen || section === 'search' ? 'block' : 'hidden sm:block')}>
                <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" />
                <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Suchen, z. B. „Hund am Strand“"
                  className="h-9 w-48 rounded-full border border-line bg-chip pl-9 pr-8 text-sm outline-none transition-[width] focus:w-64 focus:border-[var(--color-accent)] lg:w-56" />
                {q && <button type="button" onClick={() => { setQ(''); if (section === 'search') go('all') }} className="absolute right-2 top-1/2 -translate-y-1/2 text-muted" aria-label="Suche leeren"><X className="size-4" /></button>}
              </form>
              {!searchOpen && section !== 'search' && (
                <button onClick={() => setSearchOpen(true)} className="grid size-9 place-items-center rounded-full bg-chip sm:hidden" aria-label="Suchen"><Search className="size-4" /></button>
              )}
              {!['albums', 'people', 'places'].includes(section) || detail ? (
                <div className="flex items-center rounded-full bg-chip">
                  <button onClick={() => setZoom((z) => Math.max(0, z - 1))} disabled={zoom === 0} className="grid size-9 place-items-center rounded-full disabled:opacity-35" aria-label="Kleinere Vorschaubilder"><Minus className="size-4" /></button>
                  <button onClick={() => setZoom((z) => Math.min(2, z + 1))} disabled={zoom === 2} className="grid size-9 place-items-center rounded-full disabled:opacity-35" aria-label="Größere Vorschaubilder"><Plus className="size-4" /></button>
                </div>
              ) : null}
            </div>
          </header>

          {section !== 'map' && <Content section={section} arg={arg} />}
        </div>
        {section === 'map' && <div className="relative min-h-0 flex-1 overflow-hidden"><Suspense fallback={<div className="grid h-full place-items-center bg-[#020308] text-white"><Spinner /></div>}><Globe who={who} online={status.mapOnline !== false} /></Suspense></div>}
      </div>
      {viewer && (
        <Viewer items={viewer.items} index={viewer.index} onMore={viewer.more}
          onIndex={(i) => setViewer((v) => (i === null || !v ? null : { ...v, index: i }))}
          onItems={(items) => setViewer((v) => (v ? { ...v, items } : v))}
          onFavorite={(id, fav) => setFavs((f) => ({ ...f, [id]: fav }))} />
      )}
    </Library.Provider>
  )
}

function Content({ section, arg }: { section: Section; arg: string }) {
  const noPhotos = <Empty icon={<ImageOff className="size-6" />} title="Noch keine Fotos">Lade Fotos mit der Immich-App auf deinem Smartphone hoch – sie erscheinen hier automatisch.</Empty>
  switch (section) {
    case 'favorites':
      return <Timeline key="fav" filter={{ favorite: true }} empty={<Empty icon={<Heart className="size-6" />} title="Keine Favoriten">Markiere Fotos mit dem Herz in der Vollbildansicht.</Empty>} />
    case 'photos':
      return <Stream key="img" query={{ type: 'IMAGE' }} empty={noPhotos} />
    case 'videos':
      return <Stream key="vid" query={{ type: 'VIDEO' }} empty={<Empty icon={<Film className="size-6" />} title="Keine Videos" />} />
    case 'albums':
      return arg ? <><AlbumHeader id={arg} /><Timeline key={arg} filter={{ albumId: arg }} empty={<Empty title="Album ist leer" />} /></> : <Albums />
    case 'people':
      return arg ? <><PersonHeader id={arg} /><Timeline key={arg} filter={{ personId: arg }} empty={<Empty title="Keine Fotos" />} /></> : <People />
    case 'places':
      return arg ? <><h2 className="mb-5 text-2xl font-semibold tracking-tight">{arg}</h2><Stream key={arg} query={{ city: arg }} empty={<Empty title="Keine Fotos" />} /></> : <Places />
    case 'search':
      return <Stream key={'s' + arg} query={{ query: arg }} grouped={false}
        empty={<Empty icon={<Search className="size-6" />} title="Nichts gefunden">Die Suche versteht Beschreibungen wie „Sonnenuntergang am Meer“. Sie braucht das maschinelle Lernen von Immich und dessen Analyse deiner Fotos.</Empty>} />
    default:
      return <Timeline key="all" filter={{}} empty={noPhotos} />
  }
}

function SetupDialog({ open, status, owner, onClose, onDone }: { open: boolean; status: Status; owner: boolean; onClose: () => void; onDone: () => void }) {
  const [url, setUrl] = useState(status.url || '')
  const [key, setKey] = useState('')
  const [online, setOnline] = useState(status.mapOnline !== false)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (open) { setUrl(status.url || `http://${location.hostname}:2283`); setKey(''); setErr('') } }, [open, status.url])
  return (
    <Modal open={open} onClose={onClose} title={status.mode === 'personal' ? 'Mein Immich-Konto' : 'Immich verbinden'}>
      <form className="space-y-4" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try { await put('/photos/config', { url, apiKey: key }); onDone() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
      }}>
        <Input label="Immich-Serveradresse" value={url} onChange={(e) => setUrl(e.target.value)} hint="Bei der Immich-App auf diesem Server: http://127.0.0.1:2283" />
        <Input label="API-Schlüssel" type="password" value={key} onChange={(e) => setKey(e.target.value)} autoComplete="off"
          hint={status.authorized ? 'Leer lassen, um den gespeicherten Schlüssel zu behalten' : 'In Immich: Konto → Kontoeinstellungen → API-Schlüssel → Neuer Schlüssel (für die Weltkugel mit „map.read“)'} />
        <p className="text-xs text-muted">Der Schlüssel wird nur auf dem Server gespeichert und nie an den Browser übertragen.{status.mode === 'personal' ? ' Er gehört zu deinem aspectraOS-Konto; andere Benutzer sehen deine Fotos nicht.' : ' Diese Verbindung nutzen alle Benutzer.'}</p>
        {owner && status.authorized && (
          <div className="flex items-start justify-between gap-4 rounded-2xl bg-chip px-4 py-3">
            <div><div className="text-sm font-medium">Kartendetails aus dem Internet</div>
              <p className="mt-0.5 text-xs text-muted">Für die Weltkugel: Straßen und Satellitenbilder kommen von OpenFreeMap und der NASA. Der Server lädt sie; die Dienste erfahren den angesehenen Ausschnitt, aber keine Fotos. Ausgeschaltet bleibt der einfache Globus.</p></div>
            <Toggle checked={online} label="Kartendetails aus dem Internet" onChange={async (v) => { setOnline(v); try { await put('/photos/map', { online: v }) } catch (e) { setOnline(!v); setErr((e as Error).message) } }} />
          </div>
        )}
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-between gap-2">
          {status.authorized ? <Button type="button" variant="ghost" className="text-red-500" onClick={async () => { await del('/photos/config'); onDone() }}>Trennen</Button> : <span />}
          <div className="flex gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" loading={busy} disabled={!url || (!key && !status.authorized)}>Speichern</Button></div>
        </div>
      </form>
    </Modal>
  )
}
