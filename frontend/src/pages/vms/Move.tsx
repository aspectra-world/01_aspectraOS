// Moving a VM between two aspectraOS servers: the new one shows a code, the old one takes it.
import { Copy, ServerCog } from 'lucide-react'
import { useEffect, useState } from 'react'
import { post, put, type Job } from '../../lib/api'
import { copyText, dateTime } from '../../lib/format'
import { toast, trackJob } from '../../lib/live'
import { Button, ErrorNote, Modal, Spinner } from '../../components/ui'

export type Receiving = { code: string; until: number }

export function ReceiveModal({ open, receiving, onClose, onChange }: { open: boolean; receiving: Receiving | null; onClose: () => void; onChange: () => void }) {
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!open || receiving) return
    setErr('')
    put('/vms/receive', { on: true }).then(onChange).catch((e) => setErr((e as Error).message))
  }, [open]) // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Modal open={open} onClose={onClose} title="VM von einem anderen Server holen">
      <div className="space-y-4 text-sm">
        <p className="text-muted">Auf dem alten aspectraOS-Server bei der VM auf „Mehr“ → „Auf einen anderen Server umziehen“ gehen und dort diesen Code einfügen.</p>
        {receiving ? <>
          <div className="max-h-32 select-all overflow-y-auto break-all rounded-2xl bg-chip p-4 font-mono text-xs" data-no-i18n>{receiving.code}</div>
          <p className="text-xs text-muted">Gilt für eine VM bis {dateTime(receiving.until)}. Du kannst dieses Fenster schließen.</p>
        </> : !err && <Spinner />}
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2">
          {receiving && <Button variant="ghost" onClick={async () => { onClose(); await put('/vms/receive', { on: false }).catch(() => {}); onChange() }}>Nicht mehr warten</Button>}
          {receiving && <Button variant="primary" onClick={async () => { if (await copyText(receiving.code)) toast('success', 'Code kopiert') }}><Copy className="size-4" />Code kopieren</Button>}
        </div>
      </div>
    </Modal>
  )
}

export function MoveModal({ vm, onClose }: { vm: { id: string; name: string; state: string } | null; onClose: () => void }) {
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => { setCode(''); setErr('') }, [vm?.id])
  return (
    <Modal open={!!vm} onClose={onClose} title={vm ? `${vm.name} umziehen` : ''}>
      <form className="space-y-4 text-sm" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try { trackJob(await post<Job>(`/vms/${vm!.id}/move`, { code })); onClose() } catch (x) { setErr((x as Error).message) } finally { setBusy(false) }
      }}>
        <p className="text-muted">Auf dem neuen Server: VMs → „Neue VM“ → „Von einem anderen Server holen“. Den Code von dort hier einfügen.</p>
        <label className="block"><span className="mb-1.5 block text-[13px] font-medium text-muted">Code vom neuen Server</span>
          <textarea value={code} onChange={(e) => setCode(e.target.value)} rows={4} spellCheck={false} autoCapitalize="off" placeholder="aosvm-…" className="w-full rounded-xl border border-line bg-chip p-3 font-mono text-xs" /></label>
        <p className="text-xs text-muted">{vm?.state === 'running' && 'Die VM wird dafür heruntergefahren und startet drüben wieder. '}Hier bleibt sie ausgeschaltet liegen, bis du sie löschst.</p>
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={onClose}>Abbrechen</Button><Button type="submit" variant="primary" loading={busy} disabled={!code.trim().startsWith('aosvm-')}><ServerCog className="size-4" />Umziehen</Button></div>
      </form>
    </Modal>
  )
}
