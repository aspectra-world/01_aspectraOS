// Live channel: one WebSocket per tab, a tiny external store and hooks.
import { useSyncExternalStore } from 'react'
import { get, type Job, type Stats } from './api'

type LiveState = {
  connected: boolean
  stats: Stats | null
  history: Stats[]
  jobs: Record<number, Job>
  jobVersion: number
  updatesVersion: number
  toasts: { id: number; level: string; title: string; body: string }[]
  /** live state of 3D printers (aspectra Printing), by printer id */
  printers: Record<number, unknown>
  /** aspectra Home: latest state per Home Assistant entity, bumped version when devices or the connection change */
  homeStates: Record<string, unknown>
  homeVersion: number
}

let state: LiveState = { connected: false, stats: null, history: [], jobs: {}, jobVersion: 0, updatesVersion: 0, toasts: [], printers: {}, homeStates: {}, homeVersion: 0 }
const listeners = new Set<() => void>()
const set = (patch: Partial<LiveState>) => {
  state = { ...state, ...patch }
  listeners.forEach((l) => l())
}

let ws: WebSocket | null = null
let retry = 0
let stopped = true
let toastId = 0

export function toast(level: string, title: string, body = '') {
  const id = ++toastId
  set({ toasts: [...state.toasts, { id, level, title, body }] })
  setTimeout(() => set({ toasts: state.toasts.filter((t) => t.id !== id) }), level === 'error' ? 9000 : 5000)
}

export function dismissToast(id: number) {
  set({ toasts: state.toasts.filter((t) => t.id !== id) })
}

function pushStats(s: Stats) {
  const history = [...state.history, s].slice(-90)
  set({ stats: s, history })
}

function onJob(j: Job) {
  const prev = state.jobs[j.id]
  set({ jobs: { ...state.jobs, [j.id]: j }, jobVersion: state.jobVersion + 1 })
  if (prev?.status === 'running' && j.status !== 'running') {
    const label = `${jobLabel(j.kind)} · ${j.target}`
    if (j.status === 'succeeded') toast('success', label, 'Erfolgreich abgeschlossen')
    else toast('error', label, j.error || 'Fehlgeschlagen')
    // the daemon now serves a new web UI: load it
    if (j.kind === 'aspectra-update' && j.status === 'succeeded' && import.meta.env.VITE_DEMO !== '1') setTimeout(() => location.reload(), 2500)
  }
}

export function jobLabel(kind: string) {
  return (
    {
      install: 'Installation', uninstall: 'Deinstallation', start: 'Start', stop: 'Stopp', restart: 'Neustart',
      'app-update': 'App-Update', 'docker-update': 'Docker-Update', 'system-update': 'Systemupdate',
      'image-pull': 'Image-Download', 'compose-update': 'Compose-Update', 'compose-start': 'Compose-Start',
      'compose-stop': 'Compose-Stopp', 'compose-restart': 'Compose-Neustart', 'aspectra-update': 'aspectraOS-Update', 'host-update': 'Container-Update', 'host-system-update': 'Systemupdate (Docker-Host)', backup: 'Sicherung', 'backup-check': 'Wiederherstellungstest', 'backup-restore': 'Wiederherstellung', 'package-install': 'Paket-Installation', 'disk-format': 'Formatieren', 'docker-cleanup': 'Docker aufräumen', 'vm-create': 'VM anlegen', 'vm-clone': 'VM klonen', 'vm-move': 'VM umziehen', 'vm-receive': 'VM empfangen', 'vm-iso': 'ISO herunterladen', 'container-update': 'Container-Update',
    } as Record<string, string>
  )[kind] ?? kind
}

/** Register a job returned by an API call so the tray shows it immediately. */
export function trackJob(j: Job) {
  onJob(j)
}

function connect() {
  if (stopped) return
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  ws = new WebSocket(`${proto}://${location.host}/api/ws`)
  ws.onopen = () => {
    retry = 0
    set({ connected: true })
  }
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data) as { type: string; data: any }
    switch (msg.type) {
      case 'hello': {
        const jobs: Record<number, Job> = { ...state.jobs }
        const active = new Set((msg.data.jobs as Job[]).map((j) => j.id))
        for (const j of msg.data.jobs as Job[]) jobs[j.id] = j
        set({ jobs, jobVersion: state.jobVersion + 1, homeVersion: state.homeVersion + 1 })
        // jobs that finished while we were disconnected (e.g. aspectraOS restarted itself)
        for (const j of Object.values(state.jobs)) {
          if (j.status === 'running' && !active.has(j.id)) get<{ job: Job }>(`/jobs/${j.id}`).then((r) => onJob(r.job)).catch(() => {})
        }
        pushStats(msg.data.stats)
        break
      }
      case 'printer':
        set({ printers: { ...state.printers, [msg.data.id]: msg.data.live } })
        break
      case 'doorbell':
        window.dispatchEvent(new CustomEvent('aspectra-doorbell', { detail: msg.data }))
        break
      case 'household':
        window.dispatchEvent(new CustomEvent('aspectra-household', { detail: msg.data }))
        break
      case 'lists':
        window.dispatchEvent(new CustomEvent('aspectra-lists', { detail: msg.data }))
        break
      case 'clock': case 'parcels': case 'vms': case 'floorplan':
        window.dispatchEvent(new CustomEvent('aspectra-' + msg.type, { detail: msg.data }))
        break
      case 'wall':
        window.dispatchEvent(new CustomEvent('aspectra-wall-cmd', { detail: msg.data.action }))
        break
      case 'home':
        if (msg.data.kind === 'state') set({ homeStates: { ...state.homeStates, [msg.data.entity.id]: msg.data.entity } })
        else set({ homeVersion: state.homeVersion + 1 })
        break
      case 'stats':
        pushStats(msg.data)
        break
      case 'job':
        onJob(msg.data)
        break
      case 'updates':
        set({ updatesVersion: state.updatesVersion + 1 })
        break
      case 'notification':
        toast(msg.data.level, msg.data.title, msg.data.body)
        break
    }
  }
  ws.onclose = () => {
    set({ connected: false })
    ws = null
    if (!stopped) setTimeout(connect, Math.min(15000, 500 * 2 ** retry++))
  }
}

export function startLive() {
  if (!stopped) return
  stopped = false
  connect()
}

export function stopLive() {
  stopped = true
  ws?.close()
}

export function useLive<T>(sel: (s: LiveState) => T): T {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => sel(state),
  )
}
