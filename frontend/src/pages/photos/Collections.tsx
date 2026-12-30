// Albums, people and places overviews.
import { Album as AlbumIcon, ChevronRight, Globe2, ImageOff, MapPin, Users } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { cx, Empty, ErrorNote, Spinner } from '../../components/ui'
import { get } from '../../lib/api'
import { navigate } from '../../lib/router'
import { type Album, localDate, media, type Person } from './lib'
import { LOC } from '../../lib/i18n'

function useLoad<T>(path: string) {
  const [data, setData] = useState<T | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => { get<T>(path).then(setData).catch((e) => setErr(e.message)) }, [path])
  return { data, err }
}

const Loading = () => <div className="grid h-60 place-items-center"><Spinner /></div>

export function Albums() {
  const { data, err } = useLoad<Album[]>('/photos/albums')
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <Loading />
  if (data.length === 0) return <Empty icon={<AlbumIcon className="size-6" />} title="Noch keine Alben">Alben legst du in der Immich-App an, sie erscheinen dann hier.</Empty>
  const sorted = [...data].sort((a, b) => (b.endDate ?? '').localeCompare(a.endDate ?? ''))
  return (
    <div className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
      {sorted.map((al) => (
        <button key={al.id} onClick={() => navigate(`/photos/albums/${al.id}`)} className="group text-left">
          <div className="aspect-square overflow-hidden rounded-2xl bg-chip shadow-sm">
            {al.albumThumbnailAssetId
              ? <img src={media('thumbnail', al.albumThumbnailAssetId)} alt="" loading="lazy" className="size-full object-cover transition duration-300 group-hover:scale-[1.04]" />
              : <div className="grid size-full place-items-center text-muted"><ImageOff /></div>}
          </div>
          <div className="mt-2 truncate text-sm font-medium">{al.albumName || 'Ohne Titel'}</div>
          <div className="truncate text-xs text-muted">{al.assetCount} {al.assetCount === 1 ? 'Objekt' : 'Objekte'}{al.endDate && ` · ${localDate(al.endDate).getFullYear()}`}</div>
        </button>
      ))}
    </div>
  )
}

export function AlbumHeader({ id }: { id: string }) {
  const { data } = useLoad<Album>(`/photos/albums/${id}`)
  if (!data) return <div className="h-14" />
  const range = data.startDate && data.endDate
    ? [data.startDate, data.endDate].map((d) => localDate(d).toLocaleDateString(LOC, { day: 'numeric', month: 'short', year: 'numeric' }))
    : []
  return (
    <div className="mb-5">
      <h2 className="text-2xl font-semibold tracking-tight">{data.albumName || 'Ohne Titel'}</h2>
      <p className="text-sm text-muted">{data.assetCount} Objekte{range.length ? ` · ${range[0] === range[1] ? range[0] : `${range[0]} – ${range[1]}`}` : ''}</p>
    </div>
  )
}

export function People() {
  const { data, err } = useLoad<{ people: Person[] }>('/photos/people')
  const [all, setAll] = useState(false)
  const people = useMemo(() => (data?.people ?? []).filter((p) => !p.isHidden), [data])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <Loading />
  if (people.length === 0) return <Empty icon={<Users className="size-6" />} title="Noch keine Personen erkannt">Immich erkennt Gesichter im Hintergrund, sobald das maschinelle Lernen läuft. In Immich unter Administration → Aufträge kannst du die Gesichtserkennung für bestehende Fotos starten.</Empty>
  const named = people.filter((p) => p.name)
  const unnamed = people.filter((p) => !p.name)
  const shown = all ? unnamed : unnamed.slice(0, 24)
  return (
    <div className="space-y-8">
      {named.length > 0 && <PeopleGrid people={named} large />}
      {unnamed.length > 0 && (
        <section>
          <h3 className="mb-3 text-sm font-semibold text-muted">Ohne Namen <span className="font-normal">· Namen vergibst du in Immich</span></h3>
          <PeopleGrid people={shown} />
          {!all && unnamed.length > shown.length && <button onClick={() => setAll(true)} className="mt-4 text-sm text-[var(--color-accent)] hover:underline">Alle {unnamed.length} anzeigen</button>}
        </section>
      )}
    </div>
  )
}

function PeopleGrid({ people, large }: { people: Person[]; large?: boolean }) {
  return (
    <div className={cx('grid gap-x-4 gap-y-5', large ? 'grid-cols-3 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-7' : 'grid-cols-4 sm:grid-cols-6 md:grid-cols-8 lg:grid-cols-10')}>
      {people.map((p) => (
        <button key={p.id} onClick={() => navigate(`/photos/people/${p.id}`)} className="group flex min-w-0 flex-col items-center gap-2">
          <img src={media('person', p.id)} alt="" loading="lazy"
            className="aspect-square w-full rounded-full bg-chip object-cover shadow-sm ring-2 ring-transparent transition group-hover:scale-[1.04] group-hover:ring-[var(--color-accent)]" />
          {large && <span className="max-w-full truncate text-sm font-medium">{p.name}</span>}
        </button>
      ))}
    </div>
  )
}

export function PersonHeader({ id }: { id: string }) {
  const { data } = useLoad<{ people: Person[] }>('/photos/people')
  const { data: stats } = useLoad<{ assets: number }>(`/photos/people/${id}/statistics`)
  const p = data?.people.find((x) => x.id === id)
  return (
    <div className="mb-5 flex items-center gap-4">
      <img src={media('person', id)} alt="" className="size-16 rounded-full bg-chip object-cover shadow" />
      <div>
        <h2 className="text-2xl font-semibold tracking-tight">{p?.name || 'Unbenannte Person'}</h2>
        <p className="text-sm text-muted">{stats ? `${stats.assets} Fotos und Videos` : ' '}</p>
      </div>
    </div>
  )
}

type CityAsset = { id: string; exifInfo?: { city?: string | null; state?: string | null; country?: string | null } | null }

export function Places() {
  const { data, err } = useLoad<CityAsset[]>('/photos/cities')
  // Immich also lists assets without a resolved city here – keep only real places, grouped by country
  const groups = useMemo(() => {
    const m = new Map<string, CityAsset[]>()
    for (const a of data ?? []) {
      if (!a.exifInfo?.city) continue
      const c = a.exifInfo.country || 'Unbekanntes Land'
      m.set(c, [...(m.get(c) ?? []), a])
    }
    return [...m.entries()].sort((a, b) => b[1].length - a[1].length)
  }, [data])
  if (err) return <ErrorNote>{err}</ErrorNote>
  if (!data) return <Loading />
  if (groups.length === 0) return <Empty icon={<MapPin className="size-6" />} title="Keine Orte">Orte erscheinen, wenn Fotos GPS-Daten enthalten. Die Ortsbestimmung übernimmt Immich automatisch.</Empty>
  return (
    <div className="space-y-8">
      <button onClick={() => navigate('/photos/map')} className="flex w-full items-center gap-4 rounded-2xl border border-line bg-chip px-4 py-3.5 text-left transition hover:border-[var(--color-accent)]">
        <Globe2 className="size-6 shrink-0 text-[var(--color-accent)]" strokeWidth={1.7} />
        <span className="min-w-0 flex-1"><span className="block font-medium">Auf der Weltkugel ansehen</span><span className="block text-sm text-muted">Alle Fotos dort, wo sie entstanden sind</span></span>
        <ChevronRight className="size-4 shrink-0 text-muted" />
      </button>
      {groups.map(([country, cities]) => (
        <section key={country}>
          <h3 className="mb-3 text-[17px] font-semibold tracking-tight">{country}</h3>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
            {cities.map((p) => (
              <button key={p.id} onClick={() => navigate(`/photos/places/${encodeURIComponent(p.exifInfo!.city!)}`)}
                className="group relative aspect-[4/3] overflow-hidden rounded-2xl bg-chip text-left shadow-sm">
                <img src={media('thumbnail', p.id)} alt="" loading="lazy" className="size-full object-cover transition duration-300 group-hover:scale-[1.04]" />
                <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/75 to-transparent p-3 pt-8 text-white">
                  <div className="truncate text-sm font-semibold">{p.exifInfo!.city}</div>
                  {p.exifInfo?.state && <div className="truncate text-xs text-white/70">{p.exifInfo.state}</div>}
                </div>
              </button>
            ))}
          </div>
        </section>
      ))}
    </div>
  )
}
