// Fullscreen viewer: image/video, filmstrip, info panel, favourite, download, Live Photo, zoom.
import { AnimatePresence, motion } from 'framer-motion'
import { Camera, ChevronLeft, ChevronRight, Download, FileImage, Heart, ImageOff, Info, MapPin, Users, X } from 'lucide-react'
import { useCallback, useContext, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { cx } from '../../components/ui'
import { bytes } from '../../lib/format'
import { toast } from '../../lib/live'
import { navigate } from '../../lib/router'
import { Library } from './Grid'
import { type Detail, hashURL, type Item, loadDetail, localDate, media, setFavorite } from './lib'
import { LOC } from '../../lib/i18n'

type Props = {
  items: Item[]
  index: number
  onIndex: (i: number | null) => void
  onMore?: () => Promise<Item[] | null>
  onItems: (items: Item[]) => void
  onFavorite: (id: string, fav: boolean) => void
}

// Rendered into <body>: the app sheet is a transformed, clipped container that
// would otherwise trap this fullscreen view inside itself.
export function Viewer(p: Props) {
  return createPortal(<AnimatePresence>{p.items[p.index] && <ViewerInner key="v" {...p} />}</AnimatePresence>, document.body)
}

function known(a: Item, d: Detail | null): Item {
  if (a.takenAt || d?.id !== a.id) return a
  return { ...a, video: d.type === 'VIDEO', takenAt: d.localDateTime ?? d.fileCreatedAt, favorite: d.isFavorite, liveVideoId: d.livePhotoVideoId ?? null, city: d.exifInfo?.city ?? a.city }
}

function ViewerInner({ items, index, onIndex, onMore, onItems, onFavorite }: Props) {
  const { favs } = useContext(Library)
  const [detail, setDetail] = useState<Detail | null>(null)
  // photos opened from the globe come with nothing but their id: the rest is in the details
  const a = known(items[index], detail)
  const [info, setInfo] = useState(() => window.innerWidth >= 1100 && localStorage.getItem('aspectra-photos-info') === '1')
  const [zoom, setZoom] = useState<{ s: number; x: number; y: number }>({ s: 1, x: 0, y: 0 })
  const [live, setLive] = useState(false)
  const [failed, setFailed] = useState(false)
  const [menu, setMenu] = useState(false)
  const fav = favs[a.id] ?? a.favorite
  const close = useCallback(() => onIndex(null), [onIndex])

  const go = useCallback(async (d: 1 | -1) => {
    const n = index + d
    if (n < 0) return
    if (n < items.length) return onIndex(n)
    const more = await onMore?.()
    if (more && n < more.length) { onItems(more); onIndex(n) }
  }, [index, items.length, onIndex, onMore, onItems])

  useEffect(() => {
    setDetail(null); setZoom({ s: 1, x: 0, y: 0 }); setFailed(false); setLive(false); setMenu(false)
    let gone = false
    loadDetail(a.id).then((d) => { if (!gone) setDetail(d) }).catch(() => {})
    // prefetch neighbours
    for (const n of [items[index + 1], items[index - 1]]) if (n && !n.video) new Image().src = media('preview', n.id)
    return () => { gone = true }
  }, [a.id]) // eslint-disable-line

  useEffect(() => {
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => { document.body.style.overflow = prev }
  }, [])

  const toggleFav = async () => {
    onFavorite(a.id, !fav)
    try { await setFavorite(a.id, !fav) } catch (e) { onFavorite(a.id, fav); toast('error', 'Favorit', (e as Error).message) }
  }

  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { if (zoom.s > 1) setZoom({ s: 1, x: 0, y: 0 }); else close() }
      else if (e.key === 'ArrowRight') go(1)
      else if (e.key === 'ArrowLeft') go(-1)
      else if (e.key === 'i') setInfo((v) => !v)
      else if (e.key === 'f') toggleFav()
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }) // re-bound every render on purpose: closures stay current

  useEffect(() => { localStorage.setItem('aspectra-photos-info', info ? '1' : '0') }, [info])

  const date = localDate(a.takenAt)
  const zoomAt = (e: React.MouseEvent) => {
    if (a.video) return
    if (zoom.s > 1) return setZoom({ s: 1, x: 0, y: 0 })
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
    const cx0 = e.clientX - r.left - r.width / 2, cy0 = e.clientY - r.top - r.height / 2
    setZoom({ s: 2.5, x: -cx0 * 1.5, y: -cy0 * 1.5 })
  }

  return (
    <motion.div role="dialog" aria-modal="true" aria-label="Fotoansicht" className="fixed inset-0 z-[85] flex bg-black text-white"
      initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.18 }}>
      <div className="relative flex min-w-0 flex-1 flex-col">
        {/* top bar */}
        <div className="absolute inset-x-0 top-0 z-20 flex items-center gap-2 bg-gradient-to-b from-black/70 to-transparent p-3 pb-8 sm:p-4 sm:pb-10">
          <IconBtn label="Schließen (Esc)" onClick={close}><X className="size-5" /></IconBtn>
          <div className="min-w-0 flex-1 px-1">
            <div className="truncate text-sm font-semibold">{date.toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })}</div>
            <div className="truncate text-xs text-white/60">{date.toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })}{a.city && ` · ${a.city}`}</div>
          </div>
          {a.liveVideoId && !a.video && (
            <button onMouseEnter={() => setLive(true)} onMouseLeave={() => setLive(false)} onClick={() => setLive((v) => !v)}
              className={cx('h-9 rounded-full px-3 text-[11px] font-semibold tracking-wide transition', live ? 'bg-white text-black' : 'bg-white/12 hover:bg-white/20')}>LIVE</button>
          )}
          <IconBtn label={fav ? 'Aus Favoriten entfernen (F)' : 'Zu Favoriten (F)'} onClick={toggleFav}>
            <Heart className={cx('size-[18px]', fav && 'fill-white')} />
          </IconBtn>
          <div className="relative">
            <IconBtn label="Herunterladen" onClick={() => setMenu((v) => !v)}><Download className="size-[18px]" /></IconBtn>
            {menu && (
              <div className="absolute right-0 top-11 w-56 overflow-hidden rounded-xl bg-zinc-900/95 py-1 text-sm shadow-2xl ring-1 ring-white/10 backdrop-blur">
                {!a.video && <a className="block px-3 py-2 hover:bg-white/10" href={media('fullsize', a.id, true)} onClick={() => setMenu(false)}>Als JPEG<span className="block text-xs text-white/50">überall lesbar, volle Auflösung</span></a>}
                <a className="block px-3 py-2 hover:bg-white/10" href={media('original', a.id, true)} onClick={() => setMenu(false)}>Original
                  <span className="block truncate text-xs text-white/50">{detail?.originalFileName ?? 'unverändert, z. B. HEIC'}</span></a>
              </div>
            )}
          </div>
          <IconBtn label="Informationen (I)" active={info} onClick={() => setInfo((v) => !v)}><Info className="size-[18px]" /></IconBtn>
        </div>

        {/* stage */}
        <div className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden"
          onClick={(e) => { if (e.target === e.currentTarget) close() }}>
          {index > 0 && <NavBtn side="left" onClick={() => go(-1)} />}
          <AnimatePresence initial={false} mode="popLayout">
            <motion.div key={a.id} className="relative flex size-full items-center justify-center px-2 pt-16 pb-2 sm:px-16"
              initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.15 }}
              drag={zoom.s === 1 ? 'x' : false} dragConstraints={{ left: 0, right: 0 }} dragElastic={0.25}
              onDragEnd={(_, i) => { if (i.offset.x < -70) go(1); else if (i.offset.x > 70) go(-1) }}
              onClick={(e) => { if (e.target === e.currentTarget) close() }}>
              {a.video ? (
                <video src={media('video', a.id)} poster={media('preview', a.id)} controls autoPlay playsInline onError={() => setFailed(true)}
                  className="max-h-full max-w-full rounded-md" />
              ) : (
                <div className="relative max-h-full max-w-full" style={{ aspectRatio: String(a.ratio), height: '100%' }} onDoubleClick={zoomAt}>
                  <img src={hashURL(a.thumbhash) ?? media('thumbnail', a.id)} alt="" aria-hidden className="absolute inset-0 size-full object-contain blur-[2px]" />
                  <img src={media('thumbnail', a.id)} alt="" aria-hidden className="absolute inset-0 size-full object-contain" />
                  <motion.img src={zoom.s > 1 ? media('fullsize', a.id) : media('preview', a.id)} alt={detail?.originalFileName ?? ''} draggable={false}
                    onError={() => setFailed(true)} animate={{ scale: zoom.s, x: zoom.x, y: zoom.y }} transition={{ type: 'spring', stiffness: 300, damping: 32 }}
                    drag={zoom.s > 1} dragMomentum={false}
                    className={cx('relative size-full object-contain', zoom.s > 1 ? 'cursor-grab active:cursor-grabbing' : 'cursor-zoom-in')} />
                  {live && a.liveVideoId && (
                    <video src={media('video', a.liveVideoId)} autoPlay muted playsInline onEnded={() => setLive(false)} className="absolute inset-0 size-full object-contain" />
                  )}
                </div>
              )}
              {failed && (
                <div className="pointer-events-none absolute inset-0 grid place-items-center text-sm text-white/70">
                  <div className="flex flex-col items-center gap-2 rounded-2xl bg-black/60 px-5 py-4"><ImageOff className="size-7" />Vorschau ist in Immich noch nicht fertig</div>
                </div>
              )}
            </motion.div>
          </AnimatePresence>
          {index < items.length - 1 || onMore ? <NavBtn side="right" onClick={() => go(1)} /> : null}
        </div>

        <Filmstrip items={items} index={index} onIndex={onIndex} />
      </div>

      <AnimatePresence>
        {info && (
          <motion.aside initial={{ x: 40, opacity: 0 }} animate={{ x: 0, opacity: 1 }} exit={{ x: 40, opacity: 0 }} transition={{ duration: 0.2 }}
            className="absolute inset-x-0 bottom-0 z-30 max-h-[60vh] overflow-y-auto rounded-t-3xl bg-zinc-950/95 p-5 ring-1 ring-white/10 backdrop-blur scroll-thin md:static md:max-h-none md:w-80 md:shrink-0 md:rounded-none md:border-l md:border-white/10 md:ring-0">
            <InfoPanel item={a} detail={detail} onClose={() => setInfo(false)} onPerson={(id) => { close(); navigate(`/photos/people/${id}`) }} />
          </motion.aside>
        )}
      </AnimatePresence>
    </motion.div>
  )
}

function IconBtn({ label, onClick, active, children }: { label: string; onClick: () => void; active?: boolean; children: React.ReactNode }) {
  return (
    <button onClick={onClick} aria-label={label} title={label}
      className={cx('grid size-9 shrink-0 place-items-center rounded-full transition', active ? 'bg-white text-black' : 'bg-white/12 hover:bg-white/20')}>{children}</button>
  )
}

function NavBtn({ side, onClick }: { side: 'left' | 'right'; onClick: () => void }) {
  return (
    <button onClick={onClick} aria-label={side === 'left' ? 'Vorheriges' : 'Nächstes'}
      className={cx('absolute z-10 hidden size-11 place-items-center rounded-full bg-white/10 transition hover:bg-white/20 sm:grid', side === 'left' ? 'left-3' : 'right-3')}>
      {side === 'left' ? <ChevronLeft /> : <ChevronRight />}
    </button>
  )
}

function Filmstrip({ items, index, onIndex }: { items: Item[]; index: number; onIndex: (i: number) => void }) {
  const ref = useRef<HTMLDivElement>(null)
  const from = Math.max(0, index - 25), to = Math.min(items.length, index + 26)
  useEffect(() => {
    ref.current?.querySelector<HTMLElement>('[data-current]')?.scrollIntoView({ inline: 'center', block: 'nearest', behavior: 'smooth' })
  }, [index])
  return (
    <div ref={ref} className="hidden shrink-0 gap-1 overflow-x-auto px-4 pb-3 pt-1 scroll-thin sm:flex">
      <div className="mx-auto flex gap-1">
        {items.slice(from, to).map((it, i) => {
          const n = from + i
          return (
            <button key={it.id} data-current={n === index ? '' : undefined} onClick={() => onIndex(n)}
              className={cx('h-12 shrink-0 overflow-hidden rounded-md bg-white/10 bg-cover transition', n === index ? 'w-16 opacity-100 ring-2 ring-white' : 'w-9 opacity-55 hover:opacity-90')}
              style={{ backgroundImage: hashURL(it.thumbhash) ? `url(${hashURL(it.thumbhash)})` : undefined }}>
              <img src={media('thumbnail', it.id)} alt="" loading="lazy" className="size-full object-cover" />
            </button>
          )
        })}
      </div>
    </div>
  )
}

function InfoPanel({ item, detail, onClose, onPerson }: { item: Item; detail: Detail | null; onClose: () => void; onPerson: (id: string) => void }) {
  const e = detail?.exifInfo ?? undefined
  const date = localDate(detail?.localDateTime ?? item.takenAt)
  const w = e?.exifImageWidth ?? detail?.width, h = e?.exifImageHeight ?? detail?.height
  const mp = w && h ? (w * h) / 1e6 : 0
  const settings = [e?.fNumber && `ƒ/${e.fNumber}`, e?.exposureTime && `${e.exposureTime} s`, e?.focalLength && `${Math.round(e.focalLength)} mm`, e?.iso && `ISO ${e.iso}`].filter(Boolean)
  const place = [e?.city, e?.state, e?.country].filter(Boolean).join(', ')
  const people = (detail?.people ?? []).filter((p) => !p.isHidden)
  return (
    <div className="space-y-5 text-sm">
      <div className="flex items-center justify-between">
        <h2 className="text-base font-semibold">Informationen</h2>
        <button onClick={onClose} className="grid size-8 place-items-center rounded-full hover:bg-white/10" aria-label="Informationen schließen"><X className="size-4" /></button>
      </div>
      {e?.description && <p className="text-white/85">{e.description}</p>}
      <div>
        <div className="font-medium">{date.toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })}</div>
        <div className="text-white/55">{date.toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' })} Uhr</div>
      </div>
      <Section icon={<FileImage className="size-4" />} title={detail?.originalFileName ?? '…'}>
        {[mp ? `${mp.toFixed(1)} MP` : '', w && h ? `${w} × ${h}` : '', e?.fileSizeInByte ? bytes(e.fileSizeInByte) : '', detail?.originalMimeType?.split('/')[1]?.toUpperCase() ?? '']
          .filter(Boolean).join(' · ')}
      </Section>
      {(e?.make || e?.model) && (
        <Section icon={<Camera className="size-4" />} title={[e?.make, e?.model].filter(Boolean).join(' ')}>
          {e?.lensModel && <div>{e.lensModel}</div>}
          {settings.length > 0 && <div className="mt-1 flex flex-wrap gap-1.5">{settings.map((s) => <span key={s as string} className="rounded-md bg-white/10 px-1.5 py-0.5 text-xs">{s}</span>)}</div>}
        </Section>
      )}
      {place && <Section icon={<MapPin className="size-4" />} title={place} />}
      {people.length > 0 && (
        <Section icon={<Users className="size-4" />} title="Personen">
          <div className="mt-2 flex flex-wrap gap-2">
            {people.map((p) => (
              <button key={p.id} onClick={() => onPerson(p.id)} className="flex items-center gap-2 rounded-full bg-white/10 py-1 pl-1 pr-3 text-xs hover:bg-white/20">
                <img src={media('person', p.id)} alt="" className="size-6 rounded-full object-cover" />{p.name || 'Unbenannt'}
              </button>
            ))}
          </div>
        </Section>
      )}
      {!detail && <div className="text-white/50">Lädt …</div>}
    </div>
  )
}

function Section({ icon, title, children }: { icon: React.ReactNode; title: string; children?: React.ReactNode }) {
  return (
    <div className="flex gap-3">
      <div className="mt-0.5 text-white/50">{icon}</div>
      <div className="min-w-0 flex-1"><div className="break-words font-medium">{title}</div>{children && <div className="text-white/55">{children}</div>}</div>
    </div>
  )
}
