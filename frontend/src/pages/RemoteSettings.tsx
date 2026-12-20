// Settings → Fernzugriff: reaching aspectraOS through the WireGuard VPN of the
// router – which addresses work (with QR code), and "only home network and VPN".
import { Copy, ExternalLink, QrCode, Route, ShieldCheck, Wifi } from 'lucide-react'
import { useEffect, useState } from 'react'
import { apiSrc, get, put } from '../lib/api'
import { toast } from '../lib/live'
import { navigate } from '../lib/router'
import { Badge, Button, ErrorNote, Modal, Section, Spinner, Toggle } from '../components/ui'

type Addr = { host: string; http: string; https?: string }
type Remote = { localOnly: boolean; extraNets: string[]; clientIP: string; origin: string; clientAllowed: boolean; proxied?: boolean; addresses: Addr[]; https: boolean }

export function RemoteSettings() {
  const [r, setR] = useState<Remote | null>(null)
  const [nets, setNets] = useState('')
  const [qr, setQr] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const load = () => get<Remote>('/remote').then((x) => { setR(x); setNets(x.extraNets.join('\n')) }).catch((e) => setErr(e.message))
  useEffect(() => { load() }, [])
  if (!r) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const save = async (localOnly: boolean) => {
    setBusy(true); setErr('')
    try {
      const x = await put<Remote>('/remote', { localOnly, extraNets: nets.split(/[\s,]+/).filter(Boolean) })
      setR(x); setNets(x.extraNets.join('\n'))
      toast('success', 'Fernzugriff', localOnly ? 'Nur noch aus Heimnetz und VPN erreichbar' : 'Gespeichert')
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const copy = async (u: string) => { try { await navigator.clipboard.writeText(u); toast('success', 'Adresse kopiert') } catch { toast('error', 'Kopieren nicht möglich') } }
  // IP addresses first: names like .local do not travel through a VPN
  const addrs = [...r.addresses].sort((a, b) => Number(!/^[\d.:]+$/.test(a.host)) - Number(!/^[\d.:]+$/.test(b.host)))
  return (
    <div className="max-w-2xl space-y-8">
      <div className="flex items-start gap-3 rounded-2xl bg-chip p-4 text-sm">
        <Wifi className="mt-0.5 size-5 shrink-0 text-[var(--color-accent)]" />
        <div>
          <div className="font-medium">Du bist gerade verbunden über: {r.origin}</div>
          <div className="text-muted">Adresse deines Geräts: <span className="font-mono">{r.clientIP}</span></div>
        </div>
      </div>
      {r.proxied && (
        <div className="flex items-start gap-3 rounded-2xl bg-amber-500/15 p-4 text-sm">
          <Route className="mt-0.5 size-5 shrink-0 text-amber-600 dark:text-amber-300" />
          <div>
            <div className="font-medium">Diese Verbindung läuft über einen Proxy oder Tunnel</div>
            <div className="text-muted">Etwa Nginx Proxy Manager, Traefik oder Cloudflare Tunnel. Was davor hängt, ist für alle erreichbar, die die Adresse kennen. aspectraOS steuert Docker, Dateien und dein Zuhause – besser nur über das VPN öffnen. „Nur Heimnetz und VPN“ prüft auch die Adresse, die der Proxy nennt, und weist Besucher aus dem Internet ab.</div>
          </div>
        </div>
      )}

      <Section title="So erreichst du aspectraOS">
        <p className="text-sm text-muted">Über das WireGuard-VPN deines Routers bist du unterwegs im Heimnetz. Öffne dann eine dieser Adressen – am zuverlässigsten die IP-Adresse. Mit dem QR-Code geht es am Handy am schnellsten.</p>
        <div className="divide-y divide-[var(--line)] overflow-hidden rounded-2xl bg-chip">
          {addrs.map((a) => {
            const u = a.https ?? a.http
            return (
              <div key={a.host} className="flex items-center gap-3 px-4 py-2.5">
                <div className="min-w-0 flex-1">
                  <div className="truncate font-mono text-sm">{u}</div>
                  <div className="text-xs text-muted">{/^[\d.:]+$/.test(a.host) ? 'IP-Adresse' : a.host.endsWith('.local') ? 'nur im Heimnetz (nicht über VPN)' : 'Name'}</div>
                </div>
                <button onClick={() => setQr(u)} aria-label={`QR-Code für ${u}`} title="QR-Code" className="grid size-8 place-items-center rounded-full bg-[var(--glass)]"><QrCode className="size-4" /></button>
                <button onClick={() => copy(u)} aria-label={`${u} kopieren`} title="Kopieren" className="grid size-8 place-items-center rounded-full bg-[var(--glass)]"><Copy className="size-4" /></button>
                <a href={u} target="_blank" rel="noreferrer" aria-label={`${u} öffnen`} title="Öffnen" className="grid size-8 place-items-center rounded-full bg-[var(--glass)]"><ExternalLink className="size-4" /></a>
              </div>
            )
          })}
        </div>
        {!r.https && (
          <p className="text-xs text-muted">Tipp: Schalte unter <button className="underline" onClick={() => navigate('/settings/system')}>System → HTTPS</button> das eigene Zertifikat ein – dann sind die Adressen auch unterwegs verschlüsselt und ohne Warnung. Dort kannst du zusätzlich den Namen eintragen, unter dem dein Router den Server kennt (z. B. <span className="font-mono">aspectra.fritz.box</span>).</p>
        )}
      </Section>

      <Section title="Zugriff begrenzen">
        <div className="space-y-4 rounded-2xl bg-chip p-4 text-sm">
          <div className="flex items-center justify-between gap-3">
            <div>
              <div className="flex items-center gap-2 font-medium">Nur aus Heimnetz und VPN erreichbar {r.localOnly && <Badge tone="ok"><ShieldCheck className="size-3.5" />aktiv</Badge>}</div>
              <div className="text-xs text-muted">aspectraOS antwortet dann nur Geräten aus privaten Netzen – Heimnetz, WireGuard, Tailscale. Anfragen aus dem Internet (z. B. über eine vergessene Portfreigabe) werden abgewiesen. Apps mit eigenem Port (Immich, Jellyfin …) betrifft das nicht.</div>
            </div>
            <Toggle label="Nur Heimnetz und VPN" checked={r.localOnly} disabled={busy} onChange={(v) => save(v)} />
          </div>
          <label className="block">
            <span className="mb-1.5 block text-[13px] font-medium text-muted">Weitere erlaubte Netze (optional, eins pro Zeile)</span>
            <textarea value={nets} onChange={(e) => setNets(e.target.value)} rows={2} placeholder="z. B. 203.0.113.0/24" spellCheck={false}
              className="w-full rounded-xl border border-line bg-[var(--glass)] px-3 py-2 font-mono text-xs outline-none focus:border-[var(--color-accent)]" />
            <span className="mt-1 block text-xs text-muted">Nur nötig, wenn dein VPN öffentliche Adressen vergibt. Private Netze (10.x, 172.16–31.x, 192.168.x, 100.64.x, fd00::) sind immer erlaubt.</span>
          </label>
          <ErrorNote>{err}</ErrorNote>
          <div className="flex justify-end"><Button size="sm" loading={busy} disabled={nets === r.extraNets.join('\n')} onClick={() => save(r.localOnly)}>Netze speichern</Button></div>
        </div>
      </Section>

      <Section title="WireGuard am Router einrichten">
        <div className="space-y-2 text-sm text-muted">
          <details className="rounded-xl bg-chip px-4 py-3"><summary className="cursor-pointer font-medium text-[var(--fg)]">FRITZ!Box (ab FRITZ!OS 7.50)</summary>
            <ol className="mt-2 list-decimal space-y-1 pl-5">
              <li>Internet → Freigaben → VPN (WireGuard) → „VPN-Verbindung hinzufügen“ → „Vereinfachte Einrichtung“ → Einzelgerät.</li>
              <li>Den QR-Code mit der WireGuard-App am Handy scannen (Laptop: Konfigurationsdatei importieren).</li>
              <li>VPN einschalten und hier eine Adresse öffnen – z. B. die IP oder <span className="font-mono">name.fritz.box</span>.</li>
            </ol></details>
          <details className="rounded-xl bg-chip px-4 py-3"><summary className="cursor-pointer font-medium text-[var(--fg)]">OPNsense, pfSense, UniFi, eigener WireGuard-Server</summary>
            <ul className="mt-2 list-disc space-y-1 pl-5">
              <li>Im Profil des Geräts bei <span className="font-mono">AllowedIPs</span> das Heimnetz eintragen (z. B. <span className="font-mono">192.168.1.0/24</span>) oder <span className="font-mono">0.0.0.0/0</span> für allen Verkehr.</li>
              <li>Als <span className="font-mono">DNS</span> den Router eintragen, damit Namen wie <span className="font-mono">aspectra.lan</span> auch unterwegs aufgelöst werden.</li>
              <li>Die Firewall muss Verkehr vom VPN-Netz ins Heimnetz erlauben (Port 80/443 zu aspectraOS genügt).</li>
            </ul></details>
          <p className="text-xs">„.local“-Namen funktionieren nur im Heimnetz selbst – im VPN die IP-Adresse oder den Namen aus dem Router nehmen.</p>
        </div>
      </Section>

      <Modal open={!!qr} onClose={() => setQr('')} title="Am Handy öffnen">
        <div className="space-y-3 text-center">
          {qr && <img src={apiSrc(`/remote/qr?u=${encodeURIComponent(qr)}`)} alt={`QR-Code für ${qr}`} className="mx-auto size-64 rounded-xl bg-white p-2" />}
          <div className="break-all font-mono text-sm">{qr}</div>
          <p className="text-xs text-muted">Mit der Kamera scannen – bei aktivem VPN auch unterwegs.</p>
        </div>
      </Modal>
    </div>
  )
}
