import type { FeatureCollection } from 'geojson'
import type { GeoJSONSource, Map as MapLibreMap } from 'maplibre-gl'
import { fetchInfrastructuresInView } from '../api/client'
import type { Family, Layer } from '../api/types'
import type { LayerStatus } from '../layers/status'
import { type BBox, type LoadedArea, padBBox, shouldFetch } from './viewport'

const EMPTY: FeatureCollection = { type: 'FeatureCollection', features: [] }
const LABEL_FONT = ['Montserrat Medium', 'Open Sans Bold', 'Noto Sans Regular']

export const sourceId = (layer: Layer) => `layer:${layer.id}`

interface Active {
  layer: Layer
  loaded?: LoadedArea
  controller?: AbortController
}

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

  /** Makes exactly these layers active, keeping the ones already loaded. */
  sync(layers: Layer[], families: Family[]): void {
    const wanted = new Map(layers.filter((l) => l.renderMode === 'features').map((l) => [l.id, l]))
    for (const [id, entry] of this.active) {
      if (!wanted.has(id)) this.remove(entry)
    }
    for (const layer of wanted.values()) {
      if (!this.active.has(layer.id)) {
        const color = families.find((f) => f.id === layer.family)?.color ?? '#94a3b8'
        this.add(layer, color)
      }
    }
  }

  destroy(): void {
    this.map.off('moveend', this.onMoveEnd)
    for (const entry of this.active.values()) entry.controller?.abort()
    this.active.clear()
  }

  private add(layer: Layer, color: string): void {
    const id = sourceId(layer)
    this.map.addSource(id, {
      type: 'geojson',
      data: EMPTY,
      cluster: true,
      clusterRadius: 40,
      clusterMaxZoom: 12,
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
      filter: ['!', ['has', 'point_count']],
      ...zoomRange,
      paint: {
        'circle-color': color,
        'circle-radius': 6,
        'circle-stroke-color': '#0f172a',
        'circle-stroke-width': 1.5,
      },
    })
    const entry: Active = { layer }
    this.active.set(layer.id, entry)
    this.refresh(entry)
  }

  private remove(entry: Active): void {
    entry.controller?.abort()
    const id = sourceId(entry.layer)
    for (const suffix of ['points', 'cluster-count', 'clusters']) {
      if (this.map.getLayer(`${id}:${suffix}`)) this.map.removeLayer(`${id}:${suffix}`)
    }
    if (this.map.getSource(id)) this.map.removeSource(id)
    this.active.delete(entry.layer.id)
    this.onStatus(entry.layer.id, undefined)
  }

  private refreshAll(): void {
    for (const entry of this.active.values()) this.refresh(entry)
  }

  private refresh(entry: Active): void {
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
      this.onStatus(layer.id, { kind: 'ready', complete: entry.loaded?.complete ?? true })
      return
    }

    entry.controller?.abort()
    const controller = new AbortController()
    entry.controller = controller
    const bbox = padBBox(view, 0.5)
    this.onStatus(layer.id, { kind: 'loading' })

    fetchInfrastructuresInView(layer.id, bbox, controller.signal)
      .then(({ features, complete }) => {
        if (controller.signal.aborted) return
        const source = this.map.getSource<GeoJSONSource>(sourceId(layer))
        source?.setData({ type: 'FeatureCollection', features })
        entry.loaded = { bbox, complete, zoom }
        this.onStatus(layer.id, { kind: 'ready', complete })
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
