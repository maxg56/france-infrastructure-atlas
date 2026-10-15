// Types of the REST API contract (mirrors GET /api/v1/layers).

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
}

export interface Catalog {
  families: Family[]
  layers: Layer[]
}

export interface ApiErrorBody {
  error: { code: string; message: string }
}
