// The data client: the only module that knows the API contract.
import type {
  ApiErrorBody,
  Catalog,
  DatasetInfo,
  InfrastructureDetail,
  InfrastructurePage,
  InfrastructureResult,
  PlaceResult,
  SearchResults,
  StatsNational,
  StatsTerritory,
  Territories,
} from './types'

export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, { headers: { Accept: 'application/json' }, signal: signal ?? null })
  if (!res.ok) {
    // Proxies may answer with any body: only trust the uniform error format.
    const body = (await res.json().catch(() => null)) as Partial<ApiErrorBody> | null
    throw new ApiError(
      res.status,
      body?.error?.code ?? 'http_error',
      body?.error?.message ?? `HTTP ${res.status}`,
    )
  }
  return (await res.json()) as T
}

export function fetchCatalog(signal?: AbortSignal): Promise<Catalog> {
  return getJSON<Catalog>('/api/v1/layers', signal)
}

export function fetchTerritories(signal?: AbortSignal): Promise<Territories> {
  return getJSON<Territories>('/api/v1/regions', signal)
}

/** Places (communes, départements, régions) and infrastructures matching q. */
export async function search(q: string, signal?: AbortSignal): Promise<SearchResults> {
  const body = await getJSON<{ results: PlaceResult[]; infrastructures?: InfrastructureResult[] }>(
    `/api/v1/search?${new URLSearchParams({ q })}`,
    signal,
  )
  return { places: body.results, infrastructures: body.infrastructures ?? [] }
}

/** Extra query parameters: territory and attribute filters. */
export type QueryParams = Readonly<Record<string, string>>

export interface InfrastructureQuery {
  layer: string
  bbox: readonly [number, number, number, number]
  params?: QueryParams
  limit?: number
  cursor?: string
}

export function fetchInfrastructures(
  q: InfrastructureQuery,
  signal?: AbortSignal,
): Promise<InfrastructurePage> {
  const params = new URLSearchParams({ ...q.params, layer: q.layer, bbox: q.bbox.join(',') })
  if (q.limit !== undefined) params.set('limit', String(q.limit))
  if (q.cursor !== undefined) params.set('cursor', q.cursor)
  return getJSON<InfrastructurePage>(`/api/v1/infrastructures?${params}`, signal)
}

/**
 * Loads every infrastructure of a layer in the bbox, following cursors up to
 * `maxPages`. `complete` is false when the cap truncated the result.
 */
export async function fetchInfrastructuresInView(
  layer: string,
  bbox: readonly [number, number, number, number],
  params: QueryParams,
  signal: AbortSignal,
  { pageSize = 2000, maxPages = 5 } = {},
): Promise<{ features: InfrastructurePage['features']; complete: boolean }> {
  const features: InfrastructurePage['features'] = []
  let cursor: string | undefined
  for (let page = 0; page < maxPages; page++) {
    const res = await fetchInfrastructures(
      { layer, bbox, params, limit: pageSize, ...(cursor === undefined ? {} : { cursor }) },
      signal,
    )
    features.push(...res.features)
    if (res.nextCursor === null) return { features, complete: true }
    cursor = res.nextCursor
  }
  return { features, complete: false }
}

export async function fetchDatasets(signal?: AbortSignal): Promise<DatasetInfo[]> {
  return (await getJSON<{ datasets: DatasetInfo[] }>('/api/v1/datasets', signal)).datasets
}

export function fetchInfrastructure(id: string, signal?: AbortSignal): Promise<InfrastructureDetail> {
  return getJSON<InfrastructureDetail>(`/api/v1/infrastructures/${encodeURIComponent(id)}`, signal)
}

/** National indicators and series. */
export async function fetchStatsOverview(signal?: AbortSignal): Promise<StatsNational> {
  const body = await getJSON<Partial<StatsNational>>('/api/v1/stats/overview', signal)
  return { indicators: body.indicators ?? [], series: body.series ?? [] }
}

/** Indicators of every région. */
export async function fetchStatsRegions(signal?: AbortSignal): Promise<StatsTerritory[]> {
  return (await getJSON<{ regions: StatsTerritory[] }>('/api/v1/stats/regions', signal)).regions
}

/** Indicators of every département. */
export async function fetchStatsDepartements(signal?: AbortSignal): Promise<StatsTerritory[]> {
  return (await getJSON<{ departements: StatsTerritory[] }>('/api/v1/stats/departements', signal)).departements
}

export type ExportFormat = 'csv' | 'geojson'

/** The download URL of a layer's objects in a bbox, with the given filters. */
export function exportUrl(layer: string, format: ExportFormat, bbox: readonly number[] | undefined, params: QueryParams): string {
  const p = new URLSearchParams({ ...params, layer, format })
  if (bbox) p.set('bbox', bbox.map((v) => v.toFixed(5)).join(','))
  return `/api/v1/export?${p}`
}
