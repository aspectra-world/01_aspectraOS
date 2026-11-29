// Folds dist-preview/ (index.html + one JS + one CSS) into a single self-contained HTML file.
import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

const dir = 'dist-preview'
const out = process.argv[2] ?? 'aspectraOS-preview.html'
let html = readFileSync(join(dir, 'index.html'), 'utf8')
const esc = (s) => s.replace(/<\/script/gi, '<\\/script')

html = html.replace(/<link rel="stylesheet"[^>]*href="\.\/([^"]+)"[^>]*>/g, (_, f) => `<style>${readFileSync(join(dir, f), 'utf8')}</style>`)
html = html.replace(/<script type="module"[^>]*src="\.\/([^"]+)"[^>]*><\/script>/g, (_, f) => `<script type="module">${esc(readFileSync(join(dir, f), 'utf8'))}</script>`)
html = html.replace(/<link rel="icon"[^>]*href="\.\/([^"]+\.svg)"[^>]*>/g, (_, f) =>
  `<link rel="icon" type="image/svg+xml" href="data:image/svg+xml;base64,${readFileSync(join(dir, f)).toString('base64')}">`)
html = html.replace('<title>', '<title>Vorschau · ')
if (/(src|href)="\.\//.test(html)) console.warn('warning: unresolved relative asset left in HTML')
writeFileSync(out, html)
console.log(`${out}: ${(Buffer.byteLength(html) / 1024).toFixed(0)} KB`)
