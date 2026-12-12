import { Camera, Trash2, ZoomIn, ZoomOut } from 'lucide-react'
import { useEffect, useRef, useState, type PointerEvent as RPointerEvent } from 'react'
import { api, apiSrc, upload, type User } from '../lib/api'
import { toast } from '../lib/live'
import { Button, cx, ErrorNote, Modal } from './ui'

/** Profile picture, or the initials on a quiet disc when there is none. */
export function Avatar({ user, className }: { user: Pick<User, 'id' | 'displayName' | 'avatar'>; className?: string }) {
  const [broken, setBroken] = useState(false)
  useEffect(() => setBroken(false), [user.avatar])
  if (user.avatar && !broken) {
    return <img src={apiSrc(`/users/${user.id}/avatar?v=${user.avatar}`)} alt="" onError={() => setBroken(true)} className={cx('shrink-0 rounded-full object-cover', className)} />
  }
  const initials = user.displayName.trim().split(/\s+/).slice(0, 2).map((w) => w[0]?.toUpperCase() ?? '').join('') || '?'
  return (
    <span className={cx('grid shrink-0 place-items-center rounded-full bg-[color-mix(in_oklab,var(--fg)_16%,transparent)] font-medium text-[var(--fg)]', className)}>
      {initials}
    </span>
  )
}

const VIEW = 240 // crop viewport in CSS px; fits the phone layout
const OUT = 512 // uploaded size; the server scales it to its own size again

/** Upload, crop/zoom and remove the own profile picture. */
export function AvatarControls({ user, onUserChange }: { user: User; onUserChange: (u: User) => void }) {
  const input = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [busy, setBusy] = useState(false)
  return (
    <div className="flex items-center gap-4">
      <button type="button" onClick={() => input.current?.click()} className="group relative rounded-full" aria-label="Profilbild ändern">
        <Avatar user={user} className="size-20 text-2xl" />
        <span className="absolute -bottom-0.5 -right-0.5 grid size-7 place-items-center rounded-full border-2 border-[var(--bg)] bg-[var(--fg)] text-[var(--bg)] transition group-hover:scale-110"><Camera className="size-3.5" /></span>
      </button>
      <div className="min-w-0">
        <div className="text-lg font-semibold">{user.displayName}</div>
        <div className="text-sm text-muted">@{user.username} · {user.role === 'admin' ? 'Administrator' : 'Benutzer'}</div>
        <div className="mt-2 flex flex-wrap gap-2">
          <Button size="sm" onClick={() => input.current?.click()}><Camera className="size-3.5" />{user.avatar ? 'Ändern' : 'Profilbild hochladen'}</Button>
          {user.avatar > 0 && (
            <Button size="sm" variant="ghost" loading={busy} onClick={async () => {
              setBusy(true)
              try { onUserChange(await api<User>('/profile/avatar', { method: 'DELETE' })); toast('success', 'Profilbild entfernt') } catch (e) { toast('error', 'Profilbild', (e as Error).message) } finally { setBusy(false) }
            }}><Trash2 className="size-3.5" />Entfernen</Button>
          )}
        </div>
      </div>
      <input ref={input} type="file" accept="image/jpeg,image/png,image/webp,image/gif" className="hidden"
        onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) setFile(f) }} />
      <CropDialog file={file} onClose={() => setFile(null)} onDone={(u) => { setFile(null); onUserChange(u); toast('success', 'Profilbild gespeichert') }} />
    </div>
  )
}

function CropDialog({ file, onClose, onDone }: { file: File | null; onClose: () => void; onDone: (u: User) => void }) {
  const [img, setImg] = useState<HTMLImageElement | null>(null)
  const [zoom, setZoom] = useState(1)
  const [off, setOff] = useState({ x: 0, y: 0 })
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const drag = useRef<{ x: number; y: number; ox: number; oy: number } | null>(null)

  useEffect(() => {
    setImg(null); setErr(''); setZoom(1)
    if (!file) return
    const url = URL.createObjectURL(file)
    const el = new Image()
    el.onload = () => {
      setImg(el)
      const s = VIEW / Math.min(el.naturalWidth, el.naturalHeight)
      setOff({ x: (VIEW - el.naturalWidth * s) / 2, y: (VIEW - el.naturalHeight * s) / 2 })
    }
    el.onerror = () => setErr('Dieses Bildformat kann der Browser nicht öffnen. Bitte JPEG, PNG oder WebP verwenden.')
    el.src = url
    return () => URL.revokeObjectURL(url)
  }, [file])

  const scale = img ? (VIEW / Math.min(img.naturalWidth, img.naturalHeight)) * zoom : 1
  const clamp = (x: number, y: number, s = scale) => img ? ({
    x: Math.min(0, Math.max(VIEW - img.naturalWidth * s, x)),
    y: Math.min(0, Math.max(VIEW - img.naturalHeight * s, y)),
  }) : { x, y }

  const setZoomKeepCenter = (z: number) => {
    if (!img) return
    z = Math.min(4, Math.max(1, z))
    const s0 = VIEW / Math.min(img.naturalWidth, img.naturalHeight)
    const cx = (VIEW / 2 - off.x) / scale, cy = (VIEW / 2 - off.y) / scale
    const ns = s0 * z
    setZoom(z)
    setOff(clamp(VIEW / 2 - cx * ns, VIEW / 2 - cy * ns, ns))
  }

  const onDown = (e: RPointerEvent) => { (e.target as Element).setPointerCapture(e.pointerId); drag.current = { x: e.clientX, y: e.clientY, ox: off.x, oy: off.y } }
  const onMove = (e: RPointerEvent) => { const d = drag.current; if (d) setOff(clamp(d.ox + e.clientX - d.x, d.oy + e.clientY - d.y)) }
  const onUp = () => { drag.current = null }

  const save = async () => {
    if (!img) return
    setBusy(true); setErr('')
    try {
      const c = document.createElement('canvas')
      c.width = c.height = OUT
      const side = VIEW / scale
      c.getContext('2d')!.drawImage(img, -off.x / scale, -off.y / scale, side, side, 0, 0, OUT, OUT)
      const blob = await new Promise<Blob | null>((r) => c.toBlob(r, 'image/jpeg', 0.9))
      if (!blob) throw new Error('Bild konnte nicht verarbeitet werden')
      onDone(await upload<User>('/profile/avatar', blob, 'image/jpeg', 'PUT'))
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal open={!!file} onClose={onClose} title="Profilbild zuschneiden">
      <div className="space-y-4">
        <div className="mx-auto overflow-hidden rounded-3xl bg-black/40" style={{ width: VIEW, height: VIEW }}>
          {img && (
            <div className="relative size-full cursor-grab touch-none select-none active:cursor-grabbing" onPointerDown={onDown} onPointerMove={onMove} onPointerUp={onUp} onPointerCancel={onUp}
              onWheel={(e) => setZoomKeepCenter(zoom - e.deltaY * 0.002)}>
              <img src={img.src} alt="" draggable={false} className="pointer-events-none absolute left-0 top-0 max-w-none origin-top-left"
                style={{ width: img.naturalWidth * scale, height: img.naturalHeight * scale, transform: `translate(${off.x}px, ${off.y}px)` }} />
              {/* round mask: shows how the picture appears in menus and lists */}
              <div className="pointer-events-none absolute inset-0 rounded-full shadow-[0_0_0_200px_rgba(0,0,0,0.45)]" />
            </div>
          )}
        </div>
        {img && (
          <div className="flex items-center gap-3">
            <button type="button" aria-label="Verkleinern" onClick={() => setZoomKeepCenter(zoom - 0.25)} className="text-muted"><ZoomOut className="size-4" /></button>
            <input type="range" min={1} max={4} step={0.01} value={zoom} onChange={(e) => setZoomKeepCenter(+e.target.value)} aria-label="Zoom" className="flex-1 accent-[var(--color-accent)]" />
            <button type="button" aria-label="Vergrößern" onClick={() => setZoomKeepCenter(zoom + 0.25)} className="text-muted"><ZoomIn className="size-4" /></button>
          </div>
        )}
        <p className="text-center text-xs text-muted">Ziehen zum Verschieben, Regler oder Mausrad zum Zoomen. Der Server speichert das Bild neu kodiert mit 256 × 256 Pixeln.</p>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant="primary" loading={busy} disabled={!img} onClick={save}>Speichern</Button>
        </div>
      </div>
    </Modal>
  )
}
