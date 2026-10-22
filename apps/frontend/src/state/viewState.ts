import type { FilterValue, LayerFilterValues } from '../layers/filters'

/**
 * Everything that makes up a view of the atlas, serialized in the URL so a
 * view can be shared, bookmarked and navigated with the browser history.
 * (The UI theme is a reader's preference, kept out of shared links.)
 */
export interface ViewState {
  view: ViewId
  /** Absent: the whole of metropolitan France. */
  camera?: { center: [number, number]; zoom: number }
  basemap: BasemapId
  /** Active layer ids, in activation order. */
  layers: string[]
  /** Attribute filters of active layers. */
  filters: Readonly<Record<string, LayerFilterValues>>
  territory: { region?: string; departement?: string }
  /** The infrastructure whose sheet is open (undefined: none). */
  selected?: string | undefined
  /** Territories shown by the dashboard (none: the whole of France). */
  stats: { level: 'region' | 'departement'; codes: string[] }
}

export const VIEW_IDS = ['carte', 'dashboard', 'qualite'] as const
export type ViewId = (typeof VIEW_IDS)[number]

export const BASEMAP_IDS = ['sombre', 'clair', 'plan-ign', 'photo-ign'] as const
export type BasemapId = (typeof BASEMAP_IDS)[number]

export const DEFAULT_VIEW: ViewState = {
  view: 'carte',
  basemap: 'sombre',
  layers: [],
  filters: {},
  territory: {},
  stats: { level: 'region', codes: [] },
}

const identifier = /^[a-z][a-z0-9_]*$/
const layerId = /^[a-z0-9][a-z0-9-]*$/
const enumValue = /^[a-z0-9][a-z0-9-]*$/
const territoryCode = /^([0-9]{2,3}|2[AB])$/

const round = (v: number, digits: number) => Number(v.toFixed(digits))

function serializeFilter(v: FilterValue): string | undefined {
  switch (v.kind) {
    case 'enum':
      return v.values.length > 0 ? `e:${v.values.join('|')}` : undefined
    case 'range':
      return v.min === undefined && v.max === undefined ? undefined : `r:${v.min ?? ''}~${v.max ?? ''}`
    case 'boolean':
      return v.value === undefined ? undefined : `b:${v.value ? 1 : 0}`
  }
}

function parseFilter(s: string): FilterValue | undefined {
  const [kind, body = ''] = [s.slice(0, 1), s.slice(2)]
  if (s[1] !== ':') return undefined
  if (kind === 'e') {
    const values = body.split('|')
    return values.length > 0 && values.every((v) => enumValue.test(v)) ? { kind: 'enum', values } : undefined
  }
  if (kind === 'r') {
    const [lo = '', hi = ''] = body.split('~')
    const num = (x: string) => (x === '' ? undefined : Number(x))
    const min = num(lo)
    const max = num(hi)
    if ((min !== undefined && !Number.isFinite(min)) || (max !== undefined && !Number.isFinite(max))) return undefined
    if (min === undefined && max === undefined) return undefined
    return { kind: 'range', ...(min === undefined ? {} : { min }), ...(max === undefined ? {} : { max }) }
  }
  if (kind === 'b' && (body === '0' || body === '1')) return { kind: 'boolean', value: body === '1' }
  return undefined
}

/**
 * The URL query (without "?") for a view; the default view is "". The basemap
 * is left out when it is the reader's default (which follows their theme).
 */
export function serializeView(state: ViewState, basemapDefault: BasemapId = DEFAULT_VIEW.basemap): string {
  const p = new URLSearchParams()
  if (state.view !== 'carte') p.set('v', state.view)
  if (state.camera) {
    p.set('c', `${round(state.camera.center[0], 5)},${round(state.camera.center[1], 5)}`)
    p.set('z', String(round(state.camera.zoom, 2)))
  }
  if (state.basemap !== basemapDefault) p.set('fond', state.basemap)
  if (state.layers.length > 0) p.set('couches', state.layers.join(','))
  for (const layer of [...state.layers].sort()) {
    const values = state.filters[layer] ?? {}
    const tokens = Object.keys(values)
      .sort()
      .flatMap((attr) => {
        const v = values[attr]
        const s = v && serializeFilter(v)
        return s ? [`${attr}:${s}`] : []
      })
    if (tokens.length > 0) p.set(`f.${layer}`, tokens.join(';'))
  }
  if (state.territory.region) p.set('region', state.territory.region)
  if (state.territory.departement) p.set('dep', state.territory.departement)
  if (state.selected) p.set('sel', state.selected)
  if (state.stats.level !== 'region') p.set('niveau', 'dep')
  if (state.stats.codes.length > 0) p.set('cmp', state.stats.codes.join(','))
  return p.toString()
}

/** The view a URL query describes; anything malformed falls back to the default. */
export function parseView(query: string, basemapDefault: BasemapId = DEFAULT_VIEW.basemap): ViewState {
  const p = new URLSearchParams(query)
  const state: ViewState = {
    ...DEFAULT_VIEW,
    basemap: basemapDefault,
    layers: [],
    filters: {},
    territory: {},
    stats: { level: p.get('niveau') === 'dep' ? 'departement' : 'region', codes: [] },
  }

  const view = p.get('v')
  if (view && (VIEW_IDS as readonly string[]).includes(view)) state.view = view as ViewId

  const parts = (p.get('c') ?? '').split(',')
  const [lon, lat] = parts.map(Number)
  const zText = p.get('z') ?? ''
  const zoom = Number(zText)
  if (
    parts.length === 2 && parts.every((x) => x.trim() !== '') && zText.trim() !== '' &&
    lon !== undefined && lat !== undefined && Number.isFinite(lon) && Number.isFinite(lat) &&
    Math.abs(lon) <= 180 && Math.abs(lat) <= 90 && Number.isFinite(zoom) && zoom >= 0 && zoom <= 22
  ) {
    state.camera = { center: [lon, lat], zoom }
  }

  const basemap = p.get('fond')
  if (basemap && (BASEMAP_IDS as readonly string[]).includes(basemap)) state.basemap = basemap as BasemapId

  state.layers = [...new Set((p.get('couches') ?? '').split(',').filter((id) => layerId.test(id)))]

  const filters: Record<string, LayerFilterValues> = {}
  for (const layer of state.layers) {
    const raw = p.get(`f.${layer}`)
    if (!raw) continue
    const values: Record<string, FilterValue> = {}
    for (const token of raw.split(';')) {
      const sep = token.indexOf(':')
      const attr = token.slice(0, sep)
      const value = sep > 0 && identifier.test(attr) ? parseFilter(token.slice(sep + 1)) : undefined
      if (value) values[attr] = value
    }
    if (Object.keys(values).length > 0) filters[layer] = values
  }
  state.filters = filters

  const region = p.get('region')
  const departement = p.get('dep')
  if (region && territoryCode.test(region)) state.territory.region = region
  if (departement && territoryCode.test(departement)) state.territory.departement = departement

  const selected = p.get('sel')
  if (selected) state.selected = selected

  state.stats.codes = [...new Set((p.get('cmp') ?? '').split(',').filter((c) => territoryCode.test(c)))]
  return state
}
