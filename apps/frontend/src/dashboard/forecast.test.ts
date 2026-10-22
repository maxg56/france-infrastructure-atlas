import { describe, expect, it } from 'vitest'
import type { Series } from '../api/types'
import { chartRows, componentPoints, components, findForecast, formatShare, isCurrent, type ForecastRow } from './forecast'

const series: Series = {
  id: 'production-electrique',
  family: 'production',
  label: "Production d'électricité",
  unit: 'GWh',
  period: '2021/2024',
  sources: [],
  limitations: '',
  points: [
    { period: '2021', value: 30, breakdown: [{ key: 'nucleaire', label: 'Nucléaire', value: 30 }] },
    {
      period: '2023',
      value: 45,
      breakdown: [
        { key: 'nucleaire', label: 'Nucléaire', value: 40 },
        { key: 'solaire', label: 'Solaire', value: 5 },
      ],
    },
    {
      period: '2024',
      value: 48,
      breakdown: [
        { key: 'nucleaire', label: 'Nucléaire', value: 41 },
        { key: 'solaire', label: 'Solaire', value: 7 },
      ],
    },
  ],
}

function row(overrides: Partial<ForecastRow> = {}): ForecastRow {
  return {
    serie: 'production-electrique',
    territoire: '84',
    cle: '',
    points: 3,
    premiereAnnee: 2021,
    derniereAnnee: 2024,
    statut: 'prevision',
    modele: 'lineaire',
    plis: 3,
    mae: 1,
    rmse: 1.2,
    mape: 0.02,
    maeBaseline: 4,
    modeles: [],
    projection: [
      { annee: 2025, valeur: 51, bas80: 49, haut80: 53, bas95: 47, haut95: 55 },
      { annee: 2026, valeur: 54, bas80: 50, haut80: 58, bas95: 48, haut95: 60 },
    ],
    ...overrides,
  }
}

describe('series components', () => {
  it('lists the filières in publication order', () => {
    expect(components(series)).toEqual([
      { key: 'nucleaire', label: 'Nucléaire' },
      { key: 'solaire', label: 'Solaire' },
    ])
  })

  it('reads a filière where it is published, the total otherwise', () => {
    expect(componentPoints(series, 'solaire')).toEqual([
      { period: '2023', value: 5 },
      { period: '2024', value: 7 },
    ])
    expect(componentPoints(series, '').map((p) => p.value)).toEqual([30, 45, 48])
  })

  it('finds the row of a series, territory and component', () => {
    const rows = [row(), row({ cle: 'solaire' }), row({ territoire: '' })]
    expect(findForecast(rows, 'production-electrique', '84', 'solaire')).toBe(rows[1])
    expect(findForecast(rows, 'production-electrique', '', '')).toBe(rows[2])
    expect(findForecast(rows, 'production-electrique', '11', '')).toBeUndefined()
  })
})

describe('forecast chart', () => {
  it('appends the projection and its bands from the last published value', () => {
    expect(chartRows(componentPoints(series, ''), row())).toEqual([
      { period: '2021', value: 30 },
      { period: '2022', value: null },
      { period: '2023', value: 45 },
      { period: '2024', value: 48, forecast: 48, band80: [48, 48], band95: [48, 48] },
      { period: '2025', forecast: 51, band80: [49, 53], band95: [47, 55] },
      { period: '2026', forecast: 54, band80: [50, 58], band95: [48, 60] },
    ])
  })

  it('draws no projection without a model that beats the baseline', () => {
    const history = componentPoints(series, '')
    for (const statut of ['repli_baseline', 'donnees_insuffisantes'] as const) {
      expect(chartRows(history, row({ statut })).some((r) => r.forecast !== undefined)).toBe(false)
    }
    expect(chartRows(history, undefined)).toHaveLength(4)
  })

  it('draws no projection computed before the last published year', () => {
    const stale = row({ derniereAnnee: 2023 })
    expect(isCurrent(componentPoints(series, ''), stale)).toBe(false)
    expect(chartRows(componentPoints(series, ''), stale).some((r) => r.forecast !== undefined)).toBe(false)
  })

  it('formats shares as French percentages', () => {
    expect(formatShare(0.0123).replace(/\s/g, ' ')).toBe('1,2 %')
    expect(formatShare(null)).toBe('—')
  })
})
