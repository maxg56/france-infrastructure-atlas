import {
  type LngLatBoundsLike,
  Map as MapLibreMap,
  type StyleSpecification,
  NavigationControl,
  ScaleControl,
} from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import './maplibreWorker'
import { useEffect, useRef, useState } from 'react'
import type { BBox, Catalog } from '../api/types'
import { categoryLabel } from '../details/labels'
import type { LayerStatus } from '../layers/status'
import { FeatureLayerManager, type LayerEvents, type LayerRequest } from './featureLayers'
import { Tooltip } from './Tooltip'

declare global {
  interface Window {
    /** The map instance, for debugging and end-to-end tests. */
    __atlasMap?: MapLibreMap
  }
}

/** Metropolitan France, Corsica included. */
const FRANCE_BOUNDS: LngLatBoundsLike = [
  [-5.5, 41.2],
  [10.0, 51.3],
]

// `||`, not `??`: Compose passes an empty build arg when the variable is unset.
const BASEMAP_STYLE_URL =
  import.meta.env.VITE_BASEMAP_STYLE_URL ||
  'https://basemaps.cartocdn.com/gl/dark-matter-gl-style/style.json'

/** An area to zoom to; a new object means a new request, even for the same bbox. */
export interface MapFocus {
  bbox: BBox
}

/**
 * Used when the basemap cannot be loaded, so the data layers still work. No
 * glyphs: the font server is likely down too, so cluster counts are not labelled.
 */
const FALLBACK_STYLE: StyleSpecification = {
  version: 8,
  sources: {},
  layers: [{ id: 'background', type: 'background', paint: { 'background-color': '#0b1220' } }],
}

interface Props {
  layers: LayerRequest[]
  catalog: Catalog | undefined
  focus: MapFocus | undefined
  onLayerStatus: (layerId: string, status: LayerStatus | undefined) => void
  onSelect: LayerEvents['onSelect']
}

type Hover = Parameters<LayerEvents['onHover']>[0]

export function AtlasMap({ layers, catalog, focus, onLayerStatus, onSelect }: Props) {
  const container = useRef<HTMLDivElement>(null)
  const [map, setMap] = useState<MapLibreMap>()
  const [manager, setManager] = useState<FeatureLayerManager>()
  const [hover, setHover] = useState<Hover>(null)
  const [basemapFailed, setBasemapFailed] = useState(false)
  // The manager is created once; keep it calling the latest callbacks.
  const callbacks = useRef({ onLayerStatus, onSelect })
  useEffect(() => {
    callbacks.current = { onLayerStatus, onSelect }
  })

  useEffect(() => {
    if (!container.current) return
    const map = new MapLibreMap({
      container: container.current,
      style: BASEMAP_STYLE_URL,
      bounds: FRANCE_BOUNDS,
      fitBoundsOptions: { padding: 24 },
      attributionControl: { compact: true },
    })
    map.addControl(new NavigationControl(), 'top-right')
    map.addControl(new ScaleControl({ unit: 'metric' }), 'bottom-left')
    window.__atlasMap = map

    // A basemap style that fails to load would leave the map without a style,
    // and every data layer unusable: fall back to a plain background. Only the
    // initial style load counts; later errors (a missing tile…) are left alone.
    const onError = () => {
      if (map.isStyleLoaded() !== false) return
      map.off('error', onError)
      setBasemapFailed(true)
      map.setStyle(FALLBACK_STYLE)
    }
    map.on('error', onError)
    map.once('load', () => map.off('error', onError))

    let layerManager: FeatureLayerManager | undefined
    map.once('load', () => {
      layerManager = new FeatureLayerManager(map, {
        onStatus: (id, status) => callbacks.current.onLayerStatus(id, status),
        onHover: setHover,
        onSelect: (id) => callbacks.current.onSelect(id),
      })
      setManager(layerManager)
      setMap(map)
    })
    return () => {
      layerManager?.destroy()
      map.remove()
      delete window.__atlasMap
    }
  }, [])

  // Focus first: when a territory choice changes both the filters and the
  // view, the camera is already moving when the layers sync, so they load once,
  // for the final view.
  useEffect(() => {
    if (map && focus) map.fitBounds(focus.bbox, { padding: 32, maxZoom: 14, duration: 600 })
  }, [map, focus])

  const families = catalog?.families
  useEffect(() => {
    manager?.sync(layers, families ?? [])
  }, [manager, layers, families])

  return (
    <section aria-label="Carte" className="relative min-w-0 flex-1">
      {/* Sized with h-full, not absolute positioning: MapLibre's unlayered
          `.maplibregl-map { position: relative }` overrides Tailwind's layered utilities. */}
      <div ref={container} className="h-full w-full" />
      {basemapFailed && (
        <p className="absolute top-2 left-2 rounded bg-slate-950/90 px-2 py-1 text-xs text-amber-300 ring-1 ring-slate-700">
          Fond de carte indisponible : les couches restent consultables.
        </p>
      )}
      <DataAttribution layers={layers} />
      {hover && catalog && (
        <Tooltip
          x={hover.x}
          y={hover.y}
          title={String(hover.properties.name ?? '')}
          subtitle={categoryLabel(catalog, hover.layer, hover.properties.subcategory)}
        />
      )}
    </section>
  )
}

/**
 * Sources of the active layers. Kept apart from MapLibre's attribution
 * control, which does not drop a source's attribution when it is removed.
 */
function DataAttribution({ layers }: { layers: LayerRequest[] }) {
  const lines = [...new Set(layers.map((r) => r.layer.attribution).filter((a): a is string => Boolean(a)))]
  if (lines.length === 0) return null
  return (
    <ul
      aria-label="Sources des données affichées"
      className="pointer-events-none absolute right-2 bottom-9 z-10 max-w-[70%] rounded bg-slate-950/80 px-2 py-1 text-right text-[11px] text-slate-300"
    >
      {lines.map((line) => (
        <li key={line}>{line}</li>
      ))}
    </ul>
  )
}
