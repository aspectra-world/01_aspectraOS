// Push straight to the phone (Web Push): switch it on for this device, see and
// test the devices that get messages. Needs HTTPS (or localhost); on the iPhone
// aspectraOS first has to be added to the home screen (Safari → Teilen).
import { BellRing, Send, Smartphone, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { del, get, post } from '../lib/api'
import { toast } from '../lib/live'
import { ago } from '../lib/format'
import { Badge, Button, cx, ErrorNote, Section, Spinner } from './ui'
import { HelpButton } from './Help'

type Dev = { id: string; user: number; username: string; name: string; service: string; scope: string; created: number; lastOk: number; failures?: number }
const KEY = 'aspectra-push-id'

const b64 = (s: string) => {
  const p = '='.repeat((4 - (s.length % 4)) % 4)
  const raw = atob((s + p).replace(/-/g, '+').replace(/_/g, '/'))
  return Uint8Array.from(raw, (c) => c.charCodeAt(0))
}

function deviceName() {
  const ua = navigator.userAgent
  const os = /iPhone/.test(ua) ? 'iPhone' : /iPad/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1) ? 'iPad' : /Android/.test(ua) ? (/Mobile/.test(ua) ? 'Android-Handy' : 'Android-Tablet')
    : /Mac/.test(ua) ? 'Mac' : /Windows/.test(ua) ? 'Windows-PC' : /Linux/.test(ua) ? 'Linux-PC' : 'Gerät'
  const br = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ''
  return br ? `${os} · ${br}` : os
}

const ios = () => /iPhone|iPad/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1)
const standalone = () => matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true

export function PushSettings({ admin = false }: { admin?: boolean }) {
  const [devs, setDevs] = useState<Dev[] | null>(null)
  const [key, setKey] = useState('')
  const [mine, setMine] = useState(() => localStorage.getItem(KEY) ?? '')
  const [scope, setScope] = useState<'all' | 'home'>(admin ? 'all' : 'home')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const supported = 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
  const secure = window.isSecureContext
  const load = useCallback(() => get<{ key: string; devices: Dev[] }>(`/push${admin ? '?all=1' : ''}`).then((x) => { setKey(x.key); setDevs(x.devices) }).catch((e) => { setErr(e.message); setDevs([]) }), [admin])
  useEffect(() => { load() }, [load])
  // forget the remembered id if the server no longer knows this device
  useEffect(() => { if (devs && mine && !devs.some((d) => d.id === mine) && !admin) { localStorage.removeItem(KEY); setMine('') } }, [devs, mine, admin])

  const enable = async () => {
    setBusy(true); setErr('')
    try {
      const perm = await Notification.requestPermission()
      if (perm !== 'granted') throw new Error('Benachrichtigungen sind für aspectraOS in diesem Browser blockiert. Erlaube sie in den Browser-/Systemeinstellungen.')
      const reg = await navigator.serviceWorker.register('/sw.js', { scope: '/' })
      await navigator.serviceWorker.ready
      let sub = await reg.pushManager.getSubscription()
      if (sub && sub.options.applicationServerKey && btoa(String.fromCharCode(...new Uint8Array(sub.options.applicationServerKey))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '') !== key) {
        await sub.unsubscribe(); sub = null
      }
      sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: b64(key) })
      const j = sub.toJSON()
      const d = await post<Dev>('/push', { endpoint: j.endpoint, keys: j.keys, name: deviceName(), scope })
      localStorage.setItem(KEY, d.id); setMine(d.id)
      await post(`/push/${d.id}/test`).catch(() => {})
      toast('success', 'Push eingeschaltet', 'Eine Testnachricht ist unterwegs.')
      load()
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const remove = async (id: string) => {
    try {
      await del(`/push/${id}`)
      if (id === mine) {
        localStorage.removeItem(KEY); setMine('')
        const reg = await navigator.serviceWorker?.getRegistration('/')
        await (await reg?.pushManager.getSubscription())?.unsubscribe()
      }
      load()
    } catch (e) { toast('error', 'Push', (e as Error).message) }
  }
  const test = (id: string) => post(`/push/${id}/test`).then(() => toast('success', 'Testnachricht gesendet')).catch((e) => toast('error', 'Push', e.message))

  const here = devs?.find((d) => d.id === mine)
  return (
    <Section title="Push aufs Handy" action={<HelpButton topic="push" />}>
      <p className="text-sm text-muted">Benachrichtigungen kommen direkt von deinem aspectraOS auf dieses Gerät – ohne zusätzliche App. Klingel, Timer, Wecker, Pakete und fertige Drucke{admin ? ', bei „Alles“ auch Systemmeldungen' : ''}. Welche Ereignisse melden, stellst du unter Ereignisse ein.</p>
      {!secure ? (
        <ErrorNote>Push braucht eine sichere Verbindung. Öffne aspectraOS über HTTPS (Einstellungen → System → HTTPS) – über http:// lässt der Browser es nicht zu.</ErrorNote>
      ) : !supported ? (
        ios() && !standalone()
          ? <div className="rounded-2xl border border-line p-3 text-sm"><b>Auf dem iPhone:</b> in Safari auf <i>Teilen</i> → <i>Zum Home-Bildschirm</i> tippen, aspectraOS von dort öffnen und hier Push einschalten (ab iOS 16.4).</div>
          : <p className="text-sm text-muted">Dieser Browser kann keine Push-Nachrichten empfangen.</p>
      ) : here ? (
        <div className="flex flex-wrap items-center gap-2 text-sm"><Badge tone="ok">Auf diesem Gerät an</Badge><Button size="sm" variant="ghost" onClick={() => test(here.id)}><Send className="size-4" />Testen</Button>
          <Button size="sm" variant="ghost" onClick={() => remove(here.id)}>Ausschalten</Button></div>
      ) : (
        <div className="space-y-3">
          {admin && (
            <div className="flex flex-wrap gap-1.5 text-sm" role="radiogroup" aria-label="Was auf dieses Gerät kommt">
              {([['all', 'Alles'], ['home', 'Nur Zuhause']] as const).map(([v, l]) => (
                <button key={v} role="radio" aria-checked={scope === v} onClick={() => setScope(v)}
                  className={cx('rounded-full border px-3 py-1', scope === v ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{l}</button>
              ))}
            </div>
          )}
          <Button variant="primary" loading={busy} disabled={!key} onClick={enable}><BellRing className="size-4" />Push auf diesem Gerät einschalten</Button>
        </div>
      )}
      <ErrorNote>{err}</ErrorNote>
      {devs === null ? <Spinner /> : devs.length > 0 && (
        <div className="divide-y divide-[var(--line)]">
          {devs.map((d) => (
            <div key={d.id} className="flex items-center gap-3 py-2.5 text-sm">
              <Smartphone className="size-4 shrink-0 text-muted" />
              <div className="min-w-0 flex-1">
                <div className="truncate">{d.name || 'Gerät'}{d.id === mine && <span className="text-muted"> · dieses Gerät</span>}</div>
                <div className="truncate text-xs text-muted">{admin && `${d.username} · `}{d.scope === 'home' ? 'Nur Zuhause' : 'Alles'} · {d.service}{d.lastOk ? ` · zuletzt zugestellt ${ago(d.lastOk)}` : ''}{d.failures ? ` · ${d.failures} Fehler` : ''}</div>
              </div>
              <button onClick={() => test(d.id)} className="grid size-8 place-items-center rounded-full text-muted hover:bg-chip hover:text-[var(--fg)]" aria-label={`${d.name} testen`} title="Testnachricht"><Send className="size-4" /></button>
              <button onClick={() => remove(d.id)} className="grid size-8 place-items-center rounded-full text-muted hover:bg-chip hover:text-red-500" aria-label={`${d.name} entfernen`} title="Entfernen"><Trash2 className="size-4" /></button>
            </div>
          ))}
        </div>
      )}
    </Section>
  )
}
