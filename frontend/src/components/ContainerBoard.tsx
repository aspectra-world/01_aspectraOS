// Home-screen board of pinned containers (this server and connected Docker hosts).
import { motion } from 'framer-motion'
import { ArrowLeft, ArrowRight, Check, ExternalLink, Gauge, LayoutGrid, Play, Plus, RotateCw, Server, Square, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { get, post } from '../lib/api'
import { bytes } from '../lib/format'
import { toast } from '../lib/live'
import { type Pin, samePin, savePins, usePins } from '../lib/pins'
import { navigate } from '../lib/router'
import { updatePrefs, usePrefs } from '../lib/prefs'
import { Button, cx, Modal, Progress, Spinner, StatusDot } from './ui'

type PinView = Pin & {
  hostName: string; hostAddr: string; found: boolean; id?: string; image?: string; state?: string; status?: string; health?: string
  ports: { PrivatePort: number; PublicPort: number; Type: string }[]; cpu: number; mem: number; memLimit: number; error?: string
}

const q = (host: string) => (host ? `?host=${encodeURIComponent(host)}` : '')

export function ContainerBoard() {
  const pins = usePins()
  const [views, setViews] = useState<PinView[] | null>(null)
  const [edit, setEdit] = useState(false)
  const [picker, setPicker] = useState(false)
  const [busy, setBusy] = useState('')
  const compact = usePrefs().containerTiles === 'buttons'

  const load = useCallback(() => get<PinView[]>('/desktop/containers').then(setViews).catch(() => {}), [])
  useEffect(() => { load() }, [load, pins])
  useEffect(() => { const t = setInterval(load, 8000); return () => clearInterval(t) }, [load])

  if (!pins) return null
  const move = (i: number, d: -1 | 1) => {
    const next = [...pins]
    ;[next[i], next[i + d]] = [next[i + d], next[i]]
    setViews((v) => { if (!v) return v; const n = [...v]; [n[i], n[i + d]] = [n[i + d], n[i]]; return n })
    savePins(next).catch((e) => toast('error', 'Homescreen', e.message))
  }
  const remove = (p: Pin) => {
    setViews((v) => v?.filter((x) => !samePin(x, p)) ?? v)
    savePins(pins.filter((x) => !samePin(x, p))).catch((e) => toast('error', 'Homescreen', e.message))
  }
  const act = async (v: PinView, a: 'start' | 'stop' | 'restart') => {
    if (!v.id) return
    setBusy(v.host + v.name)
    try { await post(`/docker/containers/${v.id}/action/${a}${q(v.host)}`); await load() }
    catch (e) { toast('error', v.name, (e as Error).message) } finally { setBusy('') }
  }

  return (
    <section className="mt-10">
      <div className="mb-3 flex items-center gap-2">
        <h2 className="text-[15px] font-semibold tracking-tight">Container</h2>
        <div className="ml-auto flex gap-1.5">
          {pins.length > 0 && !edit && (
            <button onClick={() => updatePrefs({ containerTiles: compact ? 'full' : 'buttons' }, (m) => toast('error', 'Homescreen', m))}
              title={compact ? 'Mit CPU und RAM anzeigen' : 'Nur als Knöpfe anzeigen'} aria-label={compact ? 'Mit CPU und RAM anzeigen' : 'Nur als Knöpfe anzeigen'}
              className="glass inline-flex h-8 items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 text-xs font-medium sm:px-3">
              {compact ? <><Gauge className="size-3.5" /><span className="hidden sm:inline">Mit Werten</span></> : <><LayoutGrid className="size-3.5" /><span className="hidden sm:inline">Nur Knöpfe</span></>}
            </button>
          )}
          {pins.length > 0 && (
            <button onClick={() => setEdit((e) => !e)} className={cx('glass inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-xs font-medium', edit && 'ring-1 ring-[var(--color-accent)]')}>
              {edit ? <><Check className="size-3.5" />Fertig</> : 'Anpassen'}
            </button>
          )}
          <button onClick={() => setPicker(true)} className="glass inline-flex h-8 items-center gap-1.5 whitespace-nowrap rounded-full px-3 text-xs font-medium"><Plus className="size-3.5" />Hinzufügen</button>
        </div>
      </div>
      {pins.length === 0 ? (
        <button onClick={() => setPicker(true)} className="glass flex w-full items-center gap-3 rounded-3xl p-4 text-left text-sm text-muted transition hover:brightness-110">
          <span className="grid size-10 place-items-center rounded-2xl bg-chip"><Server className="size-5" /></span>
          Lege Container von diesem Server und deinen Docker-Hosts hierher, um sie im Blick zu behalten.
        </button>
      ) : !views ? <div className="grid h-24 place-items-center"><Spinner /></div> : compact && !edit ? (
        <div className="grid grid-cols-1 gap-2.5 min-[420px]:grid-cols-2 lg:grid-cols-3">
          {views.map((v, i) => <Chip key={v.host + '/' + v.name} v={v} index={i} busy={busy === v.host + v.name} onAct={(a) => act(v, a)} />)}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {views.map((v, i) => (
            <Card key={v.host + '/' + v.name} v={v} index={i} edit={edit} busy={busy === v.host + v.name}
              onAct={(a) => act(v, a)} onRemove={() => remove(v)}
              onLeft={i > 0 ? () => move(i, -1) : undefined} onRight={i < views.length - 1 ? () => move(i, 1) : undefined} />
          ))}
        </div>
      )}
      <Picker open={picker} pins={pins} onClose={() => setPicker(false)} />
    </section>
  )
}

function Card({ v, index, edit, busy, onAct, onRemove, onLeft, onRight }: {
  v: PinView; index: number; edit: boolean; busy: boolean; onAct: (a: 'start' | 'stop' | 'restart') => void
  onRemove: () => void; onLeft?: () => void; onRight?: () => void
}) {
  const running = v.state === 'running'
  const port = v.ports.find((p) => p.PublicPort && p.Type === 'tcp')
  const openURL = port ? `${location.protocol === 'https:' ? 'https' : 'http'}://${v.hostAddr || location.hostname}:${port.PublicPort}/` : ''
  const memP = v.memLimit ? (v.mem / v.memLimit) * 100 : 0
  const state = v.error ? 'error' : v.health === 'unhealthy' ? 'unhealthy' : v.state ?? 'stopped'
  return (
    <motion.div layout initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: index * 0.03, type: 'spring', stiffness: 320, damping: 30 }}
      className={cx('glass group relative flex flex-col rounded-3xl p-4', edit && 'outline-1 outline-offset-2 outline-dashed outline-[var(--color-accent)]')}>
      <div className="flex items-start gap-2.5">
        <span className="mt-1.5"><StatusDot state={state} /></span>
        <div className="min-w-0 flex-1">
          <div className="truncate font-semibold">{v.name}</div>
          <div className="truncate text-xs text-muted">{v.host ? <span className="font-medium">{v.hostName} · </span> : null}{v.image ?? ''}</div>
        </div>
        {edit ? (
          <button onClick={onRemove} className="grid size-7 shrink-0 place-items-center rounded-full bg-chip hover:bg-red-500/20 hover:text-red-500" aria-label={`${v.name} entfernen`}><X className="size-4" /></button>
        ) : openURL && running ? (
          <a href={openURL} target="_blank" rel="noopener noreferrer" className="grid size-7 shrink-0 place-items-center rounded-full bg-chip opacity-70 transition hover:opacity-100" aria-label={`${v.name} öffnen`} title={`Öffnen (Port ${port!.PublicPort})`}>
            <ExternalLink className="size-3.5" />
          </a>
        ) : null}
      </div>

      {v.error ? (
        <div className="mt-3 text-xs text-red-500 dark:text-red-300">{v.error}</div>
      ) : running ? (
        <div className="mt-3 space-y-2">
          <div className="flex justify-between text-xs tabular-nums text-muted"><span>CPU</span><span>{v.cpu.toFixed(1)} %</span></div>
          <Progress value={Math.min(100, v.cpu)} tone={v.cpu > 90 ? 'bad' : 'accent'} />
          <div className="flex justify-between text-xs tabular-nums text-muted"><span>RAM</span><span>{bytes(v.mem)}</span></div>
          <Progress value={memP} tone={memP > 90 ? 'bad' : memP > 75 ? 'warn' : 'accent'} />
        </div>
      ) : (
        <div className="mt-3 text-xs text-muted">{v.status || 'Gestoppt'}</div>
      )}

      <div className="mt-3 flex items-center gap-1.5">
        {edit ? (
          <>
            <button disabled={!onLeft} onClick={onLeft} className="grid size-8 place-items-center rounded-full bg-chip disabled:opacity-30" aria-label="Nach vorne"><ArrowLeft className="size-4" /></button>
            <button disabled={!onRight} onClick={onRight} className="grid size-8 place-items-center rounded-full bg-chip disabled:opacity-30" aria-label="Nach hinten"><ArrowRight className="size-4" /></button>
          </>
        ) : v.found && (
          <>
            <span className="truncate text-[11px] text-muted">{running ? v.status : ''}</span>
            <div className="ml-auto flex gap-1">
              {running ? <>
                <IconAction label="Neu starten" busy={busy} onClick={() => onAct('restart')}><RotateCw className="size-3.5" /></IconAction>
                <IconAction label="Stoppen" busy={busy} onClick={() => onAct('stop')}><Square className="size-3.5" /></IconAction>
              </> : <IconAction label="Starten" busy={busy} onClick={() => onAct('start')}><Play className="size-3.5" /></IconAction>}
            </div>
          </>
        )}
      </div>
    </motion.div>
  )
}

/** Button-only tile: open the web UI with a tap, start or stop on the side. */
function Chip({ v, index, busy, onAct }: { v: PinView; index: number; busy: boolean; onAct: (a: 'start' | 'stop') => void }) {
  const running = v.state === 'running'
  const port = v.ports.find((p) => p.PublicPort && p.Type === 'tcp')
  const openURL = port && running ? `${location.protocol === 'https:' ? 'https' : 'http'}://${v.hostAddr || location.hostname}:${port.PublicPort}/` : ''
  const state = v.error ? 'error' : v.health === 'unhealthy' ? 'unhealthy' : v.state ?? 'stopped'
  const body = (
    <>
      <StatusDot state={state} />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13.5px] font-semibold">{v.name}</span>
        <span className="block truncate text-[11px] text-muted">{v.error ? 'Fehler' : v.host ? v.hostName : running ? 'Läuft' : 'Gestoppt'}</span>
      </span>
      {openURL && <ExternalLink className="size-3.5 shrink-0 text-muted" />}
    </>
  )
  return (
    <motion.div layout initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: index * 0.025, type: 'spring', stiffness: 360, damping: 30 }}
      className="glass flex items-center gap-1 rounded-2xl p-1.5 pl-1">
      {openURL ? (
        <a href={openURL} target="_blank" rel="noopener noreferrer" title={`${v.name} öffnen`} className="flex min-w-0 flex-1 items-center gap-2.5 rounded-xl px-2.5 py-2 transition hover:bg-chip">{body}</a>
      ) : <div className="flex min-w-0 flex-1 items-center gap-2.5 px-2.5 py-2">{body}</div>}
      {v.found && !v.error && (running
        ? <IconAction label={`${v.name} stoppen`} busy={busy} onClick={() => onAct('stop')}><Square className="size-3.5" /></IconAction>
        : <IconAction label={`${v.name} starten`} busy={busy} onClick={() => onAct('start')}><Play className="size-3.5" /></IconAction>)}
    </motion.div>
  )
}

function IconAction({ label, busy, onClick, children }: { label: string; busy: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button onClick={onClick} disabled={busy} aria-label={label} title={label}
      className="grid size-8 place-items-center rounded-full bg-chip transition hover:bg-[var(--color-accent)] hover:text-white disabled:opacity-40">
      {busy ? <Spinner className="size-3.5" /> : children}
    </button>
  )
}

type HostStatus = { id: string; name: string; online: boolean }
type C = { id: string; name: string; image: string; state: string }

/** Choose containers from this server and every connected host. */
function Picker({ open, pins, onClose }: { open: boolean; pins: Pin[]; onClose: () => void }) {
  const [hosts, setHosts] = useState<{ id: string; name: string; containers: C[] | null; error?: string }[]>([])
  const [sel, setSel] = useState<Pin[]>(pins)
  const [saving, setSaving] = useState(false)
  useEffect(() => {
    if (!open) return
    setSel(pins)
    get<HostStatus[]>('/docker/hosts').catch(() => [] as HostStatus[]).then((hs) => {
      const all = [{ id: '', name: 'Dieser Server', online: true }, ...hs]
      setHosts(all.map((h) => ({ id: h.id, name: h.name, containers: null, error: h.online ? undefined : 'nicht erreichbar' })))
      all.filter((h) => h.online).forEach((h) =>
        get<C[]>(`/docker/containers${q(h.id)}`).then((cs) => setHosts((x) => x.map((y) => (y.id === h.id ? { ...y, containers: cs } : y))))
          .catch((e) => setHosts((x) => x.map((y) => (y.id === h.id ? { ...y, error: e.message } : y)))))
    })
  }, [open]) // eslint-disable-line
  const has = (p: Pin) => sel.some((x) => samePin(x, p))
  const toggle = (p: Pin) => setSel((s) => (has(p) ? s.filter((x) => !samePin(x, p)) : [...s, p]))
  const changed = useMemo(() => sel.length !== pins.length || sel.some((p, i) => !samePin(p, pins[i])), [sel, pins])
  return (
    <Modal open={open} onClose={onClose} title="Container auf den Homescreen" wide>
      <div className="space-y-5">
        {hosts.map((h) => (
          <section key={h.id}>
            <h3 className="mb-2 flex items-center gap-2 text-sm font-semibold"><Server className="size-4 text-muted" />{h.name}{h.error && <span className="font-normal text-red-500">· {h.error}</span>}</h3>
            {!h.error && !h.containers ? <div className="grid h-14 place-items-center"><Spinner /></div> : h.containers && (
              <div className="overflow-hidden rounded-2xl border border-line">
                {h.containers.map((c) => {
                  const p = { host: h.id, name: c.name }
                  const on = has(p)
                  return (
                    <button key={c.id} onClick={() => toggle(p)} className="flex w-full items-center gap-3 border-b border-line px-4 py-2.5 text-left last:border-0 hover:bg-chip">
                      <StatusDot state={c.state} />
                      <div className="min-w-0 flex-1"><div className="truncate text-sm font-medium">{c.name}</div><div className="truncate font-mono text-[11px] text-muted">{c.image}</div></div>
                      <span className={cx('grid size-5 place-items-center rounded-md border', on ? 'border-transparent bg-[var(--color-accent)] text-white' : 'border-line')}>{on && <Check className="size-3.5" />}</span>
                    </button>
                  )
                })}
                {h.containers.length === 0 && <div className="px-4 py-3 text-sm text-muted">Keine Container</div>}
              </div>
            )}
          </section>
        ))}
        <p className="text-xs text-muted">Weitere Docker-Hosts bindest du unter <button className="underline" onClick={() => { onClose(); navigate('/docker') }}>Docker</button> ein.</p>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant="primary" loading={saving} disabled={!changed} onClick={async () => {
            setSaving(true)
            try { await savePins(sel); onClose() } catch (e) { toast('error', 'Homescreen', (e as Error).message) } finally { setSaving(false) }
          }}>Übernehmen ({sel.length})</Button>
        </div>
      </div>
    </Modal>
  )
}
