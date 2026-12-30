// Shared types, data access and layout helpers for aspectra Photos.
import { thumbHashToDataURL } from 'thumbhash'
import { apiSrc, get, post, put } from '../../lib/api'
import { LOC } from '../../lib/i18n'

export type Status = { configured: boolean; reachable: boolean; authorized: boolean; url: string; version: string; user: string; immichInstalled: boolean; error?: string; mode?: 'shared' | 'personal'; mapOnline?: boolean }

/** One photo or video as the grid and the viewer use it (normalised from Immich). */
export type Item = {
  id: string
  video: boolean
  ratio: number // width / height, already rotated
  thumbhash: string | null
  takenAt: string // local wall-clock time, ISO without zone
  favorite: boolean
  duration: string | number | null
  liveVideoId: string | null
  city: string | null
  country: string | null
}

export type Album = { id: string; albumName: string; assetCount: number; albumThumbnailAssetId: string | null; startDate?: string; endDate?: string }
export type Person = { id: string; name: string; isHidden: boolean; isFavorite?: boolean }
export type Bucket = { timeBucket: string; count: number }

export type Detail = {
  id: string; type: 'IMAGE' | 'VIDEO'; originalFileName: string; originalMimeType?: string; fileCreatedAt: string; localDateTime?: string
  width?: number; height?: number; isFavorite: boolean; livePhotoVideoId?: string | null
  people?: { id: string; name: string; isHidden?: boolean }[]
  exifInfo?: {
    make?: string | null; model?: string | null; lensModel?: string | null; fNumber?: number | null; exposureTime?: string | null; iso?: number | null
    focalLength?: number | null; exifImageWidth?: number | null; exifImageHeight?: number | null; fileSizeInByte?: number | null
    city?: string | null; state?: string | null; country?: string | null; description?: string | null
  } | null
}

// ---------- media URLs ----------

export const media = (kind: 'thumbnail' | 'preview' | 'fullsize' | 'original' | 'video' | 'person', id: string, download = false) =>
  apiSrc(`/photos/media/${kind}/${id}${download ? '?download=1' : ''}`)

const hashCache = new Map<string, string>()
/** Blurred colour preview from Immich's thumbhash (shown until the real thumbnail loaded). */
export function hashURL(h: string | null): string | undefined {
  if (!h) return undefined
  let u = hashCache.get(h)
  if (!u) {
    try {
      u = thumbHashToDataURL(Uint8Array.from(atob(h), (c) => c.charCodeAt(0)))
    } catch {
      return undefined
    }
    hashCache.set(h, u)
  }
  return u
}

// ---------- formatting ----------

// Immich ≥ 3 sends the duration in milliseconds (4000), older versions as
// "HH:MM:SS.ffffff". Anything else shows nothing instead of breaking the page.
export function fmtDuration(d: unknown): string {
  let sec: number
  if (typeof d === 'number') sec = d / 1000
  else if (typeof d === 'string' && d.includes(':')) sec = d.split(':').reduce((acc, x) => acc * 60 + (parseFloat(x) || 0), 0)
  else return ''
  if (!Number.isFinite(sec) || sec < 0) return ''
  sec = Math.round(sec)
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), ss = String(sec % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`
}

/** Immich local times come without zone ("2026-11-20T10:00:00") – read them as wall-clock time. */
export function localDate(s: string): Date {
  const m = s.match(/^(\d{4})-(\d{2})-(\d{2})(?:T(\d{2}):(\d{2}):?(\d{2})?)?/)
  if (!m) return new Date(s)
  return new Date(+m[1], +m[2] - 1, +m[3], +(m[4] ?? 0), +(m[5] ?? 0), +(m[6] ?? 0))
}

export const monthLabel = (s: string) => localDate(s).toLocaleDateString(LOC, { month: 'long', year: 'numeric' })
export const dayLabel = (s: string) => {
  const d = localDate(s), now = new Date()
  const sameYear = d.getFullYear() === now.getFullYear()
  return d.toLocaleDateString(LOC, { weekday: 'short', day: 'numeric', month: 'long', ...(sameYear ? {} : { year: 'numeric' }) })
}
export const dayKey = (s: string) => s.slice(0, 10)

// ---------- normalising Immich responses ----------

type SearchAsset = {
  id: string; type: 'IMAGE' | 'VIDEO'; fileCreatedAt: string; localDateTime?: string; isFavorite: boolean; duration?: string | number | null
  width?: number | null; height?: number | null; thumbhash?: string | null; livePhotoVideoId?: string | null
  exifInfo?: { exifImageWidth?: number | null; exifImageHeight?: number | null; orientation?: string | null; city?: string | null; country?: string | null } | null
}

function ratioOf(a: SearchAsset): number {
  let w = a.width ?? 0, h = a.height ?? 0
  if (!w || !h) {
    w = a.exifInfo?.exifImageWidth ?? 0
    h = a.exifInfo?.exifImageHeight ?? 0
    if (['5', '6', '7', '8'].includes(a.exifInfo?.orientation ?? '')) [w, h] = [h, w]
  }
  return w && h ? w / h : 1
}

export function fromSearch(a: SearchAsset): Item {
  return {
    id: a.id, video: a.type === 'VIDEO', ratio: ratioOf(a), thumbhash: a.thumbhash ?? null, takenAt: a.localDateTime ?? a.fileCreatedAt,
    favorite: a.isFavorite, duration: a.duration ?? null, liveVideoId: a.livePhotoVideoId ?? null,
    city: a.exifInfo?.city ?? null, country: a.exifInfo?.country ?? null,
  }
}

/** Buckets carry UTC times plus the offset of where the photo was taken → local wall-clock time. */
function shiftHours(utc: string, h: number): string {
  if (!h) return utc
  const t = Date.parse(/[zZ]|[+-]\d\d:?\d\d$/.test(utc) ? utc : utc + 'Z')
  if (Number.isNaN(t)) return utc
  return new Date(t + h * 3600e3).toISOString().slice(0, 19)
}

/** Immich timeline buckets are column-oriented: one array per field. */
type BucketColumns = {
  id: string[]; isImage: boolean[]; ratio: number[]; thumbhash: (string | null)[]; fileCreatedAt: string[]; isFavorite: boolean[]
  localOffsetHours?: (number | null)[]; duration?: (string | number | null)[]; livePhotoVideoId?: (string | null)[]; city?: (string | null)[]; country?: (string | null)[]
}

export function fromBucket(b: BucketColumns): Item[] {
  return (b.id ?? []).map((id, i) => ({
    id, video: !b.isImage[i], ratio: b.ratio?.[i] || 1, thumbhash: b.thumbhash?.[i] ?? null, takenAt: shiftHours(b.fileCreatedAt[i], b.localOffsetHours?.[i] ?? 0),
    favorite: !!b.isFavorite?.[i], duration: b.duration?.[i] ?? null, liveVideoId: b.livePhotoVideoId?.[i] ?? null,
    city: b.city?.[i] ?? null, country: b.country?.[i] ?? null,
  }))
}

// ---------- API ----------

export type TimelineFilter = { albumId?: string; personId?: string; favorite?: boolean }

const filterQS = (f: TimelineFilter) => {
  const q = new URLSearchParams()
  if (f.albumId) q.set('albumId', f.albumId)
  if (f.personId) q.set('personId', f.personId)
  if (f.favorite) q.set('favorite', '1')
  return q
}

export const loadBuckets = (f: TimelineFilter) => get<Bucket[]>(`/photos/timeline/buckets?${filterQS(f)}`)
export const loadBucket = (f: TimelineFilter, b: string) => {
  const q = filterQS(f)
  q.set('timeBucket', b)
  return get<BucketColumns>(`/photos/timeline/bucket?${q}`).then(fromBucket)
}

export type SearchQuery = { type?: 'IMAGE' | 'VIDEO'; query?: string; city?: string; fileName?: string }
export const search = (q: SearchQuery, page: number, size = 200) =>
  post<{ assets: { items: SearchAsset[]; nextPage: string | null } }>('/photos/search', { ...q, page, size })
    .then((r) => ({ items: (r.assets?.items ?? []).map(fromSearch), more: !!r.assets?.nextPage }))

export const loadDetail = (id: string) => get<Detail>(`/photos/assets/${id}`)
export const setFavorite = (id: string, favorite: boolean) => put(`/photos/assets/${id}/favorite`, { favorite })

// ---------- justified layout ----------

export type Row = { height: number; items: { item: Item; index: number; width: number }[] }

/**
 * Lays items out in rows of equal height that fill the width exactly, keeping
 * every photo's aspect ratio (no square crops). The last row is not stretched.
 */
export function justify(items: Item[], width: number, target: number, gap: number, offset = 0): Row[] {
  const rows: Row[] = []
  if (width <= 0) return rows
  let row: Row['items'] = []
  let sum = 0
  const clamp = (r: number) => Math.min(Math.max(r, 0.45), 3)
  items.forEach((item, i) => {
    const r = clamp(item.ratio)
    row.push({ item, index: offset + i, width: 0 })
    sum += r
    const full = sum * target + gap * (row.length - 1)
    if (full >= width) {
      const h = (width - gap * (row.length - 1)) / sum
      row.forEach((c) => (c.width = clamp(c.item.ratio) * h))
      rows.push({ height: h, items: row })
      row = []
      sum = 0
    }
  })
  if (row.length) {
    const h = Math.min(target, (width - gap * (row.length - 1)) / sum)
    row.forEach((c) => (c.width = clamp(c.item.ratio) * h))
    rows.push({ height: h, items: row })
  }
  return rows
}

export const ZOOM = [96, 160, 260] // target row heights (px)
