// Rows of the quality analyses (analytics/qualite_*) and what the page derives from them.

export type ImportIndicator = 'volume' | 'taux_rejet' | 'taux_reparation'

/** One import of a source on the control chart of one indicator (analysis qualite_imports). */
export interface ControlPoint {
  datasetId: string
  indicateur: ImportIndicator
  debut: string
  jobId: number
  valeur: number
  /** Mean of the last imports; null at the start of the series. */
  moyenneMobile: number | null
  /** Limits of the series; null while the history is too short. */
  centre: number | null
  sigma: number | null
  /** 95 % confidence interval of sigma: the uncertainty of the limits. */
  sigmaBas: number | null
  sigmaHaut: number | null
  limiteBasse: number | null
  limiteHaute: number | null
  /** Points the limits were estimated from. */
  pointsReference: number
  /** Drift rules triggered by this import. */
  regles: string[]
  /** The pipeline's current rule (a drop of more than 50 %), volume only. */
  regleActuelle: boolean | null
}

/** A numeric value flagged by at least one method (analysis qualite_aberrations). */
export interface Outlier {
  datasetId: string
  layer: string
  subcategory: string
  attribut: string
  infrastructureId: string
  nom: string
  valeur: number
  echelle: 'log' | 'lineaire'
  borneBasse: number
  borneHaute: number
  aberrantIqr: boolean
  scoreIf: number
  aberrantIf: boolean
  effectif: number
}

/** Share of a source's objects in a layer that fill in a field (analysis qualite_completude). */
export interface Completeness {
  datasetId: string
  layer: string
  attribut: string
  objets: number
  renseignes: number
  completude: number
  scoreSource: number
}

export const INDICATORS: Record<ImportIndicator, string> = {
  volume: 'Volume importé',
  taux_rejet: 'Taux de rejet',
  taux_reparation: 'Taux de réparation',
}

export const RULES: Record<string, string> = {
  '1': 'un point au-delà de 3 σ',
  '2': '2 points sur 3 au-delà de 2 σ',
  '3': '4 points sur 5 au-delà de 1 σ',
  '4': '8 points du même côté du centre',
  mm: 'moyenne mobile hors de ses limites',
}

const count = new Intl.NumberFormat('fr-FR', { maximumFractionDigits: 0 })
const percent = new Intl.NumberFormat('fr-FR', { style: 'percent', maximumFractionDigits: 2 })
const share = new Intl.NumberFormat('fr-FR', { style: 'percent', maximumFractionDigits: 0 })

/** A value of an indicator: a number of objects, or a rate in per cent. */
export function formatIndicator(indicator: ImportIndicator, value: number): string {
  return indicator === 'volume' ? count.format(value) : percent.format(value)
}

/** A completeness share, rounded down so that 99.6 % never shows as 100 %. */
export function formatShare(value: number): string {
  return share.format(Math.floor(value * 100) / 100)
}

export interface ControlChart {
  datasetId: string
  indicator: ImportIndicator
  /** By date of import. */
  points: ControlPoint[]
  /** Absent while the history is too short to estimate them. */
  limits?: { centre: number; sigma: number; sigmaBas: number; sigmaHaut: number; basse: number; haute: number }
  /** Points the limits come from (or available, when there are no limits). */
  reference: number
}

/** Items grouped by key, in order of first appearance; a group is never empty. */
function groupBy<T>(items: T[], key: (item: T) => string): [T, ...T[]][] {
  const groups = new Map<string, [T, ...T[]]>()
  for (const item of items) {
    const group = groups.get(key(item))
    if (group) group.push(item)
    else groups.set(key(item), [item])
  }
  return [...groups.values()]
}

/** The control charts of each source, sources and indicators in a stable order. */
export function controlCharts(points: ControlPoint[]): Map<string, ControlChart[]> {
  const order = Object.keys(INDICATORS)
  const sorted = [...points].sort(
    (a, b) =>
      a.datasetId.localeCompare(b.datasetId) ||
      order.indexOf(a.indicateur) - order.indexOf(b.indicateur) ||
      a.debut.localeCompare(b.debut) ||
      a.jobId - b.jobId,
  )
  const charts = new Map<string, ControlChart[]>()
  for (const series of groupBy(sorted, (p) => `${p.datasetId}\u0000${p.indicateur}`)) {
    const [first] = series
    const { centre, sigma, sigmaBas, sigmaHaut, limiteBasse, limiteHaute } = first
    const chart: ControlChart = {
      datasetId: first.datasetId,
      indicator: first.indicateur,
      points: series,
      reference: first.pointsReference,
      ...(centre !== null && sigma !== null && sigmaBas !== null && sigmaHaut !== null && limiteBasse !== null && limiteHaute !== null
        ? { limits: { centre, sigma, sigmaBas, sigmaHaut, basse: limiteBasse, haute: limiteHaute } }
        : {}),
    }
    charts.set(first.datasetId, [...(charts.get(first.datasetId) ?? []), chart])
  }
  return charts
}

/** Imports that triggered a drift rule, the most recent first. */
export function alerts(points: ControlPoint[]): ControlPoint[] {
  return points
    .filter((p) => p.regles.length > 0)
    .sort((a, b) => b.debut.localeCompare(a.debut) || a.datasetId.localeCompare(b.datasetId))
}

/** On the imported volume: imports flagged by the control charts, by the current rule, and by the charts only. */
export function compareWithCurrentRule(points: ControlPoint[]): { spc: number; rule: number; spcOnly: number; ruleOnly: number } {
  const volume = points.filter((p) => p.indicateur === 'volume')
  const spc = volume.filter((p) => p.regles.length > 0)
  const rule = volume.filter((p) => p.regleActuelle === true)
  return {
    spc: spc.length,
    rule: rule.length,
    spcOnly: spc.filter((p) => p.regleActuelle !== true).length,
    ruleOnly: rule.filter((p) => p.regles.length === 0).length,
  }
}

/** How many flagged values each method found, alone or with the other. */
export function outlierAgreement(outliers: Outlier[]): { both: number; iqrOnly: number; ifOnly: number } {
  return {
    both: outliers.filter((o) => o.aberrantIqr && o.aberrantIf).length,
    iqrOnly: outliers.filter((o) => o.aberrantIqr && !o.aberrantIf).length,
    ifOnly: outliers.filter((o) => !o.aberrantIqr && o.aberrantIf).length,
  }
}

/** IQR alerts first (both methods, then IQR alone), then the forest alone; by score within each. */
export function rankOutliers(outliers: Outlier[]): Outlier[] {
  const rank = (o: Outlier) => (o.aberrantIqr ? (o.aberrantIf ? 0 : 1) : 2)
  return [...outliers].sort((a, b) => rank(a) - rank(b) || b.scoreIf - a.scoreIf)
}

export interface SourceCompleteness {
  datasetId: string
  layer: string
  objets: number
  score: number
  /** The least filled-in fields first. */
  fields: Completeness[]
}

/** Completeness by source and layer, the least complete sources first. */
export function completenessBySource(rows: Completeness[]): SourceCompleteness[] {
  return groupBy(rows, (r) => `${r.datasetId}\u0000${r.layer}`)
    .map((fields) => ({
      datasetId: fields[0].datasetId,
      layer: fields[0].layer,
      objets: fields[0].objets,
      score: fields[0].scoreSource,
      fields: [...fields].sort((a, b) => a.completude - b.completude || a.attribut.localeCompare(b.attribut)),
    }))
    .sort((a, b) => a.score - b.score || a.datasetId.localeCompare(b.datasetId))
}
