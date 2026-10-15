// The data client: the only module that knows the API contract.
import type { ApiErrorBody, Catalog } from './types'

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

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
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
