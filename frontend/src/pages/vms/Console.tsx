// The screen of a VM in the browser: noVNC over the aspectraOS WebSocket.
import RFB from '@novnc/novnc'
import { ClipboardPaste, Keyboard, Maximize2, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Button, Spinner } from '../../components/ui'
import type { VMStatus } from '.'

export default function Console({ vm, onClose }: { vm: VMStatus; onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  const rfb = useRef<RFB | null>(null)
  const [state, setState] = useState<'connecting' | 'connected' | 'closed'>('connecting')
  const [why, setWhy] = useState('')
  useEffect(() => {
    const url = `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/vms/${vm.id}/console`
    const r = new RFB(box.current!, url, { wsProtocols: ['binary'], shared: true })
    r.scaleViewport = true
    r.resizeSession = false
    r.background = 'transparent'
    r.addEventListener('connect', () => { setState('connected'); r.focus() })
    r.addEventListener('disconnect', (e) => { setState('closed'); setWhy((e as CustomEvent<{ clean: boolean }>).detail?.clean ? '' : 'Verbindung verloren') })
    rfb.current = r
    return () => { try { r.disconnect() } catch { /* already closed */ } }
  }, [vm.id])
  useEffect(() => {
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape' && e.shiftKey) onClose() }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [onClose])
  return (
    <div role="dialog" aria-label={`Konsole ${vm.name}`} className="fixed inset-0 z-[80] flex flex-col bg-black/90 backdrop-blur-sm">
      <div className="flex flex-wrap items-center gap-2 px-4 py-3 text-white">
        <div className="min-w-0 flex-1"><div className="truncate font-display">{vm.name}</div><div className="text-xs text-white/60">{state === 'connected' ? 'Verbunden – Tastatur geht an die VM. Schließen: Umschalt+Esc' : state === 'connecting' ? 'Verbinde …' : why || 'Getrennt'}</div></div>
        <Button size="sm" variant="ghost" className="text-white" onClick={() => rfb.current?.sendCtrlAltDel()} title="Strg+Alt+Entf senden"><Keyboard className="size-4" />Strg+Alt+Entf</Button>
        <Button size="sm" variant="ghost" className="text-white" title="Text aus der Zwischenablage in die VM tippen" onClick={async () => {
          const t = await navigator.clipboard.readText().catch(() => window.prompt('Text, der in die VM getippt wird') ?? '')
          if (!t || !rfb.current) return
          for (const ch of t.slice(0, 2000)) { const cp = ch.codePointAt(0)!; const ks = ch === '\n' ? 0xff0d : cp < 0x100 ? cp : 0x01000000 + cp; rfb.current.sendKey(ks, null) }
        }}><ClipboardPaste className="size-4" />Einfügen</Button>
        <Button size="sm" variant="ghost" className="text-white" onClick={() => box.current?.requestFullscreen?.()} aria-label="Vollbild"><Maximize2 className="size-4" /></Button>
        <Button size="sm" variant="ghost" className="text-white" onClick={onClose} aria-label="Konsole schließen"><X className="size-4" /></Button>
      </div>
      <div className="relative min-h-0 flex-1">
        <div ref={box} className="absolute inset-0" />
        {state === 'connecting' && <div className="pointer-events-none absolute inset-0 grid place-items-center"><Spinner /></div>}
      </div>
    </div>
  )
}
