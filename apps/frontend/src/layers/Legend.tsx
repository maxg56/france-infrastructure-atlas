import type { Catalog, Layer } from '../api/types'

/** Lists only the active layers, with their family colour or their colour by value. */
export function Legend({ catalog, active }: { catalog: Catalog; active: ReadonlySet<string> }) {
  const layers = catalog.layers.filter((l) => active.has(l.id))
  return (
    <section aria-label="Légende" className="mt-auto border-t border-slate-800 pt-4">
      <h2 className="mb-2 text-sm font-semibold tracking-wide text-slate-400 uppercase">Légende</h2>
      {layers.length === 0 ? (
        <p className="text-xs text-slate-500">Aucune couche active.</p>
      ) : (
        <ul className="flex flex-col gap-1 text-sm text-slate-300">
          {layers.map((layer) => (
            <li key={layer.id}>
              <span className="flex items-center gap-2">
                <Swatch layer={layer} color={catalog.families.find((f) => f.id === layer.family)?.color} />
                {layer.label}
              </span>
              <ValueColors layer={layer} />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function Swatch({ layer, color }: { layer: Layer; color: string | undefined }) {
  const shape = layer.geometryType === 'line' ? 'h-1 w-4 rounded' : 'size-3 rounded-full'
  return <span aria-hidden className={`inline-block shrink-0 border border-slate-900 ${shape}`} style={{ backgroundColor: color }} />
}

/** The colour of each value when the layer is coloured by an attribute. */
function ValueColors({ layer }: { layer: Layer }) {
  const colorBy = layer.style?.colorBy
  if (!colorBy) return null
  const labels = layer.filters.find((f) => f.attribute === colorBy.attribute)?.values ?? []
  return (
    <ul aria-label={`Couleurs de ${layer.label}`} className="mt-1 flex flex-col gap-0.5 pl-6 text-xs text-slate-400">
      {colorBy.colors.map((c) => (
        <li key={c.value} className="flex items-center gap-2">
          <Swatch layer={layer} color={c.color} />
          {labels.find((v) => v.value === c.value)?.label ?? c.value}
        </li>
      ))}
    </ul>
  )
}
