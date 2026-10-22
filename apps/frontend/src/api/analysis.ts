// Results of the analytics module, served generically by the API.
import { ApiError, getJSON } from './client'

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

/**
 * GET /api/v1/analytics/{analysis}; null when the analysis is unknown or not
 * computed yet (404), which every page shows as « pas encore calculée ».
 */
export async function fetchAnalysis<Row>(analysis: string, signal?: AbortSignal): Promise<AnalysisResult<Row> | null> {
  try {
    return await getJSON<AnalysisResult<Row>>(`/api/v1/analytics/${encodeURIComponent(analysis)}`, signal)
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null
    throw err
  }
}
