// Design preview: a fake aspectrad running entirely in the browser.
// Only bundled when VITE_DEMO=1 (make preview); never part of the real UI.
import catalogJson from './catalog.json'
import { DemoErr, extrasRoute } from './extras'
import { systemRoute } from './system'

const icons = import.meta.glob('../../../catalog/apps/*/icon.svg', { query: '?raw', import: 'default', eager: true }) as Record<string, string>
const iconFor = (id: string) => {
  const svg = Object.entries(icons).find(([p]) => p.includes(`/apps/${id}/`))?.[1]
  return svg ? 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg) : placeholder(id, 0)
}

const now = () => Math.floor(Date.now() / 1000)
const T0 = now()
const user: Record<string, any> = { id: 1, username: 'demo', displayName: 'Demo', role: 'admin', createdAt: T0 - 86400 * 30, avatar: 0 }

// ---------- state ----------
type Any = Record<string, any>
const installed: Record<string, { version: string; autoUpdate: boolean; state: string }> = {
  immich: { version: '3.4.1', autoUpdate: false, state: 'running' },
  jellyfin: { version: '10.11.3', autoUpdate: true, state: 'running' },
  'home-assistant': { version: '2026.11.3', autoUpdate: false, state: 'running' },
  syncthing: { version: '2.0', autoUpdate: true, state: 'stopped' },
}
const catalog = catalogJson as Any[]
const users: Any[] = [user, { id: 2, username: 'mia', displayName: 'Mia', role: 'user', createdAt: T0 - 86400 * 9, avatar: 0 }]

// personalization, profile picture, store sources (kept in memory; uploads become blob: URLs)
let prefs: Any = { wallpaper: 'starfield', accent: 'bluebell', blur: 0, dim: 0, dockSize: 'md', motion: 'auto', customWallpaper: 0, dockPosition: 'bottom', dockStyle: 'tile', dockAutoHide: false, dockLabels: false, dockHidden: [], servers: ['local', 'hnas01'], containerTiles: 'full', sections: ['servers', 'home', 'containers', 'apps'], hiddenSections: [], fullscreen: [], clock: true }
const blobs: Record<string, string> = {}
const demoSourceApps: Any[] = [
  { id: 'whoami', name: 'Whoami', version: 'v1.10.1', tagline: 'Zeigt Infos über den Server und die Anfrage', description: 'Kleiner Webserver, der Betriebssystem- und HTTP-Informationen ausgibt. Importiert aus einem CasaOS-App-Katalog.', category: 'tools', port: 8099 },
  { id: 'dashy', name: 'Dashy', version: '3.1.1', tagline: 'Startseite für deine selbst gehosteten Dienste', description: 'Konfigurierbares Dashboard mit Statusanzeigen. Importiert aus einem CasaOS-App-Katalog.', category: 'tools', port: 4000 },
  { id: 'freshrss', name: 'FreshRSS', version: '1.26.3', tagline: 'RSS-Reader für mehrere Benutzer', description: 'Schneller, selbst gehosteter Feed-Reader. Importiert aus einem CasaOS-App-Katalog.', category: 'media', port: 8085 },
]
let sources: Any[] = [{ id: '3f9c1a2b7d4e', name: 'IceWhaleTech/CasaOS-AppStore', url: 'https://github.com/IceWhaleTech/CasaOS-AppStore/archive/HEAD.zip', format: 'casaos', addedAt: T0 - 86400 * 3, updatedAt: T0 - 7200, apps: 3, skipped: 1 }]
const foreignApps = () => sources.flatMap((s) => (s.id === '3f9c1a2b7d4e' ? demoSourceApps : demoSourceApps.slice(0, 1).map((a) => ({ ...a, id: a.id + '-' + s.id.slice(0, 4) })))
  .map((a) => ({ developer: '', website: '', source: '', license: '', icon: 'icon.svg', screenshots: [], featured: false, architectures: ['amd64', 'arm64'], path: '/', requires: { memoryMB: 0, diskGB: 0 }, dependencies: [], conflicts: [], env: [{ key: 'PUID', label: 'Benutzer-ID (PUID)', default: '1000', required: false, secret: false }], critical: false, backup: '', changelog: '', updateNotice: '', notes: 'Importiert aus einem CasaOS-App-Katalog. Nicht von aspectraOS geprüft.', availability: { installable: true, reasons: [] }, ...a, sourceId: s.id, sourceName: s.name, unverified: true })))
let settings: Any = { autoCheck: true, checkHours: 12, autoApps: 'selected', windowStart: '03:00', windowEnd: '05:00', notifySuccess: true, notifyFailure: true, autoDocker: false, autoSystem: false, paused: false }
let hostname = 'aspectra'
let jobId = 40
const jobs: Any[] = [
  job('app-update', 'jellyfin', 'succeeded', { fromVersion: '10.11.2', toVersion: '10.11.3', trigger: 'auto', startedAt: T0 - 86400 * 2 }),
  job('app-update', 'nextcloud', 'rolled_back', { fromVersion: '32.0.2', toVersion: '32.0.3', error: 'Healthcheck nach 180 s fehlgeschlagen', recovery: 'Vorherige Images und Konfiguration wiederhergestellt', startedAt: T0 - 86400 * 5 }),
  job('system-update', 'debian', 'succeeded', { startedAt: T0 - 86400 * 8 }),
]
const notes: Any[] = [
  { id: 3, ts: T0 - 3600, level: 'info', title: 'Update verfügbar', body: 'Immich 3.4.2 ist bereit zur Installation.', read: false },
  { id: 2, ts: T0 - 86400 * 2, level: 'success', title: 'Jellyfin aktualisiert', body: '10.11.2 → 10.11.3 (automatisch)', read: true },
  { id: 1, ts: T0 - 86400 * 5, level: 'error', title: 'Nextcloud-Update zurückgerollt', body: 'Healthcheck fehlgeschlagen, vorige Version läuft wieder.', read: true },
]

function job(kind: string, target: string, status: string, extra: Any = {}): Any {
  const startedAt = extra.startedAt ?? now()
  return { id: ++jobId, kind, target, trigger: 'manual', status, step: status === 'running' ? 'Wird vorbereitet' : 'Fertig', progress: status === 'running' ? 0 : 100,
    fromVersion: '', toVersion: '', fromDigests: '', toDigests: '', error: '', recovery: '', user: 'demo', startedAt, finishedAt: status === 'running' ? 0 : startedAt + 74, ...extra }
}

function appView(a: Any): Any {
  const i = installed[a.id]
  const out: Any = { ...a, installed: !!i, autoUpdate: i?.autoUpdate ?? false, busy: jobs.some((j) => j.target === a.id && j.status === 'running') }
  if (a.id === 'immich') out.version = '3.4.2'
  if (i) {
    out.installedVersion = i.version
    out.status = { state: i.state, containers: [{ name: `aspectra-app-${a.id}-server-1`, state: i.state === 'running' ? 'running' : 'exited', health: i.state === 'running' ? 'healthy' : '' }] }
    out.config = {}
  }
  if (a.id === 'pihole' && installed['adguard-home']) out.availability = { installable: false, reasons: ['Konflikt mit AdGuard Home'] }
  return out
}

function updates(): Any {
  const apps = installed.immich?.version === '3.4.1'
    ? [{ id: 'immich', name: 'Immich', installedVersion: '3.4.1', availableVersion: '3.4.2', catalogUpdate: true, imageUpdates: ['ghcr.io/immich-app/immich-server'], notice: 'Diese Version führt eine Datenbankmigration aus. Ein Zurückrollen stellt die Daten nicht wieder her.', critical: true, changelog: 'Schnellere Gesichtserkennung, Fehlerbehebungen bei der Zeitleiste.', checkErrors: [] }]
    : []
  return {
    lastCheck: now() - 1200, apps,
    docker: { installed: '29.9.3', available: '29.10.0', update: true },
    compose: { installed: '5.8.0', available: '5.8.0', update: false },
    system: { installed: 'Debian 13.4', available: 'Debian 13.4', update: true },
    systemPackages: ['openssl 3.5.4-1~deb13u2', 'libc6 2.41-12+deb13u1', 'tzdata 2026c-0+deb13u1'],
    aspectra: { installed: selfVersion, available: '0.2.0', update: selfVersion !== '0.2.0' },
    rebootNeeded: false, count: apps.length + 3 + (selfVersion !== '0.2.0' ? 1 : 0) + hostUpdates().reduce((n, h) => n + h.containers.filter((c: Any) => c.update).length, 0),
    hosts: hostUpdates(),
    local: [{ id: 'b41c0e2f9a77', name: 'media-tools-ffmpeg-1', image: 'linuxserver/ffmpeg:7.1', update: true }],
  }
}

// ---------- fake live channel ----------
const sockets = new Set<FakeWS>()
const emit = (type: string, data: unknown) => sockets.forEach((s) => s.onmessage?.({ data: JSON.stringify({ type, data }) } as MessageEvent))

let cpu = 18, net = 400_000
function stats(): Any {
  cpu = Math.max(3, Math.min(92, cpu + (Math.random() - 0.5) * 14))
  net = Math.max(20_000, Math.min(9_000_000, net * (0.7 + Math.random() * 0.6)))
  return { ts: now(), cpu, load: [cpu / 25, cpu / 30, cpu / 35], memTotal: 16e9, memUsed: 6.4e9 + Math.random() * 3e8,
    diskTotal: 1.9e12, diskUsed: 742e9, netRx: net * 0.8, netTx: net * 0.2, tempC: 44 + cpu / 6, uptime: now() - T0 + 86400 * 6 + 3600 * 5 }
}
setInterval(() => emit('stats', stats()), 2000)

class FakeWS {
  onopen: ((e: Event) => void) | null = null
  onmessage: ((e: MessageEvent) => void) | null = null
  onclose: ((e: CloseEvent) => void) | null = null
  onerror: ((e: Event) => void) | null = null
  readyState = 0
  constructor() {
    sockets.add(this)
    setTimeout(() => {
      this.readyState = 1
      this.onopen?.(new Event('open'))
      const seed = Array.from({ length: 40 }, stats)
      seed.forEach((s, i) => this.onmessage?.({ data: JSON.stringify(i === 0 ? { type: 'hello', data: { jobs: [], stats: s } } : { type: 'stats', data: s }) } as MessageEvent))
    }, 50)
  }
  send() {}
  close() { sockets.delete(this); this.readyState = 3; this.onclose?.(new CloseEvent('close')) }
}

class FakeES {
  onmessage: ((e: MessageEvent) => void) | null = null
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  private ids: string[]
  private send = () => this.onmessage?.({ data: JSON.stringify({ id: this.ids[Math.floor(Math.random() * this.ids.length)], ...logLine() }) } as MessageEvent)
  private t = setInterval(this.send, 900)
  constructor(url: string) { this.ids = (new URLSearchParams(url.split('?')[1]).get('ids') ?? '').split(','); setTimeout(() => { this.onopen?.(); for (let i = 0; i < 18; i++) this.send() }, 150) }
  close() { clearInterval(this.t) }
}

let seqNo = 0
function logLine(i = 0) {
  const msgs = ['\x1b[32m[Nest] 7  - \x1b[39m\x1b[32mLOG\x1b[39m \x1b[33m[Api:Bootstrap]\x1b[39m \x1b[32mImmich Server is listening on http://[::1]:2283\x1b[39m', 'GET /api/server/ping 200 2ms', 'Thumbnail generated for asset', 'Library scan finished (0 new files)', 'WARN slow query took 812ms', 'Job queue idle']
  const m = msgs[Math.floor(Math.random() * msgs.length) + 0 * i]
  return { stream: m.startsWith('WARN') ? 'stderr' : 'stdout', line: `${new Date().toISOString().replace('Z', String(seqNo++ % 1e6).padStart(6, '0') + 'Z')} ${m}` }
}

function runJob(kind: string, target: string, extra: Any = {}, onDone?: () => void): Any {
  const j = job(kind, target, 'running', extra)
  jobs.unshift(j)
  const steps = ['Sicherung wird erstellt', 'Images werden geladen', 'Container werden gestartet', 'Healthcheck']
  let n = 0
  const tick = setInterval(() => {
    n++
    if (n <= steps.length) Object.assign(j, { step: steps[n - 1], progress: Math.round((n / (steps.length + 1)) * 100) })
    else {
      clearInterval(tick)
      Object.assign(j, { status: 'succeeded', step: 'Fertig', progress: 100, finishedAt: now() })
      onDone?.()
      emit('updates', {})
    }
    emit('job', { ...j })
  }, 900)
  return { ...j }
}

// ---------- docker fixtures ----------
const ctr = (name: string, image: string, state: string, extra: Any = {}): Any => ({
  id: (name + '0'.repeat(64)).replace(/[^a-f0-9]/g, 'a').slice(0, 64), name, image, state, status: state === 'running' ? 'Up 6 days' : 'Exited (0) 2 hours ago',
  health: state === 'running' && extra.health !== '' ? 'healthy' : '', created: T0 - 86400 * 6, ports: [], origin: 'app', ...extra,
})
const containers = () => [
  ctr('aspectra-app-immich-server-1', 'ghcr.io/immich-app/immich-server:v3.4.1', 'running', { appId: 'immich', project: 'aspectra-app-immich', service: 'server', ports: [{ IP: '0.0.0.0', PrivatePort: 2283, PublicPort: 2283, Type: 'tcp' }] }),
  ctr('aspectra-app-immich-ml-1', 'ghcr.io/immich-app/immich-machine-learning:v3.4.1', 'running', { appId: 'immich', project: 'aspectra-app-immich', service: 'machine-learning' }),
  ctr('aspectra-app-immich-db-1', 'ghcr.io/immich-app/postgres:14-vectorchord0.4.3', 'running', { appId: 'immich', project: 'aspectra-app-immich', service: 'database' }),
  ctr('aspectra-app-jellyfin-server-1', 'jellyfin/jellyfin:10.11.3', 'running', { appId: 'jellyfin', project: 'aspectra-app-jellyfin', service: 'server', ports: [{ IP: '0.0.0.0', PrivatePort: 8096, PublicPort: 8096, Type: 'tcp' }] }),
  ctr('aspectra-app-home-assistant-server-1', 'homeassistant/home-assistant:2026.11.3', 'running', { appId: 'home-assistant', project: 'aspectra-app-home-assistant', service: 'server' }),
  ctr('aspectra-app-syncthing-server-1', 'syncthing/syncthing:2.0', installed.syncthing?.state === 'running' ? 'running' : 'exited', { appId: 'syncthing', project: 'aspectra-app-syncthing', service: 'server' }),
  ctr('portainer-agent', 'portainer/agent:2.27', 'running', { origin: 'manual', health: '' }),
  ctr('media-tools-ffmpeg-1', 'linuxserver/ffmpeg:7.1', 'exited', { origin: 'compose', project: 'media-tools', service: 'ffmpeg' }),
]
const images = [
  ['ghcr.io/immich-app/immich-server:v3.4.1', 1.9e9, 1], ['ghcr.io/immich-app/immich-machine-learning:v3.4.1', 2.4e9, 1],
  ['jellyfin/jellyfin:10.11.3', 1.2e9, 1], ['homeassistant/home-assistant:2026.11.3', 1.8e9, 1], ['syncthing/syncthing:2.0', 3.9e7, 1],
  ['jellyfin/jellyfin:10.11.2', 1.2e9, 0], ['portainer/agent:2.27', 1.7e8, 1],
].map(([t, s, u], i) => ({ Id: 'sha256:' + String(i).repeat(64), RepoTags: [t], RepoDigests: [], Created: T0 - 86400 * (10 + i), Size: s, Containers: -1, inUse: u }))

// ---------- photos fixtures ----------
const hues = [12, 28, 200, 160, 280, 340, 45, 190, 120, 230]
function placeholder(seed: string, kind: number) {
  let h = 0
  for (const c of seed) h = (h * 31 + c.charCodeAt(0)) >>> 0
  const a = hues[h % hues.length], b = (a + 40 + (h % 60)) % 360
  const circle = kind === 1 ? `<circle cx="50" cy="42" r="18" fill="hsl(${a} 30% 92% / .7)"/><ellipse cx="50" cy="96" rx="34" ry="26" fill="hsl(${a} 30% 92% / .7)"/>` :
    `<circle cx="${20 + (h % 60)}" cy="${18 + (h % 20)}" r="9" fill="hsl(50 100% 92% / .8)"/><path d="M0 80 L${30 + (h % 20)} ${45 + (h % 15)} L60 70 L${75 + (h % 10)} 52 L100 75 V100 H0Z" fill="hsl(${b} 35% 22% / .55)"/>`
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" preserveAspectRatio="xMidYMid slice"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="hsl(${a} 70% 62%)"/><stop offset="1" stop-color="hsl(${b} 65% 38%)"/></linearGradient></defs><rect width="100" height="100" fill="url(#g)"/>${circle}</svg>`
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg)
}
const cities = ['Berlin', 'Lissabon', 'München', 'Wien', 'Kopenhagen']
const assets = Array.from({ length: 140 }, (_, i) => {
  const d = new Date(Date.now() - i * 86400e3 * 1.7 - (i % 5) * 3600e3)
  const [w, h] = [[4032, 3024], [3024, 4032], [1920, 1080], [3024, 4032], [4032, 3024], [2048, 2048]][i % 6]
  return { id: `a${String(i).padStart(4, '0')}`, type: i % 11 === 3 ? 'VIDEO' : 'IMAGE', originalFileName: i % 3 ? `IMG_${4200 - i}.HEIC` : `IMG_${4200 - i}.jpg`, originalMimeType: i % 3 ? 'image/heic' : 'image/jpeg',
    fileCreatedAt: d.toISOString(), localDateTime: d.toISOString(), width: w, height: h, thumbhash: null, livePhotoVideoId: i % 5 === 1 ? `a${String(i).padStart(4, '0')}` : null,
    isFavorite: i % 7 === 0, duration: i % 11 === 3 ? 14000 : null, people: i % 4 === 0 ? [{ id: 'p0', name: 'Mia' }, { id: 'p2', name: 'Lea' }] : [],
    exifInfo: { city: cities[i % 5], state: null, country: i % 5 === 1 ? 'Portugal' : 'Deutschland', make: 'Apple', model: 'iPhone 17 Pro', lensModel: 'iPhone 17 Pro back camera 6.86mm f/1.78', fNumber: 1.8, exposureTime: '1/120', iso: 64, focalLength: 6.9, exifImageWidth: w, exifImageHeight: h, fileSizeInByte: 2_400_000 + i * 1000 } }
})
const spots: [string, string, number, number, number][] = [['Berlin', 'Deutschland', 52.52, 13.4, 26], ['München', 'Deutschland', 48.14, 11.57, 14], ['Lissabon', 'Portugal', 38.71, -9.14, 24], ['Wien', 'Österreich', 48.21, 16.37, 11], ['Kopenhagen', 'Dänemark', 55.68, 12.57, 9], ['New York', 'USA', 40.75, -73.98, 13], ['Kyoto', 'Japan', 35.01, 135.77, 12], ['Kapstadt', 'Südafrika', -33.92, 18.42, 8], ['Reykjavík', 'Island', 64.15, -21.94, 7], ['Marrakesch', 'Marokko', 31.63, -8, 6], ['Cusco', 'Peru', -13.53, -71.97, 5], ['Sydney', 'Australien', -33.87, 151.21, 5]]
const mapPhotos = spots.flatMap(([city, country, lat, lon, n], s) => Array.from({ length: n }, (_, i) => ({ id: assets[(s * 11 + i) % assets.length].id + (s ? `-${s}` : ''), city, country, lat: lat + Math.sin(i * 7.3 + s) * 0.05, lon: lon + Math.cos(i * 4.1 + s) * 0.07 })))
;(globalThis as Any).__demoEarth = Object.fromEntries(Object.entries(import.meta.glob('../../../backend/internal/photos/earth/*.jpg', { eager: true, query: '?url', import: 'default' })).map(([k, v]) => [k.replace(/^.*\/|\.jpg$/g, '').replaceAll('_', '/'), v]))
const albums = ['Sommer am See', 'Portugal 2026', 'Familie', 'Konzerte', 'Garten'].map((n, i) => ({ id: `al${i}`, albumName: n, assetCount: 12 + i * 7, albumThumbnailAssetId: assets[i * 9].id, startDate: assets[i * 9 + 8].fileCreatedAt, endDate: assets[i * 9].fileCreatedAt }))
const people = ['Mia', 'Jonas', 'Lea', 'Opa Karl', 'Sofia', 'Ben', '', '', ''].map((n, i) => ({ id: `p${i}`, name: n, isHidden: false }))
const favs: Record<string, boolean> = {}
function photoFilter(q: URLSearchParams) {
  let list = assets
  if (q.get('favorite') === '1') list = list.filter((a) => favs[a.id] ?? a.isFavorite)
  const al = q.get('albumId'); if (al) { const i = +al.slice(2); list = list.slice(i * 9, i * 9 + albums[i].assetCount) }
  const pe = q.get('personId'); if (pe) list = list.filter((_, i) => i % 3 === +pe.slice(1) % 3)
  return list
}

// ---------- media URLs (img src) ----------
;(globalThis as Any).__demoSrc = (p: string) => {
  let m = p.match(/^\/apps\/([^/]+)\/icon/)
  if (m) return iconFor(m[1])
  if (p.startsWith('/printing/')) return placeholder(p.includes('camera') ? 'cam' : p, 0)
  if (p.startsWith('/home/camera/')) return placeholder('garten', 0)
  if (p.startsWith('/remote/qr')) return placeholder('qr', 0)
  if (p.startsWith('/profile/wallpaper')) return blobs.wallpaper ?? ''
  if (/^\/users\/1\/avatar/.test(p)) return blobs.avatar ?? ''
  m = p.match(/^\/photos\/media\/(\w+)\/(.+)$/)
  if (m) return placeholder(m[2], m[1] === 'person' ? 1 : 0)
  return 'data:text/plain,Demo'
}

// ---------- request router ----------
class DemoError extends Error {}
let selfVersion = '0.1.0'
const selfStatus = () => ({
  installed: selfVersion, update: selfVersion !== '0.2.0', repo: 'aspectra-world/01_aspectraOS', channel: 'stable', tokenSet: false, signed: true, managed: true,
  canInstall: selfVersion !== '0.2.0', checkedAt: now() - 600,
  release: { version: '0.2.0', tag: 'v0.2.0', name: 'aspectraOS 0.2.0', url: 'https://github.com/aspectra-world/01_aspectraOS/releases', published: new Date(Date.now() - 86400e3).toISOString(), prerelease: false, size: 21e6,
    notes: '- aspectraOS aktualisiert sich selbst aus GitHub-Releases\n- Docker-Hosts per aspectra-agent einbinden\n- Fehlerbehebungen' },
})
const remoteHosts: Any[] = [
  { id: 'hnas01', name: 'NAS', url: 'https://192.168.1.20:7443', fingerprint: 'ab'.repeat(32), addedAt: T0 - 86400 * 3, online: true, version: '28.5.1', containers: 5, running: 4 },
  { id: 'hpi001', name: 'Raspberry Pi', url: 'https://192.168.1.31:7443', fingerprint: 'cd'.repeat(32), addedAt: T0 - 86400, online: false, containers: 0, running: 0, error: 'Docker nicht erreichbar: dial tcp 192.168.1.31:7443: connect: no route to host' },
]
const remoteContainers = () => [
  ctr('samba', 'dperson/samba:latest', 'running', { origin: 'manual', health: '' }),
  ctr('paperless-webserver-1', 'ghcr.io/paperless-ngx/paperless-ngx:2.18', 'running', { origin: 'compose', project: 'paperless', service: 'webserver', ports: [{ IP: '0.0.0.0', PrivatePort: 8000, PublicPort: 8010, Type: 'tcp' }] }),
  ctr('paperless-db-1', 'postgres:17', 'running', { origin: 'compose', project: 'paperless', service: 'db' }),
  ctr('paperless-broker-1', 'redis:7', 'running', { origin: 'compose', project: 'paperless', service: 'broker' }),
  ctr('restic-backup', 'restic/restic:0.18', 'exited', { origin: 'manual', health: '' }),
]

const updatedRemote = new Set<string>()
function hostUpdates(): Any[] {
  return [
    { id: 'hnas01', name: 'NAS', online: true, agentVersion: '0.14.0', canUpdate: true, checked: 5, systemState: 'ok', system: { os: 'Debian GNU/Linux 13 (trixie)', kernel: '6.12.43+deb13-amd64', supported: true, reboot: true, running: false, docker: true,
      packages: [['docker-ce', '5:28.5.1-1', '5:29.1.3-1'], ['libssl3t64', '3.5.1-1', '3.5.4-1~deb13u1', 1], ['linux-image-amd64', '6.12.43-1', '6.12.57-1', 1], ['openssh-server', '1:10.0p1-7', '1:10.0p1-7+deb13u1'], ['tzdata', '2025b-4', '2026c-0+deb13u1']].map(([name, from, to, s]) => ({ name, from, to, security: !!s })) },
      containers: remoteContainers().filter((c) => ['paperless-webserver-1', 'samba'].includes(c.name) && !updatedRemote.has(c.name)).map((c) => ({ id: c.id, name: c.name, image: c.image, update: true })) },
    { id: 'hpi001', name: 'Raspberry Pi', online: false, agentVersion: '', canUpdate: false, checked: 0, error: 'Docker nicht erreichbar: no route to host', containers: [] },
  ]
}
let pins: Any[] = [{ host: '', name: 'aspectra-app-immich-server-1' }, { host: 'hnas01', name: 'paperless-webserver-1' }, { host: '', name: 'aspectra-app-jellyfin-server-1' }, { host: 'hnas01', name: 'restic-backup' }]
function pinViews(): Any[] {
  return pins.map((p) => {
    const list = p.host ? remoteContainers() : containers()
    const c = list.find((x) => x.name === p.name)
    const hostName = p.host ? remoteHosts.find((h) => h.id === p.host)?.name ?? '?' : 'Dieser Server'
    if (!c) return { ...p, hostName, hostAddr: '', found: false, ports: [], cpu: 0, mem: 0, memLimit: 0, error: 'Container nicht gefunden' }
    const run = c.state === 'running'
    return { ...p, hostName, hostAddr: p.host ? '192.168.1.20' : '', found: true, id: c.id, image: c.image, state: c.state, status: c.status, health: c.health, ports: c.ports,
      cpu: run ? Math.random() * 12 : 0, mem: run ? 2.5e8 + Math.random() * 6e8 : 0, memLimit: 8e9 }
  })
}

// ---------- aspectra Printing ----------
const pStart = Date.now()
const printerLive = () => {
  const prog = Math.min(99, ((Date.now() - pStart) / 1000 / 600) * 100 + 37)
  return {
    connection: 'online', error: '', lastReport: Date.now(), firmware: '01.04.00.00',
    status: { state: 'RUNNING', progress: Math.round(prog), remainingMinutes: Math.round((100 - prog) * 0.9), job: 'Segelboot', file: '/data/Metadata/plate_1.gcode', layer: Math.round(prog * 1.2), totalLayers: 120,
      nozzle: 219.6, nozzleTarget: 220, bed: 65, bedTarget: 65, speed: 2, light: true, fan: 87, wifi: '-48dBm', errors: [] },
    trays: [
      { slot: '0-0', empty: false, material: 'PLA', color: '#e53935', brand: 'PLA Basic', remain: 79, uuid: null, tagUid: 'A1B2', weightG: 1000 },
      { slot: '0-1', empty: false, material: 'PLA', color: '#1e88e5', brand: 'PLA Basic', remain: 45, uuid: null, tagUid: null, weightG: 1000 },
      { slot: '0-2', empty: false, material: 'PETG', color: '#212121', brand: '', remain: null, uuid: null, tagUid: null, weightG: null },
      { slot: '0-3', empty: true, material: '', color: '#808080', brand: '', remain: null, uuid: null, tagUid: null, weightG: null },
    ],
  }
}
const demoPrints = ['Segelboot', 'Kabelhalter', 'Vase spiral', 'Benchy', 'Werkzeughalter', 'Gehäuse Deckel', 'Zahnrad 32T', 'Schlüsselanhänger'].map((job, i) => ({
  id: i + 1, printerId: 1, job, startedAt: Date.now() - (i + 1) * 86400e3 * 1.3, endedAt: Date.now() - (i + 1) * 86400e3 * 1.3 + (40 + i * 13) * 60000,
  result: i === 3 ? 'failed' : i === 6 ? 'stopped' : 'finished', progress: i === 3 ? 42 : i === 6 ? 70 : 100, layers: 120, estimatedMinutes: 45, predictedSeconds: (38 + i * 12) * 60,
  weightGrams: 10 + i * 6, outcome: i % 4 === 0 ? 'good' : null, notes: '', fileState: 'stored', hasThumbnail: true, grams: 10 + i * 6, costCents: 23 + i * 14,
  energyKwh: 0.05 + i * 0.02, energyCents: 2 + i, tags: i % 3 === 0 ? ['geschenk'] : [], failureReason: i === 3 ? 'adhesion' : null, runs: 1, photos: 1,
  filaments: [{ material: 'PLA', color: i % 2 ? '#1e88e5' : '#e53935', grams: 10 + i * 6, slot: '0-0', spoolId: 1, spoolName: 'PLA Rot', costCents: 23 + i * 14 }],
}))
function printingRoute(method: string, p: string): unknown {
  const g = (re: RegExp) => method === 'GET' && re.test(p)
  if (g(/^\/printing\/printers$/)) return [{ id: 1, name: 'Bambu Lab A1', host: '192.168.1.40', serial: '03919A3B0000001', source: 'lan', live: printerLive(), messages: [] }]
  if (g(/^\/printing\/printers\/1\/temperatures/)) return Array.from({ length: 60 }, (_, i) => ({ at: Date.now() - (60 - i) * 360000, nozzle: i > 40 ? 219 + Math.random() : 25 + i * 0.1, nozzleTarget: i > 40 ? 220 : 0, bed: i > 40 ? 65 : 24, bedTarget: i > 40 ? 65 : 0 }))
  if (g(/^\/printing\/printers\/1\/errors/)) return []
  if (g(/^\/printing\/power$/)) return { available: true, on: true, error: null, autoOff: { enabled: true, waiting: false, problem: null } }
  if (g(/^\/printing\/settings\/slicer/)) return { url: '' }
  if (g(/^\/printing\/library$/)) return [{ id: 1, name: 'Segelboot', size: 2_400_000, createdAt: Date.now() - 86400e3, plates: [{ index: 1, predictionSeconds: 2730, weightGrams: 14.2, filaments: [{ type: 'PLA', color: '#e53935', grams: 11.6 }, { type: 'PLA', color: '#1e88e5', grams: 2.6 }] }] },
    { id: 2, name: 'Kabelhalter (4x)', size: 900_000, createdAt: Date.now() - 3 * 86400e3, plates: [{ index: 1, predictionSeconds: 3900, weightGrams: 32, filaments: [{ type: 'PETG', color: '#212121', grams: 32 }] }] }]
  if (g(/^\/printing\/queue$/)) return { printerFree: false, items: [{ id: 1, position: 1, source: 'library', refId: 2, plate: 1, name: 'Kabelhalter (4x)', state: 'waiting', error: null, createdAt: Date.now(), startedAt: null }] }
  if (g(/^\/printing\/queue\/supply/)) return { state: 'ok', supplies: [] }
  if (g(/^\/printing\/prints\?/) || g(/^\/printing\/prints$/)) return { total: demoPrints.length, prints: demoPrints }
  let m = p.match(/^\/printing\/prints\/(\d+)$/)
  if (method === 'GET' && m) return demoPrints.find((x) => x.id === +m![1])
  if (g(/^\/printing\/prints\/\d+\/photos/)) return [{ id: 1, type: 'image/jpeg', source: 'camera', createdAt: Date.now() }]
  if (g(/^\/printing\/prints\/\d+\/timelapse/)) return { video: null }
  if (g(/^\/printing\/tags/)) return [{ tag: 'geschenk', count: 3 }]
  if (g(/^\/printing\/stats\/calendar/)) return { from: '', total: 41, activeDays: 27, longestStreak: 5, currentStreak: 2, days: Array.from({ length: 371 }, (_, i) => ({ day: new Date(Date.now() - (370 - i) * 86400e3).toISOString().slice(0, 10), prints: (i * 7919) % 11 > 8 ? 2 : (i * 7919) % 11 > 6 ? 1 : 0, finished: 1, failed: 0, hours: 1 })) }
  if (g(/^\/printing\/stats/)) return { prints: 23, finished: 19, failed: 2, stopped: 2, successRate: 0.83, hours: 31.5, grams: 612, costCents: 1380, pricedPrints: 20, energyKwh: 2.4, energyCents: 77, meteredPrints: 20, good: 12, reject: 1,
    materials: [{ material: 'PLA', grams: 480, costCents: 1100 }, { material: 'PETG', grams: 132, costCents: 280 }], colors: [{ material: 'PLA', color: '#e53935', grams: 300 }, { material: 'PLA', color: '#1e88e5', grams: 180 }, { material: 'PETG', color: '#212121', grams: 132 }],
    timeline: Array.from({ length: 30 }, (_, i) => ({ bucket: new Date(Date.now() - (29 - i) * 86400e3).toISOString().slice(0, 10), finished: i % 3 ? 1 : 0, failed: i === 12 ? 1 : 0, stopped: 0, grams: 20 })),
    failureReasons: [{ reason: 'adhesion', count: 2 }], unexplained: 2, mostPrinted: [{ job: 'Kabelhalter', count: 4, failed: 0 }], estimate: { prints: 19, median: 1.06 }, expensive: [] }
  if (g(/^\/printing\/spools/)) return [{ id: 1, material: 'PLA', color: '#e53935', colorName: 'Rot', brand: 'Bambu Lab', weightG: 1000, remainingG: 788, priceCents: 2299, status: 'active', amsSlot: '0-0', tagUid: 'A1B2', notes: '', createdAt: 0 },
    { id: 2, material: 'PLA', color: '#1e88e5', colorName: 'Blau', brand: 'PLA Basic', weightG: 1000, remainingG: 450, priceCents: 1999, status: 'active', amsSlot: '0-1', tagUid: null, notes: '', createdAt: 0 },
    { id: 3, material: 'PETG', color: '#212121', colorName: 'Schwarz', brand: 'Sunlu', weightG: 1000, remainingG: 120, priceCents: 1799, status: 'active', amsSlot: '0-2', tagUid: null, notes: '', createdAt: 0 }]
  if (g(/^\/printing\/maintenance$/)) return { printers: [{ id: 2, name: 'Bambu Lab P2S', hours: 412.5, plan: { model: 'P2S', wiki: '#', tasks: [] } }, { id: 1, name: 'Bambu Lab A1', hours: 31.5, plan: { model: 'A1', wiki: '#', tasks: [{ name: 'Gewindespindeln fetten' }] } }], tasks: [
    { id: 6, printerId: 2, name: 'Düse und Abstreifer prüfen', everyHours: null, everyDays: 30, doneAt: Date.now() - 33 * 86400e3, notes: 'Reste an Düse und Silikonsocke entfernen. Socke und Abstreifer ersetzen, wenn sie gerissen, hart oder lose sind.', hoursSince: 80, daysSince: 33, used: 1.10, state: 'due' },
    { id: 3, printerId: 2, name: 'X- und Y-Achse reinigen und ölen', everyHours: 150, everyDays: 90, doneAt: Date.now() - 62 * 86400e3, notes: 'Drucker ausschalten und abkühlen lassen. Stangen mit Alkohol und fusselfreiem Tuch abwischen, dünn Öl auftragen, Druckkopf einige Male hin und her schieben, Überschuss abwischen. Öl, kein Fett. Kein Öl auf die Riemen.', hoursSince: 162, daysSince: 62, used: 1.08, state: 'due' },
    { id: 8, printerId: 2, name: 'Lüfter und Druckraum reinigen', everyHours: null, everyDays: 30, doneAt: Date.now() - 28 * 86400e3, notes: 'Staub und Filamentreste entfernen. Lüfterräder beim Ausblasen festhalten.', hoursSince: 66, daysSince: 28, used: 0.93, state: 'soon' },
    { id: 5, printerId: 2, name: 'Riemen und Umlenkrollen prüfen', everyHours: null, everyDays: 30, doneAt: Date.now() - 26 * 86400e3, notes: 'Riemen auf Risse und Abrieb ansehen. Quietscht eine Rolle, einen Tropfen Öl an ihre Achse geben, nicht auf den Riemen.', hoursSince: 60, daysSince: 26, used: 0.87, state: 'ok' },
    { id: 9, printerId: 2, name: 'Aktivkohlefilter prüfen', everyHours: null, everyDays: 90, doneAt: Date.now() - 62 * 86400e3, notes: 'Ersetzen, wenn er stark verschmutzt ist oder es riecht. Mit ABS und ASA öfter nachsehen.', hoursSince: 162, daysSince: 62, used: 0.69, state: 'ok' },
    { id: 4, printerId: 2, name: 'Z-Achse fetten und ölen', everyHours: 360, everyDays: 150, doneAt: Date.now() - 62 * 86400e3, notes: 'Druckbett ganz nach unten fahren, dann ausschalten. Alle drei Gewindespindeln und die Führungsstangen sauber wischen. Fett auf die Spindeln, Öl auf die Stangen. Danach das Druckbett einmal hoch und runter fahren.', hoursSince: 214, daysSince: 62, used: 0.59, state: 'ok' },
    { id: 7, printerId: 2, name: 'Schneidmesser und AMS prüfen', everyHours: null, everyDays: 30, doneAt: Date.now() - 12 * 86400e3, notes: 'Messer ersetzen, wenn das Filament ausfranst oder das Entladen hakt. Im AMS Staub und Filamentreste entfernen, Trockenmittel prüfen.', hoursSince: 28, daysSince: 12, used: 0.40, state: 'ok' },
    { id: 10, printerId: 2, name: 'Kameralinse reinigen', everyHours: null, everyDays: 180, doneAt: Date.now() - 62 * 86400e3, notes: 'Mit einem Mikrofasertuch abwischen.', hoursSince: 162, daysSince: 62, used: 0.34, state: 'ok' },
    { id: 1, printerId: 1, name: 'Bauteillüfter reinigen', everyHours: null, everyDays: 7, doneAt: Date.now() - 8 * 86400e3, notes: 'Luftkanal säubern.', hoursSince: 9, daysSince: 8, used: 1.14, state: 'due' },
    { id: 2, printerId: 1, name: 'X-Schiene reinigen und ölen', everyHours: null, everyDays: 30, doneAt: Date.now() - 12 * 86400e3, notes: '', hoursSince: 14, daysSince: 12, used: 0.4, state: 'ok' }] }
  if (g(/^\/printing\/settings\/(print-options)/)) return { timelapse: false, bedLevelling: true, flowCalibration: false }
  if (g(/^\/printing\/settings\/cloud/)) return { signedIn: false, pending: null }
  if (g(/^\/printing\/settings\/homeassistant/)) return { connected: true, url: 'http://homeassistant.local:8123' }
  if (g(/^\/printing\/settings\/energy/)) return { entity: 'sensor.drucker_energy', centsPerKWh: 32, powerSwitch: 'switch.drucker' }
  if (method !== 'GET' && p.startsWith('/printing/')) return { ok: true }
  return undefined
}

// ---------- aspectra Home ----------
const homeAreas = [{ id: 'buero', name: 'Büro' }, { id: 'garten', name: 'Garten' }, { id: 'kueche', name: 'Küche' }, { id: 'schlafzimmer', name: 'Schlafzimmer' }, { id: 'wohnzimmer', name: 'Wohnzimmer' }]
const ent = (id: string, name: string, state: string, attributes: Any = {}) => ({ id, domain: id.split('.')[0], name, state, attributes, changed: new Date(0).toISOString() })
const sens = (id: string, name: string, cls: string, unit: string, v: string) => ent(id, name, v, { device_class: cls, unit_of_measurement: unit })
const lamp = (id: string, name: string, color: boolean, on = true) => ent(id, name, on ? 'on' : 'off', color
  ? { brightness: on ? 180 : null, color_mode: 'hs', hs_color: [32, 70], supported_color_modes: ['color_temp', 'hs'], min_color_temp_kelvin: 2000, max_color_temp_kelvin: 6500 }
  : { brightness: on ? 140 : null, color_mode: 'brightness', supported_color_modes: ['brightness'] })
const dev = (id: string, name: string, area: string, kind: string, status: string, entities: Any[], extra: Any = {}) => ({ id, name, area, kind, status, entities, options: { readOnly: false, confirm: false }, ...extra })
const plugDev = (id: string, name: string, area: string, slug: string, on: boolean, w: string, kwh: string, status = 'added') =>
  dev(id, name, area, 'switch', status, [ent(`switch.${slug}`, name, on ? 'on' : 'off'), sens(`sensor.${slug}_power`, 'Leistung', 'power', 'W', w), sens(`sensor.${slug}_energy`, 'Energie', 'energy', 'kWh', kwh)],
    { manufacturer: 'Shelly', model: 'Plus Plug S', power: `sensor.${slug}_power`, energy: `sensor.${slug}_energy` })
const homeDevices: Any[] = [
  dev('d01', 'Stehlampe', 'wohnzimmer', 'light', 'added', [lamp('light.stehlampe', 'Stehlampe', true)], { manufacturer: 'Philips', model: 'Hue Go' }),
  dev('d02', 'Deckenlicht', 'wohnzimmer', 'light', 'added', [lamp('light.deckenlicht', 'Deckenlicht', false, false)], { manufacturer: 'IKEA' }),
  plugDev('d03', 'Fernseher', 'wohnzimmer', 'fernseher', true, '84.2', '112.47'),
  plugDev('d04', 'Kaffeemaschine', 'kueche', 'kaffeemaschine', false, '0', '41.9'),
  plugDev('d05', 'Schreibtisch', 'buero', 'schreibtisch', true, '126.5', '302.18'),
  dev('d06', 'Küchenlicht', 'kueche', 'light', 'added', [lamp('light.kuechenlicht', 'Küchenlicht', false)]),
  dev('d07', 'Klima Büro', 'buero', 'sensor', 'added', [sens('sensor.klima_batterie', 'Batterie', 'battery', '%', '88'), sens('sensor.klima_feuchte', 'Luftfeuchtigkeit', 'humidity', '%', '47'), sens('sensor.klima_temp', 'Temperatur', 'temperature', '°C', '21.4')], { manufacturer: 'Aqara' }),
  dev('d08', 'Rollladen', 'wohnzimmer', 'cover', 'added', [ent('cover.rollladen', 'Rollladen', 'open', { current_position: 70 })], { manufacturer: 'Somfy' }),
  dev('d09', 'Thermostat', 'schlafzimmer', 'climate', 'added', [ent('climate.thermostat', 'Thermostat', 'heat', { current_temperature: 19.5, temperature: 20.5, min_temp: 5, max_temp: 25, target_temp_step: 0.5, hvac_modes: ['off', 'heat', 'auto'], hvac_action: 'heating' })], { manufacturer: 'tado' }),
  dev('d10', 'Ventilator', 'schlafzimmer', 'fan', 'added', [ent('fan.ventilator', 'Ventilator', 'off', { percentage: 0, percentage_step: 10, oscillating: false })]),
  dev('d11', 'Gartenkamera', 'garten', 'camera', 'added', [ent('camera.gartenkamera', 'Gartenkamera', 'streaming'), ent('binary_sensor.garten_bewegung', 'Bewegung', 'off', { device_class: 'motion' })], { manufacturer: 'Reolink', model: 'RLC-510A' }),
  dev('scene.filmabend', 'Filmabend', 'wohnzimmer', 'scene', 'added', [ent('scene.filmabend', 'Filmabend', 'unknown')]),
  dev('d12', 'Haustür', '', 'binary_sensor', 'new', [ent('binary_sensor.haustuer', 'Haustür', 'off', { device_class: 'door' })], { manufacturer: 'Aqara' }),
  plugDev('d13', 'Waschmaschine', 'kueche', 'waschmaschine', true, '412', '88.1', 'new'),
  dev('script.alles_aus', 'Alles aus', '', 'script', 'new', [ent('script.alles_aus', 'Alles aus', 'off')]),
]
let homeConnected = true
function demoWeather(): Any {
  const t0 = new Date(); t0.setMinutes(0, 0, 0)
  const hours = Array.from({ length: 48 }, (_, i) => new Date(t0.getTime() + i * 3600e3).toISOString().slice(0, 16))
  const days = Array.from({ length: 6 }, (_, i) => new Date(Date.now() + i * 86400e3).toISOString().slice(0, 10))
  return {
    current: { temperature_2m: 7.4, apparent_temperature: 4.9, relative_humidity_2m: 81, weather_code: 2, wind_speed_10m: 14, is_day: 1 },
    hourly: { time: hours, temperature_2m: hours.map((_, i) => 6 + 3 * Math.sin(i / 4)), weather_code: hours.map((_, i) => [2, 3, 61, 2, 0][i % 5]), precipitation_probability: hours.map((_, i) => (i % 5 === 2 ? 60 : 5)), is_day: hours.map((_, i) => ((t0.getHours() + i) % 24 > 7 && (t0.getHours() + i) % 24 < 17 ? 1 : 0)) },
    daily: { time: days, weather_code: [2, 61, 3, 0, 71, 2], temperature_2m_max: [9, 8, 7, 10, 3, 6], temperature_2m_min: [3, 4, 2, 1, -2, 0], precipitation_probability_max: [10, 70, 20, 0, 50, 10] },
  }
}
let homeBoard: Any | null = null // built from the sections on first load
let wallBoards: Any[] = [{ id: 'kueche', name: 'Küche', dim: 10, format: 'ipad-air-11', widgets: [
  { id: 'k1', type: 'clock', w: 2, h: 1, cfg: {} }, { id: 'k2', type: 'weather', w: 2, h: 1, cfg: { place: 'Köln', lat: '50.94', lon: '6.96' } },
  { id: 'k3', type: 'timer', w: 2, h: 2, cfg: {} }, { id: 'k4', type: 'floorplan', w: 2, h: 2, cfg: {} }, { id: 'k5', type: 'parcels', w: 2, h: 2, cfg: {} },
] }, { id: 'flur', name: 'Flur', dim: 10, format: 'ipad-air-11', widgets: [
  { id: 'w1', type: 'clock', w: 2, h: 1, cfg: {} }, { id: 'w2', type: 'greeting', w: 2, h: 1, cfg: {} },
  { id: 'w3', type: 'room', w: 2, h: 2, cfg: { area: 'wohnzimmer' } }, { id: 'w4', type: 'camera', w: 2, h: 2, cfg: { entity: 'camera.gartenkamera' } },
  { id: 'w5', type: 'scene', w: 1, h: 1, cfg: { id: 'scene.filmabend' } }, { id: 'w6', type: 'device', w: 1, h: 1, cfg: { id: 'd09' } },
  { id: 'w8', type: 'weather', w: 2, h: 2, cfg: { place: 'Köln', lat: '50.94', lon: '6.96' } },
  { id: 'w9', type: 'printing', w: 2, h: 2, cfg: {} },
  { id: 'w10', type: 'music', w: 2, h: 1, cfg: { source: 'navidrome' } },
  { id: 'w7', type: 'text', w: 2, h: 1, cfg: { text: 'WLAN: Zuhause · Passwort am Kühlschrank' } },
] }]
let accessRules: Any = { apps: { photos: { who: 'all', users: [] }, printing: { who: 'all', users: [] }, smarthome: { who: 'users', users: [2] }, 'app:syncthing': { who: 'admins', users: [] } }, photosMode: 'personal' }
let remoteState: Any = { localOnly: false, extraNets: [], clientIP: '10.6.0.3', origin: 'Heimnetz oder VPN', clientAllowed: true, https: true,
  addresses: [{ host: '192.168.178.50', http: 'http://192.168.178.50/', https: 'https://192.168.178.50/' }, { host: 'aspectra.fritz.box', http: 'http://aspectra.fritz.box/', https: 'https://aspectra.fritz.box/' }, { host: 'aspectra.local', http: 'http://aspectra.local/', https: 'https://aspectra.local/' }] }
let tlsState: Any = { mode: 'off', redirect: false, httpsPort: 443, listening: true }
let homePins: string[] = ['d01', 'd03', 'd09']
function homeCall(id: string, body: Any) {
  const e = homeDevices.flatMap((d) => d.entities).find((x: Any) => x.id === id)
  if (!e) throw new DemoError('Gerät ist nicht in aspectra Home')
  const a = { ...e.attributes }, d = body.data ?? {}
  switch (body.service) {
    case 'toggle': e.state = e.state === 'on' ? 'off' : 'on'; break
    case 'turn_on': e.state = 'on'; if (d.brightness_pct != null) a.brightness = Math.round(d.brightness_pct * 2.55); if (d.hs_color) { a.hs_color = d.hs_color; a.color_mode = 'hs' } if (d.color_temp_kelvin) { a.color_temp_kelvin = d.color_temp_kelvin; a.color_mode = 'color_temp' } if (e.domain === 'light' && a.brightness == null) a.brightness = 255; break
    case 'turn_off': e.state = 'off'; break
    case 'open_cover': e.state = 'open'; a.current_position = 100; break
    case 'close_cover': e.state = 'closed'; a.current_position = 0; break
    case 'set_cover_position': a.current_position = d.position; e.state = d.position ? 'open' : 'closed'; break
    case 'set_temperature': a.temperature = d.temperature; break
    case 'set_hvac_mode': e.state = d.hvac_mode; break
    case 'set_percentage': a.percentage = d.percentage; e.state = 'on'; break
    case 'oscillate': a.oscillating = d.oscillating; break
  }
  if (e.domain === 'scene' || e.domain === 'script') e.state = new Date().toISOString()
  e.attributes = a
  e.changed = new Date().toISOString()
  setTimeout(() => emit('home', { kind: 'state', entity: { ...e } }), 150)
  return { ok: true }
}
function homeRoute(method: string, p: string, body: Any): unknown {
  const status = () => ({ configured: homeConnected, connected: homeConnected, url: homeConnected ? 'http://homeassistant.local:8123' : '', version: homeConnected ? '2026.11.3' : '' })
  if (method === 'GET' && p === '/home/status') return status()
  if (method === 'GET' && p === '/home/devices') return { status: status(), areas: homeConnected ? homeAreas : [], devices: homeConnected ? homeDevices : [] }
  const om = p.match(/^\/home\/devices\/([^/]+)\/options$/)
  if (method === 'PUT' && om) { const d = homeDevices.find((x) => x.id === om[1]); if (d) d.options = body; emit('home', { kind: 'devices' }); return body }
  if (method === 'PUT' && p === '/home/devices') { for (const d of homeDevices) if (body.ids.includes(d.id)) d.status = body.status || 'new'; emit('home', { kind: 'devices' }); return { ok: true } }
  if (method === 'PUT' && p === '/home/config') { if (!String(body.url).startsWith('http')) throw new DemoError('Adresse muss mit http:// oder https:// beginnen'); homeConnected = true; return status() }
  if (method === 'DELETE' && p === '/home/config') { homeConnected = false; return { ok: true } }
  if (method === 'GET' && p === '/home/pins') return homePins
  if (method === 'PUT' && p === '/home/pins') return (homePins = body as unknown as string[])
  const m = p.match(/^\/home\/entities\/([a-z_]+\.[a-z0-9_]+)\/call$/)
  if (method === 'POST' && m) return homeCall(m[1], body)
  return undefined
}

// ---------- 0.10: notifications, automations, backups, household widgets, files, security ----------
const dDay = (n: number, h = 0, m = 0) => { const d = new Date(); d.setHours(h, m, 0, 0); d.setDate(d.getDate() + n); return d.toISOString() }
let notifyCfg: Any = { channels: [{ id: 'n1', type: 'ntfy', name: 'Handy', enabled: true, url: 'https://ntfy.sh', topic: 'haus-demo-7f3k', token: '' }], events: { 'update.failed': true, 'container.died': true, 'disk.full': true, 'print.finished': true, 'host.offline': true, 'backup.failed': true, 'monitor.down': true }, motion: [], quiet: { from: '22:00', to: '07:00' } }
let rules: Any[] = [
  { id: 'r1', name: 'Drucker nach dem Druck aus', enabled: true, trigger: { type: 'event', event: 'print.cooled' }, conditions: [], actions: [{ type: 'home', entity: 'switch.schreibtisch', service: 'turn_off' }, { type: 'notify', title: 'Drucker ausgeschaltet', body: '{body}' }] },
  { id: 'r2', name: 'Wandtablet nachts', enabled: true, trigger: { type: 'time', at: '23:00', days: [] }, conditions: [], actions: [{ type: 'wall', wall: 'dim' }] },
  { id: 'r3', name: 'Container nachts aktualisieren', enabled: true, trigger: { type: 'time', at: '03:00', days: [] }, conditions: [], actions: [{ type: 'containers_update', all: false, targets: ['local/media-tools-ffmpeg-1', 'hnas01/samba'] }] },
]
let backupCfg: Any = { target: { type: 'smb', host: '192.168.1.20', share: 'backup', path: 'aspectra-backup', url: '', bucket: '', user: 'aspectra', secret: '••••', vendor: '' }, schedule: { enabled: true, at: '03:00', days: [] }, keep: { daily: 7, weekly: 4, monthly: 6 }, apps: [], skipApps: false, vms: [], skipVms: false, folders: ['/mnt/aspectra/daten/Dokumente'], hosts: [{ id: 'hnas01', containers: [], skip: [], stop: true }], stopApps: true, autoCheck: true, keySaved: true, copy: { enabled: true, weekly: true, target: { type: 's3', host: '', share: '', path: '', url: 'https://s3.eu-central-003.backblazeb2.com', bucket: 'aspectra-kopie', user: '003a', secret: '••••', vendor: '' }, keep: { daily: 0, weekly: 4, monthly: 12 } } }
let backupPoints: Any[] = [{ id: 'p1', time: now() - 7 * 3600, reason: 'daily', version: '0.12.5', size: 2.1e6 }, { id: 'p2', time: now() - 3 * 86400, reason: 'update', version: '0.12.4', size: 2.1e6 }, { id: 'p3', time: now() - 9 * 86400, reason: 'manual', version: '0.12.4', size: 2e6 }]
const backupCtrs = [{ name: 'paperless-webserver-1', data: '/usr/src/paperless/data' }, { name: 'paperless-db-1', data: '/var/lib/postgresql/data' }, { name: 'vaultwarden', data: '/data' }]
const calSources: Any[] = [{ id: 'fam1', name: 'Familie', kind: 'calendar', url: 'https://cloud.example.de/••••', color: '#4e9bd6' }, { id: 'muell', name: 'Abfallkalender', kind: 'waste', url: 'https://abfall.example.de/••••' }]
let monitors: Any[] = [{ id: 'nc01', name: 'Nextcloud', target: 'https://cloud.example.de', insecure: false }, { id: 'ha01', name: 'Home Assistant', target: 'http://192.168.1.30:8123', insecure: false }, { id: 'rt01', name: 'Router', target: 'tcp://192.168.1.1:80', insecure: false }]
let lists: Any[] = [
  { id: 'einkauf', name: 'Einkaufsliste', kind: 'shopping', items: [{ id: 'i1', text: 'Milch', done: false, by: 'Robin' }, { id: 'i2', text: 'Brot', done: false, by: 'Anna' }, { id: 'i3', text: 'Kaffeebohnen', done: true }], updated: 0 },
  { id: 'notizen', name: 'Notizen', kind: 'notes', note: 'WLAN für Gäste: aspectra-gast\nPasswort: steht am Kühlschrank', items: [], updated: 0 },
]
let guests: Any[] = [{ id: 'g1', name: 'Babysitter Lena', scope: { kind: 'wall', board: 'demo' }, expires: now() + 6 * 3600, created: now() - 3600, createdBy: 'robin', lastUsed: now() - 600 }]
const files: Record<string, Any[]> = {
  '/': [{ name: 'Dokumente', path: '/Dokumente', dir: true, size: 18e6, modified: now() - 86400 * 3, preview: false }, { name: 'Fotos', path: '/Fotos', dir: true, size: 2.1e9, modified: now() - 7200, preview: false },
    { name: 'Rezepte.pdf', path: '/Rezepte.pdf', dir: false, size: 820e3, modified: now() - 86400 * 20, type: 'application/pdf', preview: false }, { name: 'Urlaub 2026.jpg', path: '/Urlaub 2026.jpg', dir: false, size: 3.4e6, modified: now() - 86400 * 40, type: 'image/jpeg', preview: false }],
  '/Dokumente': [{ name: 'Mietvertrag.pdf', path: '/Dokumente/Mietvertrag.pdf', dir: false, size: 1.2e6, modified: now() - 86400 * 200, type: 'application/pdf', preview: false }],
  '/Fotos': [],
}
function boardRoute(method: string, p: string, qs: URLSearchParams, body: Any): unknown {
  const is = (meth: string, re: RegExp) => method === meth && re.test(p)
  if (is('GET', /^\/notify$/)) return notifyCfg
  if (is('PUT', /^\/notify$/)) return (notifyCfg = body)
  if (is('POST', /^\/notify\/test\//)) return { ok: true }
  if (is('GET', /^\/automations$/)) return { rules, runs: { r1: { at: now() - 3 * 3600, result: 'ok' } } }
  if (is('PUT', /^\/automations$/)) { rules = body as unknown as Any[]; return { rules, runs: {} } }
  if (is('POST', /^\/automations\/[^/]+\/run$/)) return { ok: true }
  if (is('GET', /^\/backup$/)) return { config: backupCfg, state: { lastRun: now() - 9 * 3600, lastOk: now() - 9 * 3600, lastError: '', lastAdded: 184e6, lastTotal: 41e9, lastCheck: now() - 3 * 86400, checkOk: true, checkError: '', warning: '', copyOk: now() - 3 * 86400, copyError: '' }, installed: true, managed: true, nasReady: true, points: backupPoints, folders: ['/mnt/aspectra/daten/Dokumente', '/mnt/aspectra/daten/Filme'] }
  if (is('PUT', /^\/backup$/)) return (backupCfg = body)
  if (is('POST', /^\/backup\/key$/)) return { key: 'demo-Schluessel-nur-in-der-Vorschau-0123456789' }
  if (is('GET', /^\/backup\/files$/)) {
    const at = qs.get('path') ?? ''
    if (!at) return { roots: [{ path: '/apps/immich', app: 'immich' }, { path: '/apps/jellyfin', app: 'jellyfin' }] }
    const f = (name: string, size: number, dir = false) => ({ name, path: at + '/' + name, dir, size, time: dDay(-2, 3) })
    return { entries: at.split('/').length > 5 ? [] : [f('data', 0, true), f('Dokumente', 0, true), f('Steuererklärung 2025.pdf', 1.8e6), f('compose.yml', 1240), f('notizen.txt', 860)] }
  }
  if (is('POST', /^\/backup\/copy$/)) return runJob('backup-copy', 'backup', {}, () => {})
  if (is('GET', /^\/backup\/snapshots$/)) return { snapshots: [...[0, 1, 2, 3, 4].flatMap((i): Any[] => [
    { id: `ab${i}cdef0123456789`, short_id: `ab${i}cdef0`, time: dDay(-i, 3), run: 'r' + i, safety: false, system: true, host: null, container: '', apps: ['immich', 'nextcloud', 'jellyfin'], folders: ['/mnt/aspectra/daten/Dokumente'], vms: [{ id: 'a1b2c3d4', name: 'Home Assistant' }, { id: 'e5f6a7b8', name: 'Windows 11' }] },
    ...backupCtrs.map((x, k) => ({ id: `cd${i}${k}ef0123456789`, short_id: `cd${i}${k}ef0`, time: dDay(-i, 3.2), run: 'r' + i, safety: false, system: false, host: { id: 'hnas01', name: 'NAS' }, container: x.name, apps: [], folders: [], vms: [] })),
  ]), { id: 'ee0cdef0123456789', short_id: 'ee0cdef0', time: dDay(-1, 19), run: 's1', safety: true, system: false, host: null, container: '', apps: ['nextcloud'], folders: [], vms: [] }] }
  if (is('POST', /^\/backup\/test$/)) { if (!body.host && !body.path && !body.url && !body.bucket) throw new DemoErr('Bitte die Adresse des NAS eintragen'); return { free: 3.4e12, total: 8e12, existing: false, readable: false } }
  if (is('POST', /^\/backup\/shares$/)) return { shares: body.type === 'nfs' ? ['/volume1/backup', '/volume1/media'] : ['backup', 'home', 'media'] }
  if (is('POST', /^\/backup\/connect$/)) throw new DemoErr('Der Schlüssel passt nicht zu dieser Sicherung')
  if (is('GET', /^\/backup\/hosts\/(\w+)$/)) return { containers: backupCtrs.map((x) => ({ name: x.name, image: '', project: '', running: true, mounts: [{ path: x.data, type: 'volume', source: 'a'.repeat(64), reason: '' }, ...(x.name === 'vaultwarden' ? [{ path: '/etc/localtime', type: 'bind', source: '/etc/localtime', reason: 'readonly' }] : [])] })) }
  if (is('POST', /^\/backup\/points$/)) { backupPoints = [{ id: 'p' + Date.now(), time: now(), reason: 'manual', version: '0.12.5', size: 2.1e6 }, ...backupPoints]; return backupPoints[0] }
  if (is('POST', /^\/backup\/points\/(\w+)\/rollback$/)) return runJob('backup-restore', 'aspectraOS', {}, () => {})
  if (is('POST', /^\/backup\/(run|check|restore)$/)) return runJob(p.endsWith('run') ? 'backup' : p.endsWith('check') ? 'backup-check' : 'backup-restore', 'backup', {}, () => {})
  if (is('GET', /^\/calendar\/sources$/)) return { sources: calSources }
  if (is('PUT', /^\/calendar\/sources$/)) return { sources: body }
  if (is('GET', /^\/calendar\/events$/)) {
    const ev: Any[] = [
      { source: 'Familie', title: 'Elternabend', start: dDay(0, 19), end: dDay(0, 20, 30), allDay: false, color: '#4e9bd6' },
      { source: 'Familie', title: 'Zahnarzt Mia', start: dDay(1, 10, 15), end: dDay(1, 11), allDay: false, color: '#4e9bd6' },
      { source: 'Familie', title: 'Oma kommt', start: dDay(3), end: dDay(4), allDay: true, color: '#b5a9eb' },
      { source: 'Abfallkalender', title: 'Biotonne', start: dDay(1), end: dDay(2), allDay: true, waste: 'bio' },
      { source: 'Abfallkalender', title: 'Gelber Sack', start: dDay(4), end: dDay(5), allDay: true, waste: 'gelb' },
      { source: 'Abfallkalender', title: 'Restmüll', start: dDay(8), end: dDay(9), allDay: true, waste: 'rest' },
      { source: 'Abfallkalender', title: 'Altpapier', start: dDay(11), end: dDay(12), allDay: true, waste: 'papier' },
    ]
    const kind = qs.get('kind')
    return { events: ev.filter((e) => !kind || (kind === 'waste') === !!e.waste), problems: [], sources: 2 }
  }
  if (is('GET', /^\/lists$/)) return { lists }
  const lm = p.match(/^\/lists\/([^/]+)(?:\/(items|clear))?(?:\/([^/]+))?$/)
  if (lm) {
    const l = lists.find((x) => x.id === lm[1])
    if (!l) throw new DemoError('Liste nicht gefunden')
    if (method === 'POST' && lm[2] === 'items') l.items.push({ id: Math.random().toString(36).slice(2), text: body.text, done: false, by: 'Robin' })
    if (method === 'PATCH' && lm[2] === 'items') l.items = l.items.map((i: Any) => (i.id === lm[3] ? { ...i, ...body } : i))
    if (method === 'DELETE' && lm[2] === 'items') l.items = l.items.filter((i: Any) => i.id !== lm[3])
    if (method === 'POST' && lm[2] === 'clear') l.items = l.items.filter((i: Any) => !i.done)
    if (method === 'PATCH' && !lm[2]) Object.assign(l, body)
    window.dispatchEvent(new CustomEvent('aspectra-lists', { detail: { list: { ...l }, deleted: false } }))
    return l
  }
  if (is('POST', /^\/lists$/)) { const l = { id: Math.random().toString(36).slice(2), name: body.name, kind: body.kind, items: [], note: '' }; lists = [...lists, l]; return l }
  if (is('GET', /^\/uptime\/monitors$/)) return { monitors }
  if (is('PUT', /^\/uptime\/monitors$/)) return { monitors: (monitors = body as unknown as Any[]) }
  if (is('GET', /^\/uptime$/)) return { monitors: monitors.map((x, i) => ({ id: x.id, name: x.name, checked: true, up: i !== 2, latency: 12 + i * 9, uptime: i === 2 ? 97.4 : 100, error: i === 2 ? 'keine Verbindung' : '', bars: Array.from({ length: 48 }, (_, k) => (i === 2 && k > 44 ? 0 : 1)) })) }
  if (is('GET', /^\/home\/energy$/)) return { series: qs.getAll('entity').map((e, j) => ({ entity: e, name: ['Fernseher', 'Schreibtisch'][j] ?? e, days: Array.from({ length: 31 }, (_, k) => ({ date: dDay(k - 30).slice(0, 10), kwh: +(0.6 + j * 0.4 + 0.5 * Math.abs(Math.sin(k * 1.7 + j))).toFixed(2) })) })) }
  if (is('GET', /^\/files\/status$/)) return { connected: true, config: { kind: 'nextcloud', url: 'https://cloud.example.de', user: 'demo' }, quota: { used: 23.4e9, free: 976e9 } }
  if (is('GET', /^\/files\/list$/)) return { entries: files[qs.get('path') || '/'] ?? [] }
  if (is('POST', /^\/files\/share$/)) return { url: 'https://cloud.example.de/s/Demo123' }
  if (p.startsWith('/files/')) return { ok: true }
  if (is('GET', /^\/auth\/security$/)) return { totp: false, recoveryLeft: 0, passkeys: [{ id: 'pk1', name: 'iPhone', created: now() - 86400 * 9, lastUsed: now() - 3600 }] }
  if (is('POST', /^\/auth\/totp\/setup$/)) throw new DemoError('In der Vorschau nicht verfügbar')
  if (is('GET', /^\/guests$/)) return { guests }
  if (is('POST', /^\/guests$/)) { const g = { id: 'g' + Math.random().toString(36).slice(2, 6), name: body.name, scope: { kind: body.kind, board: body.board, devices: body.devices }, expires: now() + body.hours * 3600, created: now(), createdBy: 'robin', lastUsed: 0 }; guests = [g, ...guests]; return { guest: g, link: `https://aspectra.local/guest/demo-token-0123456789abcdef`, qr: '' } }
  if (is('DELETE', /^\/guests\//)) { guests = guests.filter((g) => !p.endsWith(g.id)); return {} }
  return undefined
}

function route(method: string, path: string, body: Any): unknown {
  {
    try { const r = extrasRoute(method, path.split('?')[0], body, emit); if (r !== undefined) return r } catch (e) { if (e instanceof DemoErr) throw new DemoError(e.message); throw e }
  }
  {
    const [bp, bq = ''] = path.split('?')
    const r = boardRoute(method, bp, new URLSearchParams(bq), body)
    if (r !== undefined) return r
  }
  {
    const [bp, bq = ''] = path.split('?')
    try { const r = systemRoute(method, bp, body, new URLSearchParams(bq)); if (r !== undefined) return r } catch (e) { if (e instanceof DemoErr) throw new DemoError(e.message); throw e }
  }
  if (path.startsWith('/home/')) { const r = homeRoute(method, path, body); if (r !== undefined) return r }
  {
    const sm = path.match(/^\/desktop\/servers\/([a-z0-9]+)\/stats$/)
    if (method === 'GET' && sm) {
      if (sm[1] === 'hpi001') throw new DemoError('nicht erreichbar')
      if (sm[1] === 'local') return { stats: stats(), network: true, host: hostname }
      const t = Date.now() / 1000
      return { network: false, cores: 4, host: 'NAS', stats: { ts: now(), cpu: Math.round(18 + 9 * Math.sin(t / 7) + Math.random() * 4), load: [0.6, 0.5, 0.4], memTotal: 16e9, memUsed: 9.4e9, diskTotal: 8e12, diskUsed: 5.1e12, netRx: 0, netTx: 0, tempC: 47, uptime: 86400 * 23 } }
    }
  }
  if (path.startsWith('/printing/')) { const r = printingRoute(method, path.split('?')[0] === '/printing/prints' ? '/printing/prints' : path); if (r !== undefined) return r }
  const [p, q = ''] = path.split('?')
  const qs = new URLSearchParams(q)
  const host = qs.get('host') ?? ''
  if (host === 'hpi001') throw new Error('offline')
  let m: RegExpMatchArray | null
  const is = (meth: string, re: RegExp) => method === meth && (m = p.match(re))

  if (is('GET', /^\/setup$/)) return { needsSetup: false, hostname }
  if (is('GET', /^\/auth\/me$/) || is('POST', /^\/auth\/login$/) || is('POST', /^\/setup$/)) return user
  if (is('GET', /^\/apps$/)) return { apps: [...catalog, ...foreignApps()].map(appView), catalogErrors: sources.some((x) => x.id === '3f9c1a2b7d4e') ? { 'IceWhaleTech/CasaOS-AppStore/Portainer': 'Zugriff auf den Docker-Socket ist für Apps aus Fremdquellen nicht erlaubt' } : {} }
  if (is('GET', /^\/profile\/prefs$/)) return prefs
  if (is('GET', /^\/weather$/)) return demoWeather()
  if (is('GET', /^\/weather\/search$/)) return [{ name: 'Köln', region: 'Nordrhein-Westfalen', country: 'Deutschland', lat: 50.94, lon: 6.96 }]
  if (is('GET', /^\/music\/status$/)) return { status: { navidrome: { connected: true, url: 'http://192.168.1.20:4533', user: 'demo' }, spotify: { connected: false } }, redirect: 'https://aspectra.local/api/music/spotify/callback' }
  if (is('GET', /^\/music\/navidrome\/playlists$/)) return [{ id: 'pl1', name: 'Küche', songs: 2 }]
  if (is('GET', /^\/music\/navidrome\/queue$/)) return [{ id: 's1', title: 'Saturn Rising', artist: 'Orbit', album: 'Ringe', duration: 214 }, { id: 's2', title: 'Blue Bell', artist: 'Wisteria', album: 'Nebel', duration: 187 }]
  if (is('GET', /^\/profile\/home$/)) return homeBoard
  if (is('PUT', /^\/profile\/home$/)) return (homeBoard = body)
  if (is('GET', /^\/profile\/wall$/)) return wallBoards
  if (is('PUT', /^\/profile\/wall$/)) return (wallBoards = body as unknown as Any[])
  if (is('GET', /^\/access\/me$/)) return { apps: { photos: true, printing: true, smarthome: true, files: true }, photosMode: accessRules.photosMode, ready: { photos: true, printing: true, smarthome: true, files: true } }
  if (is('GET', /^\/access$/)) return accessRules
  if (is('PUT', /^\/access$/)) return (accessRules = body)
  if (is('GET', /^\/remote$/)) return remoteState
  if (is('PUT', /^\/remote$/)) return (remoteState = { ...remoteState, ...body })
  if (is('GET', /^\/tls$/)) return tlsState
  if (is('PUT', /^\/tls$/)) { tlsState = { ...tlsState, ...body, cert: body.mode === 'off' ? undefined : { subject: 'aspectra', issuer: 'aspectraOS aspectra CA', names: ['aspectra', 'aspectra.local', '192.168.1.50'], notAfter: new Date(Date.now() + 397 * 86400e3).toISOString() } }; return tlsState }
  if (is('PUT', /^\/profile\/prefs$/)) return (prefs = { ...prefs, ...body, customWallpaper: prefs.customWallpaper })
  if (is('PUT', /^\/profile\/wallpaper$/)) { blobs.wallpaper = URL.createObjectURL(body as Blob); return (prefs = { ...prefs, wallpaper: 'custom', customWallpaper: Date.now() }) }
  if (is('DELETE', /^\/profile\/wallpaper$/)) return (prefs = { ...prefs, wallpaper: prefs.wallpaper === 'custom' ? 'aurora' : prefs.wallpaper, customWallpaper: 0 })
  if (is('PUT', /^\/profile\/avatar$/)) { blobs.avatar = URL.createObjectURL(body as Blob); user.avatar = Date.now(); return user }
  if (is('DELETE', /^\/profile\/avatar$/)) { user.avatar = 0; return user }
  if (is('GET', /^\/store\/sources$/)) return sources
  if (is('POST', /^\/store\/sources$/)) {
    const url = String(body.url ?? '').trim()
    if (!url.startsWith('https://')) throw new DemoError('Nur https-Links sind erlaubt')
    const s = { id: Math.random().toString(16).slice(2, 14), name: url.replace(/^https:\/\/(github\.com\/)?/, '').split('/').slice(0, 2).join('/'), url, format: 'aspectra', addedAt: now(), updatedAt: now(), apps: 1, skipped: 0 }
    sources = [...sources, s]
    return s
  }
  if (is('POST', /^\/store\/sources\/([^/]+)\/refresh$/)) { const s = sources.find((x) => x.id === m![1]); if (s) s.updatedAt = now(); return s }
  if (is('DELETE', /^\/store\/sources\/([^/]+)$/)) { sources = sources.filter((x) => x.id !== m![1]); return {} }
  if (is('POST', /^\/apps\/([^/]+)\/install$/)) { const id = m![1]; return runJob('install', id, {}, () => { installed[id] = { version: catalog.find((a) => a.id === id)?.version ?? '1.0', autoUpdate: false, state: 'running' } }) }
  if (is('POST', /^\/apps\/([^/]+)\/uninstall$/)) { const id = m![1]; return runJob('uninstall', id, {}, () => { delete installed[id] }) }
  if (is('POST', /^\/apps\/([^/]+)\/action\/(\w+)$/)) { const [, id, a] = m!; return runJob(a, id, {}, () => { if (installed[id]) installed[id].state = a === 'stop' ? 'stopped' : 'running' }) }
  if (is('PUT', /^\/apps\/([^/]+)\/autoupdate$/)) { if (installed[m![1]]) installed[m![1]].autoUpdate = !!body.enabled; return {} }

  if (is('GET', /^\/updates$/) || is('POST', /^\/updates\/check$/)) return updates()
  if (is('GET', /^\/updates\/settings$/)) return settings
  if (is('PUT', /^\/updates\/settings$/)) return (settings = { ...settings, ...body })
  if (is('POST', /^\/updates\/apps\/([^/]+)$/)) { const id = m![1]; return runJob('app-update', id, { fromVersion: installed[id]?.version, toVersion: '3.4.2' }, () => { if (installed[id]) installed[id].version = '3.4.2' }) }
  if (is('POST', /^\/updates\/(docker|system)$/)) return runJob(`${m![1]}-update`, m![1])
  if (is('GET', /^\/jobs$/)) { const kinds = (qs.get('kind') ?? '').split(','); return jobs.filter((j) => !kinds[0] || kinds.includes(j.kind)) }
  if (is('GET', /^\/jobs\/(\d+)$/)) return { log: '[03:00:01] Sicherung nach backups/20261126-030001\n[03:00:04] Pull ghcr.io/…\n[03:01:12] Container gestartet\n[03:01:15] Healthcheck ok\n' }

  if (is('GET', /^\/notifications$/)) return notes
  if (is('POST', /^\/notifications\/read$/)) { notes.forEach((n) => (n.read = true)); return {} }

  if (is('GET', /^\/system\/info$/)) return { hostname, os: 'aspectraOS 0.1.0 (Debian 13)', kernel: '6.12.118+deb13-amd64', arch: 'amd64', cpuModel: 'Intel(R) N100', cpuCores: 4, ips: ['192.168.1.50'], version: '0.1.0', managed: true, timezone: 'Europe/Berlin' }
  if (is('GET', /^\/system\/network$/)) return { config: { mode: 'dhcp' }, hostname, managed: true, interfaces: [{ name: 'enp1s0', mac: '52:54:00:12:34:56', up: true, addrs: ['192.168.1.50/24', 'fe80::5054:ff:fe12:3456/64'] }] }
  if (is('PUT', /^\/system\/hostname$/)) { hostname = body.hostname ?? hostname; return {} }
  if (is('GET', /^\/system\/disks$/)) return [
    { name: 'nvme0n1', model: 'Samsung SSD 990 EVO 2TB', size: 2e12, type: 'disk', mountpoint: '', fstype: '', fsUsed: 0, fsSize: 0, children: [
      { name: 'nvme0n1p2', model: '', size: 5.4e8, type: 'part', mountpoint: '/boot/efi', fstype: 'vfat', fsUsed: 6e6, fsSize: 5.4e8 },
      { name: 'nvme0n1p3', model: '', size: 1.99e12, type: 'part', mountpoint: '/', fstype: 'ext4', fsUsed: 742e9, fsSize: 1.9e12 }] },
    { name: 'sda', model: 'WD Red Plus 8TB', size: 8e12, type: 'disk', mountpoint: '', fstype: '', fsUsed: 0, fsSize: 0, formattable: true },
    ...['sdb', 'sdc'].map((name) => ({ name, model: 'Seagate IronWolf 4TB', size: 4e12, type: 'disk', mountpoint: '', fstype: '', fsUsed: 0, fsSize: 0, formattable: false, children: [{ name: name + '1', model: '', size: 4e12, type: 'part', mountpoint: '', fstype: 'linux_raid_member', fsUsed: 0, fsSize: 0 }] })),
    { name: 'sdd', model: 'Seagate IronWolf 4TB', size: 4e12, type: 'disk', mountpoint: '', fstype: '', fsUsed: 0, fsSize: 0, formattable: true }]
  if (is('GET', /^\/system\/audit$/)) return [
    { id: 4, ts: now() - 300, user: 'demo', action: 'auth.login', target: '192.168.1.20', result: 'ok', detail: '' },
    { id: 3, ts: now() - 86400 * 2, user: 'system', action: 'app.update', target: 'jellyfin', result: 'ok', detail: '10.11.2 → 10.11.3' },
    { id: 2, ts: now() - 86400 * 5, user: 'demo', action: 'app.update', target: 'nextcloud', result: 'rolled_back', detail: 'healthcheck' },
    { id: 1, ts: now() - 86400 * 9, user: 'demo', action: 'user.create', target: 'mia', result: 'ok', detail: '' }]
  if (is('GET', /^\/system\/logs$/)) return { log: Array.from({ length: 30 }, (_, i) => `Nov 28 10:${String(i).padStart(2, '0')}:00 aspectra ${qs.get('unit')}[812]: ${logLine().line.slice(25)}`).join('\n') }

  if (is('GET', /^\/users$/)) return users
  if (is('POST', /^\/users$/)) { const u = { id: users.length + 1, username: body.username, displayName: body.displayName || body.username, role: body.role ?? 'user', createdAt: now() }; users.push(u); return u }
  if (is('PUT', /^\/users\/(\d+)\/role$/)) { const u = users.find((x) => x.id === +m![1]); if (u) u.role = body.role; return u }
  if (is('DELETE', /^\/users\/(\d+)$/)) { users.splice(users.findIndex((x) => x.id === +m![1]), 1); return {} }

  if (is('GET', /^\/backups$/)) return { freeBytes: 1.15e12, backups: [
    { app: 'jellyfin', name: '20261126-030001', version: '10.11.2', createdAt: T0 - 86400 * 2, hasData: false, size: 2.1e5 },
    { app: 'nextcloud', name: '20261123-030004', version: '32.0.2', createdAt: T0 - 86400 * 5, hasData: true, size: 4.8e9 }] }

  if (is('GET', /^\/desktop\/pins$/)) return pins
  if (is('PUT', /^\/desktop\/pins$/)) { pins = body as unknown as Any[]; return pins }
  if (is('GET', /^\/desktop\/containers$/)) return pinViews()
  if (is('POST', /^\/updates\/hosts\/(\w+)\/containers\/(\w+)$/)) {
    const c = remoteContainers().find((x) => x.id === m![2])
    return runJob('host-update', `NAS/${c?.name ?? '?'}`, {}, () => { if (c) updatedRemote.add(c.name) })
  }
  if (is('POST', /^\/updates\/hosts\/(\w+)\/system$/)) return runJob('host-system-update', 'NAS')
  if (is('POST', /^\/docker\/containers\/([^/]+)\/update$/)) return runJob(host ? 'host-update' : 'container-update', m![1].slice(0, 12), {}, () => {})
  if (is('GET', /^\/docker\/hosts$/)) return remoteHosts
  if (is('POST', /^\/docker\/hosts$/)) { const h = { id: 'h' + Date.now().toString(16), name: body.name, url: 'https://' + String(body.url).replace(/^https:\/\//, ''), fingerprint: '', addedAt: now(), online: true, version: '28.5.1', containers: 3, running: 3 }; remoteHosts.push(h); return h }
  if (is('DELETE', /^\/docker\/hosts\/(\w+)$/)) { remoteHosts.splice(remoteHosts.findIndex((h) => h.id === m![1]), 1); return {} }
  if (host && is('GET', /^\/docker\/info$/)) return { engine: { Version: '28.5.1', ApiVersion: '1.51', Os: 'linux', Arch: 'amd64' }, compose: '' }
  if (host && is('GET', /^\/docker\/containers$/)) return remoteContainers()
  if (is('GET', /^\/updates\/aspectra$/)) return selfStatus()
  if (is('PUT', /^\/updates\/aspectra\/config$/)) return selfStatus()
  if (is('POST', /^\/updates\/aspectra$/)) return runJob('aspectra-update', 'aspectraos', { fromVersion: selfVersion, toVersion: '0.2.0' }, () => { selfVersion = '0.2.0' })
  if (is('GET', /^\/docker\/info$/)) return { engine: { Version: '29.9.3', ApiVersion: '1.52', Os: 'linux', Arch: 'amd64' }, compose: '5.8.0' }
  if (is('GET', /^\/docker\/containers$/)) return containers()
  if (is('GET', /^\/docker\/containers\/([^/]+)$/)) {
    const c = [...containers(), ...remoteContainers()].find((x) => x.id === m![1]) ?? containers()[0]
    return { ...c, imageId: 'sha256:' + '1'.repeat(64), created: new Date((c.created) * 1000).toISOString(), running: c.state === 'running', startedAt: new Date(Date.now() - 86400e3 * 6).toISOString(),
      exitCode: 0, restartCount: 0, restartPolicy: 'unless-stopped', env: [{ key: 'TZ', value: 'Europe/Berlin', masked: false }, { key: 'DB_PASSWORD', value: '••••••', masked: true }],
      ports: c.ports.map((x: Any) => `${x.PublicPort}:${x.PrivatePort}/${x.Type}`), networks: { [`${c.project ?? 'bridge'}_default`]: '172.20.0.4' },
      mounts: [{ type: 'bind', name: '', source: `/var/lib/aspectra/apps/${c.appId ?? 'x'}/data`, destination: '/data', rw: true }], cmd: null, appId: c.appId ?? '', project: c.project ?? '', service: c.service ?? '' }
  }
  if (is('GET', /^\/docker\/containers\/[^/]+\/stats$/)) return { cpu: Math.random() * 20, mem: 4.2e8 + Math.random() * 5e7, memLimit: 16e9, netRx: 3.2e8, netTx: 9e7, blkRead: 1.2e9, blkWrite: 4e8 }
  if (is('GET', /^\/docker\/containers\/[^/]+\/logs$/)) return Array.from({ length: 40 }, (_, i) => logLine(i))
  if (is('GET', /^\/docker\/images$/)) return images
  if (is('GET', /^\/docker\/volumes$/)) return [
    { name: 'aspectra-app-immich_model-cache', driver: 'local', mountpoint: '/var/lib/docker/volumes/aspectra-app-immich_model-cache/_data', createdAt: new Date(T0 * 1000 - 6 * 86400e3).toISOString(), project: 'aspectra-app-immich', usedBy: ['aspectra-app-immich-ml-1'] },
    { name: 'media-tools_cache', driver: 'local', mountpoint: '/var/lib/docker/volumes/media-tools_cache/_data', createdAt: new Date(T0 * 1000 - 20 * 86400e3).toISOString(), project: 'media-tools', usedBy: [] }]
  if (is('GET', /^\/docker\/networks$/)) return [
    { id: 'n1'.padEnd(64, '0'), name: 'bridge', driver: 'bridge', scope: 'local', internal: false, builtin: true, containers: 1, project: '' },
    { id: 'n2'.padEnd(64, '0'), name: 'aspectra-app-immich_default', driver: 'bridge', scope: 'local', internal: false, builtin: false, containers: 3, project: 'aspectra-app-immich' }]
  if (is('GET', /^\/docker\/compose$/)) return [
    { name: 'aspectra-app-immich', workingDir: '/var/lib/aspectra/apps/immich', configFiles: ['/var/lib/aspectra/apps/immich/compose.yml'], containers: 3, running: 3, kind: 'app', appId: 'immich', manageable: true },
    { name: 'media-tools', workingDir: '/srv/media-tools', configFiles: ['/srv/media-tools/compose.yml'], containers: 1, running: 0, kind: 'external', manageable: false, reason: 'Nicht von aspectraOS verwaltet. Übernehmen, um es hier zu steuern.' }]
  if (is('POST', /^\/docker\/images\/pull$/)) return runJob('image-pull', body.image ?? 'image')
  if (is('POST', /^\/updates\/compose\/(.+)$/)) return runJob('compose-update', m![1])

  if (is('GET', /^\/photos\/status$/)) return { configured: true, reachable: true, authorized: true, url: 'http://probe:2283', version: '3.4.1', user: 'demo@aspectra.local', immichInstalled: true }
  if (is('GET', /^\/photos\/albums$/)) return albums
  if (is('GET', /^\/photos\/albums\/(.+)$/)) { const i = +m![1].slice(2); return { ...albums[i], assets: assets.slice(i * 9, i * 9 + albums[i].assetCount) } }
  if (is('GET', /^\/photos\/people$/)) return { people }
  if (is('GET', /^\/photos\/map$/)) return { online: true, photos: mapPhotos }
  if (is('GET', /^\/photos\/cities$/)) return cities.map((c) => assets.find((a) => a.exifInfo.city === c))
  if (is('GET', /^\/photos\/timeline\/buckets$/) || is('GET', /^\/photos\/timeline\/bucket$/)) {
    let list = photoFilter(qs)
    if (p.endsWith('/buckets')) {
      const counts = new Map<string, number>()
      for (const a of list) { const k = a.localDateTime.slice(0, 7) + '-01'; counts.set(k, (counts.get(k) ?? 0) + 1) }
      return [...counts].map(([timeBucket, count]) => ({ timeBucket, count }))
    }
    list = list.filter((a) => a.localDateTime.startsWith(String(qs.get('timeBucket')).slice(0, 7)))
    return { id: list.map((a) => a.id), isImage: list.map((a) => a.type === 'IMAGE'), ratio: list.map((a) => a.width / a.height), thumbhash: list.map(() => null),
      fileCreatedAt: list.map((a) => a.localDateTime.slice(0, 19)), localOffsetHours: list.map(() => 0), isFavorite: list.map((a) => favs[a.id] ?? a.isFavorite),
      duration: list.map((a) => a.duration), livePhotoVideoId: list.map((a) => a.livePhotoVideoId), city: list.map((a) => a.exifInfo.city), country: list.map((a) => a.exifInfo.country) }
  }
  if (is('GET', /^\/photos\/assets\/([\w-]+)$/)) { const a = assets.find((x) => x.id === m![1].split('-')[0]); return a && { ...a, isFavorite: favs[a.id] ?? a.isFavorite } }
  if (is('PUT', /^\/photos\/assets\/(\w+)\/favorite$/)) { favs[m![1]] = !!body.favorite; return {} }
  if (is('GET', /^\/photos\/people\/(\w+)\/statistics$/)) return { assets: photoFilter(new URLSearchParams({ personId: m![1] })).length }
  if (is('POST', /^\/photos\/search$/)) {
    let list = assets
    if (body.type) list = list.filter((a) => a.type === body.type)
    if (body.isFavorite) list = list.filter((a) => a.isFavorite)
    if (body.city) list = list.filter((a) => a.exifInfo.city === body.city)
    if (body.personIds) list = list.filter((_, i) => i % 3 === +String(body.personIds[0]).slice(1) % 3)
    if (body.query) list = list.filter((_, i) => i % 4 === 0)
    if (body.albumIds) { const i = +String(body.albumIds[0]).slice(2); list = list.slice(i * 9, i * 9 + albums[i].assetCount) }
    const page = body.page ?? 1, size = body.size ?? 150
    return { assets: { items: list.slice((page - 1) * size, page * size), nextPage: page * size < list.length ? String(page + 1) : null } }
  }

  if (method !== 'GET') return {}
  throw new Error('404')
}

// ---------- install shims ----------
const realFetch = window.fetch.bind(window)
window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url
  if (!url.startsWith('/api')) return realFetch(input, init)
  const method = (init?.method ?? 'GET').toUpperCase()
  const body = init?.body instanceof Blob ? init.body : init?.body ? JSON.parse(String(init.body)) : {}
  await new Promise((r) => setTimeout(r, 120 + Math.random() * 180))
  try {
    return new Response(JSON.stringify(route(method, url.slice(4), body)), { status: 200, headers: { 'Content-Type': 'application/json' } })
  } catch (e) {
    if (e instanceof DemoError) return new Response(JSON.stringify({ error: e.message }), { status: 400 })
    console.debug('[demo] keine Beispieldaten für', method, url)
    return new Response(JSON.stringify({ error: 'Im Demo-Modus nicht verfügbar' }), { status: 404 })
  }
}
;(window as Any).WebSocket = FakeWS
;(window as Any).EventSource = FakeES
console.info('[aspectraOS] Design-Vorschau mit Beispieldaten')
