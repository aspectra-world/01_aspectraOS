// Furniture for the 3D floor plan: every piece is built from a few unit boxes and
// cylinders, scaled to its size – shared geometry, so nothing needs disposing.
import * as THREE from 'three'

export type Kind =
  | 'sofa' | 'armchair' | 'bed' | 'bed-single' | 'table' | 'dining' | 'chair' | 'desk' | 'office-chair' | 'wardrobe' | 'shelf'
  | 'sideboard' | 'tv' | 'tv-board' | 'kitchen' | 'fridge' | 'stove' | 'sink' | 'bath' | 'shower' | 'toilet' | 'washer' | 'plant'
  | 'lamp-floor' | 'rug' | 'door' | 'window' | 'stairs' | 'piano' | 'fireplace' | 'car' | 'bike' | 'box' | 'cylinder'

export const FURNITURE: { kind: Kind; label: string; group: string; w: number; d: number; h: number; color: string }[] = [
  { kind: 'sofa', label: 'Sofa', group: 'Wohnen', w: 2.2, d: 0.95, h: 0.85, color: '#6f7682' },
  { kind: 'armchair', label: 'Sessel', group: 'Wohnen', w: 0.9, d: 0.9, h: 0.85, color: '#8b6f5a' },
  { kind: 'table', label: 'Couchtisch', group: 'Wohnen', w: 1.1, d: 0.6, h: 0.42, color: '#a47551' },
  { kind: 'tv-board', label: 'TV-Board', group: 'Wohnen', w: 1.8, d: 0.4, h: 0.45, color: '#3a3d44' },
  { kind: 'tv', label: 'Fernseher', group: 'Wohnen', w: 1.25, d: 0.08, h: 1.3, color: '#16171a' },
  { kind: 'shelf', label: 'Regal', group: 'Wohnen', w: 0.8, d: 0.35, h: 1.9, color: '#c8b392' },
  { kind: 'sideboard', label: 'Sideboard', group: 'Wohnen', w: 1.6, d: 0.45, h: 0.8, color: '#d9d4cb' },
  { kind: 'rug', label: 'Teppich', group: 'Wohnen', w: 2, d: 1.4, h: 0.01, color: '#b5a9eb' },
  { kind: 'plant', label: 'Pflanze', group: 'Wohnen', w: 0.45, d: 0.45, h: 1.2, color: '#4f7a4a' },
  { kind: 'lamp-floor', label: 'Stehlampe', group: 'Wohnen', w: 0.35, d: 0.35, h: 1.6, color: '#e9e2d0' },
  { kind: 'fireplace', label: 'Kamin', group: 'Wohnen', w: 1.2, d: 0.5, h: 1.1, color: '#8d8a85' },
  { kind: 'piano', label: 'Klavier', group: 'Wohnen', w: 1.5, d: 0.6, h: 1.25, color: '#1c1c1e' },
  { kind: 'dining', label: 'Esstisch', group: 'Essen', w: 1.8, d: 0.9, h: 0.75, color: '#a47551' },
  { kind: 'chair', label: 'Stuhl', group: 'Essen', w: 0.45, d: 0.5, h: 0.9, color: '#5b5f66' },
  { kind: 'kitchen', label: 'Küchenzeile', group: 'Küche & Bad', w: 2.4, d: 0.62, h: 2.2, color: '#e9e6e0' },
  { kind: 'fridge', label: 'Kühlschrank', group: 'Küche & Bad', w: 0.6, d: 0.65, h: 1.85, color: '#d8dadf' },
  { kind: 'stove', label: 'Herd', group: 'Küche & Bad', w: 0.6, d: 0.6, h: 0.9, color: '#e3e3e3' },
  { kind: 'sink', label: 'Waschbecken', group: 'Küche & Bad', w: 0.6, d: 0.5, h: 0.9, color: '#f1f1f1' },
  { kind: 'bath', label: 'Badewanne', group: 'Küche & Bad', w: 1.7, d: 0.75, h: 0.6, color: '#f4f4f4' },
  { kind: 'shower', label: 'Dusche', group: 'Küche & Bad', w: 0.9, d: 0.9, h: 2.0, color: '#f4f4f4' },
  { kind: 'toilet', label: 'Toilette', group: 'Küche & Bad', w: 0.38, d: 0.65, h: 0.8, color: '#f4f4f4' },
  { kind: 'washer', label: 'Waschmaschine', group: 'Küche & Bad', w: 0.6, d: 0.6, h: 0.85, color: '#eeeeee' },
  { kind: 'bed', label: 'Doppelbett', group: 'Schlafen & Arbeiten', w: 1.8, d: 2.05, h: 1.0, color: '#7d7f86' },
  { kind: 'bed-single', label: 'Einzelbett', group: 'Schlafen & Arbeiten', w: 1.0, d: 2.05, h: 0.9, color: '#9a8c7a' },
  { kind: 'wardrobe', label: 'Kleiderschrank', group: 'Schlafen & Arbeiten', w: 1.5, d: 0.6, h: 2.1, color: '#d9d4cb' },
  { kind: 'desk', label: 'Schreibtisch', group: 'Schlafen & Arbeiten', w: 1.4, d: 0.7, h: 0.75, color: '#c8b392' },
  { kind: 'office-chair', label: 'Bürostuhl', group: 'Schlafen & Arbeiten', w: 0.6, d: 0.6, h: 1.1, color: '#2b2d31' },
  { kind: 'door', label: 'Tür', group: 'Bau', w: 0.9, d: 0.12, h: 2.05, color: '#c9b79c' },
  { kind: 'window', label: 'Fenster', group: 'Bau', w: 1.2, d: 0.12, h: 1.2, color: '#9cc3e4' },
  { kind: 'stairs', label: 'Treppe', group: 'Bau', w: 1.0, d: 2.8, h: 2.6, color: '#b8a58a' },
  { kind: 'car', label: 'Auto', group: 'Draußen', w: 1.8, d: 4.5, h: 1.45, color: '#4e9bd6' },
  { kind: 'bike', label: 'Fahrrad', group: 'Draußen', w: 0.5, d: 1.7, h: 1.0, color: '#2b2d31' },
  { kind: 'box', label: 'Quader', group: 'Formen', w: 1, d: 1, h: 1, color: '#8a8f98' },
  { kind: 'cylinder', label: 'Zylinder', group: 'Formen', w: 0.6, d: 0.6, h: 1, color: '#8a8f98' },
]
export const FURNITURE_BY_KIND = Object.fromEntries(FURNITURE.map((f) => [f.kind, f])) as Record<Kind, (typeof FURNITURE)[number]>

// shared unit geometry
const BOX = new THREE.BoxGeometry(1, 1, 1)
const CYL = new THREE.CylinderGeometry(0.5, 0.5, 1, 24)
const CONE = new THREE.CylinderGeometry(0.3, 0.5, 1, 24)
const SPHERE = new THREE.SphereGeometry(0.5, 20, 14)
const TORUS = new THREE.TorusGeometry(0.5, 0.06, 10, 28)
export const GEO = { BOX, CYL, CONE, SPHERE, TORUS }

const mats = new Map<string, THREE.MeshStandardMaterial>()
export function mat(color: string, opts: { opacity?: number; emissive?: string; rough?: number; metal?: number } = {}) {
  const key = `${color}|${opts.opacity ?? 1}|${opts.emissive ?? ''}|${opts.rough ?? 0.8}|${opts.metal ?? 0}`
  let m = mats.get(key)
  if (!m) {
    m = new THREE.MeshStandardMaterial({ color, roughness: opts.rough ?? 0.8, metalness: opts.metal ?? 0 })
    if (opts.opacity !== undefined && opts.opacity < 1) { m.transparent = true; m.opacity = opts.opacity; m.depthWrite = false }
    if (opts.emissive) { m.emissive = new THREE.Color(opts.emissive); m.emissiveIntensity = 1 }
    mats.set(key, m)
  }
  return m
}

/** Shade a hex colour: f < 1 darker, f > 1 lighter. */
export function shade(hex: string, f: number) {
  const c = new THREE.Color(hex)
  if (f < 1) c.multiplyScalar(f)
  else c.lerp(new THREE.Color('#ffffff'), Math.min(1, f - 1))
  return '#' + c.getHexString()
}

type Add = (geo: THREE.BufferGeometry, color: string, sx: number, sy: number, sz: number, x: number, y0: number, z: number, o?: Parameters<typeof mat>[1]) => THREE.Mesh

/** Build a piece of furniture with its bottom centre at the origin; the back is -z. */
export function buildFurniture(kind: string, w: number, d: number, h: number, color: string): THREE.Group {
  const g = new THREE.Group()
  const add: Add = (geo, c, sx, sy, sz, x, y0, z, o) => {
    const m = new THREE.Mesh(geo, mat(c, o))
    m.scale.set(Math.max(sx, 0.001), Math.max(sy, 0.001), Math.max(sz, 0.001))
    m.position.set(x, y0 + sy / 2, z)
    m.castShadow = (o?.opacity ?? 1) === 1 && sy > 0.02
    m.receiveShadow = true
    g.add(m)
    return m
  }
  const box = (c: string, sx: number, sy: number, sz: number, x: number, y0: number, z: number, o?: Parameters<typeof mat>[1]) => add(BOX, c, sx, sy, sz, x, y0, z, o)
  const cyl = (c: string, dx: number, sy: number, dz: number, x: number, y0: number, z: number, o?: Parameters<typeof mat>[1]) => add(CYL, c, dx, sy, dz, x, y0, z, o)
  const dark = shade(color, 0.6), light = shade(color, 1.25)
  const legs = (top: number, inset = 0.05, s = 0.05, c = dark) => {
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) box(c, s, top, s, sx * (w / 2 - inset), 0, sz * (d / 2 - inset))
  }
  switch (kind) {
    case 'sofa':
    case 'armchair': {
      const arm = kind === 'sofa' ? Math.min(0.22, w * 0.1) : w * 0.17
      const back = d * 0.24
      box(dark, w, 0.08, d, 0, 0, 0)
      box(color, w - 2 * arm, h * 0.32, d - back, 0, 0.08, back / 2)
      box(light, w - 2 * arm - 0.02, h * 0.14, d - back - 0.04, 0, 0.08 + h * 0.32, back / 2 + 0.01)
      box(color, w, h - 0.08, back, 0, 0.08, -d / 2 + back / 2)
      for (const s of [-1, 1]) box(color, arm, h * 0.62, d, s * (w / 2 - arm / 2), 0.08, 0)
      break
    }
    case 'bed':
    case 'bed-single': {
      const frame = Math.min(0.3, h * 0.35)
      box(color, w, frame, d, 0, 0, 0)
      box('#f3efe8', w - 0.06, 0.2, d - 0.12, 0, frame, 0.03)
      box(light, w - 0.04, 0.05, d * 0.62, 0, frame + 0.2, d * 0.19)
      box(dark, w, h, 0.08, 0, 0, -d / 2 + 0.04)
      const n = w > 1.3 ? 2 : 1
      for (let i = 0; i < n; i++) box('#ffffff', (w - 0.2) / n - 0.06, 0.12, 0.36, n === 1 ? 0 : (i - 0.5) * (w / 2), frame + 0.2, -d / 2 + 0.32)
      break
    }
    case 'table':
    case 'dining':
    case 'desk':
      box(color, w, 0.04, d, 0, h - 0.04, 0)
      if (kind === 'desk') { for (const s of [-1, 1]) box(dark, 0.04, h - 0.04, d - 0.08, s * (w / 2 - 0.05), 0, 0) } else legs(h - 0.04)
      break
    case 'chair': {
      const seat = Math.min(0.46, h * 0.5)
      legs(seat, 0.04, 0.035)
      box(color, w, 0.05, d, 0, seat, 0)
      box(color, w, h - seat - 0.05, 0.04, 0, seat + 0.05, -d / 2 + 0.02)
      break
    }
    case 'office-chair': {
      const seat = Math.min(0.5, h * 0.45)
      cyl(dark, w * 0.9, 0.04, d * 0.9, 0, 0.03, 0)
      cyl('#777b83', 0.06, seat - 0.07, 0.06, 0, 0.07, 0)
      box(color, w * 0.85, 0.08, d * 0.85, 0, seat, 0)
      box(color, w * 0.8, h - seat - 0.15, 0.06, 0, seat + 0.15, -d / 2 + 0.06)
      break
    }
    case 'wardrobe':
      box(color, w, h, d, 0, 0, 0)
      box(dark, 0.01, h - 0.1, 0.005, 0, 0.05, d / 2 + 0.003)
      for (const s of [-1, 1]) box('#8a8f98', 0.02, 0.25, 0.02, s * 0.05, h * 0.5, d / 2 + 0.012)
      break
    case 'shelf': {
      for (const s of [-1, 1]) box(color, 0.025, h, d, s * (w / 2 - 0.0125), 0, 0)
      box(color, w, h, 0.01, 0, 0, -d / 2 + 0.005)
      const n = Math.max(2, Math.round(h / 0.38))
      for (let i = 0; i <= n; i++) box(color, w - 0.05, 0.022, d, 0, Math.min(i * (h / n), h - 0.022), 0)
      const books = ['#4e9bd6', '#b5a9eb', '#d9734e', '#6c9a6a', '#e3c16f']
      for (let i = 0; i < n; i++) for (let b = 0; b < 4; b++) box(books[(i * 4 + b) % books.length], (w - 0.1) / 6, h / n * 0.7, d * 0.75, -w / 2 + 0.1 + b * (w - 0.1) / 5, i * (h / n) + 0.022, 0)
      break
    }
    case 'sideboard':
    case 'tv-board':
      legs(0.08, 0.06, 0.04)
      box(color, w, h - 0.08, d, 0, 0.08, 0)
      for (let i = 1; i < 3; i++) box(dark, 0.006, h - 0.14, 0.004, -w / 2 + (i * w) / 3, 0.11, d / 2 + 0.002)
      break
    case 'tv': {
      const screen = Math.min(h, w * 0.58)
      box(color, w, screen, d, 0, h - screen, 0)
      box('#0b1622', w - 0.03, screen - 0.03, 0.005, 0, h - screen + 0.015, d / 2 + 0.003, { rough: 0.2, metal: 0.3 })
      if (h - screen > 0.05) { box(dark, 0.06, h - screen, 0.06, 0, 0, 0); box(dark, w * 0.35, 0.02, d * 3, 0, 0, 0) }
      break
    }
    case 'kitchen': {
      const base = Math.min(0.88, h)
      box(color, w, base - 0.1, d - 0.04, 0, 0.1, 0.02)
      box(dark, w, 0.1, d - 0.1, 0, 0, -0.03)
      box('#3b3a38', w, 0.04, d + 0.02, 0, base - 0.04, 0.01)
      for (let x = -w / 2 + 0.6; x < w / 2 - 0.05; x += 0.6) box(dark, 0.006, base - 0.2, 0.004, x, 0.12, d / 2 + 0.002)
      if (h > 1.6) box(color, w, Math.min(0.72, h - 1.45), 0.35, 0, h - Math.min(0.72, h - 1.45), -d / 2 + 0.175)
      box('#2b2d31', 0.58, 0.01, 0.5, -w / 4, base, 0)
      break
    }
    case 'fridge':
      box(color, w, h, d, 0, 0, 0, { rough: 0.35 })
      box(dark, w - 0.02, 0.006, 0.004, 0, h * 0.62, d / 2 + 0.002)
      box('#9aa0a8', 0.02, 0.35, 0.03, w / 2 - 0.06, h * 0.68, d / 2 + 0.015, { metal: 0.6, rough: 0.3 })
      break
    case 'stove':
      box(color, w, h, d, 0, 0, 0)
      box('#1b1b1d', w - 0.04, 0.012, d - 0.06, 0, h, 0.01, { rough: 0.2 })
      for (const sx of [-1, 1]) for (const sz of [-1, 1]) cyl('#3a3a3d', 0.16, 0.004, 0.16, sx * w / 4.5, h + 0.012, sz * d / 4.5)
      box('#1b1b1d', w - 0.1, h * 0.5, 0.005, 0, h * 0.2, d / 2 + 0.003, { rough: 0.15 })
      break
    case 'sink':
      box(color, w, h - 0.12, d, 0, 0, 0)
      box(light, w, 0.12, d, 0, h - 0.12, 0)
      box('#d5dde4', w * 0.7, 0.005, d * 0.6, 0, h + 0.001, 0.03, { rough: 0.2 })
      cyl('#b0b6bd', 0.03, 0.22, 0.03, 0, h, -d / 2 + 0.07, { metal: 0.8, rough: 0.25 })
      break
    case 'bath':
      box(color, w, h, d, 0, 0, 0, { rough: 0.3 })
      box('#cfe3f0', w - 0.12, 0.005, d - 0.12, 0, h + 0.001, 0, { rough: 0.1 })
      break
    case 'shower':
      box(color, w, 0.05, d, 0, 0, 0, { rough: 0.3 })
      box('#cfe3f0', 0.01, h, d, w / 2 - 0.005, 0, 0, { opacity: 0.28, rough: 0.05 })
      box('#cfe3f0', w, h, 0.01, 0, 0, d / 2 - 0.005, { opacity: 0.28, rough: 0.05 })
      cyl('#b0b6bd', 0.2, 0.02, 0.2, 0, h - 0.1, -d / 2 + 0.25, { metal: 0.8, rough: 0.25 })
      break
    case 'toilet':
      box(color, w * 0.9, h, 0.18, 0, 0, -d / 2 + 0.09, { rough: 0.3 })
      cyl(color, w, 0.4, d * 0.7, 0, 0, d * 0.12, { rough: 0.3 })
      cyl(shade(color, 0.92), w * 0.95, 0.03, d * 0.68, 0, 0.4, d * 0.12, { rough: 0.3 })
      break
    case 'washer': {
      box(color, w, h, d, 0, 0, 0, { rough: 0.4 })
      const door = add(CYL, '#30343a', Math.min(w, h) * 0.55, 0.02, Math.min(w, h) * 0.55, 0, h * 0.42, d / 2, { rough: 0.15, metal: 0.3 })
      door.rotation.x = Math.PI / 2
      door.position.y = h * 0.45
      break
    }
    case 'plant':
      cyl('#b4846b', w * 0.6, h * 0.25, d * 0.6, 0, 0, 0)
      add(SPHERE, color, w, h * 0.55, d, 0, h * 0.25, 0)
      add(SPHERE, shade(color, 1.15), w * 0.7, h * 0.4, d * 0.7, w * 0.12, h * 0.55, -d * 0.05)
      break
    case 'lamp-floor':
      cyl('#2b2d31', w * 0.8, 0.03, d * 0.8, 0, 0, 0)
      cyl('#2b2d31', 0.025, h - 0.3, 0.025, 0, 0.03, 0)
      add(CONE, color, w, 0.3, d, 0, h - 0.3, 0, { emissive: shade(color, 0.35) })
      break
    case 'rug':
      box(color, w, Math.max(h, 0.008), d, 0, 0, 0, { rough: 1 })
      break
    case 'door':
      box(shade(color, 0.85), w, h, d, 0, 0, 0)
      box(color, w - 0.08, h - 0.05, d + 0.01, 0, 0, 0)
      box('#9aa0a8', 0.12, 0.02, d + 0.06, w / 2 - 0.14, h * 0.48, 0, { metal: 0.7, rough: 0.3 })
      break
    case 'window': {
      const sill = 0.9
      box('#f2f2f2', w, 0.04, d, 0, sill, 0); box('#f2f2f2', w, 0.04, d, 0, sill + h - 0.04, 0)
      box(color, w - 0.08, h - 0.08, d + 0.01, 0, sill + 0.04, 0, { opacity: 0.45, rough: 0.05 })
      break
    }
    case 'stairs': {
      const steps = Math.max(3, Math.round(h / 0.18))
      for (let i = 0; i < steps; i++) box(i % 2 ? color : shade(color, 0.92), w, (i + 1) * (h / steps), d / steps, 0, 0, -d / 2 + (i + 0.5) * (d / steps))
      break
    }
    case 'piano':
      box(color, w, h, d * 0.55, 0, 0, -d * 0.225, { rough: 0.25 })
      box(color, w, 0.06, d, 0, h * 0.58, 0, { rough: 0.25 })
      box('#f7f7f2', w - 0.1, 0.02, d * 0.3, 0, h * 0.58 + 0.06, d * 0.3)
      for (const s of [-1, 1]) box(color, 0.06, h * 0.58, 0.06, s * (w / 2 - 0.05), 0, d / 2 - 0.05)
      break
    case 'fireplace':
      box(color, w, h, d, 0, 0, 0, { rough: 0.95 })
      box('#141414', w * 0.55, h * 0.45, 0.01, 0, 0.12, d / 2 + 0.003)
      box('#ff9a4a', w * 0.35, h * 0.12, 0.012, 0, 0.14, d / 2 + 0.004, { emissive: '#ff6a1a' })
      box(shade(color, 0.85), w + 0.1, 0.06, d + 0.06, 0, h, 0)
      break
    case 'car': {
      box(color, w, h * 0.42, d, 0, h * 0.2, 0, { rough: 0.3, metal: 0.4 })
      box(color, w * 0.86, h * 0.36, d * 0.5, 0, h * 0.62, -d * 0.04, { rough: 0.3, metal: 0.4 })
      box('#1f2a35', w * 0.87, h * 0.26, d * 0.48, 0, h * 0.66, -d * 0.04, { opacity: 0.75, rough: 0.1 })
      for (const sx of [-1, 1]) for (const sz of [-1, 1]) {
        const wh = add(CYL, '#1a1a1a', h * 0.42, 0.22, h * 0.42, sx * (w / 2 - 0.1), 0, sz * d * 0.32)
        wh.rotation.z = Math.PI / 2
        wh.position.y = h * 0.21
      }
      break
    }
    case 'bike': {
      const r = Math.min(h * 0.65, d * 0.38)
      for (const sz of [-1, 1]) {
        const wh = add(TORUS, '#1a1a1a', r, r, r, 0, 0, sz * (d / 2 - r / 2))
        wh.rotation.y = Math.PI / 2
        wh.position.y = r / 2
      }
      box(color, 0.04, 0.04, d - r, 0, r * 0.55, 0)
      box(color, 0.04, h - r * 0.5, 0.04, 0, r * 0.5, -d * 0.12)
      box(color, 0.04, h - r * 0.5, 0.04, 0, r * 0.5, d / 2 - r * 0.8)
      box('#2b2d31', 0.12, 0.04, 0.24, 0, h - 0.04, -d * 0.12)
      box('#2b2d31', w, 0.03, 0.03, 0, h - 0.03, d / 2 - r * 0.8)
      break
    }
    case 'cylinder':
      cyl(color, w, h, d, 0, 0, 0)
      break
    default:
      box(color, w, h, d, 0, 0, 0)
  }
  return g
}
