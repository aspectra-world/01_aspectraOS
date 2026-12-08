import { LANG, LOC } from './i18n'
export function bytes(n: number, digits = 1): string {
  if (!n || n < 0) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)))
  return `${(n / 1024 ** i).toFixed(i === 0 ? 0 : digits)} ${u[i]}`
}

export function rate(n: number): string {
  return bytes(n) + '/s'
}

export function duration(sec: number): string {
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60)
  const [D, H, M] = LANG === 'en' ? ['d', 'h', 'min'] : ['T', 'Std', 'Min']
  if (d > 0) return `${d} ${D} ${h} ${H}`
  if (h > 0) return `${h} ${H} ${m} ${M}`
  return `${m} ${M}`
}

const rtf = new Intl.RelativeTimeFormat(LOC, { numeric: 'auto' })
export function ago(unix: number): string {
  if (!unix) return '–'
  const s = Math.round(unix - Date.now() / 1000)
  const a = Math.abs(s)
  if (a < 60) return rtf.format(s, 'second')
  if (a < 3600) return rtf.format(Math.round(s / 60), 'minute')
  if (a < 86400) return rtf.format(Math.round(s / 3600), 'hour')
  return rtf.format(Math.round(s / 86400), 'day')
}

export function dateTime(unix: number): string {
  if (!unix) return '–'
  return new Date(unix * 1000).toLocaleString(LOC, { dateStyle: 'medium', timeStyle: 'short' })
}

export function pct(used: number, total: number): number {
  return total > 0 ? Math.round((used / total) * 100) : 0
}

export function greeting(): string {
  const h = new Date().getHours()
  if (h < 5) return 'Gute Nacht'
  if (h < 11) return 'Guten Morgen'
  if (h < 18) return 'Guten Tag'
  return 'Guten Abend'
}

/**
 * Copy text to the clipboard. navigator.clipboard only exists on HTTPS or
 * localhost – aspectraOS is usually opened via http://<ip>/, so fall back to
 * the classic hidden-textarea copy. Returns whether copying worked.
 */
export async function copyText(text: string): Promise<boolean> {
  try {
    if (window.isSecureContext && navigator.clipboard) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch { /* fall through */ }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  ta.style.cssText = 'position:fixed;top:0;left:0;opacity:0;pointer-events:none'
  document.body.appendChild(ta)
  ta.select()
  ta.setSelectionRange(0, text.length)
  let ok = false
  try { ok = document.execCommand('copy') } catch { ok = false }
  ta.remove()
  return ok
}
