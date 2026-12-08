// The floor plan as the server stores it (sizes in meters).
export type FPRoom = { id: string; name: string; level: number; x: number; z: number; w: number; d: number; floor: string; color: string; area: string }
export type FPItem = { id: string; kind: string; level: number; x: number; z: number; rot: number; w: number; d: number; h: number; color: string }
export type FPDevice = { entity: string; level: number; x: number; y: number; z: number }
export type Floorplan = { levels: string[]; wallHeight: number; rooms: FPRoom[]; items: FPItem[]; devices: FPDevice[]; updated: number }

export type Sel = { type: 'room' | 'item' | 'device'; id: string } | null

export const FLOORS: Record<string, { label: string; color: string }> = {
  wood: { label: 'Parkett', color: '#b48d64' },
  tiles: { label: 'Fliesen', color: '#d6d5d0' },
  carpet: { label: 'Teppich', color: '#8f8a9c' },
  concrete: { label: 'Beton', color: '#a3a3a1' },
  stone: { label: 'Stein', color: '#c2b8a8' },
}

export const newId = () => Math.random().toString(36).slice(2, 10)
export const snap = (v: number, s = 0.05) => Math.round(v / s) * s
