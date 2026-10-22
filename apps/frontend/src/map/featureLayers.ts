import type { Feature } from 'geojson'
import type {
  CircleLayerSpecification,
  ExpressionSpecification,
  GeoJSONSource,
  LayerSpecification,
  MapLayerMouseEvent,
  MapMouseEvent,
  PointLike,
  Map as MapLibreMap,
  VectorTileSource,
} from 'maplibre-gl'
import { fetchInfrastructuresInView, type QueryParams } from '../api/client'
import type { Family, Layer } from '../api/types'
import type { LayerStatus } from '../layers/status'
import { colorExpression, colorOfFamily, hasIcon, iconOfImage, pointSymbol } from './symbol'
import { ICON_PIXEL_RATIO, iconImage } from './icons/raster'
import { type BBox, type LoadedArea, padBBox, shouldFetch } from './viewport'

const LABEL_FONT = ['Montserrat Medium', 'Open Sans Bold', 'Noto Sans Regular']
/** Tiles are generated up to this zoom; MapLibre overzooms beyond. */
const TILE_MAX_ZOOM = 14

export const sourceId = (layer: Layer) => `layer:${layer.id}`

/** What the manager reports back to the map component. */
export interface LayerEvents {
  onStatus: (layerId: string, status: LayerStatus | undefined) => void
  /** A feature is hovered (or nothing anymore), at a point in map pixels. */
  onHover: (hover: { layer: Layer; properties: Record<string, unknown>; x: number; y: number } | null) => void
  /** Features under a click or the keyboard crosshair (several when they share a location). */
  onSelect: (features: { id: string; name: string }[], via: 'pointer' | 'keyboard') => void
}

/** A layer to display, with the filters to apply to it. */
export interface LayerRequest {
  layer: Layer
  /** Query parameters for the API (territory and attribute filters). */
  params: QueryParams
  /** The attribute filters as a MapLibre expression, applied at once. */
  filter: ExpressionSpecification | null
}

type Handler = [type: 'mousemove' | 'mouseleave' | 'click', layerId: string, fn: (e: MapLayerMouseEvent) => void]

interface Active {
  layer: Layer
  color: string
  params: QueryParams
  /** Stable serialization of params, to detect filter changes. */
  paramsKey: string
  filter: ExpressionSpecification | null
  /** Pointer handlers, kept to unregister them. */
  handlers: Handler[]
  // features mode
  loaded?: LoadedArea
  features: Feature[]
  controller?: AbortController
}

const UNCLUSTERED: ExpressionSpecification = ['!', ['has', 'point_count']]

const keyOf = (params: QueryParams) =>
  JSON.stringify(Object.entries(params).sort(([a], [b]) => a.localeCompare(b)))

/** Non-attribute parameters (territory): changing them invalidates loaded data. */
const baseKeyOf = (params: QueryParams) =>
  keyOf(Object.fromEntries(Object.entries(params).filter(([k]) => !k.startsWith('attr.'))))

/** Whether the feature's extent intersects the box. */
function inBounds(f: Feature, [w, s, e, n]: BBox): boolean {
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  const visit = (c: unknown): void => {
    if (Array.isArray(c) && typeof c[0] === 'number') {
      const [x, y] = c as [number, number]
      minX = Math.min(minX, x)
      maxX = Math.max(maxX, x)
      minY = Math.min(minY, y)
      maxY = Math.max(maxY, y)
    } else if (Array.isArray(c)) {
      c.forEach(visit)
    }
  }
  if (f.geometry.type === 'GeometryCollection') {
    f.geometry.geometries.forEach((g) => visit('coordinates' in g ? g.coordinates : []))
  } else {
    visit(f.geometry.coordinates)
  }
  return minX <= e && maxX >= w && minY <= n && maxY >= s
}

function tileURL(layer: Layer, params: QueryParams): string {
  const query = new URLSearchParams(params).toString()
  return `${window.location.origin}/api/v1/tiles/${encodeURIComponent(layer.id)}/{z}/{x}/{y}${query ? `?${query}` : ''}`
}

/**
 * Map layer ids drawn for a catalog layer. Points with an icon are a disc
 * and the icon on it: the icon layer is the one pointers and the keyboard query.
 */
function drawnLayers(layer: Layer): { id: string; interactive: boolean }[] {
  const id = sourceId(layer)
  if (layer.geometryType === 'polygon') {
    return [
      { id: `${id}:fill`, interactive: true },
      { id: `${id}:outline`, interactive: false },
    ]
  }
  if (layer.geometryType === 'line') return [{ id: `${id}:lines`, interactive: true }]
  const clusters =
    layer.renderMode === 'features'
      ? [
          { id: `${id}:clusters`, interactive: false },
          { id: `${id}:cluster-count`, interactive: false },
        ]
      : []
  const points = hasIcon(layer)
    ? [
        { id: `${id}:points`, interactive: false },
        { id: `${id}:icons`, interactive: true },
      ]
    : [{ id: `${id}:points`, interactive: true }]
  return [...clusters, ...points]
}

/**
 * Keeps the map's sources and layers in sync with the active catalog layers.
 * `features` layers are GeoJSON loaded for the visible area only (stale
 * requests cancelled, complete loads reused, points clustered); `tiles` layers
 * are vector tiles whose URL follows the filters.
 */
export class FeatureLayerManager {
  private readonly active = new Map<string, Active>()
  private readonly onMoveEnd = () => this.refreshAll()
  private readonly onSourceData = (e: { sourceId?: string }) => this.tileStatus(e.sourceId)
  /**
   * Icons are added when a layer first asks for them: a new style (basemap
   * switch) has none, and gets them again as the carried-over layers ask.
   */
  private readonly resolveImage = (id: string) => {
    const icon = iconOfImage(id)
    if (icon && !this.map.hasImage(id)) this.map.addImage(id, iconImage(icon), { sdf: true, pixelRatio: ICON_PIXEL_RATIO })
  }
  private readonly onError = (e: { sourceId?: string; error?: { message: string } }) => {
    const entry = [...this.active.values()].find((a) => sourceId(a.layer) === e.sourceId)
    if (entry?.layer.renderMode === 'tiles') {
      this.events.onStatus(entry.layer.id, { kind: 'error', message: e.error?.message ?? 'tuiles indisponibles' })
    }
  }
  /**
   * One click handler for all layers, so features of different layers stacked
   * at the same place are all offered.
   */
  private readonly onClick = (e: MapMouseEvent) => {
    this.selectAt(e.point)
  }

  /**
   * Offers the features of all active layers at a screen point (several when
   * they are stacked); with a radius, the ones around it (keyboard selection).
   */
  selectAt(point: { x: number; y: number }, radius = 0, via: 'pointer' | 'keyboard' = 'pointer'): boolean {
    const layers = [...this.active.values()]
      .flatMap((entry) => drawnLayers(entry.layer).filter((d) => d.interactive).map((d) => d.id))
      .filter((id) => this.map.getLayer(id))
    if (layers.length === 0) return false
    const seen = new Set<string>()
    const picked: { id: string; name: string }[] = []
    const area: PointLike | [PointLike, PointLike] =
      radius > 0
        ? [
            [point.x - radius, point.y - radius],
            [point.x + radius, point.y + radius],
          ]
        : [point.x, point.y]
    for (const f of this.map.queryRenderedFeatures(area, { layers })) {
      const fid: unknown = f.properties.id
      if (typeof fid !== 'string' || seen.has(fid)) continue
      seen.add(fid)
      picked.push({ id: fid, name: String(f.properties.name ?? fid) })
    }
    if (picked.length > 0) this.events.onSelect(picked.sort((a, b) => a.name.localeCompare(b.name, 'fr')), via)
    return picked.length > 0
  }

  constructor(
    private readonly map: MapLibreMap,
    private readonly events: LayerEvents,
  ) {
    map.on('moveend', this.onMoveEnd)
    map.on('click', this.onClick)
    map.on('sourcedata', this.onSourceData)
    map.setMissingStyleImageResolver(this.resolveImage)
    map.on('error', this.onError)
  }

  /**
   * Makes exactly these layers active. Layers already loaded with the same
   * filters keep their data; a filter change reloads the layer.
   */
  sync(requests: LayerRequest[], families: Family[]): void {
    this.last = { requests, families }
    // A basemap switch is under way: sync once the new style is in.
    if (this.switchingStyle) return
    // Drawing order: polygons, then lines, then points on top; catalog order
    // within a kind (requests come in catalog order).
    const rank = { polygon: 0, line: 1, point: 2 } as const
    this.order = [...requests]
      .map((r, i) => ({ r, i }))
      .sort((a, b) => rank[a.r.layer.geometryType] - rank[b.r.layer.geometryType] || a.i - b.i)
      .map(({ r }) => r.layer.id)
    const wanted = new Map(requests.map((r) => [r.layer.id, r]))
    for (const [id, entry] of this.active) {
      if (!wanted.has(id)) this.remove(entry)
    }
    for (const { layer, params, filter } of wanted.values()) {
      const entry = this.active.get(layer.id)
      if (!entry) {
        this.add({ layer, color: colorOfFamily(families, layer), params, paramsKey: keyOf(params), filter, handlers: [], features: [] })
        continue
      }
      if (entry.paramsKey === keyOf(params)) continue
      entry.controller?.abort()
      const sameBase = baseKeyOf(entry.params) === baseKeyOf(params)
      entry.params = params
      entry.paramsKey = keyOf(params)
      entry.filter = filter
      if (layer.renderMode === 'tiles') {
        // Filter what is drawn at once, and reload tiles with the new filters.
        for (const d of drawnLayers(layer)) if (this.map.getLayer(d.id)) this.map.setFilter(d.id, filter)
        this.map.getSource<VectorTileSource>(sourceId(layer))?.setTiles([tileURL(layer, params)])
        // Loading until the reloaded tiles arrive (reported by sourcedata).
        if (this.map.getZoom() >= layer.minZoom) this.events.onStatus(layer.id, { kind: 'loading' })
        continue
      }
      delete entry.loaded
      // Another territory: never show data from the previous one, even if the reload fails.
      if (!sameBase) entry.features = []
      // Attribute filters apply at once to what is loaded (clusters included),
      // while the server reloads.
      this.setSource(entry)
      this.refresh(entry)
    }
  }

  private switchingStyle = false
  /** Active layer ids, bottom to top. */
  private order: string[] = []

  /** The first map layer drawn above this catalog layer, to insert below it. */
  private beforeId(layer: Layer): string | undefined {
    const above = this.order.slice(this.order.indexOf(layer.id) + 1)
    for (const id of above) {
      const entry = this.active.get(id)
      const first = entry && drawnLayers(entry.layer).find((d) => this.map.getLayer(d.id))
      if (first) return first.id
    }
    return undefined
  }
  private last: { requests: LayerRequest[]; families: Family[] } | undefined

  /**
   * Call before map.setStyle: the data layers are carried over by the caller's
   * transformStyle; changes requested meanwhile are applied once the new
   * style has loaded.
   */
  beforeStyleSwitch(): void {
    this.switchingStyle = true
    const resume = () => {
      if (!this.switchingStyle) return
      this.switchingStyle = false
      clearTimeout(watchdog)
      // Layers the new style did not carry over (e.g. after a failed
      // switch) are put back, before applying the latest requests.
      for (const entry of this.active.values()) {
        if (!this.map.getSource(sourceId(entry.layer))) this.setSource(entry)
      }
      if (this.last) this.sync(this.last.requests, this.last.families)
    }
    this.map.once('style.load', resume)
    // A switch that never completes must not freeze the layers for good.
    const watchdog = setTimeout(resume, 15_000)
  }

  destroy(): void {
    this.map.off('moveend', this.onMoveEnd)
    this.map.off('click', this.onClick)
    this.map.off('sourcedata', this.onSourceData)
    this.map.setMissingStyleImageResolver(null)
    this.map.off('error', this.onError)
    for (const entry of this.active.values()) entry.controller?.abort()
    this.active.clear()
  }

  private add(entry: Active): void {
    this.active.set(entry.layer.id, entry)
    this.setSource(entry)
    this.listen(entry)
    this.refresh(entry)
  }

  /**
   * (Re)creates the layer's source and map layers. A GeoJSON source filters
   * before clustering, so cluster counts follow the filter too, but its filter
   * can only be set at creation.
   */
  private setSource(entry: Active): void {
    const { layer, filter } = entry
    const id = sourceId(layer)
    this.removeFromMap(layer)
    // Removed layers emit no mouseleave: clear any hover they had.
    this.map.getCanvas().style.cursor = ''
    this.events.onHover(null)

    if (layer.renderMode === 'tiles') {
      this.map.addSource(id, {
        type: 'vector',
        tiles: [tileURL(layer, entry.params)],
        minzoom: Math.floor(layer.minZoom),
        maxzoom: TILE_MAX_ZOOM,
      })
    } else {
      this.map.addSource(id, {
        type: 'geojson',
        data: { type: 'FeatureCollection', features: entry.features },
        ...(layer.geometryType === 'point' ? { cluster: true, clusterRadius: 40, clusterMaxZoom: 12 } : {}),
        ...(filter ? { filter } : {}),
      })
    }
    const before = this.beforeId(layer)
    for (const spec of this.layerSpecs(entry)) this.map.addLayer(spec, before)
  }

  private layerSpecs(entry: Active): LayerSpecification[] {
    const { layer } = entry
    const id = sourceId(layer)
    const color = colorExpression(layer, entry.color)
    const common = {
      source: id,
      minzoom: layer.minZoom,
      maxzoom: layer.maxZoom,
      ...(layer.renderMode === 'tiles' ? { 'source-layer': layer.id } : {}),
    }
    // Vector tile layers filter on the map; GeoJSON sources filter themselves.
    const tileFilter = layer.renderMode === 'tiles' && entry.filter ? { filter: entry.filter } : {}

    if (layer.renderMode === 'features' && layer.geometryType === 'point') {
      const specs: LayerSpecification[] = [
        {
          ...common,
          id: `${id}:clusters`,
          type: 'circle',
          filter: ['has', 'point_count'],
          paint: {
            'circle-color': entry.color,
            'circle-opacity': 0.85,
            'circle-stroke-color': '#0f172a',
            'circle-stroke-width': 1.5,
            'circle-radius': ['step', ['get', 'point_count'], 14, 10, 18, 50, 24],
          },
        },
      ]
      // Labels need the style's glyphs (absent from the fallback style).
      if (this.map.getStyle().glyphs) {
        specs.push({
          ...common,
          id: `${id}:cluster-count`,
          type: 'symbol',
          filter: ['has', 'point_count'],
          layout: { 'text-field': ['get', 'point_count_abbreviated'], 'text-font': LABEL_FONT, 'text-size': 12 },
          paint: { 'text-color': '#0f172a' },
        })
      }
      return [...specs, ...this.pointSpecs(entry, { ...common, filter: UNCLUSTERED })]
    }
    if (layer.geometryType === 'line') {
      return [
        {
          ...common,
          ...tileFilter,
          id: `${id}:lines`,
          type: 'line',
          layout: { 'line-cap': 'round', 'line-join': 'round' },
          paint: {
            'line-color': color,
            'line-width': ['interpolate', ['linear'], ['zoom'], 5, 1, 10, 2.5, 14, 4],
          },
        },
      ]
    }
    if (layer.geometryType === 'polygon') {
      // An analysis is a choropleth: opaque fills, territories set apart by
      // thin dark borders.
      const choropleth = layer.analytics !== undefined
      return [
        {
          ...common,
          ...tileFilter,
          id: `${id}:fill`,
          type: 'fill',
          paint: { 'fill-color': color, 'fill-opacity': choropleth ? 0.7 : 0.25 },
        },
        {
          ...common,
          ...tileFilter,
          id: `${id}:outline`,
          type: 'line',
          paint: choropleth ? { 'line-color': '#0f172a', 'line-width': 0.5 } : { 'line-color': color, 'line-width': 1 },
        },
      ]
    }
    return this.pointSpecs(entry, { ...common, ...tileFilter })
  }

  /**
   * Points: a disc sized and coloured by the catalog style, and its icon when
   * the layer declares one. Icons never give way to collisions, so every
   * point stays drawn and counted.
   */
  private pointSpecs(
    entry: Active,
    common: Omit<CircleLayerSpecification, 'id' | 'type' | 'paint' | 'layout'>,
  ): LayerSpecification[] {
    const id = sourceId(entry.layer)
    const symbol = pointSymbol(entry.layer, entry.color)
    const disc: LayerSpecification = {
      ...common,
      id: `${id}:points`,
      type: 'circle',
      paint: {
        'circle-color': symbol.color,
        'circle-opacity': 0.9,
        'circle-radius': symbol.radius,
        'circle-stroke-color': '#0f172a',
        'circle-stroke-width': 1.5,
      },
    }
    if (!symbol.icon) return [disc]
    return [
      disc,
      {
        ...common,
        id: `${id}:icons`,
        type: 'symbol',
        layout: {
          'icon-image': symbol.icon.image,
          'icon-size': symbol.icon.size,
          'icon-allow-overlap': true,
          'icon-ignore-placement': true,
        },
        paint: { 'icon-color': symbol.icon.color },
      },
    ]
  }

  /**
   * Hover on interactive layers; click on a cluster zooms into it. Handlers
   * bound to a layer id survive the layer being recreated by setSource.
   */
  private listen(entry: Active): void {
    const canvas = this.map.getCanvas()
    const handlers: Handler[] = []
    for (const { id, interactive } of drawnLayers(entry.layer)) {
      if (!interactive) continue
      handlers.push(
        [
          'mousemove',
          id,
          (e) => {
            const f = e.features?.[0]
            if (!f) return
            canvas.style.cursor = 'pointer'
            this.events.onHover({ layer: entry.layer, properties: f.properties, x: e.point.x, y: e.point.y })
          },
        ],
        [
          'mouseleave',
          id,
          () => {
            canvas.style.cursor = ''
            this.events.onHover(null)
          },
        ],
      )
    }
    if (entry.layer.renderMode === 'features' && entry.layer.geometryType === 'point') {
      const id = sourceId(entry.layer)
      const clusters = `${id}:clusters`
      handlers.push(
        ['mousemove', clusters, () => (canvas.style.cursor = 'pointer')],
        ['mouseleave', clusters, () => (canvas.style.cursor = '')],
        [
          'click',
          clusters,
          (e) => {
            const f = e.features?.[0]
            const clusterId = f?.properties.cluster_id
            if (!f || typeof clusterId !== 'number' || f.geometry.type !== 'Point') return
            const center = f.geometry.coordinates as [number, number]
            void this.map
              .getSource<GeoJSONSource>(id)
              ?.getClusterExpansionZoom(clusterId)
              .then((zoom) => this.map.easeTo({ center, zoom }))
          },
        ],
      )
    }
    entry.handlers = handlers
    for (const [type, layerId, fn] of handlers) this.map.on(type, layerId, fn)
  }

  private removeFromMap(layer: Layer): void {
    const id = sourceId(layer)
    for (const { id: layerId } of [...drawnLayers(layer)].reverse()) {
      if (this.map.getLayer(layerId)) this.map.removeLayer(layerId)
    }
    if (this.map.getSource(id)) this.map.removeSource(id)
  }

  private remove(entry: Active): void {
    entry.controller?.abort()
    for (const [type, layerId, fn] of entry.handlers) this.map.off(type, layerId, fn)
    this.events.onHover(null)
    this.removeFromMap(entry.layer)
    this.active.delete(entry.layer.id)
    this.events.onStatus(entry.layer.id, undefined)
  }

  private refreshAll(): void {
    for (const entry of this.active.values()) this.refresh(entry)
  }

  /** Reports a tile layer as loaded once MapLibre has its visible tiles. */
  private tileStatus(source: string | undefined): void {
    const entry = [...this.active.values()].find((a) => sourceId(a.layer) === source)
    if (!entry || entry.layer.renderMode !== 'tiles' || this.map.getZoom() < entry.layer.minZoom) return
    if (source && this.map.isSourceLoaded(source)) this.events.onStatus(entry.layer.id, { kind: 'ready', complete: true })
  }

  private refresh(entry: Active): void {
    // A camera move is under way (e.g. zooming to a chosen territory): its
    // moveend will refresh for the final view.
    if (this.map.isMoving()) return
    const { layer } = entry
    if (this.map.getZoom() < layer.minZoom) {
      entry.controller?.abort()
      this.events.onStatus(layer.id, { kind: 'zoom', minZoom: layer.minZoom })
      return
    }
    if (layer.renderMode === 'tiles') {
      const id = sourceId(layer)
      this.events.onStatus(
        layer.id,
        this.map.getSource(id) && this.map.isSourceLoaded(id) ? { kind: 'ready', complete: true } : { kind: 'loading' },
      )
      return
    }

    const b = this.map.getBounds()
    const view: BBox = [b.getWest(), b.getSouth(), b.getEast(), b.getNorth()]
    const zoom = this.map.getZoom()
    if (!shouldFetch(entry.loaded, view, zoom)) {
      // A request still in flight targets a view we have left: drop it, or its
      // late answer would replace the data that covers this one.
      entry.controller?.abort()
      this.events.onStatus(layer.id, {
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
    this.events.onStatus(layer.id, { kind: 'loading' })

    fetchInfrastructuresInView(layer.id, bbox, entry.params, controller.signal)
      .then(({ features: loaded, complete }) => {
        if (controller.signal.aborted) return
        // MapLibre drops non-integer feature ids: copy the id into the
        // properties, where the click handler finds it.
        const features = loaded.map((f) => ({ ...f, properties: { ...f.properties, id: f.id } }))
        this.map.getSource<GeoJSONSource>(sourceId(layer))?.setData({ type: 'FeatureCollection', features })
        entry.loaded = { bbox, complete, zoom }
        entry.features = features
        this.events.onStatus(layer.id, {
          kind: 'ready',
          complete,
          inView: features.filter((f) => inBounds(f, view)).length,
        })
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        this.events.onStatus(layer.id, {
          kind: 'error',
          message: err instanceof Error ? err.message : String(err),
        })
      })
  }
}
