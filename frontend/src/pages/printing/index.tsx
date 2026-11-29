// aspectra Printing: Bambu Lab printers, files and queue, archive, statistics, filament, maintenance.
import { BarChart3, Boxes, Archive as ArchiveIcon, Cog, FileBox, Printer as PrinterIcon, Wrench } from 'lucide-react'
import { useState } from 'react'
import type { ShellCtx } from '../../components/Shell'
import { cx, ErrorNote, Spinner } from '../../components/ui'
import { navigate, usePath } from '../../lib/router'
import { Archive } from './Archive'
import { Files } from './Files'
import { FilamentView } from './Filament'
import { P, type Printer, useData } from './lib'
import { MaintenanceView } from './Maintenance'
import { NoPrinter, PrinterView } from './PrinterView'
import { SettingsView } from './Settings'
import { StatsView } from './Stats'

type Section = 'printer' | 'files' | 'archive' | 'stats' | 'filament' | 'maintenance' | 'settings'
const NAV: { id: Section; label: string; icon: typeof PrinterIcon; admin?: boolean }[] = [
  { id: 'printer', label: 'Drucker', icon: PrinterIcon },
  { id: 'files', label: 'Dateien', icon: FileBox },
  { id: 'archive', label: 'Archiv', icon: ArchiveIcon },
  { id: 'stats', label: 'Statistik', icon: BarChart3 },
  { id: 'filament', label: 'Filament', icon: Boxes },
  { id: 'maintenance', label: 'Wartung', icon: Wrench },
  { id: 'settings', label: 'Einstellungen', icon: Cog, admin: true },
]

export default function PrintingPage({ user }: ShellCtx) {
  const admin = user.role === 'admin'
  const path = usePath()
  const [, , sec = 'printer', arg = ''] = path.split('/')
  const section = (NAV.some((n) => n.id === sec) ? sec : 'printer') as Section
  const go = (s: Section, a = '') => navigate(`/printing${s === 'printer' ? '' : `/${s}`}${a ? `/${a}` : ''}`)
  const printers = useData<Printer[]>(`${P}/printers`)
  const slicer = useData<{ url: string }>(`${P}/settings/slicer`)
  const [addOpen, setAddOpen] = useState(false)
  const [selected, setSelected] = useState(0)
  const list = printers.data ?? []
  const current = list.find((p) => p.id === selected) ?? list[0]

  return (
    <div className="flex h-full min-h-0 flex-col md:flex-row">
      <nav aria-label="Printing-Bereiche" className="shrink-0 border-line md:w-52 md:border-r md:py-4 md:pl-4 md:pr-3">
        <div className="scroll-thin flex gap-1.5 overflow-x-auto px-4 pb-3 md:flex-col md:gap-0.5 md:overflow-visible md:p-0">
          {NAV.filter((n) => !n.admin || admin).map((n) => {
            const active = section === n.id
            return (
              <button key={n.id} onClick={() => go(n.id)} aria-current={active ? 'page' : undefined}
                className={cx('flex shrink-0 items-center gap-2.5 rounded-full px-3.5 py-2 text-sm transition md:rounded-lg md:px-2.5 md:py-1.5',
                  active ? 'bg-[var(--fg)] text-[var(--bg)] md:bg-chip md:font-medium md:text-[var(--fg)]' : 'bg-chip md:bg-transparent md:text-muted md:hover:text-[var(--fg)]')}>
                <n.icon className={cx('size-4', active && 'md:text-[var(--color-accent)]')} strokeWidth={1.9} />{n.label}
              </button>
            )
          })}
        </div>
      </nav>
      <div className="scroll-thin relative min-h-0 flex-1 overflow-y-auto px-4 pb-28 sm:px-6 md:pb-8 md:pt-4">
        <header className="mb-5 flex flex-wrap items-center gap-3">
          <h2 className="text-2xl font-semibold tracking-tight">{NAV.find((n) => n.id === section)?.label}</h2>
          {section === 'printer' && list.length > 1 && (
            <div className="flex gap-1">{list.map((p) => <button key={p.id} onClick={() => setSelected(p.id)} className={cx('rounded-full px-3 py-1 text-sm', current?.id === p.id ? 'bg-[var(--fg)] text-[var(--bg)]' : 'bg-chip')}>{p.name}</button>)}</div>
          )}
        </header>
        {printers.err && <ErrorNote>{printers.err}</ErrorNote>}
        {!printers.data ? <div className="grid h-60 place-items-center"><Spinner /></div> : (
          <>
            {section === 'printer' && (current ? <PrinterView key={current.id} printer={current} admin={admin} onReload={printers.reload} /> : <NoPrinter admin={admin} onAdd={() => { setAddOpen(true); go('settings') }} />)}
            {section === 'files' && <Files admin={admin} slicer={slicer.data?.url ?? ''} cloud={list[0]?.source === 'cloud'} />}
            {section === 'archive' && <Archive admin={admin} day={arg} onDay={(d) => go('archive', d)} />}
            {section === 'stats' && <StatsView onDay={(d) => go('archive', d)} />}
            {section === 'filament' && <FilamentView admin={admin} printers={list} />}
            {section === 'maintenance' && <MaintenanceView admin={admin} />}
            {section === 'settings' && admin && <SettingsView printers={list} reload={printers.reload} addOpen={addOpen} setAddOpen={setAddOpen} />}
          </>
        )}
      </div>
    </div>
  )
}
