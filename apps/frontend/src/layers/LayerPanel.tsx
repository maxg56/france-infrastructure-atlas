import { groupLayersByFamily } from './group'
import type { CatalogState } from './useCatalog'

export function LayerPanel({ state }: { state: CatalogState }) {
  return (
    <aside
      aria-label="Couches"
      className="flex w-72 shrink-0 flex-col gap-4 overflow-y-auto border-r border-slate-800 bg-slate-900 p-4"
    >
      <h2 className="text-sm font-semibold tracking-wide text-slate-400 uppercase">Couches</h2>
      <LayerPanelBody state={state} />
    </aside>
  )
}

function LayerPanelBody({ state }: { state: CatalogState }) {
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
    case 'ready': {
      const groups = groupLayersByFamily(state.catalog)
      if (groups.length === 0) {
        return <p className="text-sm text-slate-400">Aucune couche disponible pour le moment.</p>
      }
      return groups.map(({ family, layers }) => (
        <section key={family.id} role="group" aria-labelledby={`family-${family.id}`}>
          <h3
            id={`family-${family.id}`}
            className="mb-2 flex items-center gap-2 text-sm font-medium text-slate-200"
          >
            <span
              aria-hidden
              className="inline-block size-3 rounded-full"
              style={{ backgroundColor: family.color }}
            />
            {family.label}
          </h3>
          <ul className="flex flex-col gap-1 pl-5 text-sm text-slate-300">
            {layers.map((layer) => (
              <li key={layer.id}>{layer.label}</li>
            ))}
          </ul>
        </section>
      ))
    }
  }
}
