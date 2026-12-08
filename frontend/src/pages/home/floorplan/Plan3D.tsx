// The 3D scene of the floor plan (three.js). Rooms are floors with walls, the
// furniture comes from furniture.ts, devices are glowing dots you can tap.
// In edit mode furniture and devices can be dragged across the floor; a room
// moves once it is selected (so one finger on the floor still turns the view).
import { useEffect, useRef } from 'react'
import * as THREE from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { buildFurniture, GEO, mat, shade } from './furniture'
import { FLOORS, type Floorplan, type Sel, snap } from './types'

export type DeviceLook = { name: string; color: string; on: boolean; glow: boolean; off: boolean }

type Props = {
  plan: Floorplan
  level: number
  editing?: boolean
  sel?: Sel
  onSelect?: (s: Sel) => void
  onMove?: (s: NonNullable<Sel>, x: number, z: number) => void
  look?: (entity: string) => DeviceLook | null
  onDevice?: (entity: string) => void
  walls?: 'high' | 'low'
  view?: 'top' | '3d'
  viewKey?: number
  labels?: boolean
  className?: string
}

const WALL = 0.1
const HIDDEN = new THREE.MeshBasicMaterial({ visible: false })
const ACCENT = '#4e9bd6'

const PLANE = new THREE.PlaneGeometry(1, 1)
const labelMats = new Map<THREE.Texture, THREE.MeshBasicMaterial>()
const spriteMats = new Map<THREE.Texture, THREE.SpriteMaterial>()
const labelMat = (t: THREE.Texture) => labelMats.get(t) ?? labelMats.set(t, new THREE.MeshBasicMaterial({ map: t, transparent: true, depthWrite: false })).get(t)!
const spriteMat = (t: THREE.Texture) => spriteMats.get(t) ?? spriteMats.set(t, new THREE.SpriteMaterial({ map: t, depthTest: false, transparent: true })).get(t)!
const textures = new Map<string, THREE.CanvasTexture>()
function textTexture(text: string, color: string, bg = '') {
  const key = `${text}|${color}|${bg}`
  let t = textures.get(key)
  if (t) return t
  const c = document.createElement('canvas')
  const ctx = c.getContext('2d')!
  const font = '600 44px "Space Grotesk", "Manrope", system-ui, sans-serif'
  ctx.font = font
  const w = Math.ceil(ctx.measureText(text).width) + 40
  c.width = Math.max(64, w); c.height = 72
  ctx.font = font
  if (bg) { ctx.fillStyle = bg; ctx.beginPath(); ctx.roundRect(0, 0, c.width, c.height, 36); ctx.fill() }
  ctx.fillStyle = color
  ctx.textBaseline = 'middle'; ctx.textAlign = 'center'
  ctx.fillText(text, c.width / 2, c.height / 2 + 2)
  t = new THREE.CanvasTexture(c)
  t.colorSpace = THREE.SRGBColorSpace
  t.anisotropy = 4
  if (textures.size > 300) { textures.clear(); labelMats.clear(); spriteMats.clear() }
  textures.set(key, t)
  return t
}

function bounds(plan: Floorplan, level: number) {
  const b = new THREE.Box2()
  for (const r of plan.rooms) if (r.level === level) { b.expandByPoint(new THREE.Vector2(r.x, r.z)); b.expandByPoint(new THREE.Vector2(r.x + r.w, r.z + r.d)) }
  for (const it of plan.items) if (it.level === level) b.expandByPoint(new THREE.Vector2(it.x, it.z))
  if (b.isEmpty()) b.set(new THREE.Vector2(-4, -3), new THREE.Vector2(4, 3))
  const c = b.getCenter(new THREE.Vector2()), s = b.getSize(new THREE.Vector2())
  return { cx: c.x, cz: c.y, size: Math.max(s.x, s.y, 4) }
}

type Stage = {
  renderer: THREE.WebGLRenderer; scene: THREE.Scene; camera: THREE.PerspectiveCamera; controls: OrbitControls
  world: THREE.Group; devs: THREE.Group; helper: THREE.Box3Helper; grid: THREE.GridHelper; sun: THREE.DirectionalLight
  render: () => void; byKey: Map<string, THREE.Object3D>; lamps: THREE.PointLight[]
}

export function Plan3D(p: Props) {
  const host = useRef<HTMLDivElement>(null)
  const st = useRef<Stage | null>(null)
  const props = useRef(p)
  props.current = p

  // set up once
  useEffect(() => {
    const el = host.current!
    const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'low-power' })
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2))
    renderer.shadowMap.enabled = true
    renderer.shadowMap.type = THREE.PCFSoftShadowMap
    renderer.toneMapping = THREE.ACESFilmicToneMapping
    renderer.toneMappingExposure = 1.05
    el.appendChild(renderer.domElement)
    renderer.domElement.style.touchAction = 'none'
    const scene = new THREE.Scene()
    const camera = new THREE.PerspectiveCamera(42, 1, 0.05, 400)
    const controls = new OrbitControls(camera, renderer.domElement)
    controls.maxPolarAngle = Math.PI * 0.47
    controls.minDistance = 1.5
    controls.maxDistance = 120
    controls.screenSpacePanning = false
    controls.touches = { ONE: THREE.TOUCH.ROTATE, TWO: THREE.TOUCH.DOLLY_PAN }
    scene.add(new THREE.HemisphereLight('#f4f1ea', '#5d6470', 1.6))
    const sun = new THREE.DirectionalLight('#fff6e8', 1.9)
    sun.castShadow = true
    sun.shadow.mapSize.set(2048, 2048)
    sun.shadow.bias = -0.0005
    sun.shadow.normalBias = 0.02
    scene.add(sun, sun.target)
    const world = new THREE.Group(), devs = new THREE.Group()
    scene.add(world, devs)
    const helper = new THREE.Box3Helper(new THREE.Box3(), new THREE.Color(ACCENT))
    helper.visible = false
    scene.add(helper)
    const grid = new THREE.GridHelper(40, 40, '#8a8f98', '#8a8f98')
    ;(grid.material as THREE.Material).transparent = true
    ;(grid.material as THREE.Material).opacity = 0.18
    grid.position.y = 0.003
    grid.visible = false
    scene.add(grid)
    let pending = false
    const render = () => {
      if (pending) return
      pending = true
      requestAnimationFrame(() => { pending = false; renderer.render(scene, camera) })
    }
    controls.addEventListener('change', render)
    const s: Stage = { renderer, scene, camera, controls, world, devs, helper, grid, sun, render, byKey: new Map(), lamps: [] }
    st.current = s
    const ro = new ResizeObserver(() => {
      const w = el.clientWidth, h = el.clientHeight
      if (!w || !h) return
      renderer.setSize(w, h)
      camera.aspect = w / h
      camera.updateProjectionMatrix()
      render()
    })
    ro.observe(el)

    // picking & dragging
    const ray = new THREE.Raycaster()
    const floor = new THREE.Plane(new THREE.Vector3(0, 1, 0), 0)
    const ndc = (e: PointerEvent) => {
      const r = renderer.domElement.getBoundingClientRect()
      return new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1)
    }
    const pick = (e: PointerEvent) => {
      ray.setFromCamera(ndc(e), camera)
      const hits = ray.intersectObjects([...devs.children, ...world.children], true)
      for (const h of hits) {
        let o: THREE.Object3D | null = h.object
        while (o && !o.userData.sel) o = o.parent
        if (o) return { obj: o, sel: o.userData.sel as NonNullable<Sel>, point: h.point }
      }
      return null
    }
    let drag: { obj: THREE.Object3D; sel: NonNullable<Sel>; off: THREE.Vector3; moved: boolean } | null = null
    let down: { x: number; y: number; hit: ReturnType<typeof pick> } | null = null
    const onDown = (e: PointerEvent) => {
      if (e.button !== 0) return
      const hit = pick(e)
      down = { x: e.clientX, y: e.clientY, hit }
      const P = props.current
      if (!P.editing || !hit) return
      const isSel = P.sel && P.sel.type === hit.sel.type && P.sel.id === hit.sel.id
      if (hit.sel.type === 'room' && !isSel) return
      const at = ray.ray.intersectPlane(floor, new THREE.Vector3())
      if (!at) return
      drag = { obj: hit.obj, sel: hit.sel, off: hit.obj.position.clone().sub(at), moved: false }
      controls.enabled = false
      renderer.domElement.setPointerCapture(e.pointerId)
      if (!isSel) P.onSelect?.(hit.sel)
    }
    const onMoveP = (e: PointerEvent) => {
      if (!drag) {
        if (e.pointerType === 'mouse') {
          const hit = pick(e)
          const P = props.current
          renderer.domElement.style.cursor = hit && (P.editing || hit.sel.type === 'device') ? 'pointer' : ''
        }
        return
      }
      ray.setFromCamera(ndc(e), camera)
      const at = ray.ray.intersectPlane(floor, new THREE.Vector3())
      if (!at) return
      const step = drag.sel.type === 'room' ? 0.1 : 0.05
      drag.obj.position.x = snap(at.x + drag.off.x, step)
      drag.obj.position.z = snap(at.z + drag.off.z, step)
      drag.moved = true
      if (s.helper.visible) { s.helper.box.setFromObject(drag.obj); }
      render()
    }
    const onUp = (e: PointerEvent) => {
      const P = props.current
      if (drag) {
        controls.enabled = true
        if (drag.moved) {
          const o = drag.obj
          P.onMove?.(drag.sel, +o.position.x.toFixed(3), +o.position.z.toFixed(3))
          drag = null; down = null
          return
        }
        drag = null
      }
      if (!down) return
      const tap = Math.hypot(e.clientX - down.x, e.clientY - down.y) < 7
      const hit = down.hit
      down = null
      if (!tap) return
      if (P.editing) P.onSelect?.(hit ? hit.sel : null)
      else if (hit?.sel.type === 'device') P.onDevice?.(hit.sel.id)
    }
    const c = renderer.domElement
    c.addEventListener('pointerdown', onDown)
    c.addEventListener('pointermove', onMoveP)
    c.addEventListener('pointerup', onUp)
    c.addEventListener('pointercancel', () => { drag = null; down = null; controls.enabled = true })
    return () => {
      ro.disconnect()
      controls.dispose()
      renderer.dispose()
      c.remove()
      st.current = null
    }
  }, [])

  // rooms and furniture
  const { plan, level, walls = 'high', editing, labels = true } = p
  useEffect(() => {
    const s = st.current!
    s.world.clear()
    s.byKey.clear()
    const wh = walls === 'low' ? 0.9 : plan.wallHeight
    for (const r of plan.rooms) {
      if (r.level !== level) continue
      const g = new THREE.Group()
      g.position.set(r.x, 0, r.z)
      g.userData.sel = { type: 'room', id: r.id }
      const fl = new THREE.Mesh(GEO.BOX, mat(FLOORS[r.floor]?.color ?? FLOORS.wood.color, { rough: r.floor === 'tiles' ? 0.4 : 0.85 }))
      fl.scale.set(r.w, 0.04, r.d)
      fl.position.set(r.w / 2, -0.02, r.d / 2)
      fl.receiveShadow = true
      g.add(fl)
      const wm = mat(r.color)
      const top = mat(shade(r.color, 0.8))
      const wall = (sx: number, sz: number, x: number, z: number) => {
        const m = new THREE.Mesh(GEO.BOX, [wm, wm, top, wm, wm, wm])
        m.scale.set(sx, wh, sz)
        m.position.set(x, wh / 2, z)
        m.castShadow = true; m.receiveShadow = true
        g.add(m)
      }
      wall(r.w, WALL, r.w / 2, WALL / 2)
      wall(r.w, WALL, r.w / 2, r.d - WALL / 2)
      wall(WALL, r.d - 2 * WALL, WALL / 2, r.d / 2)
      wall(WALL, r.d - 2 * WALL, r.w - WALL / 2, r.d / 2)
      if (labels && r.name) {
        const t = textTexture(r.name, '#ffffff', 'rgba(20,22,26,0.55)')
        const img = t.image as HTMLCanvasElement
        const hgt = Math.min(0.42, r.d * 0.16)
        const lbl = new THREE.Mesh(PLANE, labelMat(t))
        lbl.scale.set(hgt * (img.width / img.height), hgt, 1)
        lbl.rotation.x = -Math.PI / 2
        lbl.position.set(r.w / 2, 0.012, r.d / 2)
        lbl.renderOrder = 2
        g.add(lbl)
      }
      s.world.add(g)
      s.byKey.set('room:' + r.id, g)
    }
    for (const it of plan.items) {
      if (it.level !== level) continue
      const g = buildFurniture(it.kind, it.w, it.d, it.h, it.color)
      g.position.set(it.x, 0, it.z)
      g.rotation.y = -THREE.MathUtils.degToRad(it.rot)
      g.userData.sel = { type: 'item', id: it.id }
      s.world.add(g)
      s.byKey.set('item:' + it.id, g)
    }
    const b = bounds(plan, level)
    const span = b.size + 6
    s.sun.position.set(b.cx + span * 0.35, span * 0.9, b.cz + span * 0.55)
    s.sun.target.position.set(b.cx, 0, b.cz)
    const sc = s.sun.shadow.camera
    sc.left = -span; sc.right = span; sc.top = span; sc.bottom = -span; sc.near = 0.5; sc.far = span * 3
    sc.updateProjectionMatrix()
    s.grid.position.set(Math.round(b.cx), 0.003, Math.round(b.cz))
    s.render()
  }, [plan, level, walls, labels])

  // devices (rebuilt when their state changes)
  const lookKey = plan.devices.filter((d) => d.level === level).map((d) => { const l = p.look?.(d.entity); return `${d.entity}:${d.x},${d.y},${d.z}:${l ? `${l.color}${l.on}${l.off}${l.name}` : '-'}` }).join('|')
  useEffect(() => {
    const s = st.current!
    s.devs.clear()
    for (const l of s.lamps) l.dispose()
    s.lamps = []
    for (const d of plan.devices) {
      if (d.level !== level) continue
      const l = props.current.look?.(d.entity)
      const g = new THREE.Group()
      g.position.set(d.x, 0, d.z)
      g.userData.sel = { type: 'device', id: d.entity }
      const color = !l || l.off ? '#6b6f77' : l.on ? l.color : '#9aa0a8'
      const dot = new THREE.Mesh(GEO.SPHERE, mat(color, l?.on ? { emissive: l.glow ? color : shade(color, 0.5), rough: 0.3 } : { rough: 0.4 }))
      dot.scale.setScalar(0.2)
      dot.position.y = d.y
      g.add(dot)
      const ring = new THREE.Mesh(GEO.TORUS, mat(l?.on ? '#ffffff' : '#2b2d31'))
      ring.scale.set(0.26, 0.26, 0.6)
      ring.rotation.x = Math.PI / 2
      ring.position.y = d.y
      g.add(ring)
      if (d.y > 0.25) {
        const pole = new THREE.Mesh(GEO.CYL, mat('#8a8f98', { opacity: 0.5 }))
        pole.scale.set(0.012, d.y - 0.1, 0.012)
        pole.position.y = (d.y - 0.1) / 2
        g.add(pole)
      }
      const hit = new THREE.Mesh(GEO.SPHERE, HIDDEN)
      hit.scale.setScalar(0.6)
      hit.position.y = d.y
      g.add(hit)
      if (l?.name && labels) {
        const t = textTexture(l.name, '#ffffff', l.on ? 'rgba(78,155,214,0.9)' : 'rgba(20,22,26,0.72)')
        const img = t.image as HTMLCanvasElement
        const sp = new THREE.Sprite(spriteMat(t))
        sp.scale.set(0.3 * (img.width / img.height), 0.3, 1)
        sp.position.y = d.y + 0.32
        sp.renderOrder = 5
        g.add(sp)
      }
      if (l?.on && l.glow && s.lamps.length < 10) {
        const pl = new THREE.PointLight(color, 2.2, 4.5, 1.4)
        pl.position.y = d.y
        g.add(pl)
        s.lamps.push(pl)
      }
      s.devs.add(g)
      s.byKey.set('device:' + d.entity, g)
    }
    s.render()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lookKey, level, labels])

  // selection box and grid
  const selKey = p.sel ? `${p.sel.type}:${p.sel.id}` : ''
  useEffect(() => {
    const s = st.current!
    const o = selKey ? s.byKey.get(selKey) : undefined
    s.helper.visible = !!o && !!editing
    if (o) s.helper.box.setFromObject(o)
    s.grid.visible = !!editing
    s.render()
  }, [selKey, editing, plan, lookKey])

  // camera: fit on first load, when the level changes or a view is asked for
  const { view = '3d', viewKey = 0 } = p
  useEffect(() => {
    const s = st.current!
    const fit = () => {
      const b = bounds(props.current.plan, level)
      const el = s.renderer.domElement
      const aspect = el.clientWidth && el.clientHeight ? el.clientWidth / el.clientHeight : 1.5
      const half = THREE.MathUtils.degToRad(s.camera.fov / 2)
      // distance so the plan (plus a margin) fits both ways
      const d = ((b.size * 0.62 + 0.8) / Math.tan(half)) / Math.min(1, aspect) + 1
      s.controls.target.set(b.cx, 0, b.cz)
      const dir = view === 'top' ? new THREE.Vector3(0, 1, 0.002) : new THREE.Vector3(0.38, 0.78, 0.62)
      s.camera.position.copy(dir.normalize().multiplyScalar(d)).add(new THREE.Vector3(b.cx, 0, b.cz))
      s.controls.update()
      s.render()
    }
    fit()
    // the first fit can run before the canvas has its size
    const t = setTimeout(fit, 120)
    return () => clearTimeout(t)
  }, [level, view, viewKey])

  return <div ref={host} className={p.className ?? 'h-full w-full'} />
}
