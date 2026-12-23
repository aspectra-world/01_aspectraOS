// Demo data for timers & alarms, parcels, push, VMs and the 3D floor plan.
/* eslint-disable @typescript-eslint/no-explicit-any */
type Any = any

const rid = () => Math.random().toString(36).slice(2, 10)
const now = () => Math.floor(Date.now() / 1000)

let clock: Any = {
  timers: [{ id: 't1', label: 'Nudeln', seconds: 600, ends: Date.now() + 7 * 60_000, left: 0, ringing: false, by: 'Robin' }],
  alarms: [
    { id: 'a1', label: 'Aufstehen', at: '06:45', days: [1, 2, 3, 4, 5], enabled: true, sound: 'chime', ringing: false, snooze: 0 },
    { id: 'a2', label: 'Wochenende', at: '08:30', days: [0, 6], enabled: false, sound: 'soft', ringing: false, snooze: 0 },
  ],
}

const carriers = { dhl: 'DHL', dpd: 'DPD', hermes: 'Hermes', gls: 'GLS', ups: 'UPS', amazon: 'Amazon', fedex: 'FedEx', other: 'Andere' }
const today = new Date().toISOString().slice(0, 10)
let parcels: Any[] = [
  { id: 'p1', code: '00340434161234567890', carrier: 'dhl', name: 'Neue Laufschuhe', added: now() - 86400 * 2, status: 'out', text: 'Die Sendung wurde in das Zustellfahrzeug geladen', location: 'Köln', expected: today, updated: now() - 1800, events: [
    { at: now() - 1800, text: 'Die Sendung wurde in das Zustellfahrzeug geladen', location: 'Köln' },
    { at: now() - 30000, text: 'Die Sendung wurde im Start-Paketzentrum bearbeitet', location: 'Köln-Eifeltor' },
    { at: now() - 86400 * 2, text: 'Die Sendung wurde elektronisch angekündigt' }], source: 'DHL', url: 'https://www.dhl.de/de/privatkunden/pakete-empfangen/verfolgen.html?piececode=00340434161234567890' },
  { id: 'p2', code: 'H1004560078912345678', carrier: 'hermes', name: 'Filament PETG', added: now() - 86400, status: 'transit', text: 'Die Sendung ist auf dem Weg zum Hermes Verteilzentrum', updated: now() - 7200, events: [{ at: now() - 7200, text: 'Die Sendung ist auf dem Weg zum Hermes Verteilzentrum' }], source: '17TRACK', url: 'https://www.myhermes.de/empfangen/sendungsverfolgung/sendungsinformation#H1004560078912345678' },
  { id: 'p3', code: '01234567890123', carrier: 'dpd', name: 'Lampe Flur', added: now() - 86400 * 3, status: 'delivered', text: 'Zugestellt', delivered: now() - 5400, updated: now() - 5400, events: [{ at: now() - 5400, text: 'Zugestellt' }], url: 'https://tracking.dpd.de/status/de_DE/parcel/01234567890123' },
]
const keys = { dhl: true, track17: true }

let pushDevs: Any[] = [{ id: 'd1', user: 1, username: 'robin', name: 'iPhone · Safari', service: 'Apple', scope: 'all', created: now() - 86400 * 9, lastOk: now() - 3600 }]

let vms: Any[] = [
  { id: 'a1b2c3d4', name: 'Home Assistant', os: 'haos', cpus: 2, memoryMB: 4096, diskGB: 32, firmware: 'uefi', net: 'bridge', ports: [], iso: '', autostart: true, mac: '52:54:00:3a:1f:09', created: now() - 86400 * 30, state: 'running', ip: '192.168.1.61', diskUsed: 7.4e9, snapshots: [{ name: 'Vor HA 2026.11', created: now() - 86400 * 12, live: true }], backup: false, cpu: 6, memory: 2.9e9, since: now() - 86400 * 9, problem: '', tpm: false, virtio: false, usb: [{ id: '10c4:ea60', name: 'Sonoff Zigbee 3.0 USB Dongle Plus' }], machine: '' },
  { id: 'e5f6a7b8', name: 'Windows 11', os: 'windows', cpus: 4, memoryMB: 8192, diskGB: 80, firmware: 'uefi', net: 'nat', ports: [{ host: 3389, guest: 3389, proto: 'tcp' }], iso: 'Win11_24H2_German_x64.iso', autostart: false, mac: '52:54:00:7c:22:41', created: now() - 86400 * 4, state: 'stopped', ip: '', diskUsed: 21.3e9, snapshots: [{ name: 'Frisch installiert', created: now() - 86400 * 4 }, { name: 'Office eingerichtet', created: now() - 86400 * 2 }], backup: false, cpu: 0, memory: 0, since: 0, problem: '', tpm: true, virtio: true, usb: [], machine: '' },
]
let isos = [{ name: 'Win11_24H2_German_x64.iso', size: 5.8e9 }, { name: 'debian-13.2.0-amd64-netinst.iso', size: 7.5e8 }, { name: 'virtio-win.iso', size: 7.3e8 }]
let bridge = true
let receiving: Any | null = null
const gpus = [{ addr: '0000:01:00.0', id: '10de:2783', name: 'NVIDIA GeForce RTX 4070 SUPER', ok: true, why: '', primary: false }, { addr: '0000:00:02.0', id: '8086:a780', name: 'Intel UHD Graphics 770', ok: true, why: '', primary: true }]

const room = (id: string, name: string, x: number, z: number, w: number, d: number, floor = 'wood', color = '#e8e4dc') => ({ id, name, level: 0, x, z, w, d, floor, color, area: '' })
const item = (id: string, kind: string, x: number, z: number, rot: number, w: number, d: number, h: number, color: string) => ({ id, kind, level: 0, x, z, rot, w, d, h, color })
let floorplan: Any = {
  levels: ['Erdgeschoss'], wallHeight: 2.5, updated: now() - 86400,
  rooms: [room('r1', 'Wohnzimmer', 0, 0, 5.5, 4.5), room('r2', 'Küche', 5.5, 0, 3.5, 3), room('r3', 'Bad', 5.5, 3, 3.5, 1.5, 'tiles', '#d9dde3'), room('r4', 'Arbeitszimmer', 0, 4.5, 4.2, 3.5, 'carpet', '#c9c3d9'), room('r5', 'Flur', 4.2, 4.5, 4.8, 3.5, 'stone')],
  items: [
    item('i1', 'sofa', 2.2, 3.8, 180, 2.2, 0.95, 0.85, '#6f7682'), item('i2', 'rug', 2.2, 2.6, 0, 2, 1.4, 0.01, '#b5a9eb'), item('i3', 'table', 2.2, 2.6, 0, 1.1, 0.6, 0.42, '#a47551'),
    item('i4', 'tv-board', 2.2, 0.35, 0, 1.8, 0.4, 0.45, '#3a3d44'), item('i5', 'tv', 2.2, 0.25, 0, 1.25, 0.08, 1.3, '#16171a'), item('i6', 'armchair', 4.4, 2.6, 270, 0.9, 0.9, 0.85, '#8b6f5a'),
    item('i7', 'plant', 0.45, 0.45, 0, 0.45, 0.45, 1.2, '#4f7a4a'), item('i8', 'lamp-floor', 0.4, 4.0, 0, 0.35, 0.35, 1.6, '#e9e2d0'),
    item('i9', 'kitchen', 7.25, 0.42, 0, 2.4, 0.62, 2.2, '#e9e6e0'), item('i10', 'dining', 7.25, 2.0, 0, 1.8, 0.9, 0.75, '#a47551'),
    item('i11', 'chair', 6.7, 2.6, 180, 0.45, 0.5, 0.9, '#5b5f66'), item('i12', 'chair', 7.8, 2.6, 180, 0.45, 0.5, 0.9, '#5b5f66'), item('i13', 'chair', 6.7, 1.4, 0, 0.45, 0.5, 0.9, '#5b5f66'), item('i14', 'chair', 7.8, 1.4, 0, 0.45, 0.5, 0.9, '#5b5f66'),
    item('i15', 'bath', 6.5, 4.05, 0, 1.7, 0.75, 0.6, '#f4f4f4'), item('i16', 'toilet', 8.4, 3.45, 0, 0.38, 0.65, 0.8, '#f4f4f4'), item('i17', 'sink', 7.6, 3.4, 0, 0.6, 0.5, 0.9, '#f1f1f1'),
    item('i18', 'desk', 2.0, 7.55, 180, 1.4, 0.7, 0.75, '#c8b392'), item('i19', 'office-chair', 2.0, 6.9, 180, 0.6, 0.6, 1.1, '#2b2d31'), item('i20', 'shelf', 0.3, 5.6, 90, 0.8, 0.35, 1.9, '#c8b392'),
    item('i21', 'door', 4.2, 6.0, 90, 0.9, 0.12, 2.05, '#c9b79c'), item('i22', 'door', 5.0, 4.5, 0, 0.9, 0.12, 2.05, '#c9b79c'), item('i23', 'window', 2.75, 0.05, 0, 1.2, 0.12, 1.2, '#9cc3e4'),
    item('i24', 'washer', 8.55, 7.6, 180, 0.6, 0.6, 0.85, '#eeeeee'), item('i25', 'bike', 6.4, 7.2, 90, 0.5, 1.7, 1.0, '#2b2d31'),
  ],
  devices: [
    { entity: 'light.deckenlicht', level: 0, x: 2.75, y: 2.3, z: 2.25 }, { entity: 'light.stehlampe', level: 0, x: 0.4, y: 1.7, z: 4.0 },
    { entity: 'light.kuechenlicht', level: 0, x: 7.25, y: 2.3, z: 1.5 }, { entity: 'switch.schreibtisch', level: 0, x: 2.8, y: 0.3, z: 7.8 },
    { entity: 'climate.thermostat', level: 0, x: 0.15, y: 0.5, z: 2.2 }, { entity: 'cover.rollladen', level: 0, x: 2.75, y: 2.1, z: 0.1 },
    { entity: 'sensor.klima_temp', level: 0, x: 3.9, y: 1.5, z: 4.8 },
  ],
}

class DemoErr extends Error {}

/** Returns undefined when the path is not one of these features. */
export function extrasRoute(method: string, p: string, body: Any, emit: (type: string, data: unknown) => void): unknown {
  let m: RegExpMatchArray | null
  const is = (meth: string, re: RegExp) => method === meth && (m = p.match(re))
  const pubClock = () => { emit('clock', clock); return clock }

  // timers & alarms
  if (is('GET', /^\/clock$/)) return clock
  if (is('POST', /^\/clock\/timers$/)) { clock.timers = [...clock.timers, { id: rid(), label: body.label || '', seconds: body.seconds, ends: Date.now() + body.seconds * 1000, left: 0, ringing: false, by: 'Robin' }]; return pubClock() }
  if (is('POST', /^\/clock\/timers\/([a-z0-9]+)\/([a-z]+)$/)) {
    const [, id, a] = m!
    clock.timers = clock.timers.flatMap((t: Any) => {
      if (t.id !== id) return [t]
      if (a === 'stop') return []
      if (a === 'pause') return [{ ...t, left: Math.max(0, t.ends - Date.now()), ends: 0 }]
      if (a === 'resume') return [{ ...t, ends: Date.now() + t.left, left: 0 }]
      if (a === 'add') return [{ ...t, ringing: false, ends: (t.ringing ? Date.now() : t.ends || Date.now() + t.left) + 60_000, seconds: t.seconds + 60 }]
      return [t]
    })
    return pubClock()
  }
  if (is('PUT', /^\/clock\/alarms$/)) { clock.alarms = (body as Any[]).map((a) => ({ ringing: false, snooze: 0, ...a, id: a.id || rid() })); return pubClock() }
  if (is('POST', /^\/clock\/alarms\/([a-z0-9]+)\/([a-z]+)$/)) { clock.alarms = clock.alarms.map((a: Any) => (a.id === m![1] ? { ...a, ringing: false, snooze: m![2] === 'snooze' ? Date.now() + 9 * 60_000 : 0 } : a)); return pubClock() }

  // parcels
  if (is('GET', /^\/parcels$/)) return { parcels, carriers, keys }
  if (is('POST', /^\/parcels\/find$/)) {
    const codes = [...new Set(String(body.text || '').toUpperCase().match(/\b(JJD\d{18,20}|00\d{18}|H\d{19}|1Z[0-9A-Z]{16}|\d{14}|[A-Z]{2}\d{9}DE|\d{12,20})\b/g) ?? [])]
    return codes.map((c) => ({ code: c, carrier: c.startsWith('H') ? 'hermes' : c.startsWith('1Z') ? 'ups' : c.length === 14 ? 'dpd' : 'dhl' }))
  }
  if (is('POST', /^\/parcels$/)) {
    if (parcels.some((x) => x.code === body.code)) throw new DemoErr('Dieses Paket ist schon in der Liste')
    const x = { id: rid(), code: body.code, carrier: body.carrier || 'dhl', name: body.name || '', added: now(), status: 'pending', text: 'Wird abgefragt …', updated: now(), events: [], url: 'https://www.dhl.de/' }
    parcels = [x, ...parcels]; emit('parcels', {}); return x
  }
  if (is('PATCH', /^\/parcels\/([a-z0-9]+)$/)) { parcels = parcels.map((x) => (x.id === m![1] ? { ...x, ...body } : x)); emit('parcels', {}); return parcels.find((x) => x.id === m![1]) }
  if (is('DELETE', /^\/parcels\/([a-z0-9]+)$/)) { parcels = parcels.filter((x) => x.id !== m![1]); emit('parcels', {}); return { ok: true } }
  if (is('POST', /^\/parcels\/refresh$/) || is('POST', /^\/parcels\/([a-z0-9]+)\/refresh$/)) return { ok: true }
  if (is('PUT', /^\/parcels\/config$/)) return keys

  // push
  if (is('GET', /^\/push$/)) return { key: 'BDemoKeyDemoKeyDemoKeyDemoKeyDemoKeyDemoKeyDemoKeyDemoKeyDemoKeyDemoKeyDemoKey', devices: pushDevs }
  if (is('POST', /^\/push$/)) { const d = { id: rid(), user: 1, username: 'robin', name: body.name, service: 'Browser', scope: body.scope, created: now(), lastOk: 0 }; pushDevs = [...pushDevs, d]; return d }
  if (is('DELETE', /^\/push\/([a-z0-9]+)$/)) { pushDevs = pushDevs.filter((d) => d.id !== m![1]); return { ok: true } }
  if (is('POST', /^\/push\/([a-z0-9]+)\/test$/)) return { ok: true }

  // VMs
  if (is('GET', /^\/vms$/)) return { available: true, kvm: true, bridge, managed: true, isos, vms, memoryMB: 32768, cpus: 8, freeMB: 14200, diskFree: 6.2e11, tpm: true, gpus, iommu: true, receiving, usb: [{ id: '10c4:ea60', name: 'Sonoff Zigbee 3.0 USB Dongle Plus' }, { id: '0463:ffff', name: 'Eaton Ellipse ECO 650' }] }
  if (is('POST', /^\/vms$/)) {
    const v = { ...body, id: rid(), mac: '52:54:00:12:34:56', created: now(), state: 'running', ip: '', diskUsed: 2e9, snapshots: [], backup: false, cpu: 12, memory: 1.1e9, since: now(), problem: '' }
    vms = [...vms, v]; emit('vms', {}); return { id: Date.now() % 100000, kind: 'vm-create', title: 'VM anlegen', status: 'done', progress: 100 }
  }
  if (is('POST', /^\/vms\/([a-z0-9]+)\/snapshots$/)) {
    const v = vms.find((x) => x.id === m![1])
    if (!v) throw new DemoErr('VM nicht gefunden')
    if (body.action === 'create') v.snapshots = [...v.snapshots, { name: body.name, created: now(), live: v.state === 'running' }]
    if (body.action === 'delete') v.snapshots = v.snapshots.filter((x: Any) => x.name !== body.name)
    emit('vms', {}); return { ok: true }
  }
  if (is('GET', /^\/vms\/([a-z0-9]+)\/log$/)) return { log: '23.12. 03:00:02  VM gestartet\n23.12. 03:00:04  swtpm bereit\n' }
  if (is('POST', /^\/vms\/([a-z0-9]+)\/clone$/)) {
    const v = vms.find((x) => x.id === m![1]); vms = [...vms, { ...v, id: rid(), name: body.name, state: 'stopped', ip: '', snapshots: [], mac: '52:54:00:9a:10:02', cpu: 0, memory: 0 }]
    emit('vms', {}); return { id: Date.now() % 100000, kind: 'vm-clone', title: 'VM klonen', status: 'done', progress: 100 }
  }
  if (is('POST', /^\/vms\/([a-z0-9]+)\/move$/)) {
    if (!String(body.code).startsWith('aosvm-')) throw new DemoErr('Der Code ist unvollständig – auf dem anderen Server noch einmal kopieren')
    vms = vms.map((v) => (v.id === m![1] ? { ...v, state: 'stopped', ip: '', autostart: false, moved: 'aspectra-keller' } : v))
    emit('vms', {}); return { id: Date.now() % 100000, kind: 'vm-move', title: 'VM umziehen', status: 'done', progress: 100 }
  }
  if (is('PUT', /^\/vms\/receive$/)) { receiving = body.on ? { code: 'aosvm-eyJhIjpbIjE5Mi4xNjguMS41MDo4Mzc3Il0sInQiOiJkZW1vZGVtb2RlbW9kZW1vZGVtb2RlbW8iLCJmIjoiZGVtb2RlbW9kZW1vZGVtb2RlbW9kZW1vIn0', until: now() + 3600 } : null; emit('vms', {}); return receiving ?? { ok: true } }
  if (is('PUT', /^\/vms\/iommu$/)) return { reboot: true }
  if (is('PUT', /^\/vms\/bridge$/)) { bridge = !!body.on; return { ok: true } }
  if (is('PUT', /^\/vms\/([a-z0-9]+)$/)) { vms = vms.map((v) => (v.id === m![1] ? { ...v, ...body, id: v.id } : v)); return vms.find((v) => v.id === m![1]) }
  if (is('POST', /^\/vms\/isos$/)) throw new DemoErr('Im Demo-Modus werden keine Dateien geladen')
  if (is('DELETE', /^\/vms\/isos\/(.+)$/)) { isos = isos.filter((i) => i.name !== decodeURIComponent(m![1])); return { ok: true } }
  if (is('POST', /^\/vms\/([a-z0-9]+)\/([a-z]+)$/)) { const st = m![2] === 'start' || m![2] === 'reset' || m![2] === 'resume' ? 'running' : 'stopped'; vms = vms.map((v) => (v.id === m![1] ? { ...v, state: st, ip: st === 'running' ? v.ip || '192.168.1.77' : '' } : v)); return { ok: true } }
  if (is('DELETE', /^\/vms\/([a-z0-9]+)$/)) { vms = vms.filter((v) => v.id !== m![1]); return { ok: true } }

  // 3D floor plan
  if (is('GET', /^\/home\/floorplan$/)) return floorplan
  if (is('PUT', /^\/home\/floorplan$/)) { floorplan = { ...body, updated: now() }; return floorplan }
  return undefined
}
export { DemoErr }
