import { useCallback, useMemo, useState } from 'react'
import { LayerPanel } from './layers/LayerPanel'
import type { LayerStatus, LayerStatuses } from './layers/status'
import { useCatalog } from './layers/useCatalog'
import { AtlasMap } from './map/AtlasMap'
import { DetailsPanel } from './shell/DetailsPanel'
import { TopBar } from './shell/TopBar'

export function App() {
  const catalog = useCatalog()
  const [active, setActive] = useState<ReadonlySet<string>>(new Set())
  const [statuses, setStatuses] = useState<LayerStatuses>({})

  const toggle = useCallback((layerId: string, on: boolean) => {
    setActive((prev) => {
      const next = new Set(prev)
      if (on) next.add(layerId)
      else next.delete(layerId)
      return next
    })
  }, [])

  const setStatus = useCallback((layerId: string, status: LayerStatus | undefined) => {
    setStatuses((prev) =>
      status
        ? { ...prev, [layerId]: status }
        : Object.fromEntries(Object.entries(prev).filter(([id]) => id !== layerId)),
    )
  }, [])

  const activeLayers = useMemo(
    () => (catalog.status === 'ready' ? catalog.catalog.layers.filter((l) => active.has(l.id)) : []),
    [catalog, active],
  )
  const families = useMemo(() => (catalog.status === 'ready' ? catalog.catalog.families : []), [catalog])

  return (
    <div className="flex h-dvh flex-col bg-slate-950 text-slate-100">
      <TopBar />
      <main className="flex min-h-0 flex-1">
        <LayerPanel state={catalog} active={active} statuses={statuses} onToggle={toggle} />
        <AtlasMap layers={activeLayers} families={families} onLayerStatus={setStatus} />
        <DetailsPanel />
      </main>
    </div>
  )
}
