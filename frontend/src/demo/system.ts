// Demo data for Settings → Speicher, USV, Verlauf and Zuhause (doorbell, power price, transit, people).
/* eslint-disable @typescript-eslint/no-explicit-any */
import { DemoErr } from './extras'
type Any = any

const now = () => Math.floor(Date.now() / 1000)
const GB = 1024 ** 3

const smart = {
  installed: true, managed: true,
  disks: [
    { disk: 'nvme0n1', model: 'Samsung SSD 990 EVO 2TB', kind: 'nvme', state: 'ok', reasons: [], temperature: 41, powerOnHours: 5210, wear: 4, checked: now() - 3600 },
    { disk: 'sda', model: 'WD Red Plus 8TB', kind: 'hdd', state: 'warning', reasons: ['8 umgelagerte Sektoren'], temperature: 36, powerOnHours: 21877, checked: now() - 3600 },
  ],
}

let shares: Any[] = [
  { id: 's1', name: 'Daten', path: '/mnt/aspectra/daten', smb: true, nfs: false, readOnly: false, users: [], guest: false, timeMachine: false, nfsClients: '' },
  { id: 's2', name: 'TimeMachine', path: '/mnt/aspectra/daten/timemachine', smb: true, nfs: false, readOnly: false, users: ['robin'], guest: false, timeMachine: true, nfsClients: '' },
]
const shareFolders = ['/mnt/aspectra/daten', '/var/lib/aspectra/shares']

let cleanup = { images: 'unused', volumes: false, buildCache: true, schedule: { enabled: true, day: 0, at: '04:00' }, lastRun: now() - 86400 * 5, lastFreed: 2.1 * GB }
const cleanupPreview = {
  images: [{ name: 'ghcr.io/home-assistant/home-assistant:2026.10.4', size: 1.9 * GB }, { name: 'nextcloud:31-apache', size: 1.2 * GB }, { name: 'postgres:16', size: 0.43 * GB }],
  dangling: [{ name: '<none> 3f2a9c1', size: 0.21 * GB }],
  volumes: [{ name: 'old_db_data', size: 0.62 * GB }],
  buildCache: 0.35 * GB,
}

let ups: Any = { mode: 'usb', driver: 'usbhid-ups', host: '', port: 3493, name: 'ups', afterMinutes: 3, minRuntime: 300, hosts: [] }
const upsDrivers = ['usbhid-ups', 'blazer_usb', 'nutdrv_qx', 'snmp-ups']

let bell = { entity: 'binary_sensor.haustuer_klingel', camera: 'camera.haustuer', seconds: 30 }
let power = { provider: 'awattar-de', surcharge: 18.5, vat: 19 }
let transit = 'https://v6.vbb.transport.rest'
const transitPresets = { vbb: 'https://v6.vbb.transport.rest', bvg: 'https://v6.bvg.transport.rest' }

const people = [
  { id: 'person.robin', name: 'Robin', home: true, state: 'home' },
  { id: 'person.alex', name: 'Alex', home: false, state: 'Arbeit' },
]
const entities = [
  { id: 'binary_sensor.haustuer_klingel', name: 'Haustür Klingel', domain: 'binary_sensor', class: 'sound', state: 'off' },
  { id: 'event.tuerklingel', name: 'Türklingel Ereignis', domain: 'event', state: 'unknown' },
  { id: 'camera.haustuer', name: 'Haustür Kamera', domain: 'camera', state: 'idle' },
  { id: 'camera.garten', name: 'Garten Kamera', domain: 'camera', state: 'idle' },
]

// host history: smooth day curve with some noise
function history(range: string) {
  const span = { '1h': 3600, '24h': 86400, '7d': 7 * 86400, '30d': 30 * 86400 }[range] ?? 86400
  const n = 120, t0 = now() - span
  const memTotal = 32 * GB
  return Array.from({ length: n }, (_, i) => {
    const ts = t0 + (span * i) / (n - 1)
    const h = new Date(ts * 1000).getHours() + new Date(ts * 1000).getMinutes() / 60
    const day = Math.max(0, Math.sin(((h - 7) / 16) * Math.PI))
    const noise = Math.sin(i * 1.7) * 0.5 + Math.sin(i * 0.37) * 0.5
    return {
      ts: Math.round(ts), memTotal,
      cpu: Math.max(2, 9 + 22 * day + 6 * noise),
      mem: (11.5 + 3 * day + 0.6 * noise) * GB,
      disk: 412 * GB + i * (span > 86400 ? 0.4 : 0.02) * GB,
      temp: 44 + 9 * day + 2 * noise,
      rx: (180 + 2400 * day + 400 * noise) * 1024,
      tx: (60 + 700 * day + 120 * noise) * 1024,
    }
  })
}
const containerLoad = [
  { name: 'home-assistant', avgCpu: 6.2, avgMem: 1.1 * GB },
  { name: 'immich-server', avgCpu: 4.8, avgMem: 1.6 * GB },
  { name: 'nextcloud', avgCpu: 2.1, avgMem: 0.7 * GB },
  { name: 'jellyfin', avgCpu: 1.4, avgMem: 0.5 * GB },
  { name: 'paperless-webserver', avgCpu: 0.9, avgMem: 0.6 * GB },
]

export function systemRoute(method: string, path: string, body: Any, query: URLSearchParams): unknown {
  const is = (meth: string, re: RegExp) => method === meth && re.test(path)

  if (is('GET', /^\/storage\/smart$/)) return smart
  if (is('GET', /^\/storage\/arrays$/)) return { installed: true, managed: true, arrays: [{ dev: 'md127', name: 'familie', level: 'raid1', mount: '/mnt/aspectra/familie', size: 4e12, used: 1.3e12, disks: 2, missing: 0, tolerates: 1, state: 'ok', percent: 0, members: [{ part: 'sdb1', disk: 'sdb', state: 'ok' }, { part: 'sdc1', disk: 'sdc', state: 'ok' }] }] }
  if (is('GET', /^\/shares$/)) return { shares, status: { installed: true, smb: shares.some((s) => s.smb), nfs: shares.some((s) => s.nfs) }, folders: shareFolders, users: ['robin', 'alex', 'family'], hostname: 'aspectra', managed: true }
  if (is('PUT', /^\/shares$/)) { shares = (body as Any[]).map((s, i) => ({ ...s, id: s.id || 's' + (i + 10) })); return { shares, status: { installed: true, smb: shares.some((s) => s.smb), nfs: shares.some((s) => s.nfs) } } }
  if (is('GET', /^\/docker\/cleanup$/)) return { config: cleanup, preview: cleanupPreview }
  if (is('PUT', /^\/docker\/cleanup$/)) { cleanup = { ...cleanup, ...body }; return cleanup }
  if (is('POST', /^\/docker\/cleanup\/run$/)) throw new DemoErr('In der Vorschau wird nichts gelöscht')

  if (is('GET', /^\/ups$/)) return {
    config: ups, installed: true, drivers: upsDrivers, managed: true,
    status: ups.mode === 'off' ? { configured: false, reachable: false, status: 'unknown', raw: '', model: '', since: 0, shuttingDown: false }
      : { configured: true, reachable: true, status: 'online', raw: 'OL', charge: 100, runtime: 1860, load: 23, model: 'APC Back-UPS 900', since: now() - 86400 * 3, shuttingDown: false, inputVoltage: 231 },
  }
  if (is('PUT', /^\/ups$/)) { ups = { ...ups, ...body }; return { config: ups } }

  if (is('GET', /^\/system\/history$/)) return { points: history(query.get('range') ?? '24h') }
  if (is('GET', /^\/docker\/history$/)) return { containers: containerLoad }

  if (is('GET', /^\/doorbell$/)) return bell
  if (is('PUT', /^\/doorbell$/)) { bell = { ...bell, ...body }; return bell }
  if (is('POST', /^\/doorbell\/test$/)) return { ok: true }
  if (is('GET', /^\/power\/config$/)) return power
  if (is('PUT', /^\/power\/config$/)) { power = { ...power, ...body }; return { config: power, view: { now: { ct: 27.4 } } } }
  if (is('GET', /^\/transit\/config$/)) return { api: transit, presets: transitPresets }
  if (is('PUT', /^\/transit\/config$/)) { transit = body.api; return { api: transit } }
  if (is('GET', /^\/home\/people$/)) return { people }
  if (is('GET', /^\/home\/entities$/)) { const d = (query.get('domains') ?? '').split(','); return { entities: entities.filter((e) => !d[0] || d.includes(e.domain)) } }
  if (is('GET', /^\/printing\/printers\/[^/]+\/camera$/)) return { mode: 'disabled', ffmpeg: true }
  return undefined
}
