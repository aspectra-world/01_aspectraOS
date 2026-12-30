export type Container = {
  id: string; name: string; image: string; state: string; status: string; health: string; created: number
  ports: { IP: string; PrivatePort: number; PublicPort: number; Type: string }[]
  origin: 'app' | 'compose' | 'manual'; appId?: string; project?: string; service?: string
}

/** Append the selected Docker host (?host=) to an API path; '' = this server. */
export function withHost(path: string, host: string) {
  return host ? `${path}${path.includes('?') ? '&' : '?'}host=${encodeURIComponent(host)}` : path
}

export type CStats = { cpu: number; mem: number; memLimit: number; netRx: number; netTx: number; blkRead: number; blkWrite: number }

type Group = { key: string; name: string; kind: 'app' | 'compose' | 'name' | 'single'; items: Container[] }

/** Containers that belong together under one heading: an App Store app, a
 *  Compose project, or – without labels – the same name start (nextcloud_app,
 *  nextcloud_db, nextcloud-redis → nextcloud). The rest under "Einzelne Container". */
export function groupContainers(list: Container[]): Group[] {
  const groups = new Map<string, Group>()
  const add = (key: string, name: string, kind: Group['kind'], c: Container) => {
    if (!groups.has(key)) groups.set(key, { key, name, kind, items: [] })
    groups.get(key)!.items.push(c)
  }
  const rest: Container[] = []
  for (const c of list) {
    if (c.origin === 'app' && c.appId) add('app:' + c.appId, c.appId, 'app', c)
    else if (c.project) add('compose:' + c.project, c.project, 'compose', c)
    else rest.push(c)
  }
  const prefix = (n: string) => n.toLowerCase().split(/[_.-]/)[0]
  const counts = new Map<string, number>()
  for (const c of rest) counts.set(prefix(c.name), (counts.get(prefix(c.name)) ?? 0) + 1)
  const single: Container[] = []
  for (const c of rest) {
    const p = prefix(c.name)
    if (p.length >= 2 && (counts.get(p) ?? 0) > 1) add('name:' + p, p, 'name', c)
    else single.push(c)
  }
  const out = [...groups.values()].sort((a, b) => a.name.localeCompare(b.name))
  for (const g of out) g.items.sort((a, b) => a.name.localeCompare(b.name))
  if (single.length) out.push({ key: 'single', name: 'Einzelne Container', kind: 'single', items: single.sort((a, b) => a.name.localeCompare(b.name)) })
  return out
}
