// The "Update" button of a container (like Dockge): pull the image and
// re-create the container; runs as a job with log and automatic restore.
import { ask } from '../components/Ask'
import { post, type Job } from './api'
import { toast, trackJob } from './live'

export async function updateContainer(id: string, name: string, host = '') {
  const ok = await ask({
    title: `${name} aktualisieren?`, danger: false, action: 'Aktualisieren',
    body: 'aspectraOS lädt das aktuelle Image für denselben Namen und Tag. Ist es neuer, wird der Container mit denselben Einstellungen neu erstellt (Ports, Volumes, Netzwerke, Umgebung) und geprüft, ob er läuft. Klappt das nicht, läuft automatisch wieder der alte Container. Daten in Volumes bleiben unverändert; der Container ist kurz nicht erreichbar.',
  })
  if (!ok) return
  try {
    trackJob(await post<Job>(`/docker/containers/${id}/update${host ? `?host=${encodeURIComponent(host)}` : ''}`))
    toast('success', `${name} wird aktualisiert`, 'Fortschritt und Log unter „Aufgaben“ oben rechts')
  } catch (e) { toast('error', name, (e as Error).message) }
}
