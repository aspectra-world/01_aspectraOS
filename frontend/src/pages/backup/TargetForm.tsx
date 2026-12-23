// Where the backups go: NAS over SMB or NFS, a local disk, or the cloud.
import { Check, Cloud, HardDrive, Loader2, Network, Search, Server } from 'lucide-react'
import { useState } from 'react'
import { post } from '../../lib/api'
import { bytes } from '../../lib/format'
import { Button, cx, ErrorNote, Input } from '../../components/ui'
import { startJob, type Target } from './types'

const TARGETS = [
  { id: 'smb', label: 'NAS (SMB)', hint: 'Windows-Freigabe, Synology, QNAP …', icon: Network },
  { id: 'nfs', label: 'NAS (NFS)', hint: 'TrueNAS, Unraid, Linux', icon: Server },
  { id: 'local', label: 'Platte am Server', hint: 'USB oder eingebaut', icon: HardDrive },
  { id: 'webdav', label: 'Nextcloud', hint: 'oder anderes WebDAV', icon: Cloud },
  { id: 's3', label: 'S3', hint: 'AWS, Backblaze, MinIO …', icon: Cloud },
  { id: 'rest', label: 'restic-Server', hint: 'REST-Server', icon: Server },
] as const

type Result = { free: number; total: number; existing: boolean; readable: boolean }

export function TargetForm({ t, set, nasReady, managed }: { t: Target; set: (p: Partial<Target>) => void; nasReady: boolean; managed: boolean }) {
  const [busy, setBusy] = useState<'' | 'test' | 'shares'>('')
  const [res, setRes] = useState<Result | null>(null)
  const [err, setErr] = useState('')
  const [shares, setShares] = useState<string[] | null>(null)
  const nas = t.type === 'smb' || t.type === 'nfs'
  const change = (p: Partial<Target>) => { set(p); setRes(null); setErr('') }
  const run = async <T,>(what: 'test' | 'shares', fn: () => Promise<T>, ok: (x: T) => void) => {
    setBusy(what); setErr(''); setRes(null)
    try { ok(await fn()) } catch (e) { setErr((e as Error).message) } finally { setBusy('') }
  }
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
        {TARGETS.map((x) => (
          <button key={x.id} aria-pressed={t.type === x.id} onClick={() => { change({ type: x.id }); setShares(null) }}
            className={cx('flex items-start gap-2.5 rounded-2xl border p-3 text-left text-sm transition', t.type === x.id ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line bg-chip hover:border-[var(--color-accent)]/50')}>
            <x.icon className="mt-0.5 size-4 shrink-0 text-muted" />
            <span className="min-w-0"><span className="block font-medium">{x.label}</span><span className="block text-xs text-muted">{x.hint}</span></span>
          </button>
        ))}
      </div>

      {nas && !nasReady && managed && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-chip p-4 text-sm">
          <span className="min-w-0 flex-1">Zum Einbinden von Netzlaufwerken fehlen noch zwei kleine Programme.</span>
          <Button size="sm" variant="primary" onClick={() => startJob('/system/packages/nas')}>Installieren</Button>
        </div>
      )}

      {nas && <div className="grid gap-3 sm:grid-cols-2">
        <Input label="Adresse des NAS" value={t.host} onChange={(e) => change({ host: e.target.value })} placeholder="192.168.1.20" autoCapitalize="none" />
        {t.type === 'smb' && <>
          <span className="hidden sm:block" />
          <Input label="Benutzer" value={t.user} onChange={(e) => change({ user: e.target.value })} autoComplete="off" autoCapitalize="none" />
          <Input label="Passwort" type="password" value={t.secret} onChange={(e) => change({ secret: e.target.value })} autoComplete="new-password" />
        </>}
        <div>
          <Input label={t.type === 'smb' ? 'Freigabe' : 'NFS-Pfad'} value={t.share} onChange={(e) => change({ share: e.target.value })} placeholder={t.type === 'smb' ? 'backup' : '/volume1/backup'} autoCapitalize="none" />
          <button className="mt-1.5 inline-flex items-center gap-1 text-xs text-[var(--color-accent)] disabled:opacity-40" disabled={!t.host || !!busy}
            onClick={() => run('shares', () => post<{ shares: string[] }>('/backup/shares', t), (x) => setShares(x.shares))}>
            {busy === 'shares' ? <Loader2 className="size-3.5 animate-spin" /> : <Search className="size-3.5" />}Freigaben anzeigen
          </button>
          {shares && <div className="mt-2 flex flex-wrap gap-1.5" data-no-i18n>
            {shares.map((x) => <button key={x} onClick={() => change({ share: x })} className={cx('rounded-full border px-2.5 py-1 text-xs', t.share === x ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{x}</button>)}
          </div>}
          {shares?.length === 0 && <p className="mt-1 text-xs text-muted">Keine Freigaben gefunden.</p>}
        </div>
        <Input label="Ordner darin" value={t.path} onChange={(e) => change({ path: e.target.value })} placeholder="aspectra-backup" hint="Wird angelegt, falls er fehlt." />
      </div>}
      {t.type === 'nfs' && <p className="text-xs text-muted">In der NFS-Freigabe des NAS muss die IP-Adresse dieses Servers mit Schreibrecht eingetragen sein.</p>}

      {t.type === 'local' && <Input label="Ordner" value={t.path} onChange={(e) => change({ path: e.target.value })} placeholder="/mnt/aspectra/usb/backup" hint="Platten richtest du unter Einstellungen → Speicher ein. Eine eigene Platte schützt nur, wenn sie nicht zusammen mit dem Server ausfällt." />}
      {t.type === 'webdav' && <div className="grid gap-3 sm:grid-cols-2">
        <div className="sm:col-span-2"><Input label="WebDAV-Adresse" value={t.url} onChange={(e) => change({ url: e.target.value })} placeholder="https://cloud.example.de/remote.php/dav/files/BENUTZER" hint="Nextcloud: Dateien → Einstellungen unten links → WebDAV" /></div>
        <Input label="Benutzer" value={t.user} onChange={(e) => change({ user: e.target.value })} autoComplete="off" />
        <Input label="App-Passwort" type="password" value={t.secret} onChange={(e) => change({ secret: e.target.value })} autoComplete="new-password" hint="Nextcloud: Einstellungen → Sicherheit → App-Passwort" />
        <Input label="Ordner" value={t.path} onChange={(e) => change({ path: e.target.value })} placeholder="aspectra-backup" />
        <label className="block text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Anbieter</span>
          <select value={t.vendor} onChange={(e) => change({ vendor: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3"><option value="nextcloud">Nextcloud</option><option value="owncloud">ownCloud</option><option value="other">Anderer</option></select></label>
      </div>}
      {t.type === 's3' && <div className="grid gap-3 sm:grid-cols-2">
        <Input label="Endpunkt" value={t.url} onChange={(e) => change({ url: e.target.value })} placeholder="https://s3.eu-central-1.amazonaws.com" />
        <Input label="Bucket" value={t.bucket} onChange={(e) => change({ bucket: e.target.value })} />
        <Input label="Zugangsschlüssel" value={t.user} onChange={(e) => change({ user: e.target.value })} autoComplete="off" />
        <Input label="Geheimer Schlüssel" type="password" value={t.secret} onChange={(e) => change({ secret: e.target.value })} autoComplete="new-password" />
        <Input label="Pfad im Bucket (optional)" value={t.path} onChange={(e) => change({ path: e.target.value })} />
      </div>}
      {t.type === 'rest' && <div className="grid gap-3 sm:grid-cols-2">
        <div className="sm:col-span-2"><Input label="Adresse" value={t.url} onChange={(e) => change({ url: e.target.value })} placeholder="http://192.168.1.5:8000" /></div>
        <Input label="Benutzer (optional)" value={t.user} onChange={(e) => change({ user: e.target.value })} autoComplete="off" />
        <Input label="Passwort" type="password" value={t.secret} onChange={(e) => change({ secret: e.target.value })} autoComplete="new-password" />
        <Input label="Pfad (optional)" value={t.path} onChange={(e) => change({ path: e.target.value })} />
      </div>}

      {t.type && <div className="flex flex-wrap items-center gap-3">
        <Button size="sm" loading={busy === 'test'} disabled={!!busy} onClick={() => run('test', () => post<Result>('/backup/test', t), setRes)}>Verbindung testen</Button>
        {res && <span className="flex items-center gap-1.5 text-sm text-emerald-600 dark:text-emerald-300"><Check className="size-4" />Verbunden, Schreiben klappt{res.total > 0 && <span className="text-muted">({bytes(res.free)} frei)</span>}</span>}
      </div>}
      {res?.existing && <p className="rounded-xl bg-chip px-3 py-2.5 text-sm">{res.readable ? 'Dort liegt schon eine Sicherung mit deinem Schlüssel. Sie wird fortgesetzt.'
        : 'Dort liegt eine Sicherung mit einem anderen Schlüssel, etwa von einem früheren Server. Speichere das Ziel und gib unter „Vorhandene Sicherung verbinden“ den alten Schlüssel ein, oder nimm einen anderen Ordner.'}</p>}
      <ErrorNote>{err}</ErrorNote>
    </div>
  )
}
