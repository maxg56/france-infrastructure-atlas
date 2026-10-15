import {
  type LngLatBoundsLike,
  Map as MapLibreMap,
  NavigationControl,
  ScaleControl,
} from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import './maplibreWorker'
import { useEffect, useRef, useState } from 'react'
import type { BBox, Family } from '../api/types'
import type { LayerStatus } from '../layers/status'
import { FeatureLayerManager, type LayerRequest } from './featureLayers'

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

interface Props {
  layers: LayerRequest[]
  families: Family[]
  focus: MapFocus | undefined
  onLayerStatus: (layerId: string, status: LayerStatus | undefined) => void
}

export function AtlasMap({ layers, families, focus, onLayerStatus }: Props) {
  const container = useRef<HTMLDivElement>(null)
  const [map, setMap] = useState<MapLibreMap>()
  const [manager, setManager] = useState<FeatureLayerManager>()
  // The manager is created once; keep it calling the latest callback.
  const onLayerStatusRef = useRef(onLayerStatus)
  useEffect(() => {
    onLayerStatusRef.current = onLayerStatus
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

    let layerManager: FeatureLayerManager | undefined
    map.once('load', () => {
      layerManager = new FeatureLayerManager(map, (id, status) => onLayerStatusRef.current(id, status))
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

  useEffect(() => {
    manager?.sync(layers, families)
  }, [manager, layers, families])

  return (
    <section aria-label="Carte" className="min-w-0 flex-1">
      {/* Sized with h-full, not absolute positioning: MapLibre's unlayered
          `.maplibregl-map { position: relative }` overrides Tailwind's layered utilities. */}
      <div ref={container} className="h-full w-full" />
    </section>
  )
}
