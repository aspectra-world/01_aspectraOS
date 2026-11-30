// Screen sizes of common wall tablets in CSS pixels (landscape, full screen),
// so the editor shows the dashboard exactly as the device will.
export type Format = { id: string; label: string; w: number; h: number }

export const FORMATS: Format[] = [
  { id: 'ipad-air-11', label: 'iPad Air 11″', w: 1180, h: 820 },
  { id: 'ipad-air-13', label: 'iPad Air 13″', w: 1366, h: 1024 },
  { id: 'ipad-pro-11', label: 'iPad Pro 11″ (M4)', w: 1210, h: 834 },
  { id: 'ipad-pro-13', label: 'iPad Pro 13″ (M4)', w: 1376, h: 1032 },
  { id: 'ipad-10', label: 'iPad 10,9″', w: 1180, h: 820 },
  { id: 'ipad-mini', label: 'iPad mini', w: 1133, h: 744 },
  { id: 'galaxy-tab-s9', label: 'Galaxy Tab S9 / S10', w: 1280, h: 800 },
  { id: 'fire-hd-10', label: 'Fire HD 10', w: 1280, h: 800 },
  { id: 'android-10', label: 'Android-Tablet 10″ (1280 × 800)', w: 1280, h: 800 },
  { id: 'monitor-fhd', label: 'Monitor Full HD', w: 1920, h: 1080 },
  { id: 'phone', label: 'Handy (iPhone 15/16)', w: 852, h: 393 },
]

/** "ipad-air-11:portrait" or "1280x800" → size in CSS px; "" → null (fits the window). */
export function parseFormat(f: string | undefined): { w: number; h: number; portrait: boolean; id: string } | null {
  if (!f) return null
  const [id, turn] = f.split(':')
  const portrait = turn === 'portrait'
  let w = 0, h = 0
  const custom = id.match(/^(\d{3,4})x(\d{3,4})$/)
  if (custom) { w = +custom[1]; h = +custom[2] } else {
    const p = FORMATS.find((x) => x.id === id)
    if (!p) return null
    w = p.w; h = p.h
  }
  const [a, b] = w >= h ? [w, h] : [h, w] // presets are landscape
  return portrait ? { w: b, h: a, portrait, id } : { w: a, h: b, portrait, id }
}
