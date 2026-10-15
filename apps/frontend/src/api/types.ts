// Types of the REST API contract.
import type { Feature, Geometry } from 'geojson'

export type RenderMode = 'tiles' | 'features'
export type GeometryType = 'point' | 'line' | 'polygon'
export type FilterKind = 'enum' | 'range' | 'boolean'

export interface Family {
  id: string
  label: string
  color: string
}

export interface FilterValue {
  value: string
  label: string
}

export interface LayerFilter {
  attribute: string
  label: string
  kind: FilterKind
  unit?: string
  values?: FilterValue[]
}

export interface Layer {
  id: string
  family: string
  label: string
  geometryType: GeometryType
  renderMode: RenderMode
  minZoom: number
  maxZoom: number
  datasets: string[]
  exportAllowed: boolean
  filters: LayerFilter[]
  style?: LayerStyle
}

export interface LayerStyle {
  /** Point symbol area proportional to a numeric attribute, from 0 to max. */
  sizeBy?: { attribute: string; max: number }
}

export interface Catalog {
  families: Family[]
  layers: Layer[]
}

export interface ApiErrorBody {
  error: { code: string; message: string }
}

export interface InfrastructureProperties {
  name: string
  dataset: string
  subcategory?: string
  region?: string
  departement?: string
  [attribute: string]: unknown
}

export interface InfrastructurePage {
  type: 'FeatureCollection'
  features: Feature<Geometry, InfrastructureProperties>[]
  nextCursor: string | null
  /** Present on the first page only. */
  total?: number
}

/** [minLon, minLat, maxLon, maxLat] in EPSG:4326. */
export type BBox = [number, number, number, number]

export interface Territory {
  code: string
  nom: string
  region?: string
  bbox: BBox
}

export interface Territories {
  regions: Territory[]
  departements: Territory[]
}

export interface PlaceResult {
  type: 'region' | 'departement' | 'commune'
  code: string
  label: string
  context?: string
  bbox: BBox
}
