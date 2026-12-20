import { AnimatePresence, motion } from 'framer-motion'
import { Bell, Check, CircleHelp, CheckCircle2, Loader2, Lock, LogOut, Maximize2, Minimize2, Moon, Palette, Pencil, Search, Settings as SettingsIcon, Sun, Tablet, X, XCircle } from 'lucide-react'
import { lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from 'react'
import { get, post, type Notification, type User } from '../lib/api'
import { ago } from '../lib/format'
import { dismissToast, jobLabel, toast, useLive } from '../lib/live'
import { navigate, usePath } from '../lib/router'
import { cx, Empty, ErrorBoundary, Progress, Spinner, Tabs } from './ui'
import { canOpen, useAccess } from '../lib/access'
import { Avatar } from './Avatar'
import { Logo } from './Logo'
import { Dock, SERVER_TABS, useDockLayout } from './Dock'
import { updatePrefs, usePrefs } from '../lib/prefs'
import { setEditMode, useEditMode } from '../lib/edit'
import { Spotlight, openSpotlight } from './Spotlight'
import { openHelp, useHelp } from '../lib/help'

const AppStore = lazy(() => import('../pages/AppStore'))
const DockerPage = lazy(() => import('../pages/Docker'))
const UpdatesPage = lazy(() => import('../pages/Updates'))
const PhotosPage = lazy(() => import('../pages/photos'))
const FilesPage = lazy(() => import('../pages/files'))
const PrintingPage = lazy(() => import('../pages/printing'))
const SmartHomePage = lazy(() => import('../pages/home'))
const WallPage = lazy(() => import('../pages/wall'))
const DoorbellPopup = lazy(() => import('../pages/wall/HouseWidgets').then((m) => ({ default: m.DoorbellPopup })))
const HomeGrid = lazy(() => import('../pages/wall/HomeGrid'))
const SettingsPage = lazy(() => import('../pages/Settings'))
const VMsPage = lazy(() => import('../pages/vms'))
const HelpPanel = lazy(() => import('./Help'))

export type ShellCtx = { user: User; onUserChange: (u: User) => void }

export function Shell({ user, onLogout, onUserChange }: { user: User; onLogout: () => void; onUserChange: (u: User) => void }) {
  const path = usePath()
  const dockAt = useDockLayout()
  const section = '/' + (path.split('/')[1] ?? '')
  const help = useHelp()
  const ctx = { user, onUserChange }
  let page: ReactNode = null
  let title = ''
  switch (section) {
    case '/store': page = <AppStore {...ctx} />; title = 'App Store'; break
    // Docker, VMs and Updates are one app „Server“ with a tab each; the old addresses stay
    case '/docker': page = user.role === 'admin' ? <ServerTabs at={section}><DockerPage /></ServerTabs> : null; title = 'Server'; break
    case '/vms': page = user.role === 'admin' ? <ServerTabs at={section}><VMsPage /></ServerTabs> : null; title = 'Server'; break
    case '/updates': page = user.role === 'admin' ? <ServerTabs at={section}><UpdatesPage /></ServerTabs> : null; title = 'Server'; break
    case '/photos': page = <PhotosPage {...ctx} />; title = 'aspectra Photos'; break
    case '/files': page = <FilesPage {...ctx} />; title = 'Dateien'; break
    case '/printing': page = <PrintingPage {...ctx} />; title = 'aspectra Printing'; break
    case '/smarthome': page = <SmartHomePage {...ctx} />; title = 'aspectra Home'; break
    case '/settings': page = <SettingsPage {...ctx} />; title = 'Einstellungen'; break
  }
  useEffect(() => {
    document.title = title ? `${title} · aspectraOS` : 'aspectraOS'
  }, [title])
  const access = useAccess()
  if (page && !canOpen(access, section)) {
    page = <Empty icon={<Lock className="size-6" />} title="Nicht freigegeben">Diese App hat ein Administrator für dein Konto nicht freigegeben.</Empty>
  }
  // Escape closes the open app – unless a dialog inside it is open (that one closes first)
  const open = !!page
  useEffect(() => {
    if (!open) return
    const k = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || document.querySelector('[role="dialog"]')) return
      const t = e.target as HTMLElement | null
      if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)) return
      navigate('/')
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [open])

  const prefs = usePrefs()
  const full = !!page && prefs.fullscreen.includes(section)
  // back from the Spotify sign-in
  useEffect(() => {
    if (new URLSearchParams(location.search).get('music') === 'spotify') {
      toast('success', 'Spotify verbunden', 'Das Musik-Widget steuert jetzt deine Spotify-Geräte.')
      history.replaceState(null, '', '/')
    }
  }, [])
  // a browser set up as wall tablet goes straight to its dashboard after login
  useEffect(() => { if (localStorage.getItem('aspectra-wall') && location.pathname === '/') navigate('/wall', true) }, [])
  if (section === '/wall') {
    return (
      <ErrorBoundary onClose={() => navigate('/')}>
        <Suspense fallback={<div className="grid h-full place-items-center"><Spinner /></div>}><WallPage user={user} /></Suspense>
        <Toasts />
      </ErrorBoundary>
    )
  }
  const toggleFull = () => updatePrefs({ fullscreen: full ? prefs.fullscreen.filter((x) => x !== section) : [...prefs.fullscreen, section] }, (m) => toast('error', 'Vollbild', m))
  return (
    <div className="flex h-full flex-col">
      <TopBar user={user} onLogout={onLogout} home={!page} />
      <Desktop user={user} dimmed={!!page} />
      <AnimatePresence>
        {page && (
          <motion.div key={section} className={cx('fixed inset-0 z-40 flex items-end justify-center', full ? 'z-[55]' : 'sm:items-center sm:p-6',
            full || dockAt.autoHide ? '' : dockAt.pos === 'left' ? 'sm:pl-32' : dockAt.pos === 'right' ? 'sm:pr-32' : dockAt.labels ? 'sm:pb-32' : 'sm:pb-28')}
            initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.2 }}>
            <div className="absolute inset-0 bg-[rgb(5_6_13/0.55)]" onClick={() => navigate('/')} />
            <motion.div layout
              initial={{ y: 40, scale: 0.98, opacity: 0 }} animate={{ y: 0, scale: 1, opacity: 1 }} exit={{ y: 30, scale: 0.98, opacity: 0 }}
              transition={{ type: 'spring', stiffness: 380, damping: 36 }}
              className={cx('glass-strong shadow-float relative flex w-full flex-col overflow-hidden',
                full ? 'h-full max-w-none rounded-none pt-[env(safe-area-inset-top)]' : 'h-[calc(100%-3.5rem)] max-w-6xl rounded-t-[28px] sm:h-full sm:rounded-[28px]')}>
              <div className="flex shrink-0 items-center justify-between gap-3 px-5 pt-5 sm:px-7">
                <h1 className="text-[22px] font-semibold tracking-tight">{title}</h1>
                <div className="flex gap-2">
                  <button onClick={toggleFull} aria-label={full ? 'Vollbild verlassen' : 'Als Vollbild öffnen'} title={full ? 'Vollbild verlassen' : 'Als Vollbild öffnen (wird für diese App gemerkt)'}
                    className="hidden size-9 place-items-center rounded-full bg-chip text-muted transition hover:text-[var(--fg)] sm:grid">
                    {full ? <Minimize2 className="size-[17px]" /> : <Maximize2 className="size-[17px]" />}
                  </button>
                  <button onClick={() => navigate('/')} aria-label="Schließen" className="grid size-9 place-items-center rounded-full bg-chip text-muted transition hover:text-[var(--fg)]">
                    <X className="size-[18px]" />
                  </button>
                </div>
              </div>
              {/* full-bleed apps (Photos) manage their own layout and scrolling */}
              <div className={cx('min-h-0 flex-1', section === '/photos' || section === '/files' || section === '/printing' || section === '/smarthome' ? 'flex flex-col pt-3' : 'scroll-thin overflow-y-auto px-5 pb-24 pt-4 sm:px-7 sm:pb-8')}>
                <ErrorBoundary key={section} onClose={() => navigate('/')}>
                  <Suspense fallback={<div className="grid h-40 place-items-center"><Spinner /></div>}>{page}</Suspense>
                </ErrorBoundary>
              </div>
            </motion.div>
          </motion.div>
        )}
      </AnimatePresence>
      {!full && <Dock user={user} active={section} />}
      <Suspense fallback={null}><DoorbellPopup /></Suspense>
      <Toasts />
      <Spotlight user={user} />
      {help.used && <Suspense fallback={null}><HelpPanel admin={user.role === 'admin'} /></Suspense>}
    </div>
  )
}

function TopBar({ user, onLogout, home }: { user: User; onLogout: () => void; home: boolean }) {
  const editing = useEditMode()
  const [open, setOpen] = useState<'none' | 'tasks' | 'notes' | 'user'>('none')
  const jobs = useLive((s) => s.jobs)
  const running = useMemo(() => Object.values(jobs).filter((j) => j.status === 'running'), [jobs])
  const recent = useMemo(() => Object.values(jobs).sort((a, b) => b.id - a.id).slice(0, 8), [jobs])
  const connected = useLive((s) => s.connected)
  const [notes, setNotes] = useState<Notification[]>([])
  const unread = notes.filter((n) => !n.read).length
  useEffect(() => {
    get<Notification[]>('/notifications').then(setNotes).catch(() => {})
  }, [open])
  const [dark, setDark] = useState(document.documentElement.classList.contains('dark'))

  return (
    <header className="relative z-30 flex items-center justify-end gap-1.5 px-4 pt-4 sm:px-6">
      <div className="mr-auto flex min-w-0 items-center gap-3">
        <button onClick={() => navigate('/')} className="on-wp flex items-center gap-2" aria-label="aspectraOS – Homescreen">
          <Logo className="size-7" />
          <span className="wordmark hidden text-[17px] sm:inline">aspectra<b>OS</b></span>
        </button>
        {!connected && <span className="flex items-center gap-2 rounded-full bg-amber-500/15 px-3 py-1 text-xs text-amber-600 dark:text-amber-300"><Loader2 className="size-3 animate-spin" />Verbinde …</span>}
      </div>
      {/* the tools share one quiet shelf instead of a row of separate circles */}
      <div className="glass flex items-center gap-0.5 rounded-full p-0.5">
      <IconBtn label="Suchen (Strg+K)" onClick={openSpotlight}><Search className="size-[18px]" /></IconBtn>
      <IconBtn label="Hilfe" onClick={() => openHelp()}><CircleHelp className="size-[18px]" /></IconBtn>
      {home && <IconBtn label={editing ? 'Bearbeiten beenden' : 'Homescreen bearbeiten'} active={editing} onClick={() => setEditMode(!editing)}>
        {editing ? <Check className="size-[18px]" /> : <Pencil className="size-[17px]" />}
      </IconBtn>}
      <IconBtn label="Aufgaben" onClick={() => setOpen(open === 'tasks' ? 'none' : 'tasks')} badge={running.length || undefined}>
        {running.length ? <Loader2 className="size-[18px] animate-spin" /> : <CheckCircle2 className="size-[18px]" />}
      </IconBtn>
      <IconBtn label="Benachrichtigungen" onClick={() => setOpen(open === 'notes' ? 'none' : 'notes')} badge={unread || undefined}>
        <Bell className="size-[18px]" />
      </IconBtn>
      <IconBtn label={dark ? 'Heller Modus' : 'Dunkler Modus'} onClick={() => {
        const d = !dark
        setDark(d)
        document.documentElement.classList.toggle('dark', d)
        localStorage.setItem('aspectra-theme', d ? 'dark' : 'light')
      }}>{dark ? <Sun className="size-[18px]" /> : <Moon className="size-[18px]" />}</IconBtn>
      </div>
      <button onClick={() => setOpen(open === 'user' ? 'none' : 'user')} className="glass ml-1 flex h-9 items-center gap-2 rounded-full pl-1 pr-3 text-sm font-medium">
        <Avatar user={user} className="size-7 text-[11px]" />
        <span className="hidden sm:inline">{user.displayName}</span>
      </button>

      <AnimatePresence>
        {open !== 'none' && (
          <>
            <div className="fixed inset-0 z-0" onClick={() => setOpen('none')} />
            <motion.div initial={{ opacity: 0, y: -8, scale: 0.98 }} animate={{ opacity: 1, y: 0, scale: 1 }} exit={{ opacity: 0, y: -6, scale: 0.98 }}
              transition={{ type: 'spring', stiffness: 500, damping: 36 }}
              className="glass-strong shadow-float absolute right-4 top-16 z-10 w-[min(380px,calc(100vw-2rem))] origin-top-right rounded-2xl p-2 sm:right-6">
              {open === 'tasks' && (
                <div className="max-h-[60vh] overflow-y-auto scroll-thin">
                  <div className="px-3 pb-1 pt-2 text-sm font-semibold">Aufgaben</div>
                  {recent.length === 0 && <div className="px-3 py-6 text-center text-sm text-muted">Keine Aufgaben in dieser Sitzung</div>}
                  {recent.map((j) => (
                    <div key={j.id} className="rounded-xl px-3 py-2.5 hover:bg-chip">
                      <div className="flex items-center justify-between gap-2 text-sm">
                        <span className="truncate font-medium">{jobLabel(j.kind)} · {j.target}</span>
                        {j.status === 'running' ? <span className="text-xs text-muted">{j.progress}%</span>
                          : j.status === 'succeeded' ? <CheckCircle2 className="size-4 text-emerald-400" /> : <XCircle className="size-4 text-red-400" />}
                      </div>
                      {j.status === 'running' ? <div className="mt-2 space-y-1.5"><Progress value={j.progress} /><div className="truncate text-xs text-muted">{j.step}</div></div>
                        : j.error ? <div className="mt-1 line-clamp-2 text-xs text-red-400">{j.error}</div> : null}
                    </div>
                  ))}
                </div>
              )}
              {open === 'notes' && (
                <div className="max-h-[60vh] overflow-y-auto scroll-thin">
                  <div className="flex items-center justify-between px-3 pb-1 pt-2">
                    <span className="text-sm font-semibold">Benachrichtigungen</span>
                    {unread > 0 && <button className="text-xs text-muted hover:text-[var(--fg)]" onClick={async () => { await post('/notifications/read'); setNotes(notes.map((n) => ({ ...n, read: true }))) }}>Alle gelesen</button>}
                  </div>
                  {notes.length === 0 && <div className="px-3 py-6 text-center text-sm text-muted">Keine Benachrichtigungen</div>}
                  {notes.map((n) => (
                    <div key={n.id} className="flex gap-3 rounded-xl px-3 py-2.5">
                      <span className={cx('mt-1.5 size-2 shrink-0 rounded-full', n.level === 'error' ? 'bg-red-400' : n.level === 'success' ? 'bg-emerald-400' : 'bg-sky-400', n.read && 'opacity-30')} />
                      <div className="min-w-0 text-sm">
                        <div className="font-medium">{n.title}</div>
                        <div className="break-words text-muted">{n.body}</div>
                        <div className="mt-0.5 text-xs text-muted">{ago(n.ts)}</div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
              {open === 'user' && (
                <div className="p-1">
                  <div className="flex items-center gap-3 px-3 py-2 text-sm">
                    <Avatar user={user} className="size-10 text-sm" />
                    <div className="min-w-0"><div className="truncate font-semibold">{user.displayName}</div><div className="truncate text-muted">@{user.username} · {user.role === 'admin' ? 'Administrator' : 'Benutzer'}</div></div>
                  </div>
                  <MenuItem onClick={() => { setOpen('none'); navigate('/settings/account') }} icon={<SettingsIcon className="size-4" />}>Konto & Profilbild</MenuItem>
                  <MenuItem onClick={() => { setOpen('none'); navigate('/settings/personalization') }} icon={<Palette className="size-4" />}>Personalisierung</MenuItem>
                  <MenuItem onClick={() => { setOpen('none'); navigate('/wall') }} icon={<Tablet className="size-4" />}>Wandtablet-Modus</MenuItem>
                  <MenuItem onClick={onLogout} icon={<LogOut className="size-4" />}>Abmelden</MenuItem>
                </div>
              )}
            </motion.div>
          </>
        )}
      </AnimatePresence>
    </header>
  )
}

function ServerTabs({ at, children }: { at: string; children: ReactNode }) {
  return (
    <>
      <div className="mb-5"><Tabs value={at} onChange={(p) => navigate(p, true)} items={SERVER_TABS.map((t) => ({ id: t.path, label: t.label }))} /></div>
      {children}
    </>
  )
}

function MenuItem({ onClick, icon, children }: { onClick: () => void; icon: ReactNode; children: ReactNode }) {
  return <button onClick={onClick} className="flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-left text-sm hover:bg-chip">{icon}{children}</button>
}

function IconBtn({ label, onClick, children, badge, active }: { label: string; onClick: () => void; children: ReactNode; badge?: number; active?: boolean }) {
  return (
    <button onClick={onClick} aria-label={label} title={label} aria-pressed={active}
      className={cx('relative grid size-8 place-items-center rounded-full transition-colors', active ? 'bg-[var(--color-accent)] text-white' : 'text-[var(--fg)]/75 hover:bg-chip hover:text-[var(--fg)]')}>
      {children}
      {badge !== undefined && <span className="absolute -right-1 -top-1 grid min-w-4 place-items-center rounded-full bg-[var(--color-accent)] px-1 text-[10px] font-medium tabular-nums text-white">{badge}</span>}
    </button>
  )
}

function Desktop({ user, dimmed }: { user: User; dimmed: boolean }) {
  const dockAt = useDockLayout()
  const editing = useEditMode()
  const [scrolled, setScrolled] = useState(false)
  return (
    <main style={dockAt.labels ? { ['--dock-fade' as string]: '175px' } : undefined} data-scrolled={scrolled || undefined}
      onScroll={(e) => setScrolled(e.currentTarget.scrollTop > 4)}
      className={cx('home-scroll scroll-thin flex-1 overflow-y-auto px-5 pt-6 transition-[transform,opacity] duration-500 sm:px-10', dimmed && 'scale-[0.985] opacity-60',
        dockAt.pos === 'bottom' ? (dockAt.labels ? 'pb-40' : 'pb-32') : 'pb-16', dockAt.pos === 'bottom' && !dockAt.autoHide && 'fade-under-dock',
        dockAt.pos === 'left' && !dockAt.autoHide && 'sm:pl-28', dockAt.pos === 'right' && !dockAt.autoHide && 'sm:pr-28')}>
      <div className="home-scroll-blur -mx-5 -mt-6 sm:-mx-10" aria-hidden="true" />
      <div className="mx-auto max-w-5xl">
        <Suspense fallback={<div className="grid h-40 place-items-center"><Spinner /></div>}>
          <HomeGrid user={user} editing={editing} />
        </Suspense>
      </div>
    </main>
  )
}

function Toasts() {
  const toasts = useLive((s) => s.toasts)
  return (
    <div className="pointer-events-none fixed right-4 top-16 z-[90] flex w-[min(360px,calc(100vw-2rem))] flex-col gap-2 sm:right-6">
      <AnimatePresence>
        {toasts.map((t) => (
          <motion.div key={t.id} layout initial={{ opacity: 0, x: 30 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0, x: 30 }}
            className="glass-strong shadow-float pointer-events-auto flex gap-3 rounded-2xl p-3.5">
            {t.level === 'error' ? <XCircle className="size-5 shrink-0 text-red-400" /> : <CheckCircle2 className="size-5 shrink-0 text-emerald-400" />}
            <div className="min-w-0 flex-1 text-sm"><div className="font-medium">{t.title}</div>{t.body && <div className="mt-0.5 break-words text-muted">{t.body}</div>}</div>
            <button onClick={() => dismissToast(t.id)} className="self-start text-muted" aria-label="Schließen"><X className="size-4" /></button>
          </motion.div>
        ))}
      </AnimatePresence>
    </div>
  )
}
