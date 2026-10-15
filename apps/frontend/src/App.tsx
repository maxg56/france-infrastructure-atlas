import { useCallback, useMemo, useState } from 'react'
import type { PlaceResult, Territory } from './api/types'
import { LayerPanel } from './layers/LayerPanel'
import type { LayerStatus, LayerStatuses } from './layers/status'
import type { TerritorySelection } from './layers/TerritoryFilter'
import { useCatalog } from './layers/useCatalog'
import { useTerritories } from './layers/useTerritories'
import { AtlasMap, type MapFocus } from './map/AtlasMap'
import type { LayerRequest } from './map/featureLayers'
import { DetailsPanel } from './shell/DetailsPanel'
import { TopBar } from './shell/TopBar'

/** Metropolitan France, Corsica included. */
const FRANCE: MapFocus = { bbox: [-5.5, 41.2, 10.0, 51.3] }

export function App() {
  const catalog = useCatalog()
  const territories = useTerritories()
  const [active, setActive] = useState<ReadonlySet<string>>(new Set())
  const [statuses, setStatuses] = useState<LayerStatuses>({})
  const [territory, setTerritory] = useState<TerritorySelection>({})
  const [focus, setFocus] = useState<MapFocus>()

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

  const chooseTerritory = useCallback((value: TerritorySelection, target: Territory | undefined) => {
    setTerritory(value)
    setFocus(target ? { bbox: target.bbox } : FRANCE)
  }, [])

  const goToPlace = useCallback((place: PlaceResult) => setFocus({ bbox: place.bbox }), [])

  const requests = useMemo<LayerRequest[]>(() => {
    if (catalog.status !== 'ready') return []
    const params: Record<string, string> = {}
    if (territory.region) params.region = territory.region
    if (territory.departement) params.departement = territory.departement
    return catalog.catalog.layers.filter((l) => active.has(l.id)).map((layer) => ({ layer, params }))
  }, [catalog, active, territory])
  const families = useMemo(() => (catalog.status === 'ready' ? catalog.catalog.families : []), [catalog])

  return (
    <div className="flex h-dvh flex-col bg-slate-950 text-slate-100">
      <TopBar onPlace={goToPlace} />
      <main className="flex min-h-0 flex-1">
        <LayerPanel
          state={catalog}
          active={active}
          statuses={statuses}
          onToggle={toggle}
          territories={territories}
          territory={territory}
          onTerritory={chooseTerritory}
        />
        <AtlasMap layers={requests} families={families} focus={focus} onLayerStatus={setStatus} />
        <DetailsPanel />
      </main>
    </div>
  )
}
