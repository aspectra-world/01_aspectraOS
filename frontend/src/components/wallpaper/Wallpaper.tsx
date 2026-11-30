import { useEffect, useRef, useState } from 'react'
import { apiSrc } from '../../lib/api'
import { accentColor, motionAllowed, usePrefs, wallpapers, type Prefs } from '../../lib/prefs'
import './wallpaper.css'

/**
 * The desktop background. Gradients and the vector scenes of the earlier
 * aspectraOS are pure CSS (scenes over a still starfield); animated ones run
 * on a canvas or CSS transforms and pause in background tabs. Blur and dim are
 * applied on top, so every wallpaper can be toned down behind the windows.
 */
export function Wallpaper({ authed }: { authed: boolean }) {
  const prefs = usePrefs()
  let id = prefs.wallpaper
  if (id === 'custom' && (!authed || !prefs.customWallpaper)) id = 'aurora'
  if (id !== 'custom' && !wallpapers.some((w) => w.id === id)) id = 'aurora'
  const tone = id === 'custom' ? 'dark' : wallpapers.find((w) => w.id === id)?.tone ?? 'dark'
  useEffect(() => { document.documentElement.dataset.wpTone = tone }, [tone])
  return (
    <div className="wp-root" aria-hidden="true">
      <div className="wp-layer" style={prefs.blur ? { filter: `blur(${prefs.blur}px)`, transform: 'scale(1.06)' } : undefined}>
        <WallpaperLayer id={id} prefs={prefs} />
      </div>
      {prefs.dim > 0 && <div className="wp-dim" style={{ opacity: prefs.dim / 100 }} />}
    </div>
  )
}

function WallpaperLayer({ id, prefs }: { id: string; prefs: Prefs }) {
  const def = wallpapers.find((w) => w.id === id)
  if (id === 'custom') return <div className="wp-fill wp-custom" style={{ backgroundImage: `url("${apiSrc(`/profile/wallpaper?v=${prefs.customWallpaper}`)}")` }} />
  if (def?.kind === 'scene') return <Scene id={id} />
  if (def?.kind === 'animated') return <Animated id={id} prefs={prefs} />
  return <div className={`wp-fill wp-${id}`} />
}

function Scene({ id }: { id: string }) {
  return (
    <div className={`wp-fill wp-scene-bg wp-scene-bg--${id}`}>
      {id !== 'chart-light' && <Stars still />}
      <div className={`wp-fill wp-scene wp-scene--${id}`} />
    </div>
  )
}

function Stars({ still }: { still: boolean }) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    let destroy: (() => void) | undefined
    let cancelled = false
    // loaded on demand, so the starfield stays out of the start bundle
    import('./starfield').then(({ createStarfield }) => {
      if (cancelled || !ref.current) return
      // toned down: a calm background behind the windows, not a light show
      destroy = createStarfield(ref.current, { parallax: false, shootingStars: !still, still, density: 0.5, intensity: 0.55 }).destroy
    })
    return () => { cancelled = true; destroy?.() }
  }, [still])
  return <canvas ref={ref} className="wp-fill wp-stars" />
}

function Animated({ id, prefs }: { id: string; prefs: Prefs }) {
  const [allowed, visible] = useMotion(prefs)
  // canvases pause themselves in hidden tabs; only the CSS animation needs the visibility flag
  const animate = allowed
  const accent = accentColor(prefs.accent)
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    if (id !== 'waves' && id !== 'constellation') return
    let stop: (() => void) | undefined
    let cancelled = false
    import('./animated').then((m) => {
      if (!cancelled && ref.current) stop = (id === 'waves' ? m.waves : m.constellation)(ref.current, accent, animate)
    })
    return () => { cancelled = true; stop?.() }
  }, [id, accent, animate])

  if (id === 'starfield') return <div className="wp-fill wp-night"><Stars still={!animate} /></div>
  if (id === 'aurora-flow') {
    return (
      <div className={`wp-fill wp-flow${animate && visible ? '' : ' wp-paused'}`} style={{ ['--flow-accent' as string]: accent }}>
        <span /><span /><span /><span />
      </div>
    )
  }
  return <canvas ref={ref} className="wp-fill" />
}

/** [animation allowed by the user switch and the OS setting, tab visible] */
function useMotion(prefs: Prefs): [boolean, boolean] {
  const [allowed, setAllowed] = useState(() => motionAllowed(prefs))
  const [visible, setVisible] = useState(() => !document.hidden)
  useEffect(() => {
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
    const update = () => { setAllowed(motionAllowed(prefs)); setVisible(!document.hidden) }
    update()
    mq.addEventListener('change', update)
    document.addEventListener('visibilitychange', update)
    return () => { mq.removeEventListener('change', update); document.removeEventListener('visibilitychange', update) }
  }, [prefs])
  return [allowed, visible]
}

/** Small still preview of a wallpaper for the settings. */
export function WallpaperThumb({ id, customSrc }: { id: string; customSrc?: string }) {
  if (id === 'custom') return <div className="wp-thumb wp-custom" style={customSrc ? { backgroundImage: `url("${customSrc}")` } : undefined} />
  return <div className={`wp-thumb wp-thumb--${id}`} />
}
