// Terminal colors in log lines (SGR escape sequences) as styled pieces of text.
// Everything else a program sends to a terminal (cursor moves, titles) is dropped.

export type Piece = { text: string; color?: string; bg?: string; bold?: boolean; dim?: boolean; italic?: boolean; underline?: boolean }

const BASE = ['#6b7280', '#f87171', '#4ade80', '#fbbf24', '#60a5fa', '#c084fc', '#22d3ee', '#e5e7eb']
const BRIGHT = ['#9ca3af', '#fca5a5', '#86efac', '#fde047', '#93c5fd', '#d8b4fe', '#67e8f9', '#ffffff']

function c256(n: number): string {
  if (n < 8) return BASE[n]
  if (n < 16) return BRIGHT[n - 8]
  if (n >= 232) { const v = 8 + (n - 232) * 10; return `rgb(${v} ${v} ${v})` }
  const q = [0, 95, 135, 175, 215, 255]
  const i = n - 16
  return `rgb(${q[Math.floor(i / 36) % 6]} ${q[Math.floor(i / 6) % 6]} ${q[i % 6]})`
}

// eslint-disable-next-line no-control-regex
const ESC = /\x1b(?:\[([0-9;:?]*)([@-~])|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_()#][0-9A-Za-z]?)/g
// eslint-disable-next-line no-control-regex
const CTRL = /[\x00-\x08\x0b-\x1f\x7f]/g

export function ansi(line: string): Piece[] {
  // a progress bar rewrites its line with \r: what stays is the last version
  const cr = line.replace(/\r+$/, '').lastIndexOf('\r')
  const src = cr >= 0 ? line.slice(cr + 1) : line
  if (!src.includes('\x1b')) return [{ text: src.replace(CTRL, '') }]
  const out: Piece[] = []
  let st: Omit<Piece, 'text'> = {}
  let at = 0
  const push = (s: string) => { const t = s.replace(CTRL, ''); if (t) out.push({ text: t, ...st }) }
  for (const m of src.matchAll(ESC)) {
    push(src.slice(at, m.index))
    at = m.index + m[0].length
    if (m[2] !== 'm') continue
    const p = (m[1] || '0').split(/[;:]/).map((x) => +x || 0)
    for (let i = 0; i < p.length; i++) {
      const n = p[i]
      if (n === 0) st = {}
      else if (n === 1) st = { ...st, bold: true }
      else if (n === 2) st = { ...st, dim: true }
      else if (n === 3) st = { ...st, italic: true }
      else if (n === 4) st = { ...st, underline: true }
      else if (n === 22) st = { ...st, bold: undefined, dim: undefined }
      else if (n === 23) st = { ...st, italic: undefined }
      else if (n === 24) st = { ...st, underline: undefined }
      else if (n >= 30 && n <= 37) st = { ...st, color: BASE[n - 30] }
      else if (n >= 90 && n <= 97) st = { ...st, color: BRIGHT[n - 90] }
      else if (n >= 40 && n <= 47) st = { ...st, bg: BASE[n - 40] }
      else if (n >= 100 && n <= 107) st = { ...st, bg: BRIGHT[n - 100] }
      else if (n === 39) st = { ...st, color: undefined }
      else if (n === 49) st = { ...st, bg: undefined }
      else if (n === 38 || n === 48) {
        const c = p[i + 1] === 5 ? c256(Math.min(255, p[i + 2] ?? 0)) : p[i + 1] === 2 ? `rgb(${p[i + 2] ?? 0} ${p[i + 3] ?? 0} ${p[i + 4] ?? 0})` : undefined
        st = n === 38 ? { ...st, color: c } : { ...st, bg: c }
        i += p[i + 1] === 5 ? 2 : p[i + 1] === 2 ? 4 : 0
      }
    }
  }
  push(src.slice(at))
  return out.length ? out : [{ text: '' }]
}
