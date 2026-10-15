import { describe, expect, it } from 'vitest'
import type { Layer } from '../api/types'
import { isNeutral, toMapLibreFilter, toQueryParams } from './filters'

const layer: Layer = {
  id: 'production',
  family: 'production',
  label: 'Production',
  geometryType: 'point',
  renderMode: 'features',
  minZoom: 6,
  maxZoom: 24,
  datasets: [],
  exportAllowed: true,
  filters: [
    {
      attribute: 'subcategory',
      label: 'Filière',
      kind: 'enum',
      values: [
        { value: 'nucleaire', label: 'Nucléaire' },
        { value: 'eolien', label: 'Éolien' },
      ],
    },
    { attribute: 'puissance_mw', label: 'Puissance', kind: 'range', unit: 'MW' },
    { attribute: 'en_service', label: 'En service', kind: 'boolean' },
  ],
}

describe('toQueryParams', () => {
  it('is empty for neutral filters', () => {
    expect(toQueryParams(layer, {})).toEqual({})
    expect(
      toQueryParams(layer, {
        subcategory: { kind: 'enum', values: [] },
        puissance_mw: { kind: 'range' },
      }),
    ).toEqual({})
  })

  it('serializes enum, range and boolean filters as attr.* parameters', () => {
    expect(
      toQueryParams(layer, {
        subcategory: { kind: 'enum', values: ['nucleaire', 'eolien'] },
        puissance_mw: { kind: 'range', min: 10, max: 900 },
        en_service: { kind: 'boolean', value: false },
      }),
    ).toEqual({
      'attr.subcategory': 'nucleaire,eolien',
      'attr.puissance_mw.min': '10',
      'attr.puissance_mw.max': '900',
      'attr.en_service': 'false',
    })
  })

  it('ignores filters the catalog does not declare, or of the wrong kind', () => {
    expect(
      toQueryParams(layer, {
        postesource: { kind: 'enum', values: ['x'] },
        puissance_mw: { kind: 'enum', values: ['12'] },
      }),
    ).toEqual({})
  })
})

describe('toMapLibreFilter', () => {
  it('is null for neutral filters', () => {
    expect(toMapLibreFilter(layer, { puissance_mw: { kind: 'range' } })).toBeNull()
  })

  it('builds the equivalent expression on feature properties', () => {
    expect(
      toMapLibreFilter(layer, {
        subcategory: { kind: 'enum', values: ['nucleaire'] },
        puissance_mw: { kind: 'range', min: 10 },
        en_service: { kind: 'boolean', value: true },
      }),
    ).toEqual([
      'all',
      ['in', ['get', 'subcategory'], ['literal', ['nucleaire']]],
      ['==', ['typeof', ['get', 'puissance_mw']], 'number'],
      ['>=', ['to-number', ['get', 'puissance_mw']], 10],
      ['==', ['get', 'en_service'], true],
    ])
  })
})

describe('invalid ranges', () => {
  it('restrict nothing when the minimum exceeds the maximum', () => {
    const values = { puissance_mw: { kind: 'range' as const, min: 500, max: 50 } }
    expect(toQueryParams(layer, values)).toEqual({})
    expect(toMapLibreFilter(layer, values)).toBeNull()
  })
})

describe('isNeutral', () => {
  it('tells whether any filter restricts the layer', () => {
    expect(isNeutral(layer, {})).toBe(true)
    expect(isNeutral(layer, { puissance_mw: { kind: 'range', max: 5 } })).toBe(false)
  })
})
