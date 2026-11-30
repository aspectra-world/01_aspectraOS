// Small canvas animations for the animated wallpapers. Each one draws at a
// capped frame rate, stops while the tab is hidden and renders a single still
// frame when motion is not allowed (prefers-reduced-motion or the user's switch).

function rgba(hex: string, a: number) {
  const n = parseInt(hex.slice(1), 16)
  return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${a})`
}

type Draw = (ctx: CanvasRenderingContext2D, w: number, h: number, t: number) => void

function loop(canvas: HTMLCanvasElement, setup: (w: number, h: number) => void, draw: Draw, animate: boolean, fps = 30): () => void {
  const ctx = canvas.getContext('2d')
  if (!ctx) return () => {}
  let w = 0, h = 0, raf = 0, last = 0, t = 0
  const dpr = Math.min(window.devicePixelRatio || 1, 1.5) // soft shapes: no need for full retina
  const resize = () => {
    w = canvas.clientWidth; h = canvas.clientHeight
    canvas.width = Math.round(w * dpr); canvas.height = Math.round(h * dpr)
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    setup(w, h)
    draw(ctx, w, h, t)
  }
  const frame = (now: number) => {
    raf = requestAnimationFrame(frame)
    const dt = now - last
    if (dt < 1000 / fps) return
    last = now
    t += Math.min(dt, 100) / 1000
    draw(ctx, w, h, t)
  }
  const start = () => { if (animate && !raf && !document.hidden) { last = performance.now(); raf = requestAnimationFrame(frame) } }
  const stop = () => { cancelAnimationFrame(raf); raf = 0 }
  const onVis = () => (document.hidden ? stop() : start())
  const ro = new ResizeObserver(resize)
  ro.observe(canvas)
  resize()
  start()
  document.addEventListener('visibilitychange', onVis)
  return () => { stop(); ro.disconnect(); document.removeEventListener('visibilitychange', onVis) }
}

/** Layered sine waves in the accent colour family. */
export function waves(canvas: HTMLCanvasElement, accent: string, animate: boolean) {
  const lines = 6
  return loop(canvas, () => {}, (ctx, w, h, t) => {
    const g = ctx.createLinearGradient(0, 0, 0, h)
    g.addColorStop(0, '#05070f'); g.addColorStop(1, '#0b1024')
    ctx.fillStyle = g
    ctx.fillRect(0, 0, w, h)
    ctx.lineWidth = 1.4
    for (let i = 0; i < lines; i++) {
      const k = i / (lines - 1)
      ctx.beginPath()
      const base = h * (0.42 + k * 0.38)
      const amp = h * (0.05 + 0.04 * Math.sin(i * 1.7))
      for (let x = 0; x <= w; x += 8) {
        const y = base + Math.sin(x * 0.0035 + t * (0.25 + k * 0.15) + i) * amp + Math.sin(x * 0.009 - t * 0.4 + i * 2) * amp * 0.35
        if (x === 0) ctx.moveTo(x, y)
        else ctx.lineTo(x, y)
      }
      ctx.strokeStyle = i % 2 ? rgba(accent, 0.7 - k * 0.4) : `rgba(56, 189, 248, ${0.55 - k * 0.35})`
      ctx.stroke()
    }
  }, animate)
}

/** Slowly drifting stars connected to their near neighbours. */
export function constellation(canvas: HTMLCanvasElement, accent: string, animate: boolean) {
  type P = { x: number; y: number; vx: number; vy: number; r: number }
  let pts: P[] = []
  let seed = 7
  const rnd = () => ((seed = (seed * 16807) % 2147483647) / 2147483647)
  return loop(canvas, (w, h) => {
    seed = 7
    const n = Math.min(55, Math.round((w * h) / 30000))
    pts = Array.from({ length: n }, () => ({ x: rnd() * w, y: rnd() * h, vx: (rnd() - 0.5) * 6, vy: (rnd() - 0.5) * 6, r: 0.5 + rnd() * 1.0 }))
  }, (ctx, w, h) => {
    ctx.fillStyle = '#04060d'
    ctx.fillRect(0, 0, w, h)
    const max = Math.min(160, Math.max(w, h) / 7)
    for (const p of pts) {
      p.x += p.vx / 30; p.y += p.vy / 30
      if (p.x < 0 || p.x > w) p.vx *= -1
      if (p.y < 0 || p.y > h) p.vy *= -1
    }
    ctx.lineWidth = 0.7
    for (let i = 0; i < pts.length; i++) {
      for (let j = i + 1; j < pts.length; j++) {
        const dx = pts[i].x - pts[j].x, dy = pts[i].y - pts[j].y
        const d = Math.hypot(dx, dy)
        if (d < max) {
          ctx.globalAlpha = (1 - d / max) * 0.22
          ctx.strokeStyle = accent
          ctx.beginPath(); ctx.moveTo(pts[i].x, pts[i].y); ctx.lineTo(pts[j].x, pts[j].y); ctx.stroke()
        }
      }
    }
    ctx.globalAlpha = 0.6
    ctx.fillStyle = '#e6e9ff'
    for (const p of pts) { ctx.beginPath(); ctx.arc(p.x, p.y, p.r, 0, Math.PI * 2); ctx.fill() }
    ctx.globalAlpha = 1
  }, animate)
}
