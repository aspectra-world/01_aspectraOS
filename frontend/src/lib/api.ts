// Thin fetch wrapper: JSON in/out, CSRF header, typed errors.

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message)
  }
}

export function csrf(): string {
  // guest links have their own cookies, so they never touch a family member's session
  const m = location.pathname.startsWith('/guest') ? document.cookie.match(/(?:^|; )aspectra_gcsrf=([^;]+)/) : document.cookie.match(/(?:^|; )aspectra_csrf=([^;]+)/)
  return m ? decodeURIComponent(m[1]) : ''
}

let onUnauthorized: () => void = () => {}
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

export async function api<T = unknown>(path: string, opts: { method?: string; body?: unknown; signal?: AbortSignal } = {}): Promise<T> {
  const method = opts.method ?? 'GET'
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET') headers['X-CSRF-Token'] = csrf()
  if (location.pathname.startsWith('/guest')) headers['X-Aspectra-Guest'] = '1'
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      credentials: 'same-origin',
      signal: opts.signal,
    })
  } catch (e) {
    if ((e as Error).name === 'AbortError') throw e
    throw new ApiError(0, 'Server nicht erreichbar')
  }
  const text = await res.text()
  let data: unknown = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    data = null
  }
  if (!res.ok) {
    if (res.status === 401 && !path.startsWith('/auth/login') && !path.startsWith('/setup')) onUnauthorized()
    const msg = (data as { error?: string } | null)?.error ?? `Fehler ${res.status}`
    throw new ApiError(res.status, msg)
  }
  return data as T
}

export const get = <T,>(p: string, signal?: AbortSignal) => api<T>(p, { signal })
export const post = <T,>(p: string, body?: unknown) => api<T>(p, { method: 'POST', body })
export const put = <T,>(p: string, body?: unknown) => api<T>(p, { method: 'PUT', body })
export const patch = <T,>(p: string, body?: unknown) => api<T>(p, { method: 'PATCH', body })
export const del = <T,>(p: string, body?: unknown) => api<T>(p, { method: 'DELETE', body })

// ---- types mirrored from the backend ----

export type User = { id: number; username: string; displayName: string; role: 'admin' | 'user' | 'guest'; createdAt: number; avatar: number }

export type Stats = {
  ts: number; cpu: number; load: [number, number, number]; memTotal: number; memUsed: number
  diskTotal: number; diskUsed: number; netRx: number; netTx: number; tempC: number; uptime: number
}

export type SystemInfo = {
  hostname: string; os: string; kernel: string; arch: string; cpuModel: string; cpuCores: number
  ips: string[]; version: string; managed: boolean; timezone: string
}

export type Job = {
  id: number; kind: string; target: string; trigger: string
  status: 'running' | 'succeeded' | 'failed' | 'rolled_back' | 'interrupted' | 'queued'
  step: string; progress: number; fromVersion: string; toVersion: string; fromDigests: string; toDigests: string
  error: string; recovery: string; user: string; startedAt: number; finishedAt: number
}

export type EnvField = { key: string; label: string; description?: string; default: string; required: boolean; secret: boolean; pattern?: string }

export type AppStatus = { state: 'running' | 'stopped' | 'starting' | 'error' | 'partial'; containers: { name: string; state: string; health: string }[] }

export type App = {
  id: string; name: string; version: string; tagline: string; description: string; category: string
  developer: string; website: string; source: string; license: string; icon: string; screenshots: string[] | null
  featured: boolean; architectures: string[]; port: number; path: string; https?: boolean
  requires: { memoryMB: number; diskGB: number }; dependencies: string[] | null; conflicts: string[] | null
  env: EnvField[] | null; critical: boolean; backup: string; changelog: string; updateNotice: string; notes: string
  installed: boolean; installedVersion?: string; autoUpdate: boolean; status?: AppStatus
  availability: { installable: boolean; reasons: string[] }; busy: boolean; config?: Record<string, string>
  sourceId?: string; sourceName?: string; unverified: boolean
}

export type StoreSource = {
  id: string; name: string; url: string; format: '' | 'aspectra' | 'casaos' | 'mixed'
  addedAt: number; updatedAt: number; apps: number; skipped: number; error?: string
}

export type Notification = { id: number; ts: number; level: string; title: string; body: string; read: boolean }

export function appURL(a: Pick<App, 'port' | 'path' | 'https'>) {
  // apps speak plain http even when aspectraOS itself is open over https
  return `${a.https ? 'https' : 'http'}://${location.hostname}:${a.port}${a.path || '/'}`
}

/** URL for an API resource used as <img src>; the design preview swaps in inline images. */
export function apiSrc(p: string): string {
  const demo = (globalThis as { __demoSrc?: (p: string) => string }).__demoSrc
  return demo ? demo(p) : '/api' + p
}

/** Uploads a file as the raw request body (3MF, photos); JSON answer. */
export async function upload<T = unknown>(path: string, file: Blob, contentType: string, method: 'POST' | 'PUT' = 'POST'): Promise<T> {
  const res = await fetch('/api' + path, {
    method, body: file, credentials: 'same-origin',
    headers: { 'Content-Type': contentType, 'X-CSRF-Token': csrf(), Accept: 'application/json' },
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(res.status, (data as { error?: string } | null)?.error ?? `Fehler ${res.status}`)
  return data as T
}
