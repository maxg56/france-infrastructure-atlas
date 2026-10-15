import { fetchTerritories } from '../api/client'
import type { Territories } from '../api/types'
import { type ApiState, useApi } from '../api/useApi'

export type TerritoriesState = ApiState<Territories>

export function useTerritories(): TerritoriesState {
  return useApi(fetchTerritories)
}
