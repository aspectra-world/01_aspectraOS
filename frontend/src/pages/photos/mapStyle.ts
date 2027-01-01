// How the globe looks: a satellite picture of the planet from afar that turns
// into a quiet dark street map, down to single buildings, on the way in.
import type { ExpressionSpecification, LayerSpecification, StyleSpecification } from 'maplibre-gl'
import { LANG } from '../../lib/i18n'

const LAND = '#1b2027', WATER = '#0b2240', GREEN = '#1c2b25', TOWN = '#20262e', LINE = '#39424e', HALO = 'rgba(8,11,16,0.85)'

const name: ExpressionSpecification = ['coalesce', ['get', LANG === 'de' ? 'name:de' : 'name:en'], ['get', 'name:latin'], ['get', 'name']]
const z = (...stops: number[]): ExpressionSpecification => ['interpolate', ['exponential', 1.5], ['zoom'], ...stops] as unknown as ExpressionSpecification

type L = Omit<Extract<LayerSpecification, { source: string }>, 'source'> & { type: string }

function label(id: string, layer: string, classes: string[], minzoom: number, maxzoom: number, size: ExpressionSpecification, color = '#eef2f7', bold = false): L {
  return {
    id, type: 'symbol', 'source-layer': layer, minzoom, maxzoom, filter: ['match', ['get', 'class'], classes, true, false],
    layout: { 'text-field': name, 'text-font': [bold ? 'Noto Sans Bold' : 'Noto Sans Regular'], 'text-size': size, 'text-max-width': 8, 'text-padding': 6, 'symbol-sort-key': ['coalesce', ['get', 'rank'], 99] },
    paint: { 'text-color': color, 'text-halo-color': HALO, 'text-halo-width': 1.3, 'text-halo-blur': 0.4 },
  } as L
}

function road(id: string, classes: string[], minzoom: number, color: string, width: ExpressionSpecification): L {
  return {
    id, type: 'line', 'source-layer': 'transportation', minzoom, filter: ['match', ['get', 'class'], classes, true, false],
    layout: { 'line-cap': 'round', 'line-join': 'round' }, paint: { 'line-color': color, 'line-width': width, 'line-opacity': ['case', ['==', ['get', 'brunnel'], 'tunnel'], 0.4, 1] },
  } as L
}

const under: L[] = [
  { id: 'cover', type: 'fill', 'source-layer': 'landcover', minzoom: 5, filter: ['match', ['get', 'class'], ['wood', 'grass', 'farmland', 'wetland'], true, false], paint: { 'fill-color': GREEN, 'fill-opacity': ['match', ['get', 'class'], 'wood', 0.9, 'farmland', 0.25, 0.6] } } as L,
  { id: 'town', type: 'fill', 'source-layer': 'landuse', minzoom: 5, filter: ['match', ['get', 'class'], ['residential', 'commercial', 'industrial', 'retail', 'school', 'hospital'], true, false], paint: { 'fill-color': TOWN } } as L,
  { id: 'park', type: 'fill', 'source-layer': 'park', minzoom: 7, paint: { 'fill-color': GREEN, 'fill-opacity': 0.7 } } as L,
  { id: 'water', type: 'fill', 'source-layer': 'water', minzoom: 5, paint: { 'fill-color': WATER } } as L,
  { id: 'river', type: 'line', 'source-layer': 'waterway', minzoom: 8, paint: { 'line-color': WATER, 'line-width': z(8, 0.8, 14, 2, 20, 8) } } as L,
]

const over: L[] = [
  // the sea of the satellite picture is almost black: painted over, so its blue stays the same from space to the coast
  { id: 'sea', type: 'fill', 'source-layer': 'water', minzoom: 3, maxzoom: 9, paint: { 'fill-color': WATER, 'fill-opacity': ['interpolate', ['linear'], ['zoom'], 3.4, 0, 4.8, 0.94] } } as L,
  { id: 'airfield', type: 'line', 'source-layer': 'aeroway', minzoom: 10, filter: ['==', ['geometry-type'], 'LineString'], paint: { 'line-color': LINE, 'line-width': z(10, 1, 14, 8, 18, 60) } } as L,
  road('path', ['path', 'track'], 14, '#343c47', z(14, 0.6, 20, 5)),
  road('service', ['service'], 14, '#2f3742', z(14, 0.8, 20, 14)),
  road('minor', ['minor', 'busway'], 12, '#38414d', z(12, 0.5, 14, 2, 20, 26)),
  road('rail', ['rail', 'transit'], 11, '#4a5361', z(11, 0.4, 20, 3)),
  road('mid', ['secondary', 'tertiary'], 9, '#465160', z(9, 0.5, 14, 3.5, 20, 34)),
  road('main', ['primary', 'trunk'], 7, '#5b6777', z(7, 0.5, 14, 4.5, 20, 40)),
  road('motorway', ['motorway'], 6, '#8a7a58', z(6, 0.6, 14, 5.5, 20, 44)),
  { id: 'state', type: 'line', 'source-layer': 'boundary', minzoom: 5, filter: ['all', ['==', ['get', 'admin_level'], 4], ['!=', ['get', 'maritime'], 1]], paint: { 'line-color': '#7c8798', 'line-opacity': 0.35, 'line-width': 0.8, 'line-dasharray': [3, 2] } } as L,
  { id: 'country', type: 'line', 'source-layer': 'boundary', minzoom: 3, filter: ['all', ['==', ['get', 'admin_level'], 2], ['!=', ['get', 'maritime'], 1]], paint: { 'line-color': '#dfe6ef', 'line-opacity': ['interpolate', ['linear'], ['zoom'], 3, 0, 4.5, 0.28, 6, 0.45], 'line-width': z(2, 0.5, 10, 1.6) } } as L,
  { id: 'buildings', type: 'fill-extrusion', 'source-layer': 'building', minzoom: 14, paint: { 'fill-extrusion-color': '#333c48', 'fill-extrusion-height': ['interpolate', ['linear'], ['zoom'], 14, 0, 15.5, ['coalesce', ['get', 'render_height'], 5]], 'fill-extrusion-base': ['interpolate', ['linear'], ['zoom'], 14, 0, 15.5, ['coalesce', ['get', 'render_min_height'], 0]], 'fill-extrusion-opacity': 0.75 } } as L,
  { id: 'street-name', type: 'symbol', 'source-layer': 'transportation_name', minzoom: 13, filter: ['!=', ['get', 'class'], 'ferry'], layout: { 'symbol-placement': 'line', 'text-field': name, 'text-font': ['Noto Sans Regular'], 'text-size': z(13, 10, 18, 14) }, paint: { 'text-color': '#c3ccd8', 'text-halo-color': HALO, 'text-halo-width': 1.3 } } as L,
  { id: 'number', type: 'symbol', 'source-layer': 'housenumber', minzoom: 17, layout: { 'text-field': ['get', 'housenumber'], 'text-font': ['Noto Sans Regular'], 'text-size': 11 }, paint: { 'text-color': '#8d98a8' } } as L,
  { id: 'poi', type: 'symbol', 'source-layer': 'poi', minzoom: 15, filter: ['<=', ['coalesce', ['get', 'rank'], 99], 20], layout: { 'text-field': name, 'text-font': ['Noto Sans Regular'], 'text-size': 11, 'text-max-width': 8, 'text-padding': 10 }, paint: { 'text-color': '#a9b8a6', 'text-halo-color': HALO, 'text-halo-width': 1.2 } } as L,
  { id: 'water-name', type: 'symbol', 'source-layer': 'water_name', minzoom: 3, layout: { 'text-field': name, 'text-font': ['Noto Sans Italic'], 'text-size': 12, 'text-max-width': 7 }, paint: { 'text-color': '#8fb8d6', 'text-halo-color': HALO, 'text-halo-width': 1 } } as L,
  label('hamlets', 'place', ['suburb', 'quarter', 'neighbourhood', 'hamlet', 'isolated_dwelling'], 12, 17, z(12, 11, 16, 14), '#aab5c4'),
  label('villages', 'place', ['village'], 10, 17, z(10, 11, 16, 17), '#cfd7e2'),
  label('towns', 'place', ['town'], 7, 17, z(7, 11, 14, 19)),
  label('cities', 'place', ['city'], 3.5, 15, z(4, 11, 12, 24), '#ffffff', true),
  label('countries', 'place', ['country'], 2.9, 7, z(3, 11.5, 6, 18), 'rgba(255,255,255,0.88)'),
]

export const EARTH = '/api/photos/map/tiles/earth/{z}/{x}/{y}?v=2'

/** online: with street map and close satellite pictures; otherwise only the built-in planet. */
export function globeStyle(base: string, online: boolean, demo: boolean): StyleSpecification {
  const earth = demo ? 'demo-earth://{z}/{x}/{y}' : `${base}${EARTH}`
  const away = ['interpolate', ['linear'], ['zoom'], 5.5, 1, 8.5, 0] as unknown as ExpressionSpecification
  const look = { 'raster-fade-duration': 250, 'raster-saturation': -0.08 }
  const near = (ls: L[]) => (online ? ls.map((l) => ({ ...l, source: 'streets' })) : []) as LayerSpecification[]
  return {
    version: 8,
    projection: { type: 'globe' },
    sky: { 'atmosphere-blend': 0 }, // the air is drawn in planet.ts
    light: { anchor: 'viewport', position: [1.5, 60, 60] },
    ...(online ? { glyphs: `${base}/api/photos/map/fonts/{fontstack}/{range}.pbf` } : {}),
    sources: {
      earth: { type: 'raster', tiles: [earth], tileSize: 128, maxzoom: 3, attribution: 'NASA Blue Marble' }, // built in: there at once
      ...(online ? { near: { type: 'raster', tiles: [earth], tileSize: 128, minzoom: 4, maxzoom: 8 } } : {}), // from the internet, only once it is needed
      ...(online ? { streets: { type: 'vector', tiles: [`${base}/api/photos/map/tiles/streets/{z}/{x}/{y}`], maxzoom: 14, attribution: '<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">© OpenStreetMap</a> · <a href="https://openfreemap.org" target="_blank" rel="noreferrer">OpenFreeMap</a> · © OpenMapTiles' } } : {}),
    },
    layers: [
      { id: 'ground', type: 'background', paint: { 'background-color': LAND } },
      ...near(under),
      { id: 'earth', type: 'raster', source: 'earth', maxzoom: online ? 9 : 24, paint: { ...look, 'raster-opacity': online ? away : 1 } },
      ...(online ? [{ id: 'near', type: 'raster', source: 'near', minzoom: 2.3, maxzoom: 9, paint: { ...look, 'raster-opacity': away } } as LayerSpecification] : []),
      ...near(over),
    ],
  }
}
