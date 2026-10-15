import { useEffect, useState } from 'react'

export type ApiState<T> =
  | { status: 'loading' }
  | { status: 'error'; message: string }
  | { status: 'ready'; data: T }

/**
 * Loads data once per `key` (none: once), cancelling the request if the key
 * changes or the component unmounts. `load` must not change between renders
 * for a given key.
 */
export function useApi<T>(load: (signal: AbortSignal) => Promise<T>, key: unknown = null): ApiState<T> {
  const [state, setState] = useState<{ key: unknown; value: ApiState<T> }>({ key, value: { status: 'loading' } })
  // A new key starts from a loading state, set during render (not in the effect).
  if (state.key !== key) setState({ key, value: { status: 'loading' } })

  useEffect(() => {
    const controller = new AbortController()
    load(controller.signal)
      .then((data) => setState({ key, value: { status: 'ready', data } }))
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        setState({ key, value: { status: 'error', message: err instanceof Error ? err.message : String(err) } })
      })
    return () => controller.abort()
    // eslint-disable-next-line react-hooks/exhaustive-deps -- `load` is tied to `key` by contract.
  }, [key])

  return state.key === key ? state.value : { status: 'loading' }
}
