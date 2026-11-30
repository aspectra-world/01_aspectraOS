// A confirmation that can be awaited from anywhere: `if (await ask({...})) …`.
// <AskHost /> is mounted once at the root, so it works in every mode.
import { useSyncExternalStore } from 'react'
import { Button, Modal } from './ui'

type Req = { title: string; body?: string; action: string; danger?: boolean; resolve: (ok: boolean) => void }
let current: Req | null = null
const subs = new Set<() => void>()
const emit = () => subs.forEach((s) => s())

export function ask(r: Omit<Req, 'resolve'>): Promise<boolean> {
  current?.resolve(false)
  return new Promise((resolve) => { current = { ...r, resolve }; emit() })
}

function close(ok: boolean) {
  const r = current
  current = null
  emit()
  r?.resolve(ok)
}

export function AskHost() {
  const r = useSyncExternalStore((l) => { subs.add(l); return () => subs.delete(l) }, () => current)
  return (
    <Modal open={!!r} onClose={() => close(false)} title={r?.title ?? ''}>
      {r && (
        <div className="space-y-5">
          {r.body && <p className="text-sm leading-relaxed text-muted">{r.body}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => close(false)}>Abbrechen</Button>
            <Button variant={r.danger === false ? 'primary' : 'danger'} autoFocus onClick={() => close(true)}>{r.action}</Button>
          </div>
        </div>
      )}
    </Modal>
  )
}
