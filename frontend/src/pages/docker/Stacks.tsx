// Containers by what belongs together: the list of stacks, and next to it the
// chosen one with its controls and a live terminal.
import { ChevronLeft, CloudDownload, Info, Play, RotateCw, Search, Square } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { ask } from '../../components/Ask'
import { Badge, Button, cx, Empty, Spinner, StatusDot } from '../../components/ui'
import { get, post, type Job } from '../../lib/api'
import { updateContainer } from '../../lib/containerUpdate'
import { bytes } from '../../lib/format'
import { toast, trackJob } from '../../lib/live'
import { navigate } from '../../lib/router'
import { type Container, type CStats, groupContainers, withHost } from './lib'
import { Terminal } from './Terminal'

type Stack = { key: string; name: string; kind: 'app' | 'compose' | 'name' | 'single'; items: Container[] }

const HEADS: [string, (s: Stack) => boolean][] = [
  ['Apps', (s) => s.kind === 'app'], ['Stacks', (s) => s.kind === 'compose' || s.kind === 'name'], ['Einzelne Container', (s) => s.kind === 'single'],
]

const running = (s: Stack) => s.items.filter((c) => c.state === 'running').length
const stateOf = (s: Stack) => s.items.some((c) => c.health === 'unhealthy') ? 'unhealthy' : s.items.some((c) => c.state === 'restarting') ? 'restarting'
  : running(s) === s.items.length ? 'running' : running(s) === 0 ? 'stopped' : 'partial'
const isAgent = (c: Container) => c.image.includes('aspectra-agent')

export function Stacks({ list, host, onDetails, reload }: { list: Container[]; host: string; onDetails: (id: string) => void; reload: () => void }) {
  const [q, setQ] = useState('')
  const [sel, setSel] = useState('')
  const [opened, setOpened] = useState(false) // narrow windows show the list or the stack
  const all = useMemo(() => groupContainers(list).flatMap((g): Stack[] => g.kind === 'single'
    ? g.items.map((c) => ({ key: 'c:' + c.name, name: c.name, kind: 'single', items: [c] })) : [g]), [list])
  const needle = q.trim().toLowerCase()
  const shown = needle ? all.filter((s) => (s.name + s.items.map((c) => c.name + c.image).join()).toLowerCase().includes(needle)) : all
  const current = all.find((s) => s.key === sel) ?? all[0]
  if (!current) return <Empty title="Keine Container" />
  return (
    <div className="@container">
      <div className="grid gap-5 @3xl:grid-cols-[16.5rem_minmax(0,1fr)]">
        <div className={cx('min-w-0 @3xl:block', opened && 'hidden')}>
          <div className="relative mb-3">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" />
            <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Container filtern" className="h-10 w-full rounded-xl border border-line bg-chip pl-9 pr-3 text-sm outline-none focus:border-[var(--color-accent)]" />
          </div>
          <div className="scroll-thin space-y-4 @3xl:max-h-[70vh] @3xl:overflow-y-auto">
            {HEADS.map(([head, is]) => {
              const part = shown.filter(is)
              return part.length > 0 && (
                <div key={head}>
                  <div className="mb-1 px-2.5 text-xs font-medium text-muted">{head}</div>
                  {part.map((s) => (
                    <button key={s.key} onClick={() => { setSel(s.key); setOpened(true) }} aria-current={s === current ? 'true' : undefined}
                      className={cx('flex min-h-11 w-full items-center gap-3 rounded-xl px-2.5 py-1.5 text-left transition hover:bg-chip', s === current && '@3xl:bg-chip')}>
                      <StatusDot state={stateOf(s)} />
                      <span className="min-w-0 flex-1 truncate text-sm font-medium" data-no-i18n>{s.name}</span>
                      {s.items.length > 1 && <span className="text-xs tabular-nums text-muted">{running(s)}/{s.items.length}</span>}
                    </button>
                  ))}
                </div>
              )
            })}
            {shown.length === 0 && <p className="px-2.5 text-sm text-muted">Nichts gefunden</p>}
          </div>
        </div>
        <div className={cx('min-w-0 @3xl:block', !opened && 'hidden')}>
          <StackView s={current} host={host} onBack={() => setOpened(false)} onDetails={onDetails} reload={reload} />
        </div>
      </div>
    </div>
  )
}

function StackView({ s, host, onBack, onDetails, reload }: { s: Stack; host: string; onBack: () => void; onDetails: (id: string) => void; reload: () => void }) {
  const [busy, setBusy] = useState('')
  const [stats, setStats] = useState<Record<string, CStats>>({})
  const up = running(s)
  const live = s.items.filter((c) => c.state === 'running').map((c) => c.id).join()
  useEffect(() => {
    let off = false
    const f = () => live.split(',').filter(Boolean).slice(0, 12).forEach((id) =>
      get<CStats>(withHost(`/docker/containers/${id}/stats`, host)).then((x) => { if (!off) setStats((o) => ({ ...o, [id]: x })) }).catch(() => {}))
    f()
    const t = setInterval(f, 5000)
    return () => { off = true; clearInterval(t) }
  }, [live, host])
  const act = async (action: 'start' | 'stop' | 'restart', ids: string[], what: string) => {
    setBusy(action + (ids.length === 1 && s.items.length > 1 ? ids[0] : ''))
    try { await post(withHost(`/docker/stack/${action}`, host), { ids }) } catch (e) { toast('error', what, (e as Error).message) } finally { setBusy(''); reload() }
  }
  const updateAll = async () => {
    if (s.items.length === 1) return updateContainer(s.items[0].id, s.items[0].name, host)
    const ok = await ask({ title: `${s.items.length} Container von „${s.name}“ aktualisieren?`, danger: false, action: 'Alle aktualisieren',
      body: 'Jeder Container lädt sein Image neu und wird bei einem neuen Image mit denselben Einstellungen neu erstellt – nacheinander, mit automatischer Rückkehr bei Fehlern.' })
    if (!ok) return
    for (const c of s.items) {
      try { trackJob(await post<Job>(withHost(`/docker/containers/${c.id}/update`, host))) } catch (e) { toast('error', c.name, (e as Error).message) }
    }
  }
  const ids = s.items.map((c) => c.id)
  const names = useMemo(() => s.items.map((c) => ({ id: c.id, name: c.service || c.name })), [ids.join()]) // eslint-disable-line
  const noStop = !!host && s.items.some(isAgent)
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-3">
        <button onClick={onBack} className="-ml-1.5 grid size-9 place-items-center rounded-xl hover:bg-chip @3xl:hidden" aria-label="Zurück zur Liste"><ChevronLeft className="size-5" /></button>
        <div className="min-w-0 flex-1">
          <h3 className="flex items-center gap-2.5 text-lg font-semibold tracking-tight"><StatusDot state={stateOf(s)} /><span className="truncate" data-no-i18n>{s.name}</span></h3>
          <p className="text-xs text-muted">{s.items.length === 1 ? s.items[0].status : `${up}/${s.items.length} aktiv`}</p>
        </div>
        <div className="flex w-full flex-wrap gap-2 @xl:w-auto">
          {up < s.items.length && <Button size="sm" variant={up === 0 ? 'primary' : 'secondary'} loading={busy === 'start'} disabled={!!busy} onClick={() => act('start', ids, s.name)}><Play className="size-3.5" />Starten</Button>}
          {up > 0 && <Button size="sm" loading={busy === 'restart'} disabled={!!busy} onClick={() => act('restart', ids, s.name)}><RotateCw className="size-3.5" />Neu starten</Button>}
          {up > 0 && !noStop && <Button size="sm" loading={busy === 'stop'} disabled={!!busy} onClick={() => act('stop', ids, s.name)}><Square className="size-3.5" />Stoppen</Button>}
          {s.kind === 'app' ? <Button size="sm" variant="ghost" onClick={() => navigate('/store/' + s.items[0].appId)}>Zur App</Button>
            : <Button size="sm" onClick={updateAll}><CloudDownload className="size-3.5" />Aktualisieren</Button>}
        </div>
      </div>
      <div className="divide-y divide-[var(--line)] overflow-hidden rounded-2xl border border-line">
        {s.items.map((c) => {
          const on = c.state === 'running'
          const st = on ? stats[c.id] : undefined
          const ports = [...new Set(c.ports.filter((p) => p.PublicPort).map((p) => `${p.PublicPort}→${p.PrivatePort}`))].join(', ')
          return (
            <div key={c.id} className="flex items-center gap-3 px-3.5 py-2.5">
              <StatusDot state={c.health === 'unhealthy' ? 'unhealthy' : c.state} />
              <div className="min-w-0 flex-1" data-no-i18n>
                <div className="truncate text-sm font-medium">{c.service || c.name}</div>
                <div className="truncate font-mono text-[11.5px] text-muted">{c.image}{ports && ` · ${ports}`}</div>
              </div>
              {c.health && c.health !== 'healthy' && <Badge tone={c.health === 'unhealthy' ? 'bad' : 'warn'}>{c.health}</Badge>}
              <div className="hidden w-32 shrink-0 text-right text-xs tabular-nums text-muted @xl:block">{on ? st ? `${st.cpu < 10 ? st.cpu.toFixed(1) : Math.round(st.cpu)}% · ${bytes(st.mem)}` : '' : 'gestoppt'}</div>
              <div className="flex shrink-0">
                {s.items.length > 1 && (on
                  ? <IconBtn label={`${c.service || c.name} neu starten`} disabled={!!busy} onClick={() => act('restart', [c.id], c.name)}>{busy === 'restart' + c.id ? <Spinner className="size-4" /> : <RotateCw className="size-4" />}</IconBtn>
                  : <IconBtn label={`${c.service || c.name} starten`} disabled={!!busy} onClick={() => act('start', [c.id], c.name)}>{busy === 'start' + c.id ? <Spinner className="size-4" /> : <Play className="size-4" />}</IconBtn>)}
                <IconBtn label={`Details zu ${c.service || c.name}`} onClick={() => onDetails(c.id)}><Info className="size-4" /></IconBtn>
              </div>
            </div>
          )
        })}
      </div>
      <Terminal stack={host + s.key} names={names} url={'/api' + withHost(`/docker/logs?tail=${s.items.length > 1 ? 150 : 400}&ids=${ids.join()}`, host)} className="h-[min(58vh,34rem)]" />
    </div>
  )
}

function IconBtn({ label, ...p }: { label: string } & React.ButtonHTMLAttributes<HTMLButtonElement>) {
  return <button {...p} aria-label={label} title={label} className="grid size-9 place-items-center rounded-lg text-muted transition hover:bg-chip hover:text-[var(--fg)] disabled:opacity-40" />
}
