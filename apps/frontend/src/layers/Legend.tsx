import type { Catalog, ColorRamp, Layer } from '../api/types'
import { rampGradient, rampStops } from '../map/ramp'
import { SymbolSwatch } from '../map/SymbolSwatch'
import { colorOfFamily, layerSwatch, type Swatch, valueSwatches } from '../map/symbol'

/**
 * Lists only the active layers, with their family colour, their colour by
 * value or their colour ramp, and the icon of their points.
 */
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
            const color = colorOfFamily(catalog.families, layer)
            const ramp = layer.style?.colorRamp
            return (
              <li key={layer.id}>
                <span className="flex items-center gap-2">
                  {ramp ? (
                    <span
                      aria-hidden
                      className="inline-block size-3 shrink-0 rounded-sm border border-slate-900"
                      style={{ backgroundImage: rampGradient(layer, ramp) }}
                    />
                  ) : (
                    <LegendSymbol layer={layer} swatch={layerSwatch(layer, color)} />
                  )}
                  {layer.label}
                </span>
                {ramp ? <Ramp layer={layer} ramp={ramp} /> : <Values layer={layer} color={color} />}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

function LegendSymbol({ layer, swatch }: { layer: Layer; swatch: Swatch }) {
  if (layer.geometryType === 'point') return <SymbolSwatch swatch={swatch} />
  const shape = layer.geometryType === 'line' ? 'h-1 w-4 rounded' : 'size-3 rounded-sm'
  return <span aria-hidden className={`inline-block shrink-0 border border-slate-900 ${shape}`} style={{ backgroundColor: swatch.color }} />
}

/** The symbol of each value when the layer is coloured or iconified by an attribute. */
function Values({ layer, color }: { layer: Layer; color: string }) {
  const values = valueSwatches(layer, color)
  if (values.length === 0) return null
  return (
    <ul aria-label={`Symboles de ${layer.label}`} className="mt-1 flex flex-col gap-0.5 pl-6 text-xs text-slate-400">
      {values.map((v) => (
        <li key={v.value} className="flex items-center gap-2">
          <LegendSymbol layer={layer} swatch={v} />
          {v.label}
        </li>
      ))}
    </ul>
  )
}

/** A colour ramp: its gradient, its stops with their values, and the colour of missing values. */
function Ramp({ layer, ramp }: { layer: Layer; ramp: ColorRamp }) {
  const stops = rampStops(layer, ramp)
  return (
    <div className="mt-1 pl-6 text-xs text-slate-400">
      <span
        aria-hidden
        className="block h-2 w-full rounded-sm border border-slate-900"
        style={{ backgroundImage: rampGradient(layer, ramp) }}
      />
      <ul aria-label={`Couleurs de ${layer.label}`} className="mt-1 flex flex-col gap-0.5">
        {stops.map((s) => (
          <li key={s.label} className="flex items-center gap-2">
            <span aria-hidden className="inline-block size-3 shrink-0 rounded-sm border border-slate-900" style={{ backgroundColor: s.color }} />
            {s.label}
          </li>
        ))}
      </ul>
    </div>
  )
}
