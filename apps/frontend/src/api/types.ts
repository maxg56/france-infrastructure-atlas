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
  /** Shown on the map while the layer is active. */
  attribution?: string
  /** Positions generalized to a grid of this step, in degrees. */
  geometryPrecision?: number
  /** Public attributes shown on the detail sheet, in order. */
  attributes?: DisplayAttribute[]
  /** Set for a layer showing the results of an analysis rather than Infrastructures. */
  analytics?: AnalyticsSource
}

/**
 * The analysis an analytics layer shows: one feature per row of its latest
 * run, drawn as the territory whose code is in the row's `territory` column,
 * or with the row's own geometry (its `geometry` column), identified by its
 * `key` column. Feature ids are "<layer id>:<territory code or key>".
 */
export interface AnalyticsSource {
  analysis: string
  territory?: 'region' | 'departement' | 'commune'
  /** Column of a row's own geometry; the row then has a key and a name. */
  geometry?: string
  key?: string
  /** Column naming a row (the title of its sheet). */
  name?: string
  /** For a typology: the columns of each row's group (catalog snake_case names). */
  groups?: { attribute: string; label: string; description?: string; rank?: string }
  /** What the results do not say, shown with the sheet. */
  limitations?: string
  /** The latest run; null when the analysis has not been computed yet. */
  run: { version: string; computedAt: string } | null
}

export interface LayerStyle {
  /**
   * Point symbol area proportional to a numeric attribute, from 0 to max; or,
   * with sizes, a share of the default size by value of an enum filter attribute.
   */
  sizeBy?: { attribute: string; max: number } | { attribute: string; sizes: { value: string; scale: number }[] }
  /** Colour by value of an enum filter attribute; others use the family colour. */
  colorBy?: { attribute: string; colors: { value: string; color: string }[] }
  /** Continuous colour by a range filter attribute (excludes colorBy). */
  colorRamp?: ColorRamp
  /** Icon of the layer's points, drawn on the disc (one of the atlas's icons). */
  icon?: string
  /** Icon by value of an enum filter attribute; others use icon. */
  iconBy?: { attribute: string; icons: { value: string; icon: string }[] }
}

/**
 * Colours interpolated between stops of increasing values (beyond them: the
 * colour of the first or last stop); features without a number take
 * noDataColor. A diverging ramp runs away from its neutral center, one of its
 * inner stops.
 */
export interface ColorRamp {
  attribute: string
  kind: 'continuous' | 'diverging'
  center?: number
  stops: { value: number; color: string }[]
  noDataColor: string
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

/** An infrastructure whose name matches a search. */
export interface InfrastructureResult {
  id: string
  layer: string
  label: string
  /** Layer label and région. */
  context?: string
  bbox: BBox
}

export interface SearchResults {
  places: PlaceResult[]
  infrastructures: InfrastructureResult[]
}

export interface DisplayAttribute {
  attribute: string
  label: string
  kind: 'text' | 'number' | 'date'
  unit?: string
}

export interface DatasetInfo {
  id: string
  name: string
  publisher: string
  license: string
  licenseUrl: string
  sourceUrl: string
  /** ISO date of the published version's import (null when never published). */
  updatedAt: string | null
  count?: number
  published?: boolean
  lastImport?: ImportInfo | null
}

export interface ImportInfo {
  id: number
  status: 'running' | 'succeeded' | 'failed'
  startedAt: string
  finishedAt: string | null
  durationMs: number | null
  imported: number
  rejected: number
  repaired: number
  skipped: number
  errors: string[]
}

export interface InfrastructureDetail {
  type: 'Feature'
  id: string
  layer: string
  geometry: Geometry
  properties: InfrastructureProperties
  dataset: DatasetInfo
  /** Rank within its région by the layer's size attribute. */
  context?: { attribute: string; rank: number; of: number; scope: string } | null
  /** Records of other sources describing the same object (dedup). */
  merged?: MergedRecord[]
}

export interface MergedRecord {
  id: string
  name: string
  dataset: DatasetInfo
  properties: Record<string, unknown>
}

/** A Dataset an indicator is computed from. */
export interface StatSource {
  id: string
  name: string
  publisher: string
  license: string
  licenseUrl: string
  sourceUrl: string
}

/** One figure of the dashboard. */
export interface Indicator {
  id: string
  layer: string
  family: string
  label: string
  value: number
  unit: string
  /** ISO 8601: a date (state of the data), a year, or an interval "a/b". */
  period: string
  sources: StatSource[]
  limitations: string
  /** The value by subcategory, in catalog order. */
  breakdown?: { key: string; label: string; value: number }[]
}

/** A yearly series as published: a missing year has no point. */
export interface Series {
  id: string
  family: string
  label: string
  unit: string
  /** "first/last" period covered. */
  period: string
  sources: StatSource[]
  limitations: string
  points: { period: string; value: number; breakdown?: { key: string; label: string; value: number }[] }[]
}

export interface StatsTerritory {
  code: string
  nom: string
  indicators: Indicator[]
  /** Published series; empty when none exists for the territory. */
  series: Series[]
}

export interface StatsNational {
  indicators: Indicator[]
  series: Series[]
}
