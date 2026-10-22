import type { Map as MapLibreMap } from 'maplibre-gl'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fetchDatasets } from './api/client'
import type { BBox, InfrastructureResult, PlaceResult, Territory } from './api/types'
import { useApi } from './api/useApi'
import { DetailsPanel, type Selection } from './details/DetailsPanel'
import { ExportMenu } from './export/ExportMenu'
import { type LayerFilterValues, toMapLibreFilter, toQueryParams } from './layers/filters'
import { LayerPanel } from './layers/LayerPanel'
import type { LayerStatus, LayerStatuses } from './layers/status'
import type { TerritorySelection } from './layers/TerritoryFilter'
import { useCatalog } from './layers/useCatalog'
import { useTerritories } from './layers/useTerritories'
import { AtlasMap, type Camera, type MapFocus } from './map/AtlasMap'
import type { LayerRequest } from './map/featureLayers'
import { TopBar } from './shell/TopBar'
import { useMediaQuery, WIDE } from './state/useMediaQuery'
import { useTheme } from './state/theme'
import { useViewState } from './state/useViewState'
import type { BasemapId } from './state/viewState'

// Charts are only loaded with the dashboard and the data quality page.
const Dashboard = lazy(() => import('./dashboard/Dashboard').then((m) => ({ default: m.Dashboard })))
const QualityPage = lazy(() => import('./quality/QualityPage').then((m) => ({ default: m.QualityPage })))

/** Metropolitan France, Corsica included. */
const FRANCE: MapFocus = { bbox: [-5.5, 41.2, 10.0, 51.3] }

export function App() {
  const [theme, setTheme] = useTheme()
  const themeBasemap: BasemapId = theme === 'clair' ? 'clair' : 'sombre'
  const { state, update, replace, restored } = useViewState(themeBasemap)
  const catalog = useCatalog()
  const territories = useTerritories()
  const datasets = useApi(fetchDatasets)
  const [statuses, setStatuses] = useState<LayerStatuses>({})
  const [focus, setFocus] = useState<MapFocus>()
  const [bounds, setBounds] = useState<BBox>()
  const [mapInstance, setMapInstance] = useState<MapLibreMap>()
  const wide = useMediaQuery(WIDE)
  const [drawerOpen, setDrawer] = useState(false)
  // The drawer only exists on small screens.
  const drawer = drawerOpen && !wide
  const layersToggle = useRef<HTMLButtonElement>(null)
  // Where the focus returns when the sheet closes (the map, for keyboard users).
  const sheetOpener = useRef<HTMLElement | null>(null)
  // Names of the features under the last click; the URL only has the opened id.
  const [candidates, setCandidates] = useState<Selection['candidates']>()
  const [viaKeyboard, setViaKeyboard] = useState(false)

  const active = useMemo(() => new Set(state.layers), [state.layers])

  const toggle = useCallback(
    (layerId: string, on: boolean) =>
      update((prev) => ({
        layers: on ? [...prev.layers.filter((id) => id !== layerId), layerId] : prev.layers.filter((id) => id !== layerId),
        filters: on ? prev.filters : Object.fromEntries(Object.entries(prev.filters).filter(([id]) => id !== layerId)),
      })),
    [update],
  )

  const setLayerFilters = useCallback(
    (layerId: string, values: LayerFilterValues) => update((prev) => ({ filters: { ...prev.filters, [layerId]: values } })),
    [update],
  )

  const setStatus = useCallback((layerId: string, status: LayerStatus | undefined) => {
    setStatuses((prev) =>
      status
        ? { ...prev, [layerId]: status }
        : Object.fromEntries(Object.entries(prev).filter(([id]) => id !== layerId)),
    )
  }, [])

  const chooseTerritory = useCallback(
    (value: TerritorySelection, target: Territory | undefined) => {
      update({ territory: value })
      setFocus(target ? { bbox: target.bbox } : FRANCE)
    },
    [update],
  )

  const goToPlace = useCallback((place: PlaceResult) => setFocus({ bbox: place.bbox }), [])
  // An infrastructure found by name: its layer is turned on, the map goes
  // there and its sheet opens.
  const goToInfrastructure = useCallback(
    (found: InfrastructureResult) => {
      setCandidates(undefined)
      update((prev) => ({
        layers: prev.layers.includes(found.layer) ? prev.layers : [...prev.layers, found.layer],
        selected: found.id,
      }))
      setFocus({ bbox: found.bbox, maxZoom: 13 })
    },
    [update],
  )
  const moved = useCallback((camera: Camera) => replace({ camera }), [replace])

  const territoryList = territories.status === 'ready' ? territories.data : undefined
  // From the dashboard to the map, centred on a région or département.
  const showOnMap = useCallback(
    (level: 'region' | 'departement', code: string) => {
      const list = level === 'region' ? territoryList?.regions : territoryList?.departements
      const target = list?.find((t) => t.code === code)
      update({ view: 'carte' })
      if (target) setFocus({ bbox: target.bbox })
    },
    [territoryList, update],
  )

  const changeTheme = useCallback(
    (next: 'sombre' | 'clair') => {
      setTheme(next)
      // The dark and light basemaps follow the theme; other basemaps stay.
      if (state.basemap === 'sombre' || state.basemap === 'clair') update({ basemap: next })
    },
    [setTheme, state.basemap, update],
  )

  // Back / Forward: the map jumps to the restored camera, or back to the whole
  // of France for an entry without one; a pending choice list is dropped.
  const [jumpTo, setJumpTo] = useState<Camera>()
  const [seenRestore, setSeenRestore] = useState(restored)
  if (seenRestore !== restored) {
    setSeenRestore(restored)
    setCandidates(undefined)
    if (state.camera) setJumpTo({ ...state.camera })
    else setFocus({ ...FRANCE })
  }

  const selection: Selection | undefined = state.selected
    ? { candidates: candidates ?? [{ id: state.selected, name: state.selected }], chosen: state.selected, viaKeyboard }
    : candidates && candidates.length > 1
      ? { candidates, viaKeyboard }
      : undefined

  const select = useCallback(
    (found: Selection['candidates'], via: 'pointer' | 'keyboard') => {
      sheetOpener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
      setViaKeyboard(via === 'keyboard')
      setCandidates(found)
      update({ selected: found.length === 1 ? found[0]?.id : undefined })
    },
    [update],
  )

  const requests = useMemo<LayerRequest[]>(() => {
    if (catalog.status !== 'ready') return []
    const territoryParams: Record<string, string> = {}
    if (state.territory.region) territoryParams.region = state.territory.region
    if (state.territory.departement) territoryParams.departement = state.territory.departement
    // Catalog order, whatever the order layers were turned on in.
    return catalog.data.layers
      .filter((layer) => active.has(layer.id))
      .map((layer) => {
        const values = state.filters[layer.id] ?? {}
        return { layer, params: { ...territoryParams, ...toQueryParams(layer, values) }, filter: toMapLibreFilter(layer, values) }
      })
  }, [catalog, active, state.territory, state.filters])

  const closeDrawer = useCallback(() => setDrawer(false), [])
  // Once the drawer has closed (the page is no longer inert), the focus goes
  // back to the button that opened it.
  const wasOpen = useRef(false)
  useEffect(() => {
    if (wasOpen.current && !drawer) layersToggle.current?.focus()
    wasOpen.current = drawer
  }, [drawer])
  const closeSheet = useCallback(() => {
    setCandidates(undefined)
    update({ selected: undefined })
    // Back to where the selection was made, if it is still there.
    if (sheetOpener.current?.isConnected) sheetOpener.current.focus()
  }, [update])

  // Escape closes the layers drawer, or else the open sheet.
  const hasSelection = selection !== undefined
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      if (drawer) closeDrawer()
      else if (hasSelection) closeSheet()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [drawer, hasSelection, closeDrawer, closeSheet])

  const catalogData = catalog.status === 'ready' ? catalog.data : undefined
  const territoryData = territories.status === 'ready' ? territories.data : undefined

  return (
    <div className="flex h-dvh flex-col bg-slate-950 text-slate-100">
      {/* While the drawer is open (a modal dialog), the rest of the page is inert. */}
      <div className="contents" inert={drawer}>
        <TopBar
          layersToggle={layersToggle}
          layersOpen={drawer}
          onLayers={() => setDrawer((d) => !d)}
          onPlace={goToPlace}
          onInfrastructure={goToInfrastructure}
          view={state.view}
          onView={(view) => update({ view })}
          mapTools={<ExportMenu requests={requests} bbox={bounds} map={mapInstance} catalog={catalogData} />}
          basemap={state.basemap}
          onBasemap={(basemap) => update({ basemap })}
          theme={theme}
          onTheme={changeTheme}
        />
      </div>
      {state.view === 'dashboard' ? (
        <main className="flex min-h-0 flex-1">
          <Suspense fallback={<p role="status" className="p-6 text-sm text-slate-400">Chargement du dashboard…</p>}>
            <Dashboard
              catalog={catalogData}
              level={state.stats.level}
              codes={state.stats.codes}
              onChange={(stats) => update({ stats })}
              onShowOnMap={showOnMap}
            />
          </Suspense>
        </main>
      ) : state.view === 'qualite' ? (
        <main className="flex min-h-0 flex-1">
          <Suspense fallback={<p role="status" className="p-6 text-sm text-slate-400">Chargement de la qualité des données…</p>}>
            <QualityPage catalog={catalogData} datasets={datasets.status === 'ready' ? datasets.data : []} />
          </Suspense>
        </main>
      ) : (
        <main className="relative flex min-h-0 flex-1">
          <LayerPanel
            state={catalog}
            active={active}
            statuses={statuses}
            onToggle={toggle}
            filters={state.filters}
            onFilter={setLayerFilters}
            datasets={datasets.status === 'ready' ? datasets.data : []}
            territories={territories}
            territory={state.territory}
            onTerritory={chooseTerritory}
            open={drawer}
            wide={wide}
            onClose={closeDrawer}
          />
          {drawer && (
            <div aria-hidden className="fixed inset-0 z-[25] bg-slate-950/60 lg:hidden" onClick={closeDrawer} />
          )}
          <div className="contents" inert={drawer}>
            <AtlasMap
              layers={requests}
              catalog={catalogData}
              basemap={state.basemap}
              initialCamera={state.camera}
              jumpTo={jumpTo}
              focus={focus}
              onCameraChange={moved}
            onBoundsChange={setBounds}
            onMap={setMapInstance}
              onLayerStatus={setStatus}
              onSelect={select}
            />
            <DetailsPanel
              selection={selection}
              catalog={catalogData}
              territories={territoryData}
              datasets={datasets.status === 'ready' ? datasets.data : []}
              onChoose={(chosen) => update({ selected: chosen })}
              onClose={closeSheet}
            />
          </div>
        </main>
      )}
    </div>
  )
}
