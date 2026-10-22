// Forecasts of the yearly series (analysis « previsions » of the analytics module).
import type { Series } from '../api/types'
import { withGaps } from './format'

export const FORECAST_ANALYSIS = 'previsions'

/** A forecast year with its 80 % and 95 % prediction intervals. */
export interface ForecastPoint {
  annee: number
  valeur: number
  bas80: number
  haut80: number
  bas95: number
  haut95: number
}

/** Walk-forward scores of one compared model (one-year-ahead errors). */
export interface ModelScore {
  modele: string
  mae: number
  rmse: number
  /** Fraction; null when an actual value is zero. */
  mape: number | null
  couverture80: number
  couverture95: number
}

/** One row of analytics_previsions: a series, territory and component. */
export interface ForecastRow {
  serie: string
  /** '' for France, else the région's INSEE code. */
  territoire: string
  /** '' for the value the chart draws (sum of the components), else a filière. */
  cle: string
  /** Published years, all used to fit the model. */
  points: number
  premiereAnnee: number
  derniereAnnee: number
  statut: 'prevision' | 'repli_baseline' | 'donnees_insuffisantes'
  modele: string | null
  /** Years forecast in the backtest, the same for every compared model. */
  plis: number
  mae: number | null
  rmse: number | null
  mape: number | null
  maeBaseline: number | null
  modeles: ModelScore[]
  /** Empty when there is no model. */
  projection: ForecastPoint[]
}

export const MODEL_LABELS: Record<string, string> = {
  naif: 'dernière valeur reconduite (baseline)',
  lineaire: 'régression linéaire sur le temps',
  polynome2: 'polynôme de degré 2 du temps',
  holt: 'lissage exponentiel de Holt',
  arima: 'ARIMA(1,1,0) avec dérive',
}

export const modelLabel = (model: string) => MODEL_LABELS[model] ?? model

/** The row of a series, territory and component, if the analysis produced one. */
export function findForecast(rows: ForecastRow[], series: string, territory: string, key: string): ForecastRow | undefined {
  return rows.find((r) => r.serie === series && r.territoire === territory && r.cle === key)
}

/** The components of a series (filières), in the order the source publishes them. */
export function components(series: Series): { key: string; label: string }[] {
  const seen = new Map<string, string>()
  for (const p of series.points) for (const b of p.breakdown ?? []) if (!seen.has(b.key)) seen.set(b.key, b.label)
  return [...seen].map(([key, label]) => ({ key, label }))
}

/** Published values of one component ('' : the series' value); a year without it has no point. */
export function componentPoints(series: Series, key: string): { period: string; value: number }[] {
  if (key === '') return series.points.map((p) => ({ period: p.period, value: p.value }))
  return series.points.flatMap((p) => {
    const part = p.breakdown?.find((b) => b.key === key)
    return part ? [{ period: p.period, value: part.value }] : []
  })
}

export interface ChartRow {
  period: string
  value?: number | null
  forecast?: number
  band80?: [number, number]
  band95?: [number, number]
}

/**
 * Whether a row was computed on the published values: a later year published
 * since the last run makes its projection out of date.
 */
export function isCurrent(points: { period: string }[], forecast: ForecastRow): boolean {
  return points.at(-1)?.period === String(forecast.derniereAnnee)
}

/**
 * Published values (missing years as gaps), then the projection when the row
 * is a current forecast. The projection starts from the last published value,
 * so the dashed line and the bands leave the curve where the data stops.
 */
export function chartRows(points: { period: string; value: number }[], forecast: ForecastRow | undefined): ChartRow[] {
  const rows: ChartRow[] = withGaps(points)
  const last = rows.at(-1)
  if (forecast?.statut !== 'prevision' || !isCurrent(points, forecast) || typeof last?.value !== 'number') return rows
  const from = last.value
  Object.assign(last, { forecast: from, band80: [from, from], band95: [from, from] })
  for (const p of forecast.projection) {
    rows.push({ period: String(p.annee), forecast: p.valeur, band80: [p.bas80, p.haut80], band95: [p.bas95, p.haut95] })
  }
  return rows
}

const percent = new Intl.NumberFormat('fr-FR', { style: 'percent', maximumFractionDigits: 1 })

/** A fraction as a French percentage ("1,2 %"); a dash when undefined. */
export function formatShare(value: number | null): string {
  return value === null ? '—' : percent.format(value)
}
