import { useCallback, useMemo, useState } from 'react'
import type { PlaceResult, Territory } from './api/types'
import { type LayerFilterValues, toMapLibreFilter, toQueryParams } from './layers/filters'
import { LayerPanel } from './layers/LayerPanel'
import type { LayerStatus, LayerStatuses } from './layers/status'
import type { TerritorySelection } from './layers/TerritoryFilter'
import { useCatalog } from './layers/useCatalog'
import { useTerritories } from './layers/useTerritories'
import { AtlasMap, type MapFocus } from './map/AtlasMap'
import type { LayerRequest } from './map/featureLayers'
import { fetchDatasets } from './api/client'
import { useApi } from './api/useApi'
import { DetailsPanel, type Selection } from './details/DetailsPanel'
import { TopBar } from './shell/TopBar'

/** Metropolitan France, Corsica included. */
const FRANCE: MapFocus = { bbox: [-5.5, 41.2, 10.0, 51.3] }

export function App() {
  const catalog = useCatalog()
  const territories = useTerritories()
  const datasets = useApi(fetchDatasets)
  const [selection, setSelection] = useState<Selection>()
  const [active, setActive] = useState<ReadonlySet<string>>(new Set())
  const [statuses, setStatuses] = useState<LayerStatuses>({})
  const [territory, setTerritory] = useState<TerritorySelection>({})
  const [focus, setFocus] = useState<MapFocus>()
  const [filters, setFilters] = useState<Readonly<Record<string, LayerFilterValues>>>({})

  const setLayerFilters = useCallback((layerId: string, values: LayerFilterValues) => {
    setFilters((prev) => ({ ...prev, [layerId]: values }))
  }, [])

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
    const territoryParams: Record<string, string> = {}
    if (territory.region) territoryParams.region = territory.region
    if (territory.departement) territoryParams.departement = territory.departement
    return catalog.data.layers
      .filter((l) => active.has(l.id))
      .map((layer) => {
        const values = filters[layer.id] ?? {}
        return {
          layer,
          params: { ...territoryParams, ...toQueryParams(layer, values) },
          filter: toMapLibreFilter(layer, values),
        }
      })
  }, [catalog, active, territory, filters])
  const catalogData = catalog.status === 'ready' ? catalog.data : undefined
  const territoryData = territories.status === 'ready' ? territories.data : undefined

  return (
    <div className="flex h-dvh flex-col bg-slate-950 text-slate-100">
      <TopBar onPlace={goToPlace} />
      <main className="flex min-h-0 flex-1">
        <LayerPanel
          state={catalog}
          active={active}
          statuses={statuses}
          onToggle={toggle}
          filters={filters}
          onFilter={setLayerFilters}
          datasets={datasets.status === 'ready' ? datasets.data : []}
          territories={territories}
          territory={territory}
          onTerritory={chooseTerritory}
        />
        <AtlasMap
          layers={requests}
          catalog={catalogData}
          focus={focus}
          onLayerStatus={setStatus}
          onSelect={(candidates) => setSelection({ candidates })}
        />
        <DetailsPanel
          selection={selection}
          onChoose={(chosen) => setSelection((s) => s && { ...s, chosen })}
          catalog={catalogData}
          territories={territoryData}
          onClose={() => setSelection(undefined)}
        />
      </main>
    </div>
  )
}
