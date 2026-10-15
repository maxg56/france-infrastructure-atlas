import type { Feature } from 'geojson'
import type { ExpressionSpecification, GeoJSONSource, Map as MapLibreMap } from 'maplibre-gl'
import { fetchInfrastructuresInView, type QueryParams } from '../api/client'
import type { Family, Layer } from '../api/types'
import type { LayerStatus } from '../layers/status'
import { type BBox, type LoadedArea, padBBox, shouldFetch } from './viewport'

const LABEL_FONT = ['Montserrat Medium', 'Open Sans Bold', 'Noto Sans Regular']

export const sourceId = (layer: Layer) => `layer:${layer.id}`

interface Active {
  layer: Layer
  params: QueryParams
  /** Stable serialization of params, to detect filter changes. */
  paramsKey: string
  color: string
  loaded?: LoadedArea
  features: Feature[]
  controller?: AbortController
}

/** A layer to display, with the filters to apply to it. */
export interface LayerRequest {
  layer: Layer
  /** Query parameters for the API (territory and attribute filters). */
  params: QueryParams
  /** The attribute filters as a MapLibre expression, applied at once. */
  filter: ExpressionSpecification | null
}

const UNCLUSTERED: ExpressionSpecification = ['!', ['has', 'point_count']]

/** Circle radius: area proportional to the attribute (radius ∝ √value). */
function pointRadius(layer: Layer): ExpressionSpecification | number {
  const sizeBy = layer.style?.sizeBy
  if (!sizeBy) return 6
  return [
    'interpolate',
    ['linear'],
    ['sqrt', ['max', ['to-number', ['get', sizeBy.attribute], 0], 0]],
    0,
    4,
    Math.sqrt(sizeBy.max),
    20,
  ]
}

/** Whether the feature's extent intersects the box. */
function inBounds(f: Feature, [w, s, e, n]: BBox): boolean {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity
  const visit = (c: unknown): void => {
    if (Array.isArray(c) && typeof c[0] === 'number') {
      const [x, y] = c as [number, number]
      minX = Math.min(minX, x); maxX = Math.max(maxX, x)
      minY = Math.min(minY, y); maxY = Math.max(maxY, y)
    } else if (Array.isArray(c)) {
      c.forEach(visit)
    }
  }
  if (f.geometry.type === 'GeometryCollection') f.geometry.geometries.forEach((g) => visit('coordinates' in g ? g.coordinates : []))
  else visit(f.geometry.coordinates)
  return minX <= e && maxX >= w && minY <= n && maxY >= s
}

/** Non-attribute parameters (territory): changing them invalidates loaded data. */
const baseKeyOf = (params: QueryParams) =>
  keyOf(Object.fromEntries(Object.entries(params).filter(([k]) => !k.startsWith('attr.'))))

const keyOf = (params: QueryParams) =>
  JSON.stringify(Object.entries(params).sort(([a], [b]) => a.localeCompare(b)))

/**
 * Keeps the map's GeoJSON sources in sync with the active `features` layers:
 * adds and removes them, and loads each one for the visible area only,
 * cancelling stale requests and reusing complete loads that still cover the view.
 */
export class FeatureLayerManager {
  private readonly active = new Map<string, Active>()
  private readonly onMoveEnd = () => this.refreshAll()

  constructor(
    private readonly map: MapLibreMap,
    private readonly onStatus: (layerId: string, status: LayerStatus | undefined) => void,
  ) {
    map.on('moveend', this.onMoveEnd)
  }

  /**
   * Makes exactly these layers active. Layers already loaded with the same
   * filters keep their data; a filter change reloads the layer.
   */
  sync(requests: LayerRequest[], families: Family[]): void {
    const wanted = new Map(
      requests.filter((r) => r.layer.renderMode === 'features').map((r) => [r.layer.id, r]),
    )
    for (const [id, entry] of this.active) {
      if (!wanted.has(id)) this.remove(entry)
    }
    for (const { layer, params, filter } of wanted.values()) {
      const entry = this.active.get(layer.id)
      if (!entry) {
        const color = families.find((f) => f.id === layer.family)?.color ?? '#94a3b8'
        this.add(layer, params, filter, color)
        continue
      }
      if (entry.paramsKey === keyOf(params)) continue
      entry.controller?.abort()
      const sameBase = baseKeyOf(entry.params) === baseKeyOf(params)
      entry.params = params
      entry.paramsKey = keyOf(params)
      delete entry.loaded
      if (!sameBase) {
        // Another territory: never show data from the previous one, even if the reload fails.
        entry.features = []
      }
      // Attribute filters apply at once to what is loaded (clusters included),
      // while the server reloads.
      this.setSource(entry, filter)
      this.refresh(entry)
    }
  }

  destroy(): void {
    this.map.off('moveend', this.onMoveEnd)
    for (const entry of this.active.values()) entry.controller?.abort()
    this.active.clear()
  }

  private add(layer: Layer, params: QueryParams, filter: ExpressionSpecification | null, color: string): Active {
    const entry: Active = { layer, params, paramsKey: keyOf(params), color, features: [] }
    this.active.set(layer.id, entry)
    this.setSource(entry, filter)
    this.refresh(entry)
    return entry
  }

  /**
   * (Re)creates the layer's source and map layers. A GeoJSON source filters
   * before clustering, so cluster counts follow the filter too, but its filter
   * can only be set at creation.
   */
  private setSource(entry: Active, filter: ExpressionSpecification | null): void {
    const { layer, color } = entry
    const id = sourceId(layer)
    this.removeFromMap(layer)
    this.map.addSource(id, {
      type: 'geojson',
      data: { type: 'FeatureCollection', features: entry.features },
      cluster: true,
      clusterRadius: 40,
      clusterMaxZoom: 12,
      ...(filter ? { filter } : {}),
    })
    const zoomRange = { minzoom: layer.minZoom, maxzoom: layer.maxZoom }
    this.map.addLayer({
      id: `${id}:clusters`,
      type: 'circle',
      source: id,
      filter: ['has', 'point_count'],
      ...zoomRange,
      paint: {
        'circle-color': color,
        'circle-opacity': 0.85,
        'circle-stroke-color': '#0f172a',
        'circle-stroke-width': 1.5,
        'circle-radius': ['step', ['get', 'point_count'], 14, 10, 18, 50, 24],
      },
    })
    this.map.addLayer({
      id: `${id}:cluster-count`,
      type: 'symbol',
      source: id,
      filter: ['has', 'point_count'],
      ...zoomRange,
      layout: { 'text-field': ['get', 'point_count_abbreviated'], 'text-font': LABEL_FONT, 'text-size': 12 },
      paint: { 'text-color': '#0f172a' },
    })
    this.map.addLayer({
      id: `${id}:points`,
      type: 'circle',
      source: id,
      filter: UNCLUSTERED,
      ...zoomRange,
      paint: {
        'circle-color': color,
        'circle-opacity': 0.9,
        'circle-radius': pointRadius(layer),
        'circle-stroke-color': '#0f172a',
        'circle-stroke-width': 1.5,
      },
    })
  }

  private removeFromMap(layer: Layer): void {
    const id = sourceId(layer)
    for (const suffix of ['points', 'cluster-count', 'clusters']) {
      if (this.map.getLayer(`${id}:${suffix}`)) this.map.removeLayer(`${id}:${suffix}`)
    }
    if (this.map.getSource(id)) this.map.removeSource(id)
  }

  private remove(entry: Active): void {
    entry.controller?.abort()
    this.removeFromMap(entry.layer)
    this.active.delete(entry.layer.id)
    this.onStatus(entry.layer.id, undefined)
  }

  private refreshAll(): void {
    for (const entry of this.active.values()) this.refresh(entry)
  }

  private refresh(entry: Active): void {
    // A camera move is under way (e.g. zooming to a chosen territory): its
    // moveend will refresh for the final view.
    if (this.map.isMoving()) return
    const { layer } = entry
    if (this.map.getZoom() < layer.minZoom) {
      entry.controller?.abort()
      this.onStatus(layer.id, { kind: 'zoom', minZoom: layer.minZoom })
      return
    }
    const b = this.map.getBounds()
    const view: BBox = [b.getWest(), b.getSouth(), b.getEast(), b.getNorth()]
    const zoom = this.map.getZoom()
    if (!shouldFetch(entry.loaded, view, zoom)) {
      // A request still in flight targets a view we have left: drop it, or its
      // late answer would replace the data that covers this one.
      entry.controller?.abort()
      this.onStatus(layer.id, {
        kind: 'ready',
        complete: entry.loaded?.complete ?? true,
        inView: entry.features.filter((f) => inBounds(f, view)).length,
      })
      return
    }

    entry.controller?.abort()
    const controller = new AbortController()
    entry.controller = controller
    const bbox = padBBox(view, 0.5)
    this.onStatus(layer.id, { kind: 'loading' })

    fetchInfrastructuresInView(layer.id, bbox, entry.params, controller.signal)
      .then(({ features, complete }) => {
        if (controller.signal.aborted) return
        const source = this.map.getSource<GeoJSONSource>(sourceId(layer))
        source?.setData({ type: 'FeatureCollection', features })
        entry.loaded = { bbox, complete, zoom }
        entry.features = features
        this.onStatus(layer.id, {
          kind: 'ready',
          complete,
          inView: features.filter((f) => inBounds(f, view)).length,
        })
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        this.onStatus(layer.id, {
          kind: 'error',
          message: err instanceof Error ? err.message : String(err),
        })
      })
  }
}
