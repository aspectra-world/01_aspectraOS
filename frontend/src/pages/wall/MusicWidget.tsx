// Music widget: Navidrome plays right here (through aspectrad), Spotify is
// remote-controlled on the user's Spotify devices. Accounts are per user.
import { ListMusic, Music2, Pause, Play, Shuffle, SkipBack, SkipForward, Speaker, Volume2 } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { del, get, post, put } from '../../lib/api'
import { toast } from '../../lib/live'
import { Button, cx, ErrorNote, Input, Modal, Spinner, Tabs } from '../../components/ui'

type Status = { navidrome: { connected: boolean; url?: string; user?: string }; spotify: { clientId?: string; connected: boolean; name?: string } }
type Song = { id: string; title: string; artist: string; album: string; duration: number; cover?: string }
type Playlist = { id: string; name: string; songs: number }
type SpotifyState = { playing: boolean; title: string; artist: string; album: string; image?: string; progress: number; duration: number; device?: string; volume?: number; shuffle: boolean }
type Device = { id: string; name: string; type: string; active: boolean }

const time = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`

const EVENT = 'aspectra-music-accounts' // all music widgets reload when an account changes

function useMusicStatus() {
  const [st, setSt] = useState<{ status: Status; redirect: string } | null>(null)
  const load = useCallback(() => get<{ status: Status; redirect: string }>('/music/status').then(setSt).catch(() => {}), [])
  useEffect(() => {
    load()
    window.addEventListener(EVENT, load)
    return () => window.removeEventListener(EVENT, load)
  }, [load])
  return { st, reload: () => window.dispatchEvent(new CustomEvent(EVENT)) }
}

export function MusicWidget({ source, big }: { source?: string; big: boolean }) {
  const { st, reload } = useMusicStatus()
  const [setup, setSetup] = useState(false)
  if (!st) return <div className="grid h-full min-h-24 place-items-center"><Spinner /></div>
  const src = source === 'spotify' || source === 'navidrome' ? source : st.status.navidrome.connected ? 'navidrome' : st.status.spotify.connected ? 'spotify' : ''
  const connected = src === 'navidrome' ? st.status.navidrome.connected : src === 'spotify' ? st.status.spotify.connected : false
  return (
    <>
      {!connected ? (
        <div className="flex h-full flex-col items-center justify-center gap-3 p-4 text-center">
          <Music2 className="size-8 text-[var(--color-accent)]" />
          <p className="text-sm text-muted">Verbinde Navidrome oder Spotify, um hier Musik zu hören und zu steuern.</p>
          <Button size="sm" onClick={() => setSetup(true)}>Musik verbinden</Button>
        </div>
      ) : src === 'navidrome' ? <NavidromePlayer big={big} /> : <SpotifyRemote big={big} />}
      <Modal open={setup} onClose={() => { setSetup(false); reload() }} title="Musik verbinden" wide>
        <MusicAccounts onChange={reload} />
      </Modal>
    </>
  )
}

// ---------- Navidrome: plays in this browser ----------

function NavidromePlayer({ big }: { big: boolean }) {
  const audio = useRef<HTMLAudioElement>(null)
  const [playlists, setPlaylists] = useState<Playlist[]>([])
  const [list, setList] = useState('')
  const [queue, setQueue] = useState<Song[]>([])
  const [i, setI] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [pos, setPos] = useState(0)
  const [vol, setVol] = useState(() => +(localStorage.getItem('aspectra-music-vol') ?? '0.8'))
  const [err, setErr] = useState('')
  useEffect(() => { get<Playlist[]>('/music/navidrome/playlists').then(setPlaylists).catch(() => {}) }, [])
  useEffect(() => {
    setErr('')
    get<Song[]>(`/music/navidrome/queue${list ? `?playlist=${list}` : ''}`).then((q) => { setQueue(q); setI(0) }).catch((e) => setErr(e.message))
  }, [list])
  useEffect(() => { if (audio.current) audio.current.volume = vol; localStorage.setItem('aspectra-music-vol', String(vol)) }, [vol])
  const song = queue[i]
  useEffect(() => { if (playing) audio.current?.play().catch(() => setPlaying(false)) }, [i, playing])
  const go = (d: number) => queue.length && setI((x) => (x + d + queue.length) % queue.length)
  return (
    <div className="flex h-full flex-col gap-3 p-4">
      {song && <audio ref={audio} src={`/api/music/navidrome/stream/${song.id}`} preload="metadata"
        onTimeUpdate={(e) => setPos(e.currentTarget.currentTime)} onEnded={() => go(1)} onPlay={() => setPlaying(true)} onPause={() => setPlaying(false)} />}
      <div className="flex min-w-0 items-center gap-3">
        <Cover src={song?.cover ? `/api/music/navidrome/cover/${song.cover}` : undefined} big={big} />
        <div className="min-w-0 flex-1">
          <div className="truncate font-display text-[15px]">{song?.title ?? (err || 'Keine Titel')}</div>
          <div className="truncate text-sm text-muted">{song ? `${song.artist}${song.album ? ` · ${song.album}` : ''}` : ''}</div>
          <select value={list} onChange={(e) => setList(e.target.value)} aria-label="Wiedergabe" className="mt-1 h-7 max-w-full rounded-lg border border-line bg-chip px-1.5 text-xs">
            <option value="">Zufällige Titel</option>
            {playlists.map((p) => <option key={p.id} value={p.id}>{p.name} ({p.songs})</option>)}
          </select>
        </div>
      </div>
      {song && <Seek pos={pos} dur={song.duration} onSeek={(t) => { if (audio.current) audio.current.currentTime = t }} />}
      <Controls playing={playing} onPrev={() => go(-1)} onNext={() => go(1)}
        onToggle={() => { const a = audio.current; if (!a) return; if (a.paused) { a.play().catch((e) => setErr(e.message)) } else a.pause() }}
        vol={Math.round(vol * 100)} onVol={(v) => setVol(v / 100)} extra={<span className="flex items-center gap-1 text-xs text-muted"><ListMusic className="size-3.5" />{queue.length ? `${i + 1}/${queue.length}` : ''}</span>} />
    </div>
  )
}

// ---------- Spotify: remote control ----------

function SpotifyRemote({ big }: { big: boolean }) {
  const [s, setS] = useState<SpotifyState | null>(null)
  const [err, setErr] = useState('')
  const [devices, setDevices] = useState<Device[] | null>(null)
  const [local, setLocal] = useState(0) // progress since the last poll
  const load = useCallback(() => get<SpotifyState>('/music/spotify/player').then((x) => { setS(x); setErr(''); setLocal(0) }).catch((e) => setErr(e.message)), [])
  useEffect(() => {
    load()
    const t = setInterval(() => { if (!document.hidden) load() }, 4000)
    const tick = setInterval(() => setLocal((x) => x + 1000), 1000)
    return () => { clearInterval(t); clearInterval(tick) }
  }, [load])
  const act = async (a: string, v?: string | number) => {
    try { await post(`/music/spotify/player/${a}${v !== undefined ? `?v=${v}` : ''}`); setTimeout(load, 350) } catch (e) { toast('error', 'Spotify', (e as Error).message) }
  }
  const progress = s ? Math.min(s.duration, s.progress + (s.playing ? local : 0)) : 0
  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <div className="flex min-w-0 items-center gap-3">
        <Cover src={s?.image} big={big} />
        <div className="min-w-0 flex-1">
          <div className="truncate font-display text-[15px]">{s?.title || (err ? 'Spotify' : 'Nichts wird abgespielt')}</div>
          <div className="truncate text-sm text-muted">{s?.artist || err}</div>
          <button onClick={() => get<Device[]>('/music/spotify/devices').then(setDevices).catch((e) => toast('error', 'Spotify', e.message))}
            className="mt-1 flex items-center gap-1 truncate text-xs text-[var(--color-accent)]"><Speaker className="size-3.5" />{s?.device || 'Gerät wählen'}</button>
        </div>
      </div>
      {s?.title && <Seek pos={progress / 1000} dur={s.duration / 1000} />}
      <Controls playing={!!s?.playing} onPrev={() => act('previous')} onNext={() => act('next')} onToggle={() => act(s?.playing ? 'pause' : 'play')}
        vol={s?.volume ?? null} onVol={(v) => act('volume', v)}
        extra={<button onClick={() => act('shuffle', s?.shuffle ? 0 : 1)} aria-label="Zufallswiedergabe" aria-pressed={s?.shuffle}
          className={cx('grid size-8 place-items-center rounded-full', s?.shuffle ? 'text-[var(--color-accent)]' : 'text-muted')}><Shuffle className="size-4" /></button>} />
      <Modal open={!!devices} onClose={() => setDevices(null)} title="Spotify-Gerät">
        <div className="space-y-1">
          {devices?.length === 0 && <p className="text-sm text-muted">Kein Gerät gefunden. Öffne Spotify auf einem Gerät (Handy, Lautsprecher, PC).</p>}
          {devices?.map((d) => (
            <button key={d.id} onClick={() => { act('device', d.id); setDevices(null) }} className={cx('flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-sm hover:bg-chip', d.active && 'text-[var(--color-accent)]')}>
              <Speaker className="size-4" /><span className="flex-1">{d.name}</span><span className="text-xs text-muted">{d.type}</span>
            </button>
          ))}
        </div>
      </Modal>
    </div>
  )
}

// ---------- shared pieces ----------

function Cover({ src, big }: { src?: string; big: boolean }) {
  const [failed, setFailed] = useState(false)
  useEffect(() => setFailed(false), [src])
  return (
    <div className={cx('grid shrink-0 place-items-center overflow-hidden rounded-xl bg-chip', big ? 'size-24' : 'size-14')} style={{ boxShadow: 'var(--app-tile-edge)' }}>
      {src && !failed ? <img src={src} alt="" className="size-full object-cover" onError={() => setFailed(true)} /> : <Music2 className="size-6 text-muted" />}
    </div>
  )
}

function Seek({ pos, dur, onSeek }: { pos: number; dur: number; onSeek?: (t: number) => void }) {
  return (
    <div className="flex items-center gap-2 text-[11px] tabular-nums text-muted">
      <span>{time(pos)}</span>
      <input type="range" min={0} max={Math.max(1, dur)} value={Math.min(pos, dur)} disabled={!onSeek} aria-label="Position"
        onChange={(e) => onSeek?.(+e.target.value)} className="h-1 flex-1 accent-[var(--color-accent)]" />
      <span>{time(dur)}</span>
    </div>
  )
}

function Controls({ playing, onPrev, onNext, onToggle, vol, onVol, extra }: {
  playing: boolean; onPrev: () => void; onNext: () => void; onToggle: () => void; vol: number | null; onVol: (v: number) => void; extra?: React.ReactNode
}) {
  const [v, setV] = useState(vol ?? 50)
  useEffect(() => { if (vol != null) setV(vol) }, [vol])
  return (
    <div className="flex items-center gap-2">
      <button onClick={onPrev} aria-label="Zurück" className="grid size-10 place-items-center rounded-full hover:bg-chip"><SkipBack className="size-5" /></button>
      <button onClick={onToggle} aria-label={playing ? 'Pause' : 'Abspielen'} className="grid size-12 place-items-center rounded-full bg-[var(--color-accent)] text-white shadow">
        {playing ? <Pause className="size-5" /> : <Play className="ml-0.5 size-5" />}
      </button>
      <button onClick={onNext} aria-label="Weiter" className="grid size-10 place-items-center rounded-full hover:bg-chip"><SkipForward className="size-5" /></button>
      {extra}
      {vol != null && (
        <label className="ml-auto flex min-w-0 items-center gap-1.5">
          <Volume2 className="size-4 shrink-0 text-muted" />
          <input type="range" min={0} max={100} value={v} aria-label="Lautstärke" onChange={(e) => setV(+e.target.value)}
            onPointerUp={() => onVol(v)} onKeyUp={() => onVol(v)} className="h-1 w-20 accent-[var(--color-accent)]" />
        </label>
      )}
    </div>
  )
}

/** Accounts of the signed-in user: Navidrome and Spotify. */
export function MusicAccounts({ onChange }: { onChange?: () => void }) {
  const { st, reload } = useMusicStatus()
  const [tab, setTab] = useState<'navidrome' | 'spotify'>('navidrome')
  const [url, setUrl] = useState('')
  const [user, setUser] = useState('')
  const [pw, setPw] = useState('')
  const [cid, setCid] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => { if (st) { setUrl(st.status.navidrome.url ?? ''); setUser(st.status.navidrome.user ?? ''); setCid(st.status.spotify.clientId ?? '') } }, [st])
  if (!st) return <Spinner />
  const done = () => { reload(); onChange?.() }
  const run = async (f: () => Promise<unknown>) => { setBusy(true); setErr(''); try { await f(); done() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) } }
  const n = st.status.navidrome, sp = st.status.spotify
  return (
    <div className="space-y-4">
      <Tabs value={tab} onChange={setTab} items={[{ id: 'navidrome', label: `Navidrome${n.connected ? ' ✓' : ''}` }, { id: 'spotify', label: `Spotify${sp.connected ? ' ✓' : ''}` }]} />
      {tab === 'navidrome' ? (
        <form className="space-y-3" onSubmit={(e) => { e.preventDefault(); run(() => put('/music/navidrome', { url, user, password: pw }).then(() => setPw(''))) }}>
          <p className="text-sm text-muted">Musik von deinem Navidrome-Server (oder einem anderen Subsonic-Server) läuft direkt auf diesem Gerät – ideal für das Wandtablet mit Lautsprecher.</p>
          <Input label="Adresse" placeholder="http://192.168.1.20:4533" value={url} onChange={(e) => setUrl(e.target.value)} spellCheck={false} />
          <Input label="Benutzer" value={user} onChange={(e) => setUser(e.target.value)} autoComplete="off" />
          <Input label="Passwort" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="off" placeholder={n.connected ? 'gespeichert – leer lassen, um es zu behalten' : ''} />
          <p className="text-xs text-muted">Das Passwort bleibt auf dem Server; an Navidrome geht nur ein Prüfwert (Subsonic-Token). Nur du siehst dieses Konto.</p>
          <ErrorNote>{err}</ErrorNote>
          <div className="flex justify-between gap-2">
            {n.connected ? <Button type="button" variant="ghost" onClick={() => run(() => del('/music/navidrome'))}>Trennen</Button> : <span />}
            <Button variant="primary" loading={busy} disabled={!url || !user || (!pw && !n.connected)}>{n.connected ? 'Speichern' : 'Verbinden'}</Button>
          </div>
        </form>
      ) : (
        <div className="space-y-3 text-sm">
          <p className="text-muted">Steuere, was auf deinen Spotify-Geräten läuft (Handy, Lautsprecher, PC). Spotify erlaubt die Steuerung nur mit <b className="text-[var(--fg)]">Premium</b>.</p>
          <ol className="list-decimal space-y-1 pl-5 text-muted">
            <li>Auf <span className="font-mono">developer.spotify.com/dashboard</span> eine App anlegen („Web API“).</li>
            <li>Als Redirect URI genau diese Adresse eintragen: <code className="break-all rounded bg-chip px-1.5 py-0.5 text-[var(--fg)]">{st.redirect}</code>
              {!st.redirect.startsWith('https://') && <span className="block text-amber-600 dark:text-amber-300">Spotify akzeptiert nur https-Adressen. Öffne aspectraOS dafür über HTTPS (Einstellungen → System → HTTPS).</span>}</li>
            <li>Die Client-ID der App hier eintragen und anmelden.</li>
          </ol>
          <Input label="Client-ID" value={cid} onChange={(e) => setCid(e.target.value)} placeholder="32 Zeichen" spellCheck={false} />
          <ErrorNote>{err}</ErrorNote>
          <div className="flex flex-wrap justify-between gap-2">
            {sp.clientId ? <Button variant="ghost" onClick={() => run(() => del('/music/spotify'))}>Trennen</Button> : <span />}
            <div className="flex gap-2">
              {cid !== (sp.clientId ?? '') && <Button loading={busy} onClick={() => run(() => put('/music/spotify', { clientId: cid }))}>Client-ID speichern</Button>}
              <Button variant="primary" disabled={!sp.clientId || cid !== sp.clientId} onClick={async () => {
                try { const r = await post<{ url: string }>('/music/spotify/login'); location.href = r.url } catch (e) { setErr((e as Error).message) }
              }}>{sp.connected ? `Neu anmelden (${sp.name})` : 'Bei Spotify anmelden'}</Button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

/** Widget settings: which service the widget uses, plus the accounts. */
export function MusicSettings({ source, onSource }: { source?: string; onSource: (v: string) => void }) {
  return (
    <div className="space-y-4">
      <label className="block">
        <span className="mb-1.5 block text-[13px] font-medium text-muted">Quelle</span>
        <select value={source ?? ''} onChange={(e) => onSource(e.target.value)} className="h-11 w-full rounded-xl border border-line bg-chip px-3 text-[15px]">
          <option value="">Automatisch (was verbunden ist)</option><option value="navidrome">Navidrome – hier abspielen</option><option value="spotify">Spotify – fernsteuern</option>
        </select>
      </label>
      <MusicAccounts />
    </div>
  )
}
