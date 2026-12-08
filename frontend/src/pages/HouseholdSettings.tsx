// Settings → Zuhause: doorbell pop-up, electricity tariff, transit, parcels, people.
import { Bell, Zap } from 'lucide-react'
import { useEffect, useState } from 'react'
import { get, post, put } from '../lib/api'
import { toast } from '../lib/live'
import { Button, ErrorNote, Input, Section, Spinner } from '../components/ui'
import { LOC } from '../lib/i18n'
import { HelpButton } from '../components/Help'

type Ent = { id: string; name: string; domain: string; class?: string; state: string }
type Bell = { entity: string; camera: string; seconds: number }
type Power = { provider: string; token?: string; surcharge: number; vat: number }

export function HouseholdSettings() {
  return (
    <div className="max-w-2xl space-y-10">
      <DoorbellSettings />
      <PowerSettings />
      <TransitSettings />
      <ParcelSettings />
      <PeopleInfo />
    </div>
  )
}

function DoorbellSettings() {
  const [c, setC] = useState<Bell | null>(null)
  const [saved, setSaved] = useState('')
  const [ents, setEnts] = useState<Ent[]>([])
  const [err, setErr] = useState('')
  useEffect(() => {
    get<Bell>('/doorbell').then((x) => { setC(x); setSaved(JSON.stringify(x)) }).catch((e) => setErr(e.message))
    get<{ entities: Ent[] }>('/home/entities?domains=binary_sensor,event,button,input_button,camera').then((x) => setEnts(x.entities)).catch(() => {})
  }, [])
  if (!c) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const bells = ents.filter((e) => e.domain !== 'camera' && (e.domain !== 'binary_sensor' || !e.class || /door|bell|klingel|ring|occupancy|presence/i.test(e.id + e.name + e.class)))
  return (
    <Section title="Türklingel">
      <p className="text-sm text-muted">Klingelt es, erscheint das Kamerabild auf allen geöffneten aspectraOS-Bildschirmen und Wandtablets – mit Gong. Aufs Handy kommt es über die Benachrichtigungen („Es hat geklingelt“).</p>
      <label className="block text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Was klingelt</span>
        <select value={c.entity} onChange={(e) => setC({ ...c, entity: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3">
          <option value="">Keine Klingel</option>{bells.map((e) => <option key={e.id} value={e.id}>{e.name || e.id} ({e.id})</option>)}
        </select></label>
      <label className="block text-sm"><span className="mb-1.5 block text-[13px] font-medium text-muted">Kamera</span>
        <select value={c.camera} onChange={(e) => setC({ ...c, camera: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3">
          <option value="">Ohne Bild</option>{ents.filter((e) => e.domain === 'camera').map((e) => <option key={e.id} value={e.id}>{e.name || e.id}</option>)}
        </select></label>
      <Input label="Wie lange das Bild bleibt (Sekunden)" inputMode="numeric" value={String(c.seconds)} onChange={(e) => setC({ ...c, seconds: +e.target.value.replace(/\D/g, '') })} />
      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-between gap-2">
        <Button variant="ghost" disabled={!c.entity} onClick={() => post('/doorbell/test').catch((e) => toast('error', 'Klingel', e.message))}><Bell className="size-4" />Testen</Button>
        <Button variant="primary" disabled={JSON.stringify(c) === saved} onClick={async () => {
          setErr('')
          try { const x = await put<Bell>('/doorbell', c); setC(x); setSaved(JSON.stringify(x)); toast('success', 'Klingel gespeichert') } catch (e) { setErr((e as Error).message) }
        }}>Speichern</Button>
      </div>
    </Section>
  )
}

function PowerSettings() {
  const [c, setC] = useState<Power | null>(null)
  const [saved, setSaved] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { get<Power>('/power/config').then((x) => { setC(x); setSaved(JSON.stringify(x)) }).catch((e) => setErr(e.message)) }, [])
  if (!c) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  const aw = c.provider.startsWith('awattar')
  return (
    <Section title="Dynamischer Stromtarif">
      <p className="text-sm text-muted">Für das Strompreis-Widget und Automationen wie „Waschmaschine starten, wenn der Strom am günstigsten ist“.</p>
      <select value={c.provider} onChange={(e) => setC({ ...c, provider: e.target.value })} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-sm" aria-label="Anbieter">
        <option value="off">Kein dynamischer Tarif</option><option value="awattar-de">aWATTar Deutschland (Börsenpreis)</option><option value="awattar-at">aWATTar Österreich (Börsenpreis)</option><option value="tibber">Tibber</option>
      </select>
      {aw && <div className="grid gap-3 sm:grid-cols-2">
        <Input label="Aufschlag in ct/kWh (netto)" inputMode="decimal" value={String(c.surcharge).replace('.', ',')} onChange={(e) => setC({ ...c, surcharge: parseFloat(e.target.value.replace(',', '.')) || 0 })} hint="Netzentgelt, Umlagen, Steuern, Marge – steht im Vertrag" />
        <Input label="Mehrwertsteuer in %" inputMode="decimal" value={String(c.vat)} onChange={(e) => setC({ ...c, vat: parseFloat(e.target.value.replace(',', '.')) || 0 })} />
      </div>}
      {c.provider === 'tibber' && <Input label="Tibber-Zugangstoken" type="password" value={c.token ?? ''} onChange={(e) => setC({ ...c, token: e.target.value })} hint="developer.tibber.com → Access Token" autoComplete="off" />}
      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-end"><Button variant="primary" loading={busy} disabled={JSON.stringify(c) === saved} onClick={async () => {
        setBusy(true); setErr('')
        try {
          const x = await put<{ config: Power; view: { now?: { ct: number }; error?: string } }>('/power/config', c)
          setC(x.config); setSaved(JSON.stringify(x.config))
          if (x.view.error) setErr(x.view.error); else toast('success', 'Stromtarif gespeichert', x.view.now ? `Jetzt ${x.view.now.ct.toLocaleString(LOC)} ct/kWh` : '')
        } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
      }}><Zap className="size-4" />Speichern</Button></div>
    </Section>
  )
}

function TransitSettings() {
  const [api, setApi] = useState<string | null>(null)
  const [saved, setSaved] = useState('')
  const [presets, setPresets] = useState<Record<string, string>>({})
  const [err, setErr] = useState('')
  useEffect(() => { get<{ api: string; presets: Record<string, string> }>('/transit/config').then((x) => { setApi(x.api); setSaved(x.api); setPresets(x.presets) }).catch((e) => setErr(e.message)) }, [])
  if (api === null) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  return (
    <Section title="Fahrplan für das Abfahrten-Widget">
      <p className="text-sm text-muted">Ein Fahrplan-Dienst im transport.rest-Format. Öffentlich gibt es ihn für Berlin/Brandenburg (VBB, BVG). Für ganz Deutschland kannst du einen eigenen <a className="text-[var(--color-accent)]" href="https://github.com/derhuerst/db-rest" target="_blank" rel="noreferrer">db-rest</a>-Server betreiben und seine Adresse hier eintragen.</p>
      <div className="flex flex-wrap gap-2 text-sm">
        {Object.entries(presets).map(([k, v]) => <button key={k} onClick={() => setApi(v)} className={'rounded-full border px-3 py-1 ' + (api === v ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line')}>{k.toUpperCase()}</button>)}
      </div>
      <Input label="Adresse" value={api} onChange={(e) => setApi(e.target.value)} placeholder="https://v6.vbb.transport.rest oder http://192.168.1.20:3000" />
      <ErrorNote>{err}</ErrorNote>
      <div className="flex justify-end"><Button variant="primary" disabled={api === saved} onClick={async () => {
        setErr('')
        try { const x = await put<{ api: string }>('/transit/config', { api }); setApi(x.api); setSaved(x.api); toast('success', 'Fahrplan gespeichert') } catch (e) { setErr((e as Error).message) }
      }}>Speichern</Button></div>
    </Section>
  )
}

function PeopleInfo() {
  const [p, setP] = useState<{ id: string; name: string; home: boolean; state: string }[] | null>(null)
  useEffect(() => { get<{ people: { id: string; name: string; home: boolean; state: string }[] }>('/home/people').then((x) => setP(x.people)).catch(() => setP([])) }, [])
  return (
    <Section title="Wer ist zu Hause">
      <p className="text-sm text-muted">aspectraOS nutzt die Personen aus Home Assistant (Einstellungen → Personen, z. B. mit der Companion-App oder dem Router). Daraus entstehen das Widget „Wer ist zu Hause“, die Ereignisse „Jemand kommt nach Hause“ / „Alle sind weg“ und die Bedingungen „jemand“ bzw. „niemand zu Hause“ für Automationen.</p>
      {p === null ? <Spinner /> : p.length === 0 ? <p className="text-sm text-muted">Keine Personen gefunden.</p>
        : <div className="flex flex-wrap gap-2 text-sm">{p.map((x) => <span key={x.id} className="rounded-full bg-chip px-3 py-1">{x.name}: {x.home ? 'zu Hause' : x.state === 'not_home' ? 'unterwegs' : x.state}</span>)}</div>}
    </Section>
  )
}

function ParcelSettings() {
  const [keys, setKeys] = useState<{ dhl: boolean; track17: boolean } | null>(null)
  const [dhl, setDhl] = useState('')
  const [t17, setT17] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { get<{ keys: { dhl: boolean; track17: boolean } }>('/parcels').then((x) => setKeys(x.keys)).catch((e) => setErr(e.message)) }, [])
  const save = async (body: { dhlKey: string; track17Key: string }) => {
    setBusy(true); setErr('')
    try { const k = await put<{ dhl: boolean; track17: boolean }>('/parcels/config', body); setKeys(k); setDhl(''); setT17(''); toast('success', 'Paketverfolgung gespeichert'); post('/parcels/refresh').catch(() => {}) }
    catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  if (!keys) return err ? <ErrorNote>{err}</ErrorNote> : <Spinner />
  return (
    <Section title="Paketverfolgung" action={<HelpButton topic="parcels" />}>
      <p className="text-sm text-muted">Pakete fügt jeder im Widget „Pakete“ oder in aspectra Home → Pakete hinzu – einfach die Versandmail hineinkopieren. Ohne Schlüssel gibt es den Link zur Sendungsverfolgung des Versanddienstes; mit einem kostenlosen Schlüssel aktualisiert aspectraOS den Status selbst (tagsüber alle 20 Minuten) und meldet „wird heute zugestellt“ und „zugestellt“.</p>
      <div className="space-y-3">
        <Input label={keys.dhl ? 'DHL-API-Schlüssel (gespeichert)' : 'DHL-API-Schlüssel'} type="password" autoComplete="off" value={dhl} onChange={(e) => setDhl(e.target.value)}
          placeholder={keys.dhl ? '•••••••• – leer lassen, um ihn zu behalten' : 'API Key von developer.dhl.com'} hint="developer.dhl.com → App anlegen → „Shipment Tracking – Unified“ (kostenlos, DHL und Deutsche Post)" />
        <Input label={keys.track17 ? '17TRACK-Schlüssel (gespeichert)' : '17TRACK-Schlüssel'} type="password" autoComplete="off" value={t17} onChange={(e) => setT17(e.target.value)}
          placeholder={keys.track17 ? '•••••••• – leer lassen, um ihn zu behalten' : 'Security Key von api.17track.net'} hint="Für Hermes, DPD, GLS, UPS, Amazon und Co. (kostenlos bis 100 Sendungen im Monat)" />
      </div>
      <ErrorNote>{err}</ErrorNote>
      <div className="flex flex-wrap justify-end gap-2">
        {(keys.dhl || keys.track17) && <Button variant="ghost" onClick={() => save({ dhlKey: keys.dhl ? '-' : '', track17Key: keys.track17 ? '-' : '' })}>Schlüssel entfernen</Button>}
        <Button variant="primary" loading={busy} disabled={!dhl && !t17} onClick={() => save({ dhlKey: dhl.trim(), track17Key: t17.trim() })}>Speichern</Button>
      </div>
    </Section>
  )
}
