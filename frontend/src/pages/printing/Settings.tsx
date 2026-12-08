// Settings: printers, Bambu account, Home Assistant + plug, print options, slicer.
import { Cloud, Pencil, Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { del, get, post, put } from '../../lib/api'
import { toast } from '../../lib/live'
import { Badge, Button, Confirm, ErrorNote, Input, Modal, Section, Spinner, Toggle } from '../../components/ui'
import { modelOf, P, type Printer, problem, useData } from './lib'
import { LOC } from '../../lib/i18n'

export function SettingsView({ printers, reload, addOpen, setAddOpen }: { printers: Printer[]; reload: () => void; addOpen: boolean; setAddOpen: (v: boolean) => void }) {
  const [edit, setEdit] = useState<Printer | null>(null)
  const [rm, setRm] = useState<Printer | null>(null)
  return (
    <div className="max-w-3xl space-y-8">
      <Section title="Drucker">
        <div className="overflow-hidden rounded-2xl border border-line">
          {printers.map((p) => (
            <div key={p.id} className="flex items-center gap-3 border-b border-line px-4 py-3 last:border-0">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2 font-medium">{p.name}{p.source === 'cloud' && <Badge>Bambu-Konto</Badge>}</div>
                <div className="truncate text-xs text-muted">{modelOf(p.serial) && `${modelOf(p.serial)} · `}{p.host || 'ohne Adresse'} · {p.serial}{p.live?.firmware && ` · Firmware ${p.live.firmware}`}</div>
              </div>
              <Badge tone={p.live?.connection === 'online' ? 'ok' : p.live?.connection === 'error' ? 'bad' : 'neutral'}>{p.live?.connection === 'online' ? 'verbunden' : p.live?.connection === 'error' ? 'Fehler' : 'verbindet'}</Badge>
              <Button size="sm" variant="ghost" onClick={() => setEdit(p)}><Pencil className="size-3.5" /></Button>
              <Button size="sm" variant="ghost" className="text-red-500" onClick={() => setRm(p)}><Trash2 className="size-3.5" /></Button>
            </div>
          ))}
          <button onClick={() => setAddOpen(true)} className="flex w-full items-center gap-2 px-4 py-3 text-sm text-[var(--color-accent)] hover:bg-chip"><Plus className="size-4" />Drucker hinzufügen</button>
        </div>
      </Section>
      <CloudSection onChanged={reload} />
      <HomeAssistantSection />
      <PrintOptionsSection />
      <SlicerSection />
      <PrinterDialog open={addOpen || !!edit} printer={edit} onClose={() => { setAddOpen(false); setEdit(null) }} onDone={() => { setAddOpen(false); setEdit(null); reload() }} />
      <Confirm open={!!rm} onClose={() => setRm(null)} title={`${rm?.name} entfernen?`} action="Entfernen" typeToConfirm={rm?.name ?? ''}
        body="Die Verbindung wird getrennt und die Wartungsaufgaben des Druckers gelöscht. Das Archiv bleibt erhalten." onConfirm={async () => { await del(`${P}/printers/${rm!.id}`); reload() }} />
    </div>
  )
}

function PrinterDialog({ open, printer, onClose, onDone }: { open: boolean; printer: Printer | null; onClose: () => void; onDone: () => void }) {
  const [f, setF] = useState({ name: '', host: '', serial: '', accessCode: '' })
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const cloud = printer?.source === 'cloud'
  useEffect(() => { if (open) { setF({ name: printer?.name ?? 'Bambu Lab A1', host: printer?.host ?? '', serial: printer?.serial ?? '', accessCode: '' }); setErr('') } }, [open, printer])
  return (
    <Modal open={open} onClose={onClose} title={printer ? 'Drucker bearbeiten' : 'Drucker hinzufügen'}>
      <form className="space-y-3" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try { const body = { ...f, source: printer?.source ?? 'lan' }; if (printer) await put(`${P}/printers/${printer.id}`, body); else await post(`${P}/printers`, body); onDone() } catch (er) { setErr(problem(er)) } finally { setBusy(false) }
      }}>
        <Input label="Name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
        <Input label="IP-Adresse" value={f.host} onChange={(e) => setF({ ...f, host: e.target.value })} placeholder="192.168.1.40"
          hint={cloud ? 'Nur für Kamera und Dateien. Wird automatisch erkannt, wenn der Drucker im selben Netz ist.' : 'Am Drucker: Einstellungen → WLAN'} />
        <Input label="Seriennummer" value={f.serial} onChange={(e) => setF({ ...f, serial: e.target.value.toUpperCase() })} placeholder="03919A3B…" hint="Am Drucker: Einstellungen → Gerät" />
        <Input label="Zugangscode" value={f.accessCode} onChange={(e) => setF({ ...f, accessCode: e.target.value })} autoComplete="off"
          hint={cloud ? 'Kommt aus dem Bambu-Konto. Nur ändern, wenn der Drucker einen neuen Code zeigt.' : printer ? 'Leer lassen, um den gespeicherten Code zu behalten' : 'Am Drucker: Einstellungen → WLAN → Zugangscode (LAN-Modus)'} />
        {cloud
          ? <p className="text-xs text-muted">Status, Temperaturen, AMS und Meldungen kommen über das Bambu-Konto, der Drucker bleibt normal mit der Bambu-Cloud verbunden (kein LAN-only-, kein Entwicklermodus). Kamera und Dateien gehen direkt im Heimnetz. P2S, X1 und H2: für die Kamera am Drucker „LAN Only Liveview“ einschalten.</p>
          : <p className="text-xs text-muted">Ohne Bambu-Konto: LAN-only-Modus am Drucker aktivieren, bei neuerer Firmware (z. B. P2S) zusätzlich den <b>Entwicklermodus</b>. P2S, X1 und H2: für die Kamera außerdem „LAN Only Liveview“ einschalten. Einfacher geht es über das Bambu-Konto unten. Der Code bleibt auf diesem Server.</p>}
        {modelOf(f.serial) && <p className="text-xs">Erkannt: <b>Bambu Lab {modelOf(f.serial)}</b></p>}
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button variant="primary" loading={busy}>Speichern</Button></div>
      </form>
    </Modal>
  )
}

type CloudState = { signedIn: boolean; account?: string; expiresAt?: number; expired?: boolean; pending?: { account: string } | null; step?: string }
type Device = { serial: string; name: string; model: string; online: boolean; printerId: number | null; host: string }

function CloudSection({ onChanged }: { onChanged: () => void }) {
  const { data: st, setData } = useData<CloudState>(`${P}/settings/cloud`)
  const [account, setAccount] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const [devices, setDevices] = useState<Device[] | null>(null)
  useEffect(() => { if (st?.signedIn) get<Device[]>(`${P}/settings/cloud/devices`).then(setDevices).catch((e) => setErr(problem(e))) }, [st?.signedIn])
  const run = async (fn: () => Promise<CloudState>) => { setBusy(true); setErr(''); try { setData(await fn()); setPassword(''); setCode('') } catch (e) { setErr(problem(e)) } finally { setBusy(false) } }
  if (!st) return null
  return (
    <Section title="Bambu-Konto (empfohlen)">
      <div className="space-y-3 rounded-2xl border border-line p-4">
        <p className="text-sm text-muted">So viel wie möglich über das Bambu-Konto: Status, Fortschritt, Temperaturen, AMS und Meldungen – der Drucker bleibt normal mit der Cloud verbunden, Bambu Handy und Studio funktionieren weiter. Kamera und Dateien laufen direkt im Heimnetz; die Adresse findet aspectraOS selbst. Starten, Pausieren und Abbrechen gehen über das Konto nicht (Bambu lässt das nur der eigenen App), Dateien lassen sich aber auf den Drucker kopieren und dort starten. Das Passwort wird nicht gespeichert.</p>
        {st.signedIn ? (
          <>
            <div className="flex items-center gap-2 text-sm"><Cloud className="size-4" />{st.account}{st.expired ? <Badge tone="bad">abgelaufen</Badge> : <span className="text-muted">gültig bis {new Date(st.expiresAt!).toLocaleDateString(LOC)}</span>}
              <Button size="sm" variant="ghost" className="ml-auto" onClick={() => run(() => del(`${P}/settings/cloud`))}>Abmelden</Button></div>
            {devices?.map((d) => (
              <div key={d.serial} className="flex items-center gap-3 rounded-xl bg-chip px-3 py-2 text-sm">
                <span className="min-w-0 flex-1">{d.name} <span className="text-muted">· {d.model} · {d.online ? 'online' : 'offline'}</span>
                  <span className="block text-xs text-muted">{d.host ? `Im Heimnetz gefunden: ${d.host} – Kamera und Dateien direkt` : 'Noch nicht im Heimnetz gefunden – Adresse wird nachgetragen, sobald er sich meldet'}</span></span>
                {d.printerId ? <Badge tone="ok">eingebunden</Badge> : <Button size="sm" onClick={async () => { try { await post(`${P}/settings/cloud/devices/${d.serial}`, { host: d.host }); onChanged(); setDevices(await get(`${P}/settings/cloud/devices`)) } catch (e) { setErr(problem(e)) } }}>Übernehmen</Button>}
              </div>
            ))}
          </>
        ) : st.pending ? (
          <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); run(() => post(`${P}/settings/cloud/code`, { code })) }}>
            <Input value={code} onChange={(e) => setCode(e.target.value)} placeholder={`Code für ${st.pending!.account}`} inputMode="numeric" autoComplete="one-time-code" />
            <Button variant="primary" loading={busy}>Bestätigen</Button>
            <Button type="button" variant="ghost" onClick={() => run(() => post(`${P}/settings/cloud/send-code`))}>Neu senden</Button>
          </form>
        ) : (
          <form className="grid gap-2 sm:grid-cols-[1fr_1fr_auto]" onSubmit={(e) => { e.preventDefault(); run(() => post(`${P}/settings/cloud/login`, { account, password })) }}>
            <Input value={account} onChange={(e) => setAccount(e.target.value)} placeholder="E-Mail" type="email" autoComplete="off" />
            <Input value={password} onChange={(e) => setPassword(e.target.value)} placeholder="Passwort (leer: Code per Mail)" type="password" autoComplete="off" />
            <Button variant="primary" loading={busy}>Anmelden</Button>
          </form>
        )}
        <ErrorNote>{err}</ErrorNote>
      </div>
    </Section>
  )
}

function HomeAssistantSection() {
  const ha = useData<{ connected: boolean; url: string | null; source: '' | 'own' | 'home' }>(`${P}/settings/homeassistant`)
  const [ownForm, setOwnForm] = useState(false)
  const [plugs, setPlugs] = useState<{ id: string; name: string; energy?: string; sw?: string }[]>([])
  useEffect(() => {
    if (!ha.data?.connected) return
    // plugs already added in aspectra Home: pick instead of typing entity IDs
    get<{ devices: { id: string; name: string; status: string; energy?: string; entities: { id: string; domain: string }[] }[] }>('/home/devices')
      .then((o) => setPlugs(o.devices.filter((d) => d.status === 'added').map((d) => ({ id: d.id, name: d.name, energy: d.energy, sw: d.entities.find((e) => e.domain === 'switch')?.id })).filter((d) => d.energy || d.sw)))
      .catch(() => setPlugs([]))
  }, [ha.data?.connected])
  const en = useData<{ entity: string | null; centsPerKWh: number | null; powerSwitch: string | null }>(`${P}/settings/energy`, [ha.data?.connected])
  const [url, setUrl] = useState('')
  const [token, setToken] = useState('')
  const [entity, setEntity] = useState('')
  const [price, setPrice] = useState('')
  const [sw, setSw] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState('')
  useEffect(() => { if (ha.data?.url) setUrl(ha.data.url) }, [ha.data?.url])
  useEffect(() => { if (en.data) { setEntity(en.data.entity ?? ''); setPrice(en.data.centsPerKWh != null ? String(en.data.centsPerKWh).replace('.', ',') : ''); setSw(en.data.powerSwitch ?? '') } }, [en.data])
  if (!ha.data) return <Spinner />
  return (
    <Section title="Home Assistant & Steckdose">
      <div className="space-y-4 rounded-2xl border border-line p-4">
        <p className="text-sm text-muted">Über die Steckdose des Druckers in Home Assistant: Stromverbrauch und -kosten je Druck, Ein/Aus auf der Druckerseite und automatisches Ausschalten nach dem Druck, sobald die Düse abgekühlt ist.</p>
        {ha.data.source === 'home' && !ownForm && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-chip px-3 py-2.5 text-sm">
            <span>Verbunden über <b>aspectra Home</b> <span className="text-muted">({ha.data.url})</span> – kein eigener Token nötig.</span>
            <button type="button" className="text-xs text-muted underline" onClick={() => setOwnForm(true)}>Andere Home-Assistant-Instanz verwenden</button>
          </div>
        )}
        {(ha.data.source !== 'home' || ownForm) && <form className="grid gap-2 sm:grid-cols-[1fr_1fr_auto]" onSubmit={async (e) => {
          e.preventDefault(); setBusy('ha'); setErr('')
          try { ha.setData(await put(`${P}/settings/homeassistant`, { url, token })); setToken(''); toast('success', 'Home Assistant verbunden', url) } catch (er) { setErr(problem(er)) } finally { setBusy('') }
        }}>
          <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="http://homeassistant.local:8123" />
          <Input value={token} onChange={(e) => setToken(e.target.value)} type="password" autoComplete="off" placeholder={ha.data.connected ? 'Token gespeichert' : 'Langlebiges Zugriffstoken'} />
          <Button variant="primary" loading={busy === 'ha'}>{ha.data.source === 'own' ? 'Aktualisieren' : 'Verbinden'}</Button>
        </form>}
        {!ha.data.connected && <p className="text-xs text-muted">Tipp: Ist Home Assistant schon in aspectra Home verbunden, nutzt Printing diese Verbindung automatisch.</p>}
        {ha.data.connected && (
          <form className="space-y-2" onSubmit={async (e) => {
            e.preventDefault(); setBusy('en'); setErr('')
            const cents = price.trim() ? parseFloat(price.replace(',', '.')) : null
            try { const r = await put<{ meter: number }>(`${P}/settings/energy`, { entity, centsPerKWh: cents, powerSwitch: sw }); toast('success', 'Steckdose gespeichert', `Zähler steht bei ${r.meter.toLocaleString(LOC)} kWh`); en.reload() } catch (er) { setErr(problem(er)) } finally { setBusy('') }
          }}>
            {plugs.length > 0 && (
              <div className="space-y-1.5">
                <div className="text-[13px] font-medium text-muted">Steckdose aus aspectra Home</div>
                <div className="flex flex-wrap gap-2">
                  {plugs.map((d) => { const on = (!!d.energy && d.energy === entity) || (!!d.sw && d.sw === sw); return (
                    <button type="button" key={d.id} onClick={() => { setEntity(d.energy ?? ''); setSw(d.sw ?? '') }}
                      className={'rounded-full border px-3 py-1.5 text-sm ' + (on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{d.name}</button>
                  ) })}
                </div>
                <p className="text-xs text-muted">Füllt Energiezähler und Schalter aus. Oder unten von Hand eintragen.</p>
              </div>
            )}
            <div className="grid gap-2 sm:grid-cols-3">
              <Input value={entity} onChange={(e) => setEntity(e.target.value)} placeholder="sensor.drucker_energy" label="Energiezähler" />
              <Input value={sw} onChange={(e) => setSw(e.target.value)} placeholder="switch.drucker" label="Schalter (optional)" />
              <Input value={price} onChange={(e) => setPrice(e.target.value)} placeholder="z. B. 32" label="Strompreis ct/kWh" inputMode="decimal" />
            </div>
            <div className="flex justify-between gap-2">
              {en.data?.entity && <Button type="button" variant="ghost" onClick={async () => { await del(`${P}/settings/energy`); en.reload() }}>Steckdose entfernen</Button>}
              <Button variant="primary" className="ml-auto" loading={busy === 'en'}>Speichern</Button>
            </div>
          </form>
        )}
        <ErrorNote>{err}</ErrorNote>
        {ha.data.source === 'own' && <button className="text-xs text-muted underline" onClick={async () => { await del(`${P}/settings/homeassistant`); setOwnForm(false); ha.reload() }}>Eigene Verbindung zu Home Assistant trennen</button>}
      </div>
    </Section>
  )
}

function PrintOptionsSection() {
  const { data, setData } = useData<{ timelapse: boolean; bedLevelling: boolean; flowCalibration: boolean }>(`${P}/settings/print-options`)
  if (!data) return null
  const set = async (k: keyof typeof data, v: boolean) => { try { setData(await put(`${P}/settings/print-options`, { ...data, [k]: v })) } catch (e) { toast('error', 'Druckoptionen', problem(e)) } }
  return (
    <Section title="Druckoptionen für Starts aus aspectra Printing">
      <div className="overflow-hidden rounded-2xl border border-line">
        {([['bedLevelling', 'Bett-Nivellierung vor dem Druck'], ['flowCalibration', 'Flusskalibrierung'], ['timelapse', 'Zeitraffer aufnehmen']] as const).map(([k, l]) => (
          <div key={k} className="flex items-center justify-between border-b border-line px-4 py-3 last:border-0 text-sm">{l}<Toggle checked={data[k]} onChange={(v) => set(k, v)} label={l} /></div>
        ))}
      </div>
    </Section>
  )
}

function SlicerSection() {
  const { data } = useData<{ url: string }>(`${P}/settings/slicer`)
  const [url, setUrl] = useState('')
  useEffect(() => { if (data) setUrl(data.url) }, [data])
  return (
    <Section title="Slicer im Browser (optional)">
      <form className="flex gap-2" onSubmit={async (e) => { e.preventDefault(); try { await put(`${P}/settings/slicer`, { url }); toast('success', 'Slicer-Link gespeichert') } catch (er) { toast('error', 'Slicer', problem(er)) } }}>
        <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="z. B. http://192.168.1.50:3000 (OrcaSlicer-Container)" />
        <Button variant="primary">Speichern</Button>
      </form>
    </Section>
  )
}
