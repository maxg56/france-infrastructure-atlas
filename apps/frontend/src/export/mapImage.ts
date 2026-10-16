import type { Catalog, Layer } from '../api/types'

export interface LegendEntry {
  label: string
  color: string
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
    const color = catalog.families.find((f) => f.id === layer.family)?.color ?? '#94a3b8'
    legend.push({ label: layer.label, color, line, indent: false })
    const colorBy = layer.style?.colorBy
    const values = layer.filters.find((f) => f.attribute === colorBy?.attribute)?.values ?? []
    for (const c of colorBy?.colors ?? []) {
      legend.push({ label: values.find((v) => v.value === c.value)?.label ?? c.value, color: c.color, line, indent: true })
    }
  }
  const attributions = [...new Set(layers.map((l) => l.attribution).filter((a): a is string => Boolean(a)))]
  if (basemapAttribution) attributions.push(`Fond de carte : ${basemapAttribution}`)
  return { legend, attributions }
}
