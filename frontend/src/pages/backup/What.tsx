// What is backed up: apps, virtual machines, folders and other Docker hosts.
import { ChevronDown } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { get } from '../../lib/api'
import { cx, ErrorNote, Spinner, Toggle } from '../../components/ui'
import { chip, type Config, type HostContainer, type HostSel, type Ref } from './types'

function Row({ title, hint, children }: { title: string; hint?: ReactNode; children?: ReactNode }) {
  return (
    <div className="space-y-2.5 py-4">
      <div className="text-sm"><div className="font-medium">{title}</div>{hint && <div className="mt-0.5 text-xs text-muted">{hint}</div>}</div>
      {children}
    </div>
  )
}

/** Chips: all, none, or single entries. */
function Pick({ all, none, items, value, skip, onChange }: { all: string; none: string; items: Ref[]; value: string[]; skip: boolean; onChange: (v: string[], skip: boolean) => void }) {
  return (
    <div className="flex flex-wrap gap-2">
      <button className={chip(!skip && !value.length)} aria-pressed={!skip && !value.length} onClick={() => onChange([], false)}>{all}</button>
      {items.map((x) => { const on = !skip && value.includes(x.id); return (
        <button key={x.id} data-no-i18n className={chip(on)} aria-pressed={on} onClick={() => { const v = on ? value.filter((y) => y !== x.id) : [...value, x.id]; onChange(v, false) }}>{x.name}</button>
      ) })}
      <button className={chip(skip)} aria-pressed={skip} onClick={() => onChange([], true)}>{none}</button>
    </div>
  )
}

export function What({ c, set, apps, vms, folders, hosts }: { c: Config; set: (p: Partial<Config>) => void; apps: Ref[]; vms: Ref[]; folders: string[]; hosts: Ref[] }) {
  const all = [...new Set([...folders, ...c.folders])]
  return (
    <div className="divide-y divide-[var(--line)] rounded-2xl bg-chip px-4">
      <Row title="aspectraOS" hint="Einstellungen, Benutzer, Automationen, Druckarchiv und die Konfiguration des Servers. Immer dabei." />
      <Row title="Apps" hint="Alle Daten der Apps aus dem App Store.">
        <Pick all="Alle Apps" none="Keine" items={apps} value={c.apps} skip={c.skipApps} onChange={(v, skip) => set({ apps: v, skipApps: skip })} />
        {!c.skipApps && <div className="flex items-center justify-between gap-3 pt-1 text-sm"><div><div>Apps kurz anhalten</div><div className="text-xs text-muted">So sind Datenbanken sauber. Die Apps starten wieder, sobald sie gelesen sind.</div></div><Toggle label="Apps kurz anhalten" checked={c.stopApps} onChange={(v) => set({ stopApps: v })} /></div>}
      </Row>
      {(vms.length > 0 || !!c.vms?.length) && <Row title="Virtuelle Maschinen" hint="Laufen während der Sicherung weiter.">
        <Pick all="Alle VMs" none="Keine" items={vms} value={c.vms ?? []} skip={c.skipVms} onChange={(v, skip) => set({ vms: v, skipVms: skip })} />
      </Row>}
      {all.length > 0 && <Row title="Ordner" hint="Freigaben und Datenplatten dieses Servers.">
        <div className="flex flex-wrap gap-2" data-no-i18n>
          {all.map((f) => { const on = c.folders.includes(f); return <button key={f} className={chip(on)} aria-pressed={on} onClick={() => set({ folders: on ? c.folders.filter((x) => x !== f) : [...c.folders, f] })}>{f}</button> })}
        </div>
      </Row>}
      <Row title="Eigene Container" hint="Container auf diesem Server, die nicht aus dem App Store kommen: ihre Daten und wie sie eingerichtet sind.">
        <HostRow host={{ id: 'local', name: 'Dieser Server' }} sel={c.hosts.find((x) => x.id === 'local')} empty="Hier laufen nur Apps aus dem App Store."
          onChange={(s) => set({ hosts: s ? [...c.hosts.filter((x) => x.id !== 'local'), s] : c.hosts.filter((x) => x.id !== 'local') })} />
      </Row>
      {hosts.length > 0 && <Row title="Docker-Hosts" hint="Container auf anderen Servern: ihre Daten (Volumes und Ordner) und wie sie eingerichtet sind.">
        <div className="space-y-2">
          {hosts.map((h) => <HostRow key={h.id} host={h} sel={c.hosts.find((x) => x.id === h.id)}
            onChange={(s) => set({ hosts: s ? [...c.hosts.filter((x) => x.id !== h.id), s] : c.hosts.filter((x) => x.id !== h.id) })} />)}
        </div>
      </Row>}
    </div>
  )
}

function HostRow({ host, sel, onChange, empty = 'Keine Container auf diesem Host.' }: { host: Ref; sel?: HostSel; empty?: string; onChange: (s: HostSel | null) => void }) {
  const [open, setOpen] = useState(false)
  const [list, setList] = useState<HostContainer[] | null>(null)
  const [err, setErr] = useState('')
  const load = () => { if (!list) get<{ containers: HostContainer[] }>(`/backup/hosts/${host.id}`).then((x) => setList(x.containers)).catch((e) => setErr(e.message)) }
  const toggle = (v: boolean) => { onChange(v ? { id: host.id, containers: [], skip: [], stop: true } : null); if (v) { setOpen(true); load() } }
  const picked = (n: string) => !!sel && (!sel.containers.length || sel.containers.includes(n))
  const pick = (n: string, on: boolean) => {
    if (!sel || !list) return
    const cur = sel.containers.length ? sel.containers : list.map((x) => x.name)
    const next = on ? [...cur, n] : cur.filter((x) => x !== n)
    if (!next.length) return onChange(null)
    onChange({ ...sel, containers: next.length === list.length ? [] : next })
  }
  return (
    <div className="rounded-2xl border border-line">
      <div className="flex items-center gap-3 px-3.5 py-2.5 text-sm">
        <button className="flex min-w-0 flex-1 items-center gap-2 text-left" aria-expanded={open} onClick={() => { setOpen(!open); load() }}>
          <ChevronDown className={cx('size-4 shrink-0 text-muted transition', !open && '-rotate-90')} />
          <span className="min-w-0"><span className="block truncate font-medium" data-no-i18n={host.id !== 'local' || undefined}>{host.name}</span>
            <span className="block text-xs text-muted">{!sel ? 'Wird nicht gesichert' : sel.containers.length ? `${sel.containers.length} Container` : 'Alle Container, auch neue'}</span></span>
        </button>
        <Toggle label={host.name} checked={!!sel} onChange={toggle} />
      </div>
      {open && <div className="border-t border-line px-3.5 py-2 text-sm">
        {err ? <ErrorNote>{err}</ErrorNote> : !list ? <Spinner className="my-2" /> : <>
          {sel && <div className="flex items-center justify-between gap-3 py-2"><div><div>Container kurz anhalten</div><div className="text-xs text-muted">Einer nach dem anderen, nur solange er gelesen wird. Für Datenbanken nötig.</div></div><Toggle label="Container kurz anhalten" checked={sel.stop} onChange={(stop) => onChange({ ...sel, stop })} /></div>}
          {list.map((x) => (
            <div key={x.name} className="border-t border-line py-2 first:border-0">
              <label className="flex items-center gap-2.5"><input type="checkbox" className="size-4 accent-[var(--color-accent)]" disabled={!sel} checked={picked(x.name)} onChange={(e) => pick(x.name, e.target.checked)} />
                <span className="min-w-0 flex-1 truncate" data-no-i18n>{x.name}</span>{!x.mounts.some((m) => !m.reason) && <span className="shrink-0 text-xs text-muted">nur Einrichtung, keine Daten</span>}</label>
              {picked(x.name) && x.mounts.filter((m) => m.reason !== 'system' || !/\.sock$|^\/(proc|sys|dev|run)\b|localtime|timezone/.test(m.source)).map((m) => { const k = `${x.name}:${m.path}`; const off = !!sel?.skip.includes(k); return (
                <label key={m.path} className="mt-1.5 flex items-start gap-2 pl-7 text-xs text-muted">
                  <input type="checkbox" className="mt-0.5 size-3.5 accent-[var(--color-accent)]" disabled={!!m.reason} checked={!m.reason && !off} onChange={() => sel && onChange({ ...sel, skip: off ? sel.skip.filter((y) => y !== k) : [...sel.skip, k] })} />
                  <span className="min-w-0"><span className="block break-all font-mono" data-no-i18n>{m.source.length === 64 ? m.path : `${m.source} → ${m.path}`}</span>{m.reason === 'readonly' && <span>nur lesend eingebunden, wird nicht gesichert</span>}{m.reason === 'system' && <span>Systemordner des Hosts, wird nicht gesichert</span>}</span>
                </label>
              ) })}
            </div>
          ))}
          {list.length === 0 && <p className="py-2 text-muted">{empty}</p>}
        </>}
      </div>}
    </div>
  )
}
