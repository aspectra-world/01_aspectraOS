// The globe: every photo where it was taken. From afar a slowly turning planet,
// close up a street map; photos that are near each other form a pile.
import { Globe2, Minus, Plus } from 'lucide-react'
import { addProtocol, type GeoJSONSource, Map as GlMap, Marker, AttributionControl, setWorkerUrl } from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import './globe.css'
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url'
import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { cx, Empty, ErrorNote, Spinner } from '../../components/ui'
import { get } from '../../lib/api'
import { LOC } from '../../lib/i18n'
import { getPrefs, motionAllowed } from '../../lib/prefs'
import { Library } from './Grid'
import { type Item, media } from './lib'
import { globeStyle } from './mapStyle'
import { planet } from './planet'

type Photo = { id: string; lat: number; lon: number; city?: string; country?: string }
type Answer = { photos: Photo[]; online: boolean }

const LAST = 17 // from here on a pile is one spot: a click opens its photos

const demo = (globalThis as { __demoEarth?: Record<string, string> }).__demoEarth
if (demo) {
  addProtocol('demo-earth', async (p) => {
    const u = demo[p.url.slice('demo-earth://'.length)]
    if (!u) throw new Error('404')
    return { data: await (await fetch(u)).arrayBuffer() }
  })
}
setWorkerUrl(new URL(workerUrl, document.baseURI).href)

const item = (p: Photo): Item => ({ id: p.id, video: false, ratio: 1, thumbhash: null, takenAt: '', favorite: false, duration: null, liveVideoId: null, city: p.city ?? null, country: p.country ?? null })

/** Where most photos are: the globe turns there first. */
function busiest(photos: Photo[]): [number, number] {
  const cells = new Map<string, Photo[]>()
  for (const p of photos) {
    const k = `${Math.round(p.lat / 8)},${Math.round(p.lon / 8)}`
    const c = cells.get(k)
    if (c) c.push(p); else cells.set(k, [p])
  }
  const best = [...cells.values()].sort((a, b) => b.length - a.length)[0]
  return [best.reduce((s, p) => s + p.lon, 0) / best.length, best.reduce((s, p) => s + p.lat, 0) / best.length]
}

function Stars() {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const c = ref.current!
    const draw = () => {
      const w = c.clientWidth, h = c.clientHeight, r = Math.min(2, devicePixelRatio)
      c.width = w * r; c.height = h * r
      const g = c.getContext('2d')!
      g.scale(r, r)
      let s = 7 // same sky every time
      const rnd = () => (s = (s * 16807) % 2147483647) / 2147483647
      for (let i = 0; i < (w * h) / 1500; i++) {
        g.globalAlpha = 0.14 + rnd() ** 4 * 0.8
        g.fillStyle = rnd() > 0.85 ? '#cfe0ff' : '#fff'
        g.beginPath(); g.arc(rnd() * w, rnd() * h, 0.34 + rnd() ** 6 * 0.75, 0, 7); g.fill()
      }
    }
    const o = new ResizeObserver(draw)
    o.observe(c)
    return () => o.disconnect()
  }, [])
  return <canvas ref={ref} className="absolute inset-0 size-full" aria-hidden />
}

export default function Globe() {
  const [data, setData] = useState<Answer | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => { get<Answer>('/photos/map').then(setData).catch((e) => setErr(e.message)) }, [])
  if (err) return <div className="p-6"><ErrorNote>{err}</ErrorNote></div>
  if (!data) return <div className="grid h-full place-items-center"><Spinner /></div>
  if (!data.photos.length) return <div className="p-6"><Empty icon={<Globe2 className="size-6" />} title="Noch keine Orte">Fotos erscheinen auf der Weltkugel, sobald sie GPS-Daten enthalten. Erlaube dazu der Kamera auf deinem Smartphone den Zugriff auf den Standort.</Empty></div>
  return <World data={data} />
}

function World({ data }: { data: Answer }) {
  const { open } = useContext(Library)
  const box = useRef<HTMLDivElement>(null)
  const map = useRef<GlMap | null>(null)
  const spin = useRef(true)
  const far = useRef({ lat: 0, zoom: 1.3 })
  const [view, setView] = useState<Photo[] | null>(null) // photos in the visible part; null = still far away
  const [close, setClose] = useState(false) // the planet reaches behind the heading
  const [down, setDown] = useState(false)
  const [broken, setBroken] = useState(false)
  const byId = useMemo(() => new Map(data.photos.map((p) => [p.id, p])), [data])
  const home = useMemo(() => busiest(data.photos), [data])
  const countries = useMemo(() => new Set(data.photos.map((p) => p.country).filter(Boolean)).size, [data])
  const openRef = useRef(open)
  openRef.current = open

  useEffect(() => {
    const calm = !motionAllowed(getPrefs())
    // the whole planet fills most of the window, whatever its size; the map draws it larger the further it is turned north or south
    const size = Math.log2((1.04 * Math.min(box.current!.clientWidth, box.current!.clientHeight - 40)) / 163)
    const farAt = (lat: number) => size + Math.log2(Math.cos((lat * Math.PI) / 180))
    const lat = Math.max(-35, Math.min(40, home[1] * 0.7)), lat0 = Math.max(-30, Math.min(35, home[1] * 0.5)), FAR = farAt(lat)
    far.current = { lat, zoom: FAR }
    let m: GlMap
    try {
      m = new GlMap({
        container: box.current!, style: globeStyle(location.origin, data.online && !demo, !!demo), center: [home[0] - 70, lat0], zoom: farAt(lat0) - 0.5,
        minZoom: size - 1.2, maxZoom: data.online && !demo ? 19 : 6, maxPitch: 70, attributionControl: false, fadeDuration: 200,
      })
    } catch { setBroken(true); return } // no WebGL
    map.current = m
    m.addControl(new AttributionControl({ compact: true }), 'bottom-right')
    m.touchZoomRotate.enable()

    const light = planet(!calm)
    const markers = new Map<string, Marker>()
    // towards the edge of the planet photos get smaller and fade, instead of sticking out into space
    const edge = () => {
      const e = light.eye, far = Math.hypot(...e), rim = 1 / far
      for (const x of markers.values()) {
        const p = x.getLngLat(), la = (p.lat * Math.PI) / 180, lo = (p.lng * Math.PI) / 180
        const c = (Math.sin(lo) * Math.cos(la) * e[0] + Math.sin(la) * e[1] + Math.cos(lo) * Math.cos(la) * e[2]) / far
        const t = Math.min(1, Math.max(0, (c - rim) / (1 - rim) / 0.34 - 0.08))
        const el = x.getElement(), v = m.getZoom() > 4 ? '1' : (t * t * (3 - 2 * t)).toFixed(2)
        if (el.dataset.near === v) continue
        el.dataset.near = v
        el.style.setProperty('--near', v)
        el.style.pointerEvents = +v < 0.3 ? 'none' : ''
      }
    }
    const refresh = () => {
      if (!m.getSource('photos')) return
      const keep = new Set<string>()
      for (const f of m.querySourceFeatures('photos')) {
        const p = f.properties as { cluster?: boolean; cluster_id?: number; point_count?: number; pid?: string; id?: string }
        const id = p.cluster ? p.pid! : p.id!
        const n = p.cluster ? p.point_count! : 1
        const key = p.cluster ? `c${p.cluster_id}` : id
        if (keep.has(key)) continue
        keep.add(key)
        if (markers.has(key)) continue
        const at = (f.geometry as unknown as { coordinates: [number, number] }).coordinates
        const el = document.createElement('button')
        el.className = cx('photo-pin', n > 1 && 'photo-pile')
        el.type = 'button'
        const where = byId.get(id)?.city
        el.setAttribute('aria-label', n > 1 ? `${n} Fotos${where ? ` bei ${where}` : ''}` : `Foto${where ? ` aus ${where}` : ''}`)
        const img = document.createElement('img')
        img.src = media('thumbnail', id); img.alt = ''; img.loading = 'lazy'; img.draggable = false
        const face = document.createElement('span')
        face.append(img)
        el.append(face)
        if (n > 1) {
          const b = document.createElement('b')
          b.textContent = n > 999 ? `${(n / 1000).toLocaleString(LOC, { maximumFractionDigits: 1 })}k` : String(n)
          face.append(b)
        }
        el.onclick = async (e) => {
          e.stopPropagation()
          spin.current = false
          if (n === 1) { openRef.current([item(byId.get(id)!)], 0); return }
          const src = m.getSource('photos') as GeoJSONSource
          const zoom = await src.getClusterExpansionZoom(p.cluster_id!).catch(() => m.getZoom() + 2)
          if (zoom > LAST || zoom > m.getMaxZoom()) {
            const leaves = await src.getClusterLeaves(p.cluster_id!, 1000, 0)
            openRef.current(leaves.map((l) => item(byId.get(l.properties!.id)!)), 0)
          } else m.flyTo({ center: at, zoom: Math.max(zoom + 0.4, m.getZoom() + 1.5), speed: 1.1, curve: 1.5, essential: !calm })
        }
        markers.set(key, new Marker({ element: el, opacityWhenCovered: '0' }).setLngLat(at).addTo(m))
      }
      for (const [k, x] of markers) if (!keep.has(k)) { x.remove(); markers.delete(k) }
      edge()
    }

    let due = 0
    const soon = () => { if (!due) due = window.setTimeout(() => { due = 0; refresh() }, 120) }
    const settled = () => {
      setClose(m.getZoom() > size + 0.5)
      if (m.getZoom() < 4) { setView(null); return }
      const b = m.getBounds(), c = m.getCenter()
      const d = (p: Photo) => (p.lat - c.lat) ** 2 + ((p.lon - c.lng) * Math.cos((c.lat * Math.PI) / 180)) ** 2
      setView(data.photos.filter((p) => b.contains([p.lon, p.lat])).sort((a, z) => d(a) - d(z)))
    }
    // shown once it is whole, not tile by tile; a slow map server must not hold it up
    let shown = false
    const show = () => {
      if (shown) return
      shown = true
      box.current?.style.setProperty('opacity', '1')
      if (calm) { spin.current = false; m.jumpTo({ center: [home[0] - 12, lat], zoom: FAR }) } else if (spin.current) m.easeTo({ center: [home[0] - 12, lat], zoom: FAR, duration: 3800, easing: (t) => 1 - (1 - t) ** 4 })
    }
    const late = window.setTimeout(show, 3000)
    m.on('load', () => { light.ready.catch(() => undefined).then(() => requestAnimationFrame(() => requestAnimationFrame(show))) })
    m.on('style.load', () => {
      m.addLayer(light, m.getLayer('sea') ? 'sea' : undefined)
      m.on('render', edge)
      m.addSource('photos', {
        type: 'geojson', cluster: true, clusterRadius: 58, clusterMaxZoom: LAST, maxzoom: LAST + 1,
        clusterProperties: { pid: [['coalesce', ['accumulated'], ['get', 'pid']], ['get', 'id']] },
        data: { type: 'FeatureCollection', features: data.photos.map((p) => ({ type: 'Feature', properties: { id: p.id }, geometry: { type: 'Point', coordinates: [p.lon, p.lat] } })) },
      })
      // markers read the source; it only loads for a layer that uses it
      m.addLayer({ id: 'photos', type: 'circle', source: 'photos', paint: { 'circle-radius': 1, 'circle-opacity': 0 } })
      m.on('data', (e) => { if ('sourceId' in e && e.sourceId === 'photos') soon() })
      m.on('move', soon)
      m.on('moveend', settled)
    })
    // the street map cannot be reached: keep showing the planet instead of an empty ground
    m.on('error', (e) => {
      if ((e as { sourceId?: string }).sourceId !== 'streets') return
      setDown(true)
      if (m.getLayer('earth')) { m.setLayerZoomRange('earth', 0, 24); m.setPaintProperty('earth', 'raster-opacity', 1) }
    })

    const stop = () => { spin.current = false }
    for (const ev of ['mousedown', 'touchstart', 'wheel', 'keydown'] as const) m.getCanvasContainer().addEventListener(ev, stop, { passive: true })
    let raf = 0, last = 0
    const turn = (t: number) => {
      raf = requestAnimationFrame(turn)
      const dt = Math.min(60, t - last)
      last = t
      if (!shown || !spin.current || calm || document.hidden || m.isMoving() || m.getZoom() > 3) return
      const c = m.getCenter()
      m.jumpTo({ center: [c.lng + dt * 0.0016, c.lat] })
    }
    raf = requestAnimationFrame(turn)
    return () => { shown = true; cancelAnimationFrame(raf); clearTimeout(due); clearTimeout(late); markers.forEach((x) => x.remove()); m.remove(); map.current = null }
  }, [data, byId, home])

  const reset = useCallback(() => {
    spin.current = true
    map.current?.flyTo({ center: [home[0] - 12, far.current.lat], zoom: far.current.zoom, pitch: 0, bearing: 0, speed: 1.4 })
  }, [home])
  const btn = 'grid size-10 place-items-center text-white/85 transition hover:bg-white/10 hover:text-white'
  const n = data.photos.length

  if (broken) return <div className="p-6"><ErrorNote>Die Weltkugel braucht WebGL. Dieser Browser oder dieses Gerät stellt es nicht bereit.</ErrorNote></div>
  return (
    <div className="relative size-full overflow-hidden bg-[#020308]">
      <Stars />
      <div ref={box} className="!absolute inset-0 opacity-0 transition-opacity duration-1000" role="application" aria-label="Weltkugel mit deinen Fotos" />
      <div className={cx('pointer-events-none absolute inset-x-0 top-0 h-28 bg-gradient-to-b from-black/70 to-transparent transition-opacity duration-500', !close && 'opacity-0')} />
      <div className="pointer-events-none absolute left-4 top-4 text-white drop-shadow sm:left-6">
        <h2 className="text-2xl font-semibold tracking-tight">Weltkugel</h2>
        <p className="mt-0.5 text-sm text-white/70"><span>{n === 1 ? '1 Foto' : `${n.toLocaleString(LOC)} Fotos`}</span>{countries > 0 && <span>{countries === 1 ? ' in einem Land' : ` in ${countries} Ländern`}</span>}</p>
        {down && <p className="mt-2 max-w-60 text-xs text-amber-200">Die Straßenkarte ist gerade nicht erreichbar.</p>}
      </div>
      <div className="absolute right-4 top-4 flex flex-col divide-y divide-white/10 overflow-hidden rounded-full border border-white/12 bg-black/35 shadow-lg shadow-black/30 backdrop-blur-xl">
        <button className={btn} onClick={() => { spin.current = false; map.current?.zoomIn() }} aria-label="Näher"><Plus className="size-4" /></button>
        <button className={btn} onClick={() => map.current?.zoomOut()} aria-label="Weiter weg"><Minus className="size-4" /></button>
        <button className={btn} onClick={reset} aria-label="Ganze Erde zeigen" title="Ganze Erde zeigen"><Globe2 className="size-4" /></button>
      </div>
      {view && view.length > 0 && (
        <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/80 to-transparent pb-30 pt-10 md:pb-9">
          <p className="mb-2 px-4 text-xs text-white/75 sm:px-6">{view.length === 1 ? '1 Foto in diesem Ausschnitt' : `${view.length.toLocaleString(LOC)} Fotos in diesem Ausschnitt`}</p>
          <div className="scroll-thin flex gap-1.5 overflow-x-auto px-4 pb-1 sm:px-6">
            {view.slice(0, 60).map((p, i) => (
              <button key={p.id} onClick={() => open(view.slice(0, 1000).map(item), i)} className="size-16 shrink-0 overflow-hidden rounded-xl bg-white/10 outline-offset-2" aria-label={p.city ? `Foto aus ${p.city}` : 'Foto öffnen'}>
                <img src={media('thumbnail', p.id)} alt="" loading="lazy" draggable={false} className="size-full object-cover" />
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
