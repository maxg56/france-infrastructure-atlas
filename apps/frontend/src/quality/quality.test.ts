import { describe, expect, it } from 'vitest'
import {
  alerts,
  compareWithCurrentRule,
  completenessBySource,
  type Completeness,
  type ControlPoint,
  controlCharts,
  formatIndicator,
  formatShare,
  type Outlier,
  outlierAgreement,
  rankOutliers,
} from './quality'

const limits = { centre: 100, sigma: 5, sigmaBas: 4, sigmaHaut: 7, limiteBasse: 85, limiteHaute: 115, pointsReference: 20 }
const noLimits = { centre: null, sigma: null, sigmaBas: null, sigmaHaut: null, limiteBasse: null, limiteHaute: null }

function point(p: Partial<ControlPoint> & Pick<ControlPoint, 'datasetId' | 'debut'>): ControlPoint {
  return { indicateur: 'volume', jobId: 1, valeur: 100, moyenneMobile: null, regles: [], regleActuelle: false, ...limits, ...p }
}

const points: ControlPoint[] = [
  point({ datasetId: 'b', debut: '2026-02-01T00:00:00Z', jobId: 2, regles: ['1'], regleActuelle: true, valeur: 30 }),
  point({ datasetId: 'b', debut: '2026-01-01T00:00:00Z', jobId: 1 }),
  point({ datasetId: 'b', indicateur: 'taux_rejet', debut: '2026-01-01T00:00:00Z', regleActuelle: null, ...noLimits, pointsReference: 3 }),
  point({ datasetId: 'a', debut: '2026-03-01T00:00:00Z', regles: ['3', 'mm'] }),
  point({ datasetId: 'a', debut: '2026-03-08T00:00:00Z', regleActuelle: true }),
]

describe('control charts', () => {
  it('groups the imports by source and indicator, by date', () => {
    const charts = controlCharts(points)
    expect([...charts.keys()]).toEqual(['a', 'b'])
    const b = charts.get('b')!
    expect(b.map((c) => c.indicator)).toEqual(['volume', 'taux_rejet'])
    expect(b[0]!.points.map((p) => p.jobId)).toEqual([1, 2])
    expect(b[0]!.limits).toEqual({ centre: 100, sigma: 5, sigmaBas: 4, sigmaHaut: 7, basse: 85, haute: 115 })
    expect(b[0]!.reference).toBe(20)
  })

  it('has no limits while the history is too short', () => {
    const rate = controlCharts(points).get('b')![1]!
    expect(rate.limits).toBeUndefined()
    expect(rate.reference).toBe(3)
  })

  it('lists the alerts, the most recent first', () => {
    expect(alerts(points).map((p) => `${p.datasetId} ${p.debut.slice(0, 10)}`)).toEqual(['a 2026-03-01', 'b 2026-02-01'])
  })

  it('counts what the charts see beyond the current rule', () => {
    expect(compareWithCurrentRule(points)).toEqual({ spc: 2, rule: 2, spcOnly: 1, ruleOnly: 1 })
  })
})

describe('outliers', () => {
  const outlier = (id: string, aberrantIqr: boolean, aberrantIf: boolean, scoreIf: number): Outlier => ({
    datasetId: 'registre',
    layer: 'production-installations',
    subcategory: 'solaire',
    attribut: 'puissance_mw',
    infrastructureId: id,
    nom: id,
    valeur: 1,
    echelle: 'log',
    borneBasse: 0.1,
    borneHaute: 10,
    aberrantIqr,
    scoreIf,
    aberrantIf,
    effectif: 300,
  })
  const list = [outlier('if', false, true, 0.9), outlier('iqr', true, false, 0.7), outlier('both-low', true, true, 0.8), outlier('both', true, true, 0.85)]

  it('counts the agreement of the two methods', () => {
    expect(outlierAgreement(list)).toEqual({ both: 2, iqrOnly: 1, ifOnly: 1 })
  })

  it('ranks the IQR alerts first', () => {
    expect(rankOutliers(list).map((o) => o.infrastructureId)).toEqual(['both', 'both-low', 'iqr', 'if'])
  })
})

describe('completeness', () => {
  const row = (datasetId: string, attribut: string, completude: number, scoreSource: number): Completeness => ({
    datasetId,
    layer: 'couche',
    attribut,
    objets: 10,
    renseignes: Math.round(completude * 10),
    completude,
    scoreSource,
  })

  it('groups the fields by source, the least complete first', () => {
    const sources = completenessBySource([row('a', 'x', 1, 0.9), row('a', 'y', 0.8, 0.9), row('b', 'x', 0.5, 0.5)])
    expect(sources.map((s) => [s.datasetId, s.score])).toEqual([
      ['b', 0.5],
      ['a', 0.9],
    ])
    expect(sources[1]!.fields.map((f) => f.attribut)).toEqual(['y', 'x'])
  })
})

describe('formats', () => {
  it('shows volumes as counts and rates in per cent', () => {
    expect(formatIndicator('volume', 8341)).toMatch(/^8\s341$/)
    expect(formatIndicator('taux_rejet', 0.01234)).toMatch(/^1,23\s%$/)
  })

  it('never rounds an incomplete field up to 100 %', () => {
    expect(formatShare(0.996)).toMatch(/^99\s%$/)
    expect(formatShare(1)).toMatch(/^100\s%$/)
  })
})
