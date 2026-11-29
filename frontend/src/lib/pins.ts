// Containers pinned to the home screen (per administrator, stored on the server).
import { useCallback, useEffect, useState } from 'react'
import { get, put } from './api'

export type Pin = { host: string; name: string }
const EVENT = 'aspectra-pins'

export const samePin = (a: Pin, b: Pin) => a.host === b.host && a.name === b.name

export async function savePins(pins: Pin[]) {
  const saved = await put<Pin[]>('/desktop/pins', pins)
  window.dispatchEvent(new CustomEvent(EVENT))
  return saved
}

/** Current pins; re-reads whenever another part of the UI changed them. */
export function usePins(enabled = true) {
  const [pins, setPins] = useState<Pin[] | null>(null)
  const load = useCallback(() => { if (enabled) get<Pin[]>('/desktop/pins').then(setPins).catch(() => setPins([])) }, [enabled])
  useEffect(() => {
    load()
    window.addEventListener(EVENT, load)
    return () => window.removeEventListener(EVENT, load)
  }, [load])
  return pins
}
