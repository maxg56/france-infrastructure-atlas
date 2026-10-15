import { fetchCatalog } from '../api/client'
import type { Catalog } from '../api/types'
import { type ApiState, useApi } from '../api/useApi'

export type CatalogState = ApiState<Catalog>

export function useCatalog(): CatalogState {
  return useApi(fetchCatalog)
}
