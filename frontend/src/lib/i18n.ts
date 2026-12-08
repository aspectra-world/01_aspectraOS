// UI language per device. The interface is written in German; for English a
// dictionary (i18n-en.ts, loaded only when needed) translates the rendered DOM:
// text nodes and the attributes placeholder, title, aria-label and alt.
export type Lang = 'de' | 'en'

const stored = localStorage.getItem('aspectra-lang')
export const LANG: Lang = stored === 'de' || stored === 'en' ? stored : /^de\b/i.test(navigator.language || 'de') ? 'de' : 'en'
/** Locale for dates and numbers. */
export const LOC = LANG === 'en' ? 'en-GB' : 'de-DE'

export function setLang(l: Lang) {
  localStorage.setItem('aspectra-lang', l)
  location.reload()
}

let exact = new Map<string, string>()
let pats: { re: RegExp; to: string; order: number[] }[] = []
let prefixes: [string, string][] = []

const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** Translates one German UI text; unknown texts come back unchanged. */
export function tr(s: string): string {
  if (LANG === 'de') return s
  const m = /^(\s*)([\s\S]*?)(\s*)$/.exec(s)!
  const core = m[2].replace(/\s+/g, ' ')
  if (!core || !/[A-Za-zÄÖÜäöüß]/.test(core)) return s
  let out = exact.get(core)
  if (out === undefined) {
    for (const p of pats) {
      const g = p.re.exec(core)
      if (g) { out = p.to.replace(/\{(\d+)\}/g, (_, i) => { const v = g[p.order.indexOf(+i) + 1] ?? ''; return exact.get(v) ?? v }); break }
    }
  }
  // Composed texts: “A · B”, “A, B”, “+ A”, “Prefix: rest”
  for (const sep of [' · ', ', ']) {
    if (out !== undefined || !core.includes(sep)) continue
    const parts = core.split(sep).map((x) => tr(x)).join(sep)
    if (parts !== core) out = parts
  }
  if (out === undefined) {
    const sym = /^([^A-Za-zÄÖÜäöüß„“"]+)(\S[\s\S]*)$/.exec(core)
    if (sym) { const t = tr(sym[2]); if (t !== sym[2]) out = sym[1] + t }
  }
  if (out === undefined) {
    for (const [de, en] of prefixes) if (core.startsWith(de)) { const rest = core.slice(de.length); out = en + (rest.startsWith(' ') ? ' ' + tr(rest.slice(1)) : rest); break }
  }
  return out === undefined ? s : m[1] + out + m[3]
}

const ATTRS = ['placeholder', 'title', 'aria-label', 'alt']
const SKIP = new Set(['SCRIPT', 'STYLE', 'CODE', 'PRE', 'TEXTAREA', 'KBD'])
const done = new WeakMap<Node, string>()

function skipped(el: Element | null) {
  for (let e = el; e; e = e.parentElement) {
    if (SKIP.has(e.tagName) || e.hasAttribute('data-no-i18n') || (e as HTMLElement).isContentEditable) return true
  }
  return false
}

function text(n: Text) {
  if (done.get(n) === n.data || skipped(n.parentElement)) return
  const t = tr(n.data)
  if (t !== n.data) n.data = t
  done.set(n, n.data)
}

function attrs(el: Element) {
  for (const a of ATTRS) {
    const v = el.getAttribute(a)
    if (v) { const t = tr(v); if (t !== v) el.setAttribute(a, t) }
  }
}

function walk(root: Node) {
  if (root.nodeType === Node.TEXT_NODE) { text(root as Text); return }
  if (root.nodeType !== Node.ELEMENT_NODE) return
  if (skipped(root as Element)) return
  attrs(root as Element)
  const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT)
  for (let n = w.nextNode(); n; n = w.nextNode()) {
    if (n.nodeType === Node.TEXT_NODE) text(n as Text)
    else attrs(n as Element)
  }
}

/** Loads the dictionary (English only) and keeps the DOM translated. */
export async function startI18n() {
  document.documentElement.lang = LANG
  if (LANG === 'de') return
  const d = await import('./i18n-en')
  exact = new Map(Object.entries(d.exact))
  pats = d.patterns
    .sort((a, b) => b[0].length - a[0].length)
    .map(([de, to]) => ({ re: new RegExp('^' + esc(de).replace(/\\\{\d+\\\}/g, '(.*?)') + '$'), to, order: [...de.matchAll(/\{(\d+)\}/g)].map((x) => +x[1]) }))
  prefixes = Object.entries(d.exact).filter(([de]) => /[:(„“]$/.test(de) && de.length > 6).sort((a, b) => b[0].length - a[0].length)
  walk(document.documentElement)
  new MutationObserver((ms) => {
    for (const m of ms) {
      if (m.type === 'characterData') text(m.target as Text)
      else if (m.type === 'attributes') attrs(m.target as Element)
      else m.addedNodes.forEach(walk)
    }
  }).observe(document.documentElement, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ATTRS })
}
