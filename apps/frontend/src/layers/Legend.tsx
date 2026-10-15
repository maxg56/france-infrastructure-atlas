import type { Catalog } from '../api/types'

/** Lists only the active layers, with their family colour. */
export function Legend({ catalog, active }: { catalog: Catalog; active: ReadonlySet<string> }) {
  const layers = catalog.layers.filter((l) => active.has(l.id))
  return (
    <section aria-label="Légende" className="mt-auto border-t border-slate-800 pt-4">
      <h2 className="mb-2 text-sm font-semibold tracking-wide text-slate-400 uppercase">Légende</h2>
      {layers.length === 0 ? (
        <p className="text-xs text-slate-500">Aucune couche active.</p>
      ) : (
        <ul className="flex flex-col gap-1 text-sm text-slate-300">
          {layers.map((layer) => {
            const color = catalog.families.find((f) => f.id === layer.family)?.color
            return (
              <li key={layer.id} className="flex items-center gap-2">
                <span
                  aria-hidden
                  className="inline-block size-3 rounded-full border border-slate-900"
                  style={{ backgroundColor: color }}
                />
                {layer.label}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
