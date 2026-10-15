import {
  type LngLatBoundsLike,
  Map as MapLibreMap,
  NavigationControl,
  ScaleControl,
} from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import { useEffect, useRef } from 'react'

/** Metropolitan France, Corsica included. */
const FRANCE_BOUNDS: LngLatBoundsLike = [
  [-5.5, 41.2],
  [10.0, 51.3],
]

// `||`, not `??`: Compose passes an empty build arg when the variable is unset.
const BASEMAP_STYLE_URL =
  import.meta.env.VITE_BASEMAP_STYLE_URL ||
  'https://basemaps.cartocdn.com/gl/dark-matter-gl-style/style.json'

export function AtlasMap() {
  const container = useRef<HTMLDivElement>(null)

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
    return () => map.remove()
  }, [])

  return (
    <section aria-label="Carte" className="relative min-w-0 flex-1">
      <div ref={container} className="absolute inset-0" />
    </section>
  )
}
