import type { Catalog, Layer } from '../api/types'

/** The label of a subcategory code, from the layer's subcategory filter. */
export function subcategoryLabel(layer: Layer | undefined, code: unknown): string | undefined {
  if (typeof code !== 'string') return undefined
  const filter = layer?.filters.find((f) => f.attribute === 'subcategory')
  return filter?.values?.find((v) => v.value === code)?.label ?? code
}

/** "Famille · Sous-catégorie" for a feature of a layer. */
export function categoryLabel(catalog: Catalog, layer: Layer | undefined, subcategory: unknown): string {
  const family = catalog.families.find((f) => f.id === layer?.family)?.label
  return [family ?? layer?.label, subcategoryLabel(layer, subcategory)].filter(Boolean).join(' · ')
}

/**
 * The second line of a feature's tooltip: its group for an analysis that has
 * groups ("Typologie des départements · Profil éolien"), else its category.
 */
export function featureSubtitle(catalog: Catalog, layer: Layer, properties: Record<string, unknown>): string {
  const groups = layer.analytics?.groups
  if (!groups) return categoryLabel(catalog, layer, properties.subcategory)
  const group = properties[groups.label]
  return [layer.label, typeof group === 'string' ? group : undefined].filter(Boolean).join(' · ')
}
