import type { StyleSpecification } from 'maplibre-gl'
import type { BasemapId } from '../state/viewState'

const GLYPHS = 'https://tiles.basemaps.cartocdn.com/fonts/{fontstack}/{range}.pbf'

/** IGN Géoplateforme WMTS raster layer (Licence Ouverte), as a MapLibre style. */
function ign(id: string, layer: string, format: 'image/png' | 'image/jpeg', label: string): StyleSpecification {
  return {
    version: 8,
    glyphs: GLYPHS,
    sources: {
      [id]: {
        type: 'raster',
        tiles: [
          `https://data.geopf.fr/wmts?SERVICE=WMTS&REQUEST=GetTile&VERSION=1.0.0&LAYER=${layer}` +
            `&STYLE=normal&FORMAT=${encodeURIComponent(format)}&TILEMATRIXSET=PM&TILEMATRIX={z}&TILEROW={y}&TILECOL={x}`,
        ],
        tileSize: 256,
        maxzoom: 19,
        attribution: `${label} © IGN — Licence Ouverte`,
      },
    },
    layers: [{ id, type: 'raster', source: id }],
  }
}

export interface Basemap {
  id: BasemapId
  label: string
  style: string | StyleSpecification
}

// `||`, not `??`: Compose passes an empty build arg when the variable is unset.
const DARK_STYLE =
  import.meta.env.VITE_BASEMAP_STYLE_URL || 'https://basemaps.cartocdn.com/gl/dark-matter-gl-style/style.json'

const DARK: Basemap = { id: 'sombre', label: 'Sombre', style: DARK_STYLE }

export const BASEMAPS: readonly Basemap[] = [
  DARK,
  { id: 'clair', label: 'Clair', style: 'https://basemaps.cartocdn.com/gl/positron-gl-style/style.json' },
  { id: 'plan-ign', label: 'Plan IGN', style: ign('plan-ign', 'GEOGRAPHICALGRIDSYSTEMS.PLANIGNV2', 'image/png', 'Plan IGN') },
  {
    id: 'photo-ign',
    label: 'Photographies aériennes (IGN)',
    style: ign('photo-ign', 'ORTHOIMAGERY.ORTHOPHOTOS', 'image/jpeg', 'Photographies aériennes'),
  },
]

export const basemapStyle = (id: BasemapId) => (BASEMAPS.find((b) => b.id === id) ?? DARK).style
