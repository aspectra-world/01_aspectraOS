// The task bar: apps as raised (3D), glass or flat buttons, at the bottom or a
// side, optionally hiding itself. Which apps it shows is up to each user.
import { AnimatePresence, motion } from 'framer-motion'
import { Boxes, FolderOpen, Home, HousePlug, Image, LayoutGrid, Monitor, Printer, RefreshCw, Server, Settings as SettingsIcon, SlidersHorizontal } from 'lucide-react'
import { useEffect, useRef, useState, type CSSProperties } from 'react'
import type { User } from '../lib/api'
import { usePrefs, type Prefs } from '../lib/prefs'
import { navigate } from '../lib/router'
import { type Access, canOpen, isReady, loadAccess, useAccess } from '../lib/access'
import { cx } from './ui'

export type DockApp = { path: string; label: string; icon: typeof Home; admin: boolean; tint: [string, string]; fixed?: boolean; also?: string[] }

/** The administrator's tools, one app „Server“ in the task bar with a tab each. */
export const SERVER_TABS = [
  { path: '/docker', label: 'Docker', icon: Boxes },
  { path: '/vms', label: 'VMs', icon: Monitor },
  { path: '/updates', label: 'Updates', icon: RefreshCw },
] as const

/** Every app of the task bar, with the colours of its raised button. */
export const DOCK_APPS: DockApp[] = [
  { path: '/', label: 'Home', icon: Home, admin: false, tint: ['#7c8597', '#454c5b'], fixed: true },
  { path: '/store', label: 'App Store', icon: LayoutGrid, admin: false, tint: ['#5aa2ff', '#2f5fe0'] },
  { path: '/files', label: 'Dateien', icon: FolderOpen, admin: false, tint: ['#6cb6ff', '#3b6fd8'] },
  { path: '/photos', label: 'Fotos', icon: Image, admin: false, tint: ['#ffb057', '#f0566e'] },
  { path: '/printing', label: 'Printing', icon: Printer, admin: false, tint: ['#ff9d4d', '#e0571f'] },
  { path: '/smarthome', label: 'aspectra Home', icon: HousePlug, admin: false, tint: ['#3fd6b4', '#13897d'] },
  { path: '/docker', label: 'Server', icon: Server, admin: true, tint: ['#4fc3ff', '#1576d6'], also: ['/vms', '/updates'] },
  { path: '/settings', label: 'Einstellungen', icon: SettingsIcon, admin: false, tint: ['#a3abbb', '#5d6577'], fixed: true },
]

export function useMedia(query: string) {
  const [m, setM] = useState(() => window.matchMedia(query).matches)
  useEffect(() => {
    const mq = window.matchMedia(query)
    const on = () => setM(mq.matches)
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [query])
  return m
}

/** Where the dock really is: phones always at the bottom, auto-hide only with a mouse. */
export function useDockLayout(p: Prefs = usePrefs()) {
  const wide = useMedia('(min-width: 640px)')
  const mouse = useMedia('(pointer: fine)')
  return { pos: wide ? p.dockPosition : 'bottom', autoHide: p.dockAutoHide && mouse && wide, labels: p.dockLabels } as const
}

/** The apps in the task bar: allowed, not hidden by the user, and set up (an app being set up right now stays). */
export function dockApps(user: User, hidden: string[], access: Access | null = null, active = '') {
  return DOCK_APPS.filter((d) => (!d.admin || user.role === 'admin') && (d.fixed || !hidden.includes(d.path)) && canOpen(access, d.path)
    && (isReady(access, d.path) || active === d.path))
}

export const isActive = (d: DockApp, active: string) => active === d.path || !!d.also?.includes(active)

export function Dock({ user, active }: { user: User; active: string }) {
  const p = usePrefs()
  const { pos, autoHide, labels } = useDockLayout(p)
  const access = useAccess()
  const items = dockApps(user, p.dockHidden, access, active)
  // what is set up can change in any app (a printer added, Immich connected): look again on every switch
  useEffect(() => { loadAccess() }, [active])
  const [shown, setShown] = useState(!autoHide)
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)
  const hideTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => setShown(!autoHide), [autoHide])
  // an open sheet keeps an auto-hiding dock out of the way; the edge brings it back
  const reveal = () => { clearTimeout(hideTimer.current); setShown(true) }
  const conceal = () => { if (autoHide) { clearTimeout(hideTimer.current); hideTimer.current = setTimeout(() => setShown(false), 450) } }

  const vertical = pos !== 'bottom'
  const style = { '--dock-n': items.length } as CSSProperties
  const off = pos === 'bottom' ? { y: 120 } : pos === 'left' ? { x: -120 } : { x: 120 }
  return (
    <>
      {autoHide && (
        <div onMouseEnter={reveal} className={cx('fixed z-50', pos === 'bottom' ? 'inset-x-0 bottom-0 h-2' : pos === 'left' ? 'inset-y-0 left-0 w-2' : 'inset-y-0 right-0 w-2')} />
      )}
      <motion.nav aria-label="Taskleiste" data-dock-style={p.dockStyle} style={style}
        onMouseEnter={reveal} onMouseLeave={conceal}
        onContextMenu={(e) => { e.preventDefault(); setMenu({ x: e.clientX, y: e.clientY }) }}
        initial={false} animate={shown ? { x: 0, y: 0, opacity: 1 } : { ...off, opacity: 0 }} transition={{ type: 'spring', stiffness: 420, damping: 38 }}
        className={cx('dock pointer-events-none fixed z-50 flex',
          pos === 'bottom' && 'inset-x-0 bottom-0 justify-center px-3 pb-[max(env(safe-area-inset-bottom),10px)] sm:pb-4',
          pos === 'left' && 'inset-y-0 left-0 items-center pl-4',
          pos === 'right' && 'inset-y-0 right-0 items-center pr-4')}>
        <div className={cx('dock-shelf pointer-events-auto flex items-center', vertical ? 'flex-col' : 'flex-row')}>
          {items.map((d) => <DockButton key={d.path} app={d} on={isActive(d, active)} labels={labels} vertical={vertical} still={p.dockStyle === 'tile'} />)}
        </div>
      </motion.nav>
      <AnimatePresence>
        {menu && (
          <>
            <div className="fixed inset-0 z-[60]" onClick={() => setMenu(null)} onContextMenu={(e) => { e.preventDefault(); setMenu(null) }} />
            <motion.div initial={{ opacity: 0, scale: 0.96 }} animate={{ opacity: 1, scale: 1 }} exit={{ opacity: 0 }}
              className="glass-strong shadow-float fixed z-[61] w-56 rounded-xl p-1 text-sm"
              style={{ left: Math.min(menu.x, window.innerWidth - 232), top: Math.min(menu.y, window.innerHeight - 60) - (pos === 'bottom' ? 52 : 0) }}>
              <button className="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-left hover:bg-chip"
                onClick={() => { setMenu(null); navigate('/settings/personalization') }}>
                <SlidersHorizontal className="size-4" />Taskleiste anpassen …
              </button>
            </motion.div>
          </>
        )}
      </AnimatePresence>
    </>
  )
}

function DockButton({ app, on, labels, vertical, still }: { app: DockApp; on: boolean; labels: boolean; vertical: boolean; still: boolean }) {
  const Icon = app.icon
  return (
    <motion.button onClick={() => navigate(app.path)} aria-label={app.label} aria-current={on ? 'page' : undefined}
      // the aspectra tiles do not grow on hover – their edge lights up instead
      whileHover={still ? undefined : vertical ? { x: 0, scale: 1.08 } : { y: -4, scale: 1.08 }} whileTap={{ scale: 0.92 }} transition={{ type: 'spring', stiffness: 500, damping: 26 }}
      className={cx('dock-item group relative flex flex-col items-center', on && 'is-on')}>
      <span className="dock-btn" style={{ '--t1': app.tint[0], '--t2': app.tint[1] } as CSSProperties}>
        <Icon className="dock-icon" strokeWidth={1.9} />
      </span>
      {labels && <span className="dock-label">{app.label}</span>}
      <span className="dock-dot" aria-hidden="true" />
      {!labels && <span className={cx('dock-tip', vertical && 'is-side')}>{app.label}</span>}
    </motion.button>
  )
}
