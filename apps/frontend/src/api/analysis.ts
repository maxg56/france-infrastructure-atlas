// Results of the analytics module, served generically by the API.
import { getJSON } from './client'

/** One computation of an analysis, as recorded by the module. */
export interface AnalysisRun {
  /** Version of the method. */
  version: string
  computedAt: string
  durationMs: number
  parameters: Record<string, unknown>
  /** Published version of each Dataset read. */
  dataVersions: Record<string, number>
  inputRows: number
  outputRows: number
}

/** The latest run of an analysis and its rows (the columns of its table, in camelCase). */
export interface AnalysisResult<Row> {
  analysis: string
  run: AnalysisRun
  rows: Row[]
}

/** GET /api/v1/analytics/{analysis}; an ApiError 404 when it is unknown or not computed yet. */
export function fetchAnalysis<Row>(analysis: string, signal?: AbortSignal): Promise<AnalysisResult<Row>> {
  return getJSON<AnalysisResult<Row>>(`/api/v1/analytics/${encodeURIComponent(analysis)}`, signal)
}
