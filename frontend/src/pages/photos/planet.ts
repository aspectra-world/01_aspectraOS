// Light on the globe: sun and night side, sea, clouds, city lights and the thin
// blue air around it. Drawn over the satellite picture, so that one stays as
// sharp as it is; fades away on the way down to the map.
import type { CustomLayerInterface, Map as GlMap } from 'maplibre-gl'
import clouds from './planet/clouds.webp'
import night from './planet/night.webp'
import sea from './planet/sea.webp'

// fetched once and kept (compressed) for the next time the globe is opened
let blobs: Promise<Blob[]> | null = null
export const pictures = () => (blobs ??= Promise.all([sea, night, clouds].map(async (u) => {
  const r = await fetch(u)
  if (!r.ok) throw new Error(String(r.status))
  return r.blob()
})).catch((e) => { blobs = null; throw e }))

const VERT = `#version 300 es
in vec2 p; uniform vec3 dx, dy, d0; out vec3 ray;
void main() { ray = dx * p.x + dy * p.y + d0; gl_Position = vec4(p, 0., 1.); }`

const FRAG = `#version 300 es
precision highp float;
in vec3 ray; out vec4 o;
uniform vec3 eye, sun; uniform float fade, cloudFade, drift; uniform int pass;
uniform sampler2D sea, night, clouds;
const float PI = 3.14159265;

// where a point of the sphere lies on the picture; the slopes skip the seam at the date line
float look(sampler2D t, vec3 n, float turn) {
  vec2 a = vec2(atan(n.x, n.z) / (2. * PI) + .5 + turn, .5 - asin(clamp(n.y, -1., 1.)) / PI);
  float b = fract(a.x + .5);
  vec2 x = dFdx(a), y = dFdy(a);
  float bx = dFdx(b), by = dFdy(b);
  if (abs(bx) < abs(x.x)) x.x = bx;
  if (abs(by) < abs(y.x)) y.x = by;
  return textureGrad(t, a, x, y).r;
}

void main() {
  vec3 d = normalize(ray);
  float along = -dot(eye, d);
  vec3 nearest = eye + d * along;
  float h = length(nearest), px = max(fwidth(h), 1e-5);
  vec3 rim = nearest / h;
  float rimSun = smoothstep(-.45, .65, dot(rim, sun));
  vec3 air = mix(vec3(.10, .26, .70), vec3(.42, .70, 1.), rimSun);

  bool ground = along > 0. && h < 1.;
  if (pass == 0 && !ground) discard;

  // the air outside the edge
  float out1 = max(h - 1., 0.);
  float glow = (exp(-out1 / .009) * .8 + exp(-out1 / .045) * .24) * (.05 + .95 * rimSun) * step(0., along);
  vec4 halo = vec4(air * glow, glow) * fade;
  if (!ground) { o = halo; return; }

  vec3 n = normalize(eye + d * (along - sqrt(max(0., 1. - h * h))));
  float l = dot(n, sun), facing = max(dot(n, -d), 0.);
  float day = smoothstep(-.14, .34, l);
  float dusk = smoothstep(-.12, .06, l) * (1. - smoothstep(.06, .42, l));
  vec3 warm = mix(vec3(1.), vec3(1.12, .84, .66), dusk * .75);
  float bright = day * (.80 + .30 * max(l, 0.));

  if (pass == 0) { // what the light does to the picture below
    vec3 side = normalize(sun - n * l);
    float shade = look(clouds, normalize(n + side * .008), drift) * cloudFade;
    vec3 k = mix(vec3(.045, .058, .105), vec3(1.34, 1.30, 1.36) * warm, bright) * (1. - .5 * shade * day);
    o = vec4(mix(vec3(1.), k, fade) * .5, 1.);
    return;
  }

  float s = look(sea, n, 0.), water = smoothstep(.02, .28, s), shallow = clamp((s - .3) / .7, 0., 1.);
  vec3 blue = mix(vec3(.010, .047, .125), vec3(.045, .185, .330), shallow * shallow);
  vec4 c = vec4(blue * mix(vec3(.05, .06, .10), warm * 1.1, bright), 1.) * water * .94;
  float glint = max(dot(n, normalize(sun - d)), 0.);
  c.rgb += vec3(1., .93, .82) * (pow(glint, 90.) * .30 + pow(glint, 14.) * .07) * water * day;

  float cl = pow(look(clouds, n, drift), .72) * cloudFade * .97;
  float lights = look(night, n, 0.) * (1. - smoothstep(-.16, .10, l)) * (1. - .75 * cl);
  c.rgb += vec3(1., .74, .42) * lights * 1.5;
  vec3 white = mix(vec3(.022, .028, .05), mix(vec3(.93, .96, 1.), vec3(1., .80, .64), dusk * .7), day * (.74 + .34 * max(l, 0.)));
  c = vec4(white * cl, cl) + c * (1. - cl);

  float haze = pow(1. - facing, 3.) * .85 * (.04 + .96 * day) + .035 * day;
  c = vec4(air * haze, haze * .8) + c * (1. - haze * .8);
  float edge = smoothstep(1. - px * 2.5, 1. - px * .5, h);
  o = mix(c * fade, halo, edge * fade);
}`

const ramp = (a: number, b: number, x: number) => { const t = Math.min(1, Math.max(0, (x - a) / (b - a))); return t * t * (3 - 2 * t) }
type V3 = [number, number, number]
const norm = (v: V3): V3 => { const l = Math.hypot(...v); return [v[0] / l, v[1] / l, v[2] / l] }

/** Inverse of a 4×4 matrix (column by column). */
function invert(m: ArrayLike<number>): number[] {
  const a = Array.from({ length: 4 }, (_, r) => [0, 1, 2, 3].map((c) => m[c * 4 + r]).concat([0, 1, 2, 3].map((c) => (c === r ? 1 : 0))))
  for (let i = 0; i < 4; i++) {
    let p = i
    for (let r = i + 1; r < 4; r++) if (Math.abs(a[r][i]) > Math.abs(a[p][i])) p = r
    ;[a[i], a[p]] = [a[p], a[i]]
    const k = a[i][i]
    a[i] = a[i].map((v) => v / k)
    for (let r = 0; r < 4; r++) if (r !== i) { const f = a[r][i]; a[r] = a[r].map((v, c) => v - f * a[i][c]) }
  }
  return Array.from({ length: 16 }, (_, i) => a[i % 4][4 + (i >> 2)])
}

export type Planet = CustomLayerInterface & {
  /** Resolves once all pictures are there. */
  ready: Promise<unknown>
  /** Where the camera is, in planet radii from the centre. */
  eye: V3
}

export function planet(moving: boolean): Planet {
  const ready = pictures().then((bs) => Promise.all(bs.map((b) => createImageBitmap(b)))) // decoded beside the page, so nothing stutters
  let prog: WebGLProgram | null = null, quad: WebGLBuffer | null = null, vao: WebGLVertexArrayObject | null = null
  let tex: WebGLTexture[] = [], at: Record<string, WebGLUniformLocation | null> = {}, map: GlMap, gone = false
  let drift = 0, last = 0
  const self: Planet = {
    id: 'planet', type: 'custom', renderingMode: '2d', ready, eye: [0, 0, 4],
    onAdd(m, gl) {
      map = m
      const make = (type: number, src: string) => { const s = gl.createShader(type)!; gl.shaderSource(s, src); gl.compileShader(s); return s }
      const p = gl.createProgram()!
      for (const s of [make(gl.VERTEX_SHADER, VERT), make(gl.FRAGMENT_SHADER, FRAG)]) gl.attachShader(p, s)
      gl.bindAttribLocation(p, 0, 'p')
      gl.linkProgram(p)
      if (!gl.getProgramParameter(p, gl.LINK_STATUS)) { console.warn('planet:', gl.getProgramInfoLog(p), ...gl.getAttachedShaders(p)!.map((s) => gl.getShaderInfoLog(s))); return }
      for (const u of ['dx', 'dy', 'd0', 'eye', 'sun', 'fade', 'cloudFade', 'drift', 'pass', 'sea', 'night', 'clouds']) at[u] = gl.getUniformLocation(p, u)
      vao = gl.createVertexArray(); quad = gl.createBuffer()
      gl.bindVertexArray(vao)
      gl.bindBuffer(gl.ARRAY_BUFFER, quad)
      gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW)
      gl.enableVertexAttribArray(0)
      gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0)
      gl.bindVertexArray(null)
      ready.then((is) => {
        if (gone) { is.forEach((i) => i.close()); return }
        const soft = gl.getExtension('EXT_texture_filter_anisotropic')
        tex = is.map((i) => {
          const t = gl.createTexture()!
          gl.bindTexture(gl.TEXTURE_2D, t)
          gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, false)
          gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false)
          gl.texImage2D(gl.TEXTURE_2D, 0, gl.R8, gl.RED, gl.UNSIGNED_BYTE, i)
          gl.generateMipmap(gl.TEXTURE_2D)
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR)
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT)
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
          if (soft) gl.texParameterf(gl.TEXTURE_2D, soft.TEXTURE_MAX_ANISOTROPY_EXT, 4)
          i.close()
          return t
        })
        gl.bindTexture(gl.TEXTURE_2D, null)
        prog = p
        m.triggerRepaint()
      }, () => undefined)
    },
    render(gl, args) {
      const v = invert(args.defaultProjectionData.mainMatrix)
      const e: V3 = [v[8] / v[11], v[9] / v[11], v[10] / v[11]] // the point all rays come from
      self.eye = e
      const zoom = map.getZoom(), fade = 1 - ramp(3.4, 5.4, zoom)
      if (!prog || fade <= 0 || !vao) return
      const now = performance.now()
      if (moving) drift = (drift - Math.min(60, now - last) * 2.2e-7) % 1
      last = now
      const row = (c: number): V3 => [0, 1, 2].map((i) => v[c * 4 + i] - e[i] * v[c * 4 + 3]) as V3
      let dx = row(0), dy = row(1), d0 = row(3)
      if (d0[0] * e[0] + d0[1] * e[1] + d0[2] * e[2] > 0) { const neg = (x: V3) => x.map((q) => -q) as V3; dx = neg(dx); dy = neg(dy); d0 = neg(d0) }
      const X = norm(dx), Y = norm(dy), E = norm(e)
      // the sun stands over the viewer's left shoulder: what one looks at lies in daylight
      const sun = norm([0, 1, 2].map((i) => X[i] * -0.62 + Y[i] * 0.42 + E[i] * 0.66) as V3)
      gl.useProgram(prog)
      gl.bindVertexArray(vao)
      gl.disable(gl.DEPTH_TEST); gl.disable(gl.STENCIL_TEST); gl.disable(gl.CULL_FACE); gl.enable(gl.BLEND)
      gl.uniform3fv(at.dx, dx); gl.uniform3fv(at.dy, dy); gl.uniform3fv(at.d0, d0); gl.uniform3fv(at.eye, e); gl.uniform3fv(at.sun, sun)
      gl.uniform1f(at.fade, fade); gl.uniform1f(at.cloudFade, 1 - ramp(2.4, 4, zoom)); gl.uniform1f(at.drift, drift)
      ;['sea', 'night', 'clouds'].forEach((n, i) => { gl.activeTexture(gl.TEXTURE0 + i); gl.bindTexture(gl.TEXTURE_2D, tex[i]); gl.uniform1i(at[n], i) })
      gl.uniform1i(at.pass, 0)
      gl.blendFuncSeparate(gl.DST_COLOR, gl.SRC_COLOR, gl.ZERO, gl.ONE)
      gl.drawArrays(gl.TRIANGLES, 0, 3)
      gl.uniform1i(at.pass, 1)
      gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
      gl.drawArrays(gl.TRIANGLES, 0, 3)
      gl.bindVertexArray(null)
    },
    onRemove(_, gl) {
      gone = true
      tex.forEach((t) => gl.deleteTexture(t))
      gl.deleteBuffer(quad); gl.deleteVertexArray(vao); gl.deleteProgram(prog)
      prog = null
    },
  }
  return self
}
