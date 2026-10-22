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
import type { BasemapId } from '../state/viewState'
import { basemapStyle } from './basemaps'
import { categoryLabel } from '../details/labels'
import type { LayerStatus } from '../layers/status'
import { FeatureLayerManager, type LayerEvents, type LayerRequest } from './featureLayers'
import { colorOfFamily, featureSwatch } from './symbol'
import { Tooltip } from './Tooltip'

declare global {
  interface Window {
    /** The map instance, for debugging and end-to-end tests. */
    __atlasMap?: MapLibreMap
  }
}

/** transformStyle keeping the atlas's data sources and layers across a basemap switch. */
function carryDataLayers(previous: StyleSpecification | undefined, next: StyleSpecification): StyleSpecification {
  // Cluster labels need glyphs, even on raster basemaps.
  const glyphs = next.glyphs ?? previous?.glyphs
  return {
    ...next,
    ...(glyphs ? { glyphs } : {}),
    sources: {
      ...next.sources,
      ...Object.fromEntries(Object.entries(previous?.sources ?? {}).filter(([id]) => id.startsWith('layer:'))),
    },
    layers: [...next.layers, ...(previous?.layers ?? []).filter((l) => l.id.startsWith('layer:'))],
  }
}

/** Metropolitan France, Corsica included. */
const FRANCE_BOUNDS: LngLatBoundsLike = [
  [-5.5, 41.2],
  [10.0, 51.3],
]


/** An area to zoom to; a new object means a new request, even for the same bbox. */
export interface MapFocus {
  bbox: BBox
  /** Closest zoom allowed (default 14), e.g. for a single point. */
  maxZoom?: number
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

export interface Camera {
  center: [number, number]
  zoom: number
}

interface Props {
  layers: LayerRequest[]
  catalog: Catalog | undefined
  basemap: BasemapId
  /** Camera at start; absent: metropolitan France. */
  initialCamera: Camera | undefined
  /** A camera to jump to (restored from the history); a new object means a new jump. */
  jumpTo: Camera | undefined
  focus: MapFocus | undefined
  onCameraChange: (camera: Camera) => void
  /** The visible extent, after each move. */
  onBoundsChange?: (bbox: BBox) => void
  /** The map once loaded (undefined once removed), for exports. */
  onMap?: (map: MapLibreMap | undefined) => void
  onLayerStatus: (layerId: string, status: LayerStatus | undefined) => void
  onSelect: LayerEvents['onSelect']
}

type Hover = Parameters<LayerEvents['onHover']>[0]

export function AtlasMap({
  layers,
  catalog,
  basemap,
  initialCamera,
  jumpTo,
  focus,
  onCameraChange,
  onBoundsChange,
  onMap,
  onLayerStatus,
  onSelect,
}: Props) {
  const container = useRef<HTMLDivElement>(null)
  const [map, setMap] = useState<MapLibreMap>()
  const [manager, setManager] = useState<FeatureLayerManager>()
  const [hover, setHover] = useState<Hover>(null)
  const [keyboardFocus, setKeyboardFocus] = useState(false)
  const [announcement, setAnnouncement] = useState('')
  const [basemapFailed, setBasemapFailed] = useState(false)
  // The manager is created once; keep it calling the latest callbacks.
  const callbacks = useRef({ onLayerStatus, onSelect, onCameraChange, onBoundsChange, onMap })
  useEffect(() => {
    callbacks.current = { onLayerStatus, onSelect, onCameraChange, onBoundsChange, onMap }
  })
  // The map is created once, with the first basemap and camera.
  const initial = useRef({ basemap, initialCamera })

  useEffect(() => {
    if (!container.current) return
    const { basemap: firstBasemap, initialCamera: camera } = initial.current
    const map = new MapLibreMap({
      container: container.current,
      style: basemapStyle(firstBasemap),
      ...(camera ? { center: camera.center, zoom: camera.zoom } : { bounds: FRANCE_BOUNDS, fitBoundsOptions: { padding: 24 } }),
      attributionControl: { compact: true },
    })
    const reportBounds = () => {
      const b = map.getBounds()
      callbacks.current.onBoundsChange?.([b.getWest(), b.getSouth(), b.getEast(), b.getNorth()])
    }
    map.on('moveend', () => {
      const c = map.getCenter()
      callbacks.current.onCameraChange({ center: [c.lng, c.lat], zoom: map.getZoom() })
      reportBounds()
    })
    map.once('load', reportBounds)
    map.addControl(new NavigationControl(), 'top-right')
    map.addControl(new ScaleControl({ unit: 'metric' }), 'bottom-left')
    window.__atlasMap = map

    // Keyboard: arrows pan and +/- zoom (MapLibre); Enter opens what lies
    // under the crosshair shown at the centre while the map has the focus.
    const canvas = map.getCanvas()
    canvas.setAttribute(
      'aria-label',
      'Navigation : flèches pour se déplacer, + et − pour zoomer, Entrée pour ouvrir l\'élément sous le réticule',
    )
    const onFocus = () => setKeyboardFocus(canvas.matches(':focus-visible'))
    const onBlur = () => setKeyboardFocus(false)
    const onPointer = () => setKeyboardFocus(false)
    const onKey = (e: KeyboardEvent) => {
      // Any key on the map: show the crosshair, even if it was focused by a click.
      setKeyboardFocus(true)
      if (e.key !== 'Enter' || e.repeat || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
      // The focus moves to the choices: this Enter must not also press the first one.
      e.preventDefault()
      const c = map.getContainer()
      const found = layerManager?.selectAt({ x: c.clientWidth / 2, y: c.clientHeight / 2 }, 16, 'keyboard')
      setAnnouncement(found ? '' : 'Aucun élément sous le réticule.')
    }
    canvas.addEventListener('focus', onFocus)
    canvas.addEventListener('blur', onBlur)
    canvas.addEventListener('pointerdown', onPointer)
    canvas.addEventListener('keydown', onKey)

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
        onSelect: (features, via) => callbacks.current.onSelect(features, via),
      })
      setManager(layerManager)
      setMap(map)
      callbacks.current.onMap?.(map)
    })
    return () => {
      canvas.removeEventListener('focus', onFocus)
      canvas.removeEventListener('blur', onBlur)
      canvas.removeEventListener('pointerdown', onPointer)
      canvas.removeEventListener('keydown', onKey)
      layerManager?.destroy()
      callbacks.current.onMap?.(undefined)
      map.remove()
      delete window.__atlasMap
    }
  }, [])

  // Focus first: when a territory choice changes both the filters and the
  // view, the camera is already moving when the layers sync, so they load once,
  // for the final view.
  useEffect(() => {
    if (map && focus) map.fitBounds(focus.bbox, { padding: 32, maxZoom: focus.maxZoom ?? 14, duration: 600 })
  }, [map, focus])

  useEffect(() => {
    if (map && jumpTo) map.jumpTo({ center: jumpTo.center, zoom: jumpTo.zoom })
  }, [map, jumpTo])

  // Switching basemap keeps the data layers: they are carried over into the new style.
  const shownBasemap = useRef(basemap)
  useEffect(() => {
    if (!map || shownBasemap.current === basemap) return
    shownBasemap.current = basemap
    setBasemapFailed(false)

    const switchTo = (style: string | StyleSpecification, carry: boolean) => {
      manager?.beforeStyleSwitch()
      map.setStyle(style, carry ? { diff: false, transformStyle: carryDataLayers } : { diff: false })
    }
    // A basemap that fails to load falls back to the plain background, as at start.
    let switching = true
    const onError = () => {
      if (!switching) return
      switching = false
      setBasemapFailed(true)
      // Not from inside MapLibre's error handling, which is still tearing the
      // failed style down. The failed style cannot be serialized to carry the
      // data layers over: the manager puts them back once the fallback loads.
      setTimeout(() => switchTo(FALLBACK_STYLE, false), 0)
    }
    map.once('style.load', () => {
      switching = false
      map.off('error', onError)
    })
    map.on('error', onError)
    switchTo(basemapStyle(basemap), true)
    return () => {
      map.off('error', onError)
    }
  }, [map, manager, basemap])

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
        <p className="absolute top-2 right-14 left-2 rounded bg-slate-950/90 px-2 py-1 text-xs text-amber-300 ring-1 ring-slate-700 sm:right-auto">
          Fond de carte indisponible : les couches restent consultables.
        </p>
      )}
      <DataAttribution layers={layers} />
      <p role="status" className="sr-only">
        {announcement}
      </p>
      {keyboardFocus && (
        <div
          data-testid="crosshair"
          aria-hidden
          className="pointer-events-none absolute top-1/2 left-1/2 z-10 size-8 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-sky-400 shadow-[0_0_0_2px_rgba(15,23,42,0.8)]"
        />
      )}
      {hover && catalog && (
        <Tooltip
          x={hover.x}
          y={hover.y}
          title={String(hover.properties.name ?? '')}
          subtitle={categoryLabel(catalog, hover.layer, hover.properties.subcategory)}
          swatch={featureSwatch(hover.layer, colorOfFamily(catalog.families, hover.layer), hover.properties)}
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
