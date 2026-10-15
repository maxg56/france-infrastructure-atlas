import { describe, expect, it } from 'vitest'
import type { Catalog } from '../api/types'
import { groupLayersByFamily } from './group'

const layer = (id: string, family: string) => ({
  id,
  family,
  label: id,
  geometryType: 'line' as const,
  renderMode: 'tiles' as const,
  minZoom: 0,
  maxZoom: 22,
  datasets: [],
  exportAllowed: true,
  filters: [],
})

describe('groupLayersByFamily', () => {
  it('keeps family order from the catalog and layer order within a family', () => {
    const catalog: Catalog = {
      families: [
        { id: 'rail', label: 'Rail', color: '#22c55e' },
        { id: 'power', label: 'Power', color: '#f97316' },
      ],
      layers: [layer('400kv', 'power'), layer('lgv', 'rail'), layer('225kv', 'power')],
    }

    const groups = groupLayersByFamily(catalog)

    expect(groups.map((g) => g.family.id)).toEqual(['rail', 'power'])
    expect(groups[1]?.layers.map((l) => l.id)).toEqual(['400kv', '225kv'])
  })

  it('omits families without layers', () => {
    const catalog: Catalog = {
      families: [{ id: 'empty', label: 'Empty', color: '#000000' }],
      layers: [],
    }
    expect(groupLayersByFamily(catalog)).toEqual([])
  })
})
