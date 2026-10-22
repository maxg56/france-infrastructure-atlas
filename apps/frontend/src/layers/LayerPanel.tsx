import { useEffect, useRef } from 'react'
import type { Catalog, DatasetInfo, Layer } from '../api/types'
import { formatShortDate } from '../details/format'
import type { LayerFilterValues } from './filters'
import { groupLayersByFamily } from './group'
import { LayerFilters } from './LayerFilters'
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
  filters: Readonly<Record<string, LayerFilterValues>>
  onFilter: (layerId: string, values: LayerFilterValues) => void
  datasets: DatasetInfo[]
}

interface PanelProps extends Props {
  territories: TerritoriesState
  territory: TerritorySelection
  onTerritory: (value: TerritorySelection, focus: Territory | undefined) => void
  /** Below lg, the panel is a drawer over the map. */
  open: boolean
  /** Whether the panel sits beside the map (lg and up) rather than in a drawer. */
  wide: boolean
  onClose: () => void
}

export function LayerPanel({ territories, territory, onTerritory, open, wide, onClose, ...props }: PanelProps) {
  const { state, active } = props
  const close = useRef<HTMLButtonElement>(null)
  // A drawer that opens takes the focus.
  useEffect(() => {
    if (open) close.current?.focus()
  }, [open])
  return (
    <aside
      id="layers-panel"
      aria-label="Couches"
      // The open drawer is a modal dialog; beside the map it is a plain panel.
      {...(open && !wide ? { role: 'dialog', 'aria-modal': true } : {})}
      className={`${open ? 'fixed inset-y-0 left-0 z-30 flex shadow-2xl' : 'hidden'} w-80 max-w-[85vw] shrink-0 flex-col gap-4 overflow-y-auto border-r border-slate-800 bg-slate-900 p-4 lg:static lg:z-auto lg:flex lg:w-72 lg:shadow-none`}
    >
      <button
        ref={close}
        type="button"
        onClick={onClose}
        className="self-end rounded px-2 text-sm text-slate-400 hover:bg-slate-800 lg:hidden"
      >
        Fermer le panneau des couches
      </button>
      <TerritoryFilter state={territories} value={territory} onChange={onTerritory} />
      <h2 className="text-sm font-semibold tracking-wide text-slate-400 uppercase">Couches</h2>
      <LayerPanelBody {...props} />
      {state.status === 'ready' && <Legend catalog={state.data} active={active} />}
    </aside>
  )
}

function LayerPanelBody({ state, ...props }: Props) {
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
      return <Families catalog={state.data} {...props} />
  }
}

function Families({
  catalog,
  active,
  statuses,
  onToggle,
  filters,
  onFilter,
  datasets,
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
            filters={filters[layer.id] ?? {}}
            onFilter={onFilter}
            datasets={datasets.filter((d) => layer.datasets.includes(d.id))}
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
  filters,
  onFilter,
  datasets,
}: {
  layer: Layer
  active: boolean
  status: LayerStatus | undefined
  onToggle: Props['onToggle']
  filters: LayerFilterValues
  onFilter: Props['onFilter']
  datasets: DatasetInfo[]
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
      {layer.analytics && <AnalysisLine run={layer.analytics.run} />}
      {datasets.map((d) => (
        <p key={d.id} className="mt-0.5 pl-6 text-[11px] leading-snug text-slate-500">
          Source : {d.publisher} · {d.license}
          {d.updatedAt ? ` · mis à jour le ${formatShortDate(d.updatedAt)}` : ' · pas encore publiée'}
          {d.lastImport?.status === 'failed' && (
            <span className="block text-amber-400" title={d.lastImport.errors.join('\n')}>
              Dernière mise à jour en échec le {formatShortDate(d.lastImport.startedAt)}
              {d.updatedAt ? ' : données précédentes conservées.' : '.'}
            </span>
          )}
        </p>
      ))}
      {active && status && <StatusLine status={status} />}
      {active && <LayerFilters layer={layer} values={filters} onChange={(v) => onFilter(layer.id, v)} />}
    </li>
  )
}

/** When the analysis an analytics layer shows was computed; its sources are listed below. */
function AnalysisLine({ run }: { run: { version: string; computedAt: string } | null }) {
  return (
    <p className="mt-0.5 pl-6 text-[11px] leading-snug text-slate-500">
      {run
        ? `Analyse calculée le ${formatShortDate(run.computedAt)} (méthode v${run.version}), d'après :`
        : 'Analyse pas encore calculée : la couche est vide.'}
    </p>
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
      if (status.inView === undefined) return null
      return (
        <p className="mt-1 pl-6 text-xs text-slate-400">
          {status.complete ? '' : '≥ '}
          {status.inView.toLocaleString('fr-FR')} dans la vue
          {!status.complete && <span className="block text-amber-300">Affichage partiel : zoomez pour tout voir.</span>}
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
