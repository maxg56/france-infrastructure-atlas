import type { Catalog, Layer } from '../api/types'
import { groupLayersByFamily } from './group'
import { Legend } from './Legend'
import type { LayerStatus, LayerStatuses } from './status'
import { TerritoryFilter, type TerritorySelection } from './TerritoryFilter'
import type { CatalogState } from './useCatalog'
import type { TerritoriesState } from './useTerritories'
import type { Territory } from '../api/types'

interface Props {
  state: CatalogState
  active: ReadonlySet<string>
  statuses: LayerStatuses
  onToggle: (layerId: string, active: boolean) => void
}

interface PanelProps extends Props {
  territories: TerritoriesState
  territory: TerritorySelection
  onTerritory: (value: TerritorySelection, focus: Territory | undefined) => void
}

export function LayerPanel({ state, active, statuses, onToggle, territories, territory, onTerritory }: PanelProps) {
  return (
    <aside
      aria-label="Couches"
      className="flex w-72 shrink-0 flex-col gap-4 overflow-y-auto border-r border-slate-800 bg-slate-900 p-4"
    >
      <TerritoryFilter state={territories} value={territory} onChange={onTerritory} />
      <h2 className="text-sm font-semibold tracking-wide text-slate-400 uppercase">Couches</h2>
      <LayerPanelBody state={state} active={active} statuses={statuses} onToggle={onToggle} />
      {state.status === 'ready' && <Legend catalog={state.catalog} active={active} />}
    </aside>
  )
}

function LayerPanelBody({ state, active, statuses, onToggle }: Props) {
  switch (state.status) {
    case 'loading':
      return (
        <p role="status" className="text-sm text-slate-400">
          Chargement du catalogue…
        </p>
      )
    case 'error':
      return (
        <p role="alert" className="rounded border border-red-900 bg-red-950 p-3 text-sm text-red-200">
          Impossible de charger le catalogue des couches.
          <span className="mt-1 block text-xs text-red-300">{state.message}</span>
        </p>
      )
    case 'ready':
      return <Families catalog={state.catalog} active={active} statuses={statuses} onToggle={onToggle} />
  }
}

function Families({
  catalog,
  active,
  statuses,
  onToggle,
}: { catalog: Catalog } & Omit<Props, 'state'>) {
  const groups = groupLayersByFamily(catalog)
  if (groups.length === 0) {
    return <p className="text-sm text-slate-400">Aucune couche disponible pour le moment.</p>
  }
  return groups.map(({ family, layers }) => (
    <section key={family.id} role="group" aria-labelledby={`family-${family.id}`}>
      <h3 id={`family-${family.id}`} className="mb-2 flex items-center gap-2 text-sm font-medium text-slate-200">
        <span aria-hidden className="inline-block size-3 rounded-full" style={{ backgroundColor: family.color }} />
        {family.label}
      </h3>
      <ul className="flex flex-col gap-2 pl-5 text-sm text-slate-300">
        {layers.map((layer) => (
          <LayerItem
            key={layer.id}
            layer={layer}
            active={active.has(layer.id)}
            status={statuses[layer.id]}
            onToggle={onToggle}
          />
        ))}
      </ul>
    </section>
  ))
}

function LayerItem({
  layer,
  active,
  status,
  onToggle,
}: {
  layer: Layer
  active: boolean
  status: LayerStatus | undefined
  onToggle: Props['onToggle']
}) {
  return (
    <li>
      <label className="flex cursor-pointer items-center gap-2">
        <input
          type="checkbox"
          className="accent-sky-500"
          checked={active}
          onChange={(e) => onToggle(layer.id, e.target.checked)}
        />
        {layer.label}
      </label>
      {active && status && <StatusLine status={status} />}
    </li>
  )
}

function StatusLine({ status }: { status: LayerStatus }) {
  switch (status.kind) {
    case 'zoom':
      return (
        <p className="mt-1 pl-6 text-xs text-slate-400">
          Zoomez pour afficher cette couche (niveau {status.minZoom} minimum).
        </p>
      )
    case 'loading':
      return (
        <p role="status" className="mt-1 pl-6 text-xs text-slate-400">
          Chargement…
        </p>
      )
    case 'ready':
      return status.complete ? null : (
        <p className="mt-1 pl-6 text-xs text-amber-300">
          Affichage partiel : zoomez pour tout voir.
        </p>
      )
    case 'error':
      return (
        <p role="alert" className="mt-1 pl-6 text-xs text-red-300">
          Chargement impossible : {status.message}
        </p>
      )
  }
}
