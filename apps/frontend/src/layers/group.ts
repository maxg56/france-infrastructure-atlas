import type { Catalog, Family, Layer } from '../api/types'

export interface FamilyGroup {
  family: Family
  layers: Layer[]
}

/** Groups catalog layers by family, keeping catalog order and dropping empty families. */
export function groupLayersByFamily(catalog: Catalog): FamilyGroup[] {
  return catalog.families
    .map((family) => ({ family, layers: catalog.layers.filter((l) => l.family === family.id) }))
    .filter((group) => group.layers.length > 0)
}
