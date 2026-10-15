import { useCallback, useEffect, useRef, useState } from 'react'
import { type BasemapId, parseView, serializeView, type ViewState } from './viewState'

type Update = Partial<ViewState> | ((prev: ViewState) => Partial<ViewState>)

/**
 * The view state, kept in the URL. `update` adds a history entry (layers,
 * filters, territory, selection…); `replace` does not (camera moves).
 * `restored` changes when the state comes back from the history (Back /
 * Forward), so the map can jump to the restored camera.
 */
export function useViewState(basemapDefault: BasemapId) {
  const [state, setState] = useState<ViewState>(() => parseView(window.location.search, basemapDefault))
  const [restored, setRestored] = useState(0)
  const pending = useRef<'push' | 'replace' | null>(null)

  const apply = useCallback((mode: 'push' | 'replace', u: Update) => {
    setState((prev) => {
      const next = { ...prev, ...(typeof u === 'function' ? u(prev) : u) }
      // Push wins over replace when both happen before the URL is written.
      if (mode === 'push' || pending.current === null) pending.current = mode
      return next
    })
  }, [])

  useEffect(() => {
    const mode = pending.current
    if (!mode) return
    const write = () => {
      pending.current = null
      const q = serializeView(state, basemapDefault)
      const url = `${window.location.pathname}${q ? `?${q}` : ''}`
      if (url === `${window.location.pathname}${window.location.search}`) return
      try {
        if (mode === 'push') window.history.pushState(null, '', url)
        else window.history.replaceState(null, '', url)
      } catch {
        // Browsers rate-limit history updates; the next change writes the URL.
      }
    }
    if (mode === 'push') {
      write()
      return
    }
    // Camera moves come in bursts: write the URL once they settle.
    const timer = setTimeout(write, 300)
    return () => clearTimeout(timer)
  }, [state, basemapDefault])

  useEffect(() => {
    const onPop = () => {
      setState(parseView(window.location.search, basemapDefault))
      setRestored((n) => n + 1)
    }
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [basemapDefault])

  const update = useCallback((u: Update) => apply('push', u), [apply])
  const replace = useCallback((u: Update) => apply('replace', u), [apply])
  return { state, update, replace, restored }
}
