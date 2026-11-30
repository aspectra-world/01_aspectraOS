import { AnimatePresence, motion } from 'framer-motion'
import { Bell, Check, CheckCircle2, ChevronDown, ChevronUp, Download, Eye, EyeOff, Loader2, Lock, LogOut, Maximize2, Minimize2, Moon, Palette, Pencil, Search, Settings as SettingsIcon, Sun, Tablet, X, XCircle } from 'lucide-react'
import { lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from 'react'
import { apiSrc, appURL, get, post, type App, type Notification, type User } from '../lib/api'
import { greeting, ago } from '../lib/format'
import { dismissToast, jobLabel, toast, useLive } from '../lib/live'
import { navigate, usePath } from '../lib/router'
import { cx, Empty, ErrorBoundary, Progress, Spinner, StatusDot, Toggle } from './ui'
import { canOpen, useAccess } from '../lib/access'
import { ContainerBoard } from './ContainerBoard'
import { Avatar } from './Avatar'
import { HomeBoard } from './HomeBoard'
import { Dock, useDockLayout } from './Dock'
import { updatePrefs, usePrefs } from '../lib/prefs'
import { setEditMode, useEditMode } from '../lib/edit'
import { Spotlight, openSpotlight } from './Spotlight'
import { ServerStats } from './ServerStats'

const AppStore = lazy(() => import('../pages/AppStore'))
const DockerPage = lazy(() => import('../pages/Docker'))
const UpdatesPage = lazy(() => import('../pages/Updates'))
const PhotosPage = lazy(() => import('../pages/photos'))
const PrintingPage = lazy(() => import('../pages/printing'))
const SmartHomePage = lazy(() => import('../pages/home'))
const WallPage = lazy(() => import('../pages/wall'))
const SettingsPage = lazy(() => import('../pages/Settings'))

export type ShellCtx = { user: User; onUserChange: (u: User) => void }

export function Shell({ user, onLogout, onUserChange }: { user: User; onLogout: () => void; onUserChange: (u: User) => void }) {
  const path = usePath()
  const dockAt = useDockLayout()
  const section = '/' + (path.split('/')[1] ?? '')
  const ctx = { user, onUserChange }
  let page: ReactNode = null
  let title = ''
  switch (section) {
    case '/store': page = <AppStore {...ctx} />; title = 'App Store'; break
    case '/docker': page = user.role === 'admin' ? <DockerPage /> : null; title = 'Docker'; break
    case '/updates': page = user.role === 'admin' ? <UpdatesPage /> : null; title = 'Updates'; break
    case '/photos': page = <PhotosPage {...ctx} />; title = 'aspectra Photos'; break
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
            <div className="absolute inset-0 bg-black/25 backdrop-blur-[2px]" onClick={() => navigate('/')} />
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
              <div className={cx('min-h-0 flex-1', section === '/photos' || section === '/printing' || section === '/smarthome' ? 'flex flex-col pt-3' : 'scroll-thin overflow-y-auto px-5 pb-24 pt-4 sm:px-7 sm:pb-8')}>
                <ErrorBoundary key={section} onClose={() => navigate('/')}>
                  <Suspense fallback={<div className="grid h-40 place-items-center"><Spinner /></div>}>{page}</Suspense>
                </ErrorBoundary>
              </div>
            </motion.div>
          </motion.div>
        )}
      </AnimatePresence>
      {!full && <Dock user={user} active={section} />}
      <Toasts />
      <Spotlight user={user} />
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
      {!connected && <span className="mr-auto flex items-center gap-2 rounded-full bg-amber-500/15 px-3 py-1 text-xs text-amber-600 dark:text-amber-300"><Loader2 className="size-3 animate-spin" />Verbinde …</span>}
      <IconBtn label="Suchen (Strg+K)" onClick={openSpotlight}><Search className="size-[18px]" /></IconBtn>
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

function MenuItem({ onClick, icon, children }: { onClick: () => void; icon: ReactNode; children: ReactNode }) {
  return <button onClick={onClick} className="flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-left text-sm hover:bg-chip">{icon}{children}</button>
}

function IconBtn({ label, onClick, children, badge, active }: { label: string; onClick: () => void; children: ReactNode; badge?: number; active?: boolean }) {
  return (
    <button onClick={onClick} aria-label={label} title={label} aria-pressed={active}
      className={cx('glass relative grid size-9 place-items-center rounded-full transition', active ? 'bg-[var(--color-accent)]! text-white' : 'text-[var(--fg)]/80 hover:text-[var(--fg)]')}>
      {children}
      {badge !== undefined && <span className="absolute -right-0.5 -top-0.5 grid min-w-4 place-items-center rounded-full bg-[var(--color-accent)] px-1 text-[10px] font-semibold text-white">{badge}</span>}
    </button>
  )
}

const SECTION_LABEL: Record<string, string> = { servers: 'Server', home: 'Zuhause', containers: 'Container', apps: 'Apps' }

/** In edit mode every section gets a bar to move it and switch it off. */
function SectionFrame({ label, editing, hidden, onUp, onDown, onToggle, children }: {
  label: string; editing: boolean; hidden: boolean; onUp?: () => void; onDown?: () => void; onToggle: () => void; children: ReactNode
}) {
  if (!editing) return <>{children}</>
  return (
    <motion.div layout className={cx('relative mt-8 rounded-[30px] border border-dashed p-3 pt-11 transition sm:p-4 sm:pt-11', hidden ? 'border-line opacity-60' : 'border-[var(--color-accent)]/50')}>
      <div className="absolute inset-x-3 top-2.5 flex items-center gap-1.5 sm:inset-x-4">
        <span className="text-xs font-semibold uppercase tracking-wide text-muted">{label}{hidden && ' · ausgeblendet'}</span>
        <div className="ml-auto flex gap-1">
          <button disabled={!onUp} onClick={onUp} aria-label={`${label} nach oben`} className="grid size-7 place-items-center rounded-full bg-chip disabled:opacity-30"><ChevronUp className="size-4" /></button>
          <button disabled={!onDown} onClick={onDown} aria-label={`${label} nach unten`} className="grid size-7 place-items-center rounded-full bg-chip disabled:opacity-30"><ChevronDown className="size-4" /></button>
          <button onClick={onToggle} aria-label={hidden ? `${label} einblenden` : `${label} ausblenden`} className="grid size-7 place-items-center rounded-full bg-chip">{hidden ? <Eye className="size-4" /> : <EyeOff className="size-4" />}</button>
        </div>
      </div>
      {!hidden && <div className="[&>*]:mt-0!">{children}</div>}
    </motion.div>
  )
}

function Clock() {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => { const t = setInterval(() => setNow(new Date()), 1000); return () => clearInterval(t) }, [])
  return (
    <div className="text-center">
      <div className="text-6xl font-semibold tabular-nums tracking-tight sm:text-7xl">{now.toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' })}</div>
      <div className="mt-1 text-sm text-muted">{now.toLocaleDateString('de-DE', { weekday: 'long', day: 'numeric', month: 'long' })}</div>
    </div>
  )
}

function Desktop({ user, dimmed }: { user: User; dimmed: boolean }) {
  const dockAt = useDockLayout()
  const prefs = usePrefs()
  const editing = useEditMode()
  const admin = user.role === 'admin'
  // sections the user may see, in their order (new ones appended)
  const known = ['servers', 'home', 'containers', 'apps'].filter((x) => admin || x !== 'containers')
  const order = [...prefs.sections.filter((x) => known.includes(x)), ...known.filter((x) => !prefs.sections.includes(x))]
  const move = (i: number, d: -1 | 1) => {
    const next = [...order]
    ;[next[i], next[i + d]] = [next[i + d], next[i]]
    updatePrefs({ sections: next })
  }
  const [apps, setApps] = useState<App[] | null>(null)
  const jobVersion = useLive((s) => s.jobVersion)
  useEffect(() => {
    get<{ apps: App[] }>('/apps').then((r) => setApps(r.apps.filter((a) => a.installed))).catch(() => setApps([]))
  }, [jobVersion])
  return (
    <main style={dockAt.labels ? { ['--dock-fade' as string]: '175px' } : undefined}
      className={cx('scroll-thin flex-1 overflow-y-auto px-5 pt-6 transition duration-500 sm:px-10', dimmed && 'scale-[0.985] opacity-60 blur-[2px]',
        dockAt.pos === 'bottom' ? (dockAt.labels ? 'pb-40' : 'pb-32') : 'pb-16', dockAt.pos === 'bottom' && !dockAt.autoHide && 'fade-under-dock',
        dockAt.pos === 'left' && !dockAt.autoHide && 'sm:pl-28', dockAt.pos === 'right' && !dockAt.autoHide && 'sm:pr-28')}>
      <div className="mx-auto max-w-5xl">
        {prefs.clock && <Clock />}
        <motion.h1 initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} className={cx('text-center font-semibold tracking-tight', prefs.clock ? 'mt-1 text-xl text-[var(--fg)]/80 sm:text-2xl' : 'text-3xl sm:text-[40px]')}>
          {greeting()}, {user.displayName.split(' ')[0]}
        </motion.h1>
        {editing && (
          <motion.div initial={{ opacity: 0, y: -6 }} animate={{ opacity: 1, y: 0 }} className="glass mx-auto mt-5 flex max-w-xl items-center gap-3 rounded-2xl px-4 py-2.5 text-sm">
            <Pencil className="size-4 shrink-0 text-[var(--color-accent)]" />
            <span className="min-w-0 flex-1 text-muted">Bereiche verschieben, ein- und ausblenden, Inhalte wählen.</span>
            <label className="flex shrink-0 items-center gap-2 text-xs text-muted">Uhr<Toggle label="Uhr anzeigen" checked={prefs.clock} onChange={(v) => updatePrefs({ clock: v })} /></label>
            <button onClick={() => setEditMode(false)} className="shrink-0 rounded-full bg-[var(--fg)] px-3 py-1 text-xs font-medium text-[var(--bg)]">Fertig</button>
          </motion.div>
        )}
        {order.map((id, i) => {
          const hidden = prefs.hiddenSections.includes(id)
          if (hidden && !editing) return null
          return (
            <SectionFrame key={id} label={SECTION_LABEL[id]} editing={editing} hidden={hidden}
              onUp={i > 0 ? () => move(i, -1) : undefined} onDown={i < order.length - 1 ? () => move(i, 1) : undefined}
              onToggle={() => updatePrefs({ hiddenSections: hidden ? prefs.hiddenSections.filter((x) => x !== id) : [...prefs.hiddenSections, id] })}>
              {id === 'servers' && <ServerStats user={user} />}
              {id === 'home' && <HomeBoard user={user} />}
              {id === 'containers' && <ContainerBoard />}
              {id === 'apps' && (
                <div className="mt-10">
                  {apps === null ? <div className="grid h-24 place-items-center"><Spinner /></div>
                    : apps.length === 0 ? (
                      <div className="mx-auto max-w-sm text-center">
                        <p className="text-sm text-muted">Noch keine Apps installiert.</p>
                        <button onClick={() => navigate('/store')} className="glass mt-4 inline-flex h-10 items-center gap-2 rounded-xl px-4 text-sm font-medium">
                          <Download className="size-4" />App Store öffnen
                        </button>
                      </div>
                    ) : (
                      <div className="grid grid-cols-4 gap-x-2 gap-y-6 sm:grid-cols-6 md:grid-cols-8">
                        {apps.map((a, i) => <AppIcon key={a.id} app={a} index={i} />)}
                      </div>
                    )}
                </div>
              )}
            </SectionFrame>
          )
        })}
      </div>
    </main>
  )
}

function AppIcon({ app, index }: { app: App; index: number }) {
  const state = app.busy ? 'running-job' : app.status?.state ?? 'stopped'
  const usable = app.status?.state === 'running' && app.port > 0
  return (
    <motion.a
      href={usable ? appURL(app) : undefined} target="_blank" rel="noopener noreferrer"
      onClick={(e) => { if (!usable) { e.preventDefault(); navigate('/store/' + app.id) } }}
      initial={{ opacity: 0, y: 12, scale: 0.9 }} animate={{ opacity: 1, y: 0, scale: 1 }} transition={{ delay: index * 0.03, type: 'spring', stiffness: 400, damping: 28 }}
      whileHover={{ y: -4 }} whileTap={{ scale: 0.94 }}
      className="group flex flex-col items-center gap-2 text-center">
      <div className="relative">
        <img src={apiSrc(`/apps/${app.id}/icon`)} alt="" className={cx('size-16 rounded-[18px] shadow-lg transition sm:size-[72px] sm:rounded-[20px]', !usable && 'opacity-55 grayscale-[40%]')} />
        {state !== 'running' && <span className="absolute -bottom-0.5 -right-0.5 rounded-full bg-[var(--bg)] p-[3px]"><StatusDot state={state} /></span>}
      </div>
      <span className="max-w-full truncate text-[12.5px] font-medium drop-shadow-sm">{app.name}</span>
    </motion.a>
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
