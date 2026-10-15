import { useEffect, useState } from 'react'
import { fetchTerritories } from '../api/client'
import type { Territories } from '../api/types'

export type TerritoriesState =
  | { status: 'loading' }
  | { status: 'error'; message: string }
  | { status: 'ready'; territories: Territories }

export function useTerritories(): TerritoriesState {
  const [state, setState] = useState<TerritoriesState>({ status: 'loading' })
  useEffect(() => {
    const controller = new AbortController()
    fetchTerritories(controller.signal)
      .then((territories) => setState({ status: 'ready', territories }))
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        setState({ status: 'error', message: err instanceof Error ? err.message : String(err) })
      })
    return () => controller.abort()
  }, [])
  return state
}
