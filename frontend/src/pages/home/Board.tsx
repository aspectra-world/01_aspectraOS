// Home-screen board of pinned aspectra Home devices (loaded only when something is pinned).
import { useState } from 'react'
import type { User } from '../../lib/api'
import { navigate } from '../../lib/router'
import { useEditMode } from '../../lib/edit'
import { useHome } from './lib'
import { cx } from '../../components/ui'
import { DeviceSheet, DeviceTile } from './Tiles'

// as many columns as tiles (up to 4), so the row ends on the same line as the other sections
const COLS = ['', 'sm:grid-cols-1', 'sm:grid-cols-2', 'sm:grid-cols-3', 'sm:grid-cols-3 lg:grid-cols-4']

export default function Board({ user, pins, save }: { user: User; pins: string[]; save: (p: string[]) => void }) {
  const { data } = useHome()
  const editing = useEditMode()
  const [open, setOpen] = useState<string | null>(null)
  const devices = pins.map((id) => data?.devices.find((d) => d.id === id && d.status === 'added')).filter((d) => !!d)
  if (!data || devices.length === 0) return null
  const current = devices.find((d) => d.id === open) ?? null
  return (
    <section className="mt-10">
      <div className="mb-3 flex items-center gap-2">
        <h2 className="kicker">Zuhause</h2>
        {editing && <button onClick={() => navigate('/smarthome')} className="glass ml-auto inline-flex h-8 items-center rounded-full px-3 text-xs font-medium">Alle Geräte</button>}
      </div>
      <div className={cx('grid grid-cols-2 gap-3', COLS[Math.min(devices.length, 4)])}>
        {devices.map((d, i) => <DeviceTile key={d.id} d={d} admin={user.role === 'admin'} index={i} compact onOpen={() => setOpen(d.id)} />)}
      </div>
      <DeviceSheet d={current} admin={user.role === 'admin'} pinned onClose={() => setOpen(null)}
        onPin={(on) => { if (!on && current) { save(pins.filter((p) => p !== current.id)); setOpen(null) } }} />
    </section>
  )
}
