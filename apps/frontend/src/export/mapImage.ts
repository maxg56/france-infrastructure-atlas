import type { Catalog, Layer } from '../api/types'
import { ICONS, type IconName } from '../map/icons/drawings'
import { rampStops } from '../map/ramp'
import { colorOfFamily, layerSwatch, type Swatch, valueSwatches } from '../map/symbol'

export interface LegendEntry {
  label: string
  color: string
  /** Drawn on the dot, in its colour. */
  icon?: { name: IconName; color: string }
  /** Drawn as a line (else a dot). */
  line: boolean
  /** A value of the layer above. */
  indent: boolean
}

/** What the exported map image states besides the map: legend and sources. */
export interface ImageCaption {
  legend: LegendEntry[]
  attributions: string[]
}

/** The legend (active layers, in catalog order) and the attributions of an image. */
export function imageCaption(catalog: Catalog, active: readonly Layer[], basemapAttribution: string | undefined): ImageCaption {
  const ids = new Set(active.map((l) => l.id))
  const layers = catalog.layers.filter((l) => ids.has(l.id))
  const legend: LegendEntry[] = []
  for (const layer of layers) {
    const line = layer.geometryType === 'line'
    const entry = (label: string, swatch: Swatch, indent: boolean): LegendEntry => ({
      label,
      color: swatch.color,
      ...(swatch.icon ? { icon: { name: swatch.icon, color: swatch.iconColor } } : {}),
      line,
      indent,
    })
    const color = colorOfFamily(catalog.families, layer)
    const ramp = layer.style?.colorRamp
    if (ramp) {
      // A ramp is listed by its stops (the image has no gradient bar), from
      // the lowest value to the highest, then the colour of missing values.
      const [first] = ramp.stops
      legend.push({ label: layer.label, color: first?.color ?? ramp.noDataColor, line, indent: false })
      for (const s of rampStops(layer, ramp)) legend.push({ label: s.label, color: s.color, line, indent: true })
      continue
    }
    legend.push(entry(layer.label, layerSwatch(layer, color), false))
    for (const v of valueSwatches(layer, color)) legend.push(entry(v.label, v, true))
  }
  const attributions = [...new Set(layers.map((l) => l.attribution).filter((a): a is string => Boolean(a)))]
  if (basemapAttribution) attributions.push(`Fond de carte : ${basemapAttribution}`)
  return { legend, attributions }
}

/** A legend entry as text (the image's metadata), its icon named. */
export function legendText(entry: LegendEntry): string {
  return entry.icon ? `${entry.label} (icône ${ICONS[entry.icon.name].label.toLowerCase()})` : entry.label
}
