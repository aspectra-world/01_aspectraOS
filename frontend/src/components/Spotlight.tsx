// Quick search (Ctrl/⌘+K or "/"): apps, settings, smart home devices,
// containers and a few actions – jump there or act with Enter.
import { AnimatePresence, motion } from 'framer-motion'
import { Box, CircleHelp, CornerDownLeft, HousePlug, LayoutGrid, Monitor, Moon, Pencil, Power, Search, Settings, Tablet } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { apiSrc, appURL, get, type App, type User } from '../lib/api'
import { setEditMode } from '../lib/edit'
import { navigate } from '../lib/router'
import { canOpen, useAccess } from '../lib/access'
import { DOCK_APPS } from './Dock'
import { loadArticles, openHelp } from '../lib/help'
import type { Article } from '../help/articles'
import { LANG } from '../lib/i18n'
import { cx } from './ui'

let open = false
const subs = new Set<() => void>()
const set = (v: boolean) => { open = v; subs.forEach((s) => s()) }
export const openSpotlight = () => set(true)

type Item = { id: string; group: string; label: string; sub?: string; icon: React.ReactNode; run: () => void; keywords?: string }

const SETTINGS = [
  ['account', 'Konto & Sicherheit', 'passwort profilbild 2fa totp passkey zwei schritte authenticator'], ['personalization', 'Personalisierung', 'hintergrund farbe taskleiste dock'],
  ['users', 'Benutzer', 'konto rolle'], ['access', 'Apps & Freigaben', 'rechte sichtbar familie immich'], ['network', 'Netzwerk', 'ip dhcp hostname'], ['remote', 'Fernzugriff', 'vpn wireguard qr unterwegs'], ['notify', 'Benachrichtigungen', 'ntfy gotify mail push handy'], ['automations', 'Automationen', 'regeln wenn dann'], ['guests', 'Gastzugang', 'babysitter gast link besuch'], ['home', 'Zuhause', 'türklingel klingel strompreis tibber awattar personen anwesenheit'], ['board', 'Kalender & Dienste', 'ical müll abfuhr uptime erreichbarkeit google nextcloud'], ['storage', 'Speicher', 'festplatte disk smart freigabe smb nfs samba time machine netzlaufwerk docker aufräumen prune'], ['ups', 'USV', 'stromausfall batterie nut ups'], ['history', 'Verlauf', 'auslastung cpu ram temperatur diagramm statistik'],
  ['backups', 'Sicherungen', 'backup'], ['system', 'System', 'neustart https ssl zertifikat'], ['logs', 'Logs & Audit', 'protokoll'],
]

type HADevice = { id: string; name: string; area: string; kind: string; status: string }
type C = { id: string; name: string; image: string; state: string }

export function Spotlight({ user }: { user: User }) {
  const isOpen = useSyncExternalStore((l) => { subs.add(l); return () => subs.delete(l) }, () => open)
  const [q, setQ] = useState('')
  const [sel, setSel] = useState(0)
  const [apps, setApps] = useState<App[]>([])
  const [devices, setDevices] = useState<HADevice[]>([])
  const [containers, setContainers] = useState<C[]>([])
  const [help, setHelp] = useState<Article[]>([])
  const input = useRef<HTMLInputElement>(null)
  const admin = user.role === 'admin'
  const access = useAccess()

  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      const typing = t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable
      if ((e.key === 'k' && (e.metaKey || e.ctrlKey)) || (e.key === '/' && !typing)) { e.preventDefault(); set(!open) }
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [])
  useEffect(() => {
    if (!isOpen) return
    setQ(''); setSel(0)
    setTimeout(() => input.current?.focus(), 30)
    get<{ apps: App[] }>('/apps').then((r) => setApps(r.apps.filter((a) => a.installed))).catch(() => {})
    if (canOpen(access, '/smarthome')) get<{ devices: HADevice[] }>('/home/devices').then((r) => setDevices(r.devices.filter((d) => d.status === 'added'))).catch(() => {})
    if (admin) get<C[]>('/docker/containers').then(setContainers).catch(() => {})
    loadArticles().then(setHelp).catch(() => {})
  }, [isOpen, admin])

  const go = (path: string) => () => { set(false); navigate(path) }
  const all = useMemo<Item[]>(() => [
    ...DOCK_APPS.filter((a) => (!a.admin || admin) && canOpen(access, a.path)).map((a) => ({ id: 'app' + a.path, group: 'Apps', label: a.label, icon: <a.icon className="size-4" />, run: go(a.path) })),
    ...apps.map((a) => ({ id: 'inst' + a.id, group: 'Installierte Apps', label: a.name, sub: a.tagline, icon: <img src={apiSrc(`/apps/${a.id}/icon`)} alt="" className="size-5 rounded-md" />,
      run: () => { set(false); if (a.status?.state === 'running' && a.port) window.open(appURL(a), '_blank', 'noopener'); else navigate('/store/' + a.id) } })),
    ...devices.map((d) => ({ id: 'ha' + d.id, group: 'Zuhause', label: d.name, sub: 'aspectra Home', icon: <HousePlug className="size-4" />, run: go('/smarthome') })),
    ...containers.map((c) => ({ id: 'c' + c.id, group: 'Container', label: c.name, sub: c.image, icon: <Box className="size-4" />, run: go('/docker') })),
    ...SETTINGS.filter(([id]) => admin || ['account', 'personalization', 'system'].includes(id)).map(([id, label, kw]) => ({ id: 's' + id, group: 'Einstellungen', label, keywords: kw, icon: <Settings className="size-4" />, run: go('/settings/' + id) })),
    { id: 'x-edit', group: 'Aktionen', label: 'Homescreen bearbeiten', icon: <Pencil className="size-4" />, run: () => { set(false); navigate('/'); setEditMode(true) } },
    { id: 'x-wall', group: 'Aktionen', label: 'Wandtablet-Modus', keywords: 'kiosk dashboard', icon: <Tablet className="size-4" />, run: go('/wall') },
    { id: 'x-dark', group: 'Aktionen', label: 'Hell / Dunkel umschalten', keywords: 'theme modus', icon: <Moon className="size-4" />, run: () => {
      const d = !document.documentElement.classList.contains('dark')
      document.documentElement.classList.toggle('dark', d); localStorage.setItem('aspectra-theme', d ? 'dark' : 'light'); set(false)
    } },
    ...(admin ? [{ id: 'x-power', group: 'Aktionen', label: 'Neustart / Herunterfahren', icon: <Power className="size-4" />, run: go('/settings/system') }] : []),
    { id: 'x-store', group: 'Aktionen', label: 'App Store durchsuchen', icon: <LayoutGrid className="size-4" />, run: go('/store') },
    { id: 'x-plan', group: 'Aktionen', label: '3D-Grundriss', keywords: 'grundriss möbel 3d plan floor', icon: <HousePlug className="size-4" />, run: go('/smarthome/plan') },
    { id: 'x-parcel', group: 'Aktionen', label: 'Paket hinzufügen', keywords: 'paket sendung tracking dhl hermes', icon: <HousePlug className="size-4" />, run: go('/smarthome/parcels') },
    { id: 'x-timer', group: 'Aktionen', label: 'Timer & Wecker', keywords: 'timer wecker alarm eieruhr', icon: <HousePlug className="size-4" />, run: go('/smarthome/timer') },
    ...(admin ? [{ id: 'x-vms', group: 'Aktionen', label: 'Virtuelle Maschinen', keywords: 'vm qemu kvm home assistant os windows linux snapshot', icon: <Monitor className="size-4" />, run: go('/vms') }] : []),
    ...help.filter((a) => admin || !a.admin).map((a) => ({ id: 'h-' + a.id, group: 'Hilfe', label: a.title[LANG], keywords: a.keywords + ' hilfe help ' + a.title.de + ' ' + a.title.en, icon: <CircleHelp className="size-4" />, run: () => { set(false); openHelp(a.id) } })),
  ], [apps, devices, containers, admin, access]) // eslint-disable-line

  const results = useMemo(() => {
    const n = q.trim().toLowerCase()
    if (!n) return all.filter((i) => i.group === 'Apps' || i.group === 'Aktionen')
    return all.filter((i) => `${i.label} ${i.sub ?? ''} ${i.keywords ?? ''}`.toLowerCase().includes(n))
      .sort((a, b) => Number(!a.label.toLowerCase().startsWith(n)) - Number(!b.label.toLowerCase().startsWith(n))).slice(0, 40)
  }, [q, all])
  useEffect(() => setSel(0), [q])

  return (
    <AnimatePresence>
      {isOpen && (
        <motion.div className="fixed inset-0 z-[85] flex justify-center p-4 pt-[12vh]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}>
          <div className="absolute inset-0 bg-[rgb(5_6_13/0.72)]" onClick={() => set(false)} />
          <motion.div role="dialog" aria-label="Suchen" initial={{ y: -12, scale: 0.98 }} animate={{ y: 0, scale: 1 }} exit={{ y: -8, opacity: 0 }}
            className="glass-strong shadow-float relative flex max-h-[70vh] w-full max-w-xl flex-col overflow-hidden rounded-3xl">
            <div className="flex items-center gap-3 border-b border-line px-4">
              <Search className="size-5 shrink-0 text-muted" />
              <input ref={input} value={q} onChange={(e) => setQ(e.target.value)} placeholder="Apps, Geräte, Container, Einstellungen …" aria-label="Suchbegriff"
                onKeyDown={(e) => {
                  if (e.key === 'ArrowDown') { e.preventDefault(); setSel((x) => Math.min(results.length - 1, x + 1)) }
                  else if (e.key === 'ArrowUp') { e.preventDefault(); setSel((x) => Math.max(0, x - 1)) }
                  else if (e.key === 'Enter') results[sel]?.run()
                  else if (e.key === 'Escape') set(false)
                }}
                className="spotlight-input h-14 min-w-0 flex-1 bg-transparent text-[16px] outline-none placeholder:text-muted focus-visible:outline-none" />
              <kbd className="hidden rounded-md bg-chip px-1.5 py-0.5 text-[11px] text-muted sm:block">esc</kbd>
            </div>
            <div className="scroll-thin overflow-y-auto p-2">
              {results.length === 0 && <div className="px-3 py-8 text-center text-sm text-muted">Nichts gefunden</div>}
              {results.map((r, i) => (
                <div key={r.id}>
                  {(i === 0 || results[i - 1].group !== r.group) && <div className="px-3 pb-1 pt-2 text-[11px] font-semibold uppercase tracking-wide text-muted">{r.group}</div>}
                  <button onClick={r.run} onMouseMove={() => setSel(i)}
                    className={cx('flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left text-sm', i === sel && 'bg-chip')}>
                    <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--glass)]">{r.icon}</span>
                    <span className="min-w-0 flex-1"><span className="block truncate font-medium">{r.label}</span>{r.sub && <span className="block truncate text-xs text-muted">{r.sub}</span>}</span>
                    {i === sel && <CornerDownLeft className="size-4 text-muted" />}
                  </button>
                </div>
              ))}
            </div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  )
}
