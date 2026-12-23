import type { Job } from '../../lib/api'
import { post } from '../../lib/api'
import { toast, trackJob } from '../../lib/live'

export type Target = { type: '' | 'smb' | 'nfs' | 'local' | 's3' | 'rest' | 'webdav'; host: string; share: string; path: string; url: string; bucket: string; user: string; secret: string; vendor: string }
export type HostSel = { id: string; containers: string[]; skip: string[]; stop: boolean }
export type Config = {
  target: Target; schedule: { enabled: boolean; at: string; days: number[] }; keep: { daily: number; weekly: number; monthly: number }
  apps: string[]; skipApps: boolean; vms: string[] | null; skipVms: boolean; folders: string[]; hosts: HostSel[]
  stopApps: boolean; autoCheck: boolean; keySaved: boolean
  copy: { enabled: boolean; target: Target; weekly: boolean; keep: { daily: number; weekly: number; monthly: number } }
}
export type State = { lastRun: number; lastOk: number; lastError: string; warning: string; lastAdded: number; lastTotal: number; lastCheck: number; checkOk: boolean; checkError: string; copyOk: number; copyError: string }
export type Point = { id: string; time: number; reason: 'daily' | 'manual' | 'update' | 'before-restore'; version: string; size: number }
export type Data = { config: Config; state: State; installed: boolean; managed: boolean; nasReady: boolean; points: Point[]; folders: string[] }
export type Ref = { id: string; name: string }
export type Snapshot = {
  id: string; short_id: string; time: string; apps: string[] | null; vms: Ref[] | null; folders: string[] | null
  system: boolean; host: Ref | null; container: string; run: string; safety: boolean
}
export type HostContainer = { name: string; image: string; project: string; running: boolean; mounts: { path: string; type: string; source: string; reason: '' | 'readonly' | 'system' }[] }

export const DAYS = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa']

export const chip = (on: boolean) => `rounded-full border px-3 py-1.5 text-sm transition ${on ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10' : 'border-line hover:border-[var(--color-accent)]/50'}`

export async function startJob(path: string, body?: unknown) {
  try { trackJob(await post<Job>(path, body)); return true } catch (e) { toast('error', 'Sicherung', (e as Error).message); return false }
}
