// Shared by the wall tablet and the home screen: the widget grid, the edit
// frame around a widget, and the dialogs to add and set up widgets.
import { ArrowLeft, ArrowRight, GripVertical, Minus, Plus, Settings2, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { get } from '../../lib/api'
import { Button, cx, ErrorNote, Input, Modal } from '../../components/ui'
import { useMedia } from '../../components/Dock'
import { WeatherSettings } from './WeatherWidget'
import { MusicSettings } from './MusicWidget'
import { EnergyPick, ListPick } from './BoardWidgets'
import { ChoresEditor, StopPick } from './HouseWidgets'
import { navigate } from '../../lib/router'
import { bare, type Ctx, type Widget, type WidgetType, WIDGETS } from './Widgets'

export const rid = () => Math.random().toString(36).slice(2, 10)

/** The dashboard grid: 2 columns on phones, 4 from tablets; widgets span w×h cells. */
export function Grid({ widgets, render, wrap, width, autoRows }: {
  widgets: Widget[]; render: (w: Widget) => React.ReactNode; wrap?: (w: Widget, i: number, body: React.ReactNode) => React.ReactNode
  width?: number // the editor's device width; otherwise the window decides
  autoRows?: boolean // home screen: rows as high as their content
}) {
  const winWide = useMedia('(min-width: 640px)'), winLarge = useMedia('(min-width: 1024px)')
  const wide = width ? width >= 640 : winWide
  const large = width ? width >= 1024 : winLarge
  const cols = wide ? 4 : 2
  return (
    <div className={cx('mx-auto grid max-w-[1600px] [grid-auto-flow:dense]', wide ? 'grid-cols-4 gap-4' : 'grid-cols-2 gap-3',
      autoRows ? 'items-start' : large ? 'auto-rows-[minmax(140px,1fr)]' : 'auto-rows-[minmax(120px,1fr)]')}>
      {widgets.map((w, i) => {
        const body = (
          <div className={cx('relative h-full rounded-3xl [&>section]:mt-0!', !autoRows && 'overflow-hidden', bare(w) ? 'on-wp' : 'glass')}>{render(w)}</div>
        )
        return (
          <div key={w.id} className={cx('min-h-0 @container', autoRows && 'h-full')} style={{ gridColumn: `span ${Math.min(w.w, cols)} / span ${Math.min(w.w, cols)}`, gridRow: autoRows ? undefined : `span ${w.h} / span ${w.h}` }}>
            {wrap ? wrap(w, i, body) : body}
          </div>
        )
      })}
    </div>
  )
}


export function EBtn({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return <button onClick={onClick} aria-label={label} title={label} className="grid size-7 place-items-center rounded-full bg-black/55 text-white transition hover:bg-[var(--color-accent)]">{children}</button>
}


export function AddDialog({ open, admin, onClose, onAdd }: { open: boolean; admin: boolean; onClose: () => void; onAdd: (t: WidgetType) => void }) {
  return (
    <Modal open={open} onClose={onClose} title="Element hinzufügen" wide>
      <div className="grid gap-2 sm:grid-cols-2">
        {WIDGETS.filter((w) => !w.admin || admin).map((w) => (
          <button key={w.type} onClick={() => onAdd(w.type)} className="rounded-2xl bg-chip p-3 text-left transition hover:bg-[var(--line)]">
            <div className="text-sm font-semibold">{w.label}</div>
            <div className="text-xs text-muted">{w.hint}</div>
          </button>
        ))}
      </div>
    </Modal>
  )
}


/** The settings of one widget (used in the dialog and in the editor's side panel). */
export function WidgetSettingsForm({ w, ctx, onChange }: { w: Widget; ctx: Ctx; onChange: (cfg: Record<string, string>) => void }) {
  const [servers, setServers] = useState<{ id: string; name: string }[]>([])
  useEffect(() => {
    if (w?.type === 'server') get<{ id: string; name: string }[]>('/docker/hosts').then((h) => setServers([{ id: 'local', name: 'Dieser Server' }, ...h])).catch(() => setServers([{ id: 'local', name: 'Dieser Server' }]))
  }, [w?.type])
  const added = useMemo(() => ctx.home?.devices.filter((d) => d.status === 'added') ?? [], [ctx.home])
  const set = (k: string, v: string) => onChange({ ...w.cfg, [k]: v })
  const pick = (label: string, key: string, options: { id: string; name: string }[]) => (
    <label className="block">
      <span className="mb-1.5 block text-[13px] font-medium text-muted">{label}</span>
      <select value={w.cfg[key] ?? ''} onChange={(e) => set(key, e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
        <option value="">Bitte wählen …</option>
        {options.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
      </select>
    </label>
  )
  const noHome = !ctx.home?.status.configured && ['device', 'room', 'scene', 'camera'].includes(w.type)
  return (
      <div className="space-y-4">
        {noHome && <ErrorNote>aspectra Home ist noch nicht mit Home Assistant verbunden.</ErrorNote>}
        {w.type === 'device' && pick('Gerät', 'id', added.filter((d) => d.kind !== 'camera').map((d) => ({ id: d.id, name: d.name })))}
        {w.type === 'scene' && <>
          {pick('Szene oder Skript', 'id', added.filter((d) => d.kind === 'scene' || d.kind === 'script').map((d) => ({ id: d.id, name: d.name })))}
          <Input label="Beschriftung (optional)" value={w.cfg.label ?? ''} maxLength={40} onChange={(e) => set('label', e.target.value)} />
        </>}
        {w.type === 'room' && pick('Raum', 'area', [...(ctx.home?.areas ?? []), { id: 'none', name: 'Ohne Raum' }])}
        {w.type === 'camera' && pick('Kamera', 'entity', added.flatMap((d) => d.entities.filter((e) => e.domain === 'camera').map((e) => ({ id: e.id, name: d.name }))))}
        {w.type === 'server' && pick('Server', 'id', servers)}
        {w.type === 'text' && <>
          <label className="block">
            <span className="mb-1.5 block text-[13px] font-medium text-muted">Text</span>
            <textarea value={w.cfg.text ?? ''} maxLength={500} rows={4} onChange={(e) => set('text', e.target.value)}
              className="w-full rounded-xl border border-line bg-chip px-3.5 py-2.5 text-[15px] outline-none focus:border-[var(--color-accent)]" />
          </label>
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={w.cfg.size === 'large'} onChange={(e) => set('size', e.target.checked ? 'large' : '')} />Große Schrift</label>
        </>}
        {w.type === 'clock' && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={w.cfg.greeting === '1'} onChange={(e) => set('greeting', e.target.checked ? '1' : '')} />Begrüßung darunter („Guten Abend, …“)</label>}
        {w.type === 'printing' && <PrinterSettings w={w} set={set} />}
        {w.type === 'weather' && <WeatherSettings place={w.cfg.place} onPick={(p) => onChange({ ...w.cfg, place: p.name, lat: String(p.lat), lon: String(p.lon) })} />}
        {w.type === 'calendar' && <label className="block"><span className="mb-1.5 block text-[13px] font-medium text-muted">Zeitraum</span>
          <select value={w.cfg.days ?? '7'} onChange={(e) => set('days', e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
            {[['1', 'Heute'], ['3', '3 Tage'], ['7', 'Eine Woche'], ['14', 'Zwei Wochen'], ['31', 'Einen Monat']].map(([v, l]) => <option key={v} value={v}>{l}</option>)}
          </select></label>}
        {(w.type === 'calendar' || w.type === 'waste' || w.type === 'uptime') && ctx.user.role === 'admin' && <p className="text-sm text-muted">{w.type === 'uptime' ? 'Dienste' : 'Kalender'} verwaltest du unter <button onClick={() => navigate('/settings/board')} className="text-[var(--color-accent)]">Einstellungen → Kalender & Dienste</button>.</p>}
        {w.type === 'uptime' && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={w.cfg.bars !== '0'} onChange={(e) => set('bars', e.target.checked ? '' : '0')} />Verlauf der letzten 24 Stunden</label>}
        {w.type === 'departures' && <StopPick cfg={w.cfg} set={set} />}
        {w.type === 'chores' && <ChoresEditor />}
        {w.type === 'power' && ctx.user.role === 'admin' && <p className="text-sm text-muted">Den Stromtarif stellst du unter <button onClick={() => navigate('/settings/home')} className="text-[var(--color-accent)]">Einstellungen → Zuhause</button> ein.</p>}
        {w.type === 'list' && <ListPick value={w.cfg.list} onChange={(v) => set('list', v)} />}
        {w.type === 'energy' && <EnergyPick entities={w.cfg.entities} price={w.cfg.price} onChange={set} />}
        {w.type === 'music' && <MusicSettings source={w.cfg.source} onSource={(v) => set('source', v)} />}
        {w.type === 'floorplan' && <>
          <label className="block"><span className="mb-1.5 block text-[13px] font-medium text-muted">Ansicht</span>
            <select value={w.cfg.view ?? ''} onChange={(e) => set('view', e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]"><option value="">3D</option><option value="top">Von oben</option></select></label>
          <label className="block"><span className="mb-1.5 block text-[13px] font-medium text-muted">Stockwerk (Nummer, 1 = unterstes)</span>
            <input inputMode="numeric" value={String((Number(w.cfg.level) || 0) + 1)} onChange={(e) => set('level', String(Math.max(0, (parseInt(e.target.value) || 1) - 1)))} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]" /></label>
          {ctx.user.role === 'admin' && <p className="text-sm text-muted">Räume, Möbel und Geräte richtest du in <button onClick={() => navigate('/smarthome/plan')} className="text-[var(--color-accent)]">aspectra Home → Grundriss</button> ein.</p>}
        </>}
        {w.type === 'parcels' && <p className="text-sm text-muted">Pakete fügst du mit dem Plus hinzu – Sendungsnummer oder gleich den ganzen Text der Versandmail einfügen. {ctx.user.role === 'admin' && <>Für den Live-Status: <button onClick={() => navigate('/settings/home')} className="text-[var(--color-accent)]">Einstellungen → Zuhause</button>.</>}</p>}
        {w.type === 'timer' && <p className="text-sm text-muted">Timer und Wecker klingeln auf diesem Tablet und – wenn eingeschaltet – als Push auf dem Handy.</p>}
        {w.type === 'apps' && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={w.cfg.big === '1'} onChange={(e) => set('big', e.target.checked ? '1' : '')} />Große Symbole</label>}
        {['servers', 'pinned', 'containers'].includes(w.type) && <p className="text-sm text-muted">Was hier erscheint, wählst du im Bearbeiten-Modus direkt im Widget („Server wählen“, „Hinzufügen“) oder in aspectra Home mit „Auf den Homescreen“.</p>}
        <label className="block">
          <span className="mb-1.5 block text-[13px] font-medium text-muted">Hintergrund</span>
          <select value={bare(w) ? 'none' : 'panel'} onChange={(e) => set('bg', e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
            <option value="panel">Panel</option><option value="none">Ohne (direkt auf dem Hintergrundbild)</option>
          </select>
        </label>
      </div>
  )
}

export function WidgetDialog({ w, ctx, onClose, onChange }: { w: Widget | null; ctx: Ctx; onClose: () => void; onChange: (cfg: Record<string, string>) => void }) {
  return (
    <Modal open={!!w} onClose={onClose} title={WIDGETS.find((x) => x.type === w?.type)?.label ?? 'Element'}>
      {w && <div className="space-y-4"><WidgetSettingsForm w={w} ctx={ctx} onChange={onChange} /><div className="flex justify-end"><Button variant="primary" onClick={onClose}>Fertig</Button></div></div>}
    </Modal>
  )
}


/** Edit controls around one widget: drag handle, settings, remove, width, height, order.
 *  `live` keeps the widget usable while editing (home screen: its own buttons like "Server wählen"). */
export function EditFrame({ w, i, body, drag, setDrag, onMove, onChange, onRemove, onSettings, live, noHeight }: {
  w: Widget; i: number; body: React.ReactNode; drag: number | null; setDrag: (i: number | null) => void
  onMove: (from: number, to: number) => void; onChange: (patch: Partial<Widget>) => void; onRemove: () => void; onSettings?: () => void
  live?: boolean; noHeight?: boolean
}) {
  return (
    <div onDragOver={(e) => { e.preventDefault(); if (drag !== null && drag !== i) { onMove(drag, i); setDrag(i) } }}
      className={cx('group relative h-full rounded-3xl outline-2 outline-offset-2 outline-dashed transition', live && 'pb-11 pt-11', drag === i ? 'opacity-50 outline-[var(--color-accent)]' : 'outline-[var(--color-accent)]/40')}>
      <div className={cx('h-full', !live && 'pointer-events-none')}>{body}</div>
      <div className="absolute inset-x-2 top-2 flex items-center gap-1">
        <span draggable onDragStart={() => setDrag(i)} onDragEnd={() => setDrag(null)} className="grid size-7 cursor-grab place-items-center rounded-full bg-black/55 text-white" title="Ziehen zum Verschieben"><GripVertical className="size-4" /></span>
        <span className="truncate rounded-full bg-black/55 px-2 py-0.5 text-[11px] text-white">{WIDGETS.find((x) => x.type === w.type)?.label}</span>
        <div className="ml-auto flex gap-1">
          {onSettings && <EBtn label="Einstellungen" onClick={onSettings}><Settings2 className="size-3.5" /></EBtn>}
          <EBtn label="Entfernen" onClick={onRemove}><Trash2 className="size-3.5" /></EBtn>
        </div>
      </div>
      <div className="absolute inset-x-2 bottom-2 flex flex-wrap items-center justify-center gap-1">
        <EBtn label="Nach vorne" onClick={() => onMove(i, i - 1)}><ArrowLeft className="size-3.5" /></EBtn>
        <EBtn label="Schmaler" onClick={() => onChange({ w: Math.max(1, w.w - 1) })}><Minus className="size-3.5" /></EBtn>
        <span className="rounded-full bg-black/55 px-2 py-0.5 text-[11px] tabular-nums text-white">{noHeight ? `${w.w} von 4` : `${w.w}×${w.h}`}</span>
        <EBtn label="Breiter" onClick={() => onChange({ w: Math.min(4, w.w + 1) })}><Plus className="size-3.5" /></EBtn>
        {!noHeight && <EBtn label="Höhe ändern" onClick={() => onChange({ h: w.h >= 3 ? 1 : w.h + 1 })}><span className="text-[11px] font-semibold">H</span></EBtn>}
        <EBtn label="Nach hinten" onClick={() => onMove(i, i + 1)}><ArrowRight className="size-3.5" /></EBtn>
      </div>
    </div>
  )
}

function PrinterSettings({ w, set }: { w: Widget; set: (k: string, v: string) => void }) {
  const [printers, setPrinters] = useState<{ id: number; name: string }[]>([])
  useEffect(() => { get<{ id: number; name: string }[]>('/printing/printers').then(setPrinters).catch(() => {}) }, [])
  return (
    <div className="space-y-3">
      {printers.length > 1 && (
        <label className="block">
          <span className="mb-1.5 block text-[13px] font-medium text-muted">Drucker</span>
          <select value={w.cfg.id ?? ''} onChange={(e) => set('id', e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
            <option value="">Erster Drucker</option>
            {printers.map((p) => <option key={p.id} value={String(p.id)}>{p.name}</option>)}
          </select>
        </label>
      )}
      <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={w.cfg.stats !== '0'} onChange={(e) => set('stats', e.target.checked ? '' : '0')} />Statistik der letzten 30 Tage</label>
      <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={w.cfg.camera === '1'} onChange={(e) => set('camera', e.target.checked ? '1' : '')} />Kamerabild (ab mittlerer Breite)</label>
    </div>
  )
}
