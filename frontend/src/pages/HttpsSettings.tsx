// Settings → System → HTTPS: own certificate authority, Let's Encrypt or an uploaded certificate.
import { Download, Lock, ShieldCheck } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, put } from '../lib/api'
import { toast } from '../lib/live'
import { Badge, Button, ErrorNote, Field, Input, Section, Spinner, Tabs, Toggle } from '../components/ui'

type Mode = 'off' | 'local' | 'acme' | 'custom'
type Status = {
  mode: Mode; domain?: string; email?: string; names?: string[]; redirect: boolean; httpsPort: number; listening: boolean; error?: string
  cert?: { subject: string; issuer: string; names: string[]; notAfter: string }
}

export function HttpsSettings() {
  const [st, setSt] = useState<Status | null>(null)
  const [mode, setMode] = useState<Mode>('off')
  const [domain, setDomain] = useState('')
  const [email, setEmail] = useState('')
  const [names, setNames] = useState('')
  const [cert, setCert] = useState('')
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const load = () => get<Status>('/tls').then((s) => { setSt(s); setMode(s.mode); setDomain(s.domain ?? ''); setEmail(s.email ?? ''); setNames((s.names ?? []).join(', ')) }).catch((e) => setErr(e.message))
  useEffect(() => { load() }, [])
  if (!st) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const port = st.httpsPort === 443 ? '' : `:${st.httpsPort}`
  const httpsURL = `https://${location.hostname}${port}/`
  const apply = async (redirect = st.redirect) => {
    setBusy(true); setErr('')
    try {
      if (mode === 'custom' && cert && key) await put('/tls/custom', { cert, key })
      const s = await put<Status>('/tls', { mode, domain, email, redirect, names: names.split(/[\s,]+/).filter(Boolean) })
      setSt(s); setCert(''); setKey('')
      toast('success', 'HTTPS', mode === 'off' ? 'Ausgeschaltet' : 'Zertifikat ist eingerichtet')
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const active = st.mode !== 'off' && !!st.cert
  return (
    <Section title="HTTPS">
      <div className="space-y-4 rounded-2xl bg-chip p-4">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          {active ? <Badge tone="ok"><ShieldCheck className="size-3.5" />Aktiv</Badge> : st.mode === 'off' ? <Badge>Aus</Badge> : <Badge tone="warn">Wird eingerichtet</Badge>}
          {location.protocol === 'https:' ? <span className="text-muted">Du bist gerade über HTTPS verbunden.</span>
            : active && <a className="font-medium text-[var(--color-accent)] underline" href={httpsURL}>Jetzt sicher öffnen: {httpsURL}</a>}
        </div>
        <Tabs value={mode} onChange={setMode} items={[{ id: 'off', label: 'Aus' }, { id: 'local', label: 'Eigenes Zertifikat (Heimnetz)' }, { id: 'acme', label: "Let's Encrypt" }, { id: 'custom', label: 'Hochladen' }]} />
        {mode === 'local' && (
          <div className="space-y-2 text-sm text-muted">
            <p>aspectraOS erstellt eine eigene kleine Zertifizierungsstelle und damit ein Zertifikat für den Servernamen, „.local“ und alle IP-Adressen. Es wird automatisch erneuert und bei neuer IP neu ausgestellt.</p>
            <p><strong className="text-[var(--fg)]">Einmal pro Gerät:</strong> Die Zertifizierungsstelle herunterladen und als vertrauenswürdig installieren – danach meldet der Browser keine Warnung mehr.</p>
            <label className="block pt-1">
              <span className="mb-1.5 block text-[13px] font-medium text-[var(--fg)]">Weitere Namen (optional)</span>
              <input value={names} onChange={(e) => setNames(e.target.value)} placeholder="z. B. aspectra.fritz.box, nas.lan" spellCheck={false}
                className="h-10 w-full rounded-xl border border-line bg-[var(--glass)] px-3 font-mono text-xs outline-none focus:border-[var(--color-accent)]" />
              <span className="mt-1 block text-xs">Namen, unter denen dein Router den Server kennt – wichtig für den Zugriff über das VPN.</span>
            </label>
            <a href="/api/tls/ca.crt" download className="inline-flex"><Button size="sm"><Download className="size-4" />aspectraOS-CA herunterladen</Button></a>
            <details className="rounded-xl bg-[var(--glass)] px-3 py-2"><summary className="cursor-pointer font-medium text-[var(--fg)]">So installierst du sie</summary>
              <ul className="mt-2 list-disc space-y-1 pl-5">
                <li><b>iPhone/iPad:</b> Datei öffnen → Einstellungen → „Profil geladen“ installieren → Allgemein → Info → Zertifikatsvertrauenseinstellungen → aspectraOS einschalten.</li>
                <li><b>Android:</b> Einstellungen → Sicherheit → Verschlüsselung &amp; Anmeldedaten → Zertifikat installieren → CA-Zertifikat.</li>
                <li><b>Windows:</b> Doppelklick → Zertifikat installieren → Lokaler Computer → „Vertrauenswürdige Stammzertifizierungsstellen“.</li>
                <li><b>macOS:</b> Doppelklick → Schlüsselbund „System“ → Zertifikat öffnen → Vertrauen → „Immer vertrauen“.</li>
                <li><b>Linux/Firefox:</b> Firefox → Einstellungen → Zertifikate → Importieren → „Websites vertrauen“.</li>
              </ul>
            </details>
          </div>
        )}
        {mode === 'acme' && (
          <div className="space-y-3">
            <p className="text-sm text-muted">Ein kostenloses, überall gültiges Zertifikat. Voraussetzung: Die Domain zeigt auf diesen Server, und Port 80 oder 443 ist aus dem Internet erreichbar (Portfreigabe im Router). Wird automatisch verlängert.</p>
            <Input label="Domain" placeholder="home.example.de" value={domain} onChange={(e) => setDomain(e.target.value)} spellCheck={false} autoComplete="off" />
            <Input label="E-Mail für Ablauf-Hinweise (optional)" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
          </div>
        )}
        {mode === 'custom' && (
          <div className="space-y-3">
            <p className="text-sm text-muted">Zertifikat (mit Zwischenzertifikaten) und privaten Schlüssel im PEM-Format einfügen. Der Schlüssel wird nur auf diesem Server gespeichert.</p>
            <textarea value={cert} onChange={(e) => setCert(e.target.value)} rows={4} placeholder="-----BEGIN CERTIFICATE-----" spellCheck={false} aria-label="Zertifikat"
              className="w-full rounded-xl border border-line bg-[var(--glass)] px-3 py-2 font-mono text-xs outline-none focus:border-[var(--color-accent)]" />
            <textarea value={key} onChange={(e) => setKey(e.target.value)} rows={4} placeholder="-----BEGIN PRIVATE KEY-----" spellCheck={false} aria-label="Privater Schlüssel"
              className="w-full rounded-xl border border-line bg-[var(--glass)] px-3 py-2 font-mono text-xs outline-none focus:border-[var(--color-accent)]" />
          </div>
        )}
        {mode !== 'off' && (
          <div className="flex items-center justify-between gap-3 text-sm">
            <div><div className="font-medium">http:// automatisch auf https:// umleiten</div><div className="text-xs text-muted">Erst einschalten, wenn HTTPS auf deinen Geräten ohne Warnung funktioniert.</div></div>
            <Toggle label="Umleiten" checked={st.redirect} disabled={busy || st.mode !== mode} onChange={(v) => apply(v)} />
          </div>
        )}
        <ErrorNote>{err || st.error}</ErrorNote>
        <div className="flex justify-end"><Button variant="primary" loading={busy} disabled={mode === st.mode && mode !== 'acme' && !(mode === 'custom' && cert && key) && !(mode === 'local' && names !== (st.names ?? []).join(', '))} onClick={() => apply()}><Lock className="size-4" />Übernehmen</Button></div>
        {st.cert && (
          <div className="divide-y divide-[var(--line)] rounded-xl bg-[var(--glass)] px-3">
            <Field label="Zertifikat für">{st.cert.subject}</Field>
            <Field label="Ausgestellt von">{st.cert.issuer}</Field>
            <Field label="Gültig bis">{new Date(st.cert.notAfter).toLocaleDateString('de-DE')}</Field>
            <Field label="Namen"><span className="font-mono text-xs">{st.cert.names.join(', ')}</span></Field>
          </div>
        )}
        {!st.listening && <p className="text-xs text-amber-600 dark:text-amber-300">Der HTTPS-Port {st.httpsPort} ist auf diesem Server belegt oder nicht freigegeben.</p>}
      </div>
    </Section>
  )
}
