import { useState } from 'react'
import { Area, Bar, BarChart, CartesianGrid, Cell, ComposedChart, Line, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { ApiError, fetchStatsDepartements, fetchStatsOverview, fetchStatsRegions } from '../api/client'
import { fetchAnalysis, type AnalysisResult } from '../api/analysis'
import type { Catalog, Indicator, Series, StatsTerritory } from '../api/types'
import type { ViewState } from '../state/viewState'
import { useApi, type ApiState } from '../api/useApi'
import { formatIndicatorValue, formatPeriod } from './format'
import {
  FORECAST_ANALYSIS,
  chartRows,
  componentPoints,
  components,
  findForecast,
  formatShare,
  isCurrent,
  modelLabel,
  type ForecastRow,
} from './forecast'
import { slug, summaryPdf, type Summary } from './summaryPdf'
import { download } from '../export/captureMap'

type Level = ViewState['stats']['level']

interface Props {
  catalog: Catalog | undefined
  /** Territories shown: none for the whole of France, several to compare. */
  level: Level
  codes: string[]
  onChange: (stats: ViewState['stats']) => void
  onShowOnMap: (level: Level, code: string) => void
}

const loadTerritories = (level: Level) => (level === 'region' ? fetchStatsRegions : fetchStatsDepartements)
const NOUN: Record<Level, { one: string; by: string }> = {
  region: { one: 'Région', by: 'par région' },
  departement: { one: 'Département', by: 'par département' },
}

export function Dashboard({ catalog, level, codes, onChange, onShowOnMap }: Props) {
  const overview = useApi(fetchStatsOverview)
  const territories = useApi(loadTerritories(level), level)

  if (overview.status === 'loading' || territories.status === 'loading') {
    return <Message>Chargement des indicateurs…</Message>
  }
  if (overview.status === 'error' || territories.status === 'error') {
    const message = overview.status === 'error' ? overview.message : territories.status === 'error' ? territories.message : ''
    return (
      <Message alert>
        Impossible de charger les indicateurs.
        <span className="mt-1 block text-xs text-red-300">{message}</span>
      </Message>
    )
  }

  const all = territories.data
  const chosen = codes.flatMap((code) => all.filter((t) => t.code === code))
  const families = catalog?.families ?? []
  const shown = (list: Indicator[]) => list.filter((i) => families.some((f) => f.id === i.family))
  const single = chosen.length === 1 ? chosen[0] : undefined

  return (
    <section aria-label="Dashboard" className="min-h-0 flex-1 overflow-y-auto px-4 py-4 lg:px-8">
      <Controls level={level} all={all} chosen={chosen} onChange={onChange} />
      {chosen.length >= 2 ? (
        <Comparison territories={chosen} indicators={shown(overview.data.indicators)} />
      ) : (
        <>
          <div className="mb-6 flex flex-wrap items-center gap-3">
            <h2 className="mr-auto text-xl font-semibold text-slate-100">{single ? single.nom : 'France métropolitaine'}</h2>
            {single && (
              <button type="button" className={control} onClick={() => onShowOnMap(level, single.code)}>
                Voir {single.nom} sur la carte
              </button>
            )}
            <PdfButton
              summary={{
                territory: single ? single.nom : 'France métropolitaine',
                indicators: shown(single ? single.indicators : overview.data.indicators),
                series: single ? single.series : overview.data.series,
                families,
              }}
            />
          </div>
          <FamilySections
            families={families}
            indicators={shown(single ? single.indicators : overview.data.indicators)}
            territories={all}
            chosen={single?.code}
            by={NOUN[level].by}
          />
          <SeriesSection
            series={single ? single.series : overview.data.series}
            families={families}
            territory={single ? single.nom : 'la France'}
            territoryCode={single ? single.code : ''}
          />
        </>
      )}
    </section>
  )
}

const control =
  'rounded border border-slate-700 bg-slate-900 px-2 py-1.5 text-sm text-slate-200 hover:border-slate-500 focus:border-sky-500 focus:outline-none'

/** Level, territory and the territories it is compared with. */
function Controls({
  level,
  all,
  chosen,
  onChange,
}: {
  level: Level
  all: StatsTerritory[]
  chosen: StatsTerritory[]
  onChange: Props['onChange']
}) {
  const codes = chosen.map((t) => t.code)
  const first = chosen[0]
  return (
    <div className="mb-6 flex flex-wrap items-end gap-3">
      <label className="flex flex-col gap-1 text-xs text-slate-400">
        Niveau
        <select
          aria-label="Niveau"
          className={control}
          value={level}
          onChange={(e) => onChange({ level: e.target.value as Level, codes: [] })}
        >
          <option value="region">Régions</option>
          <option value="departement">Départements</option>
        </select>
      </label>
      <label className="flex flex-col gap-1 text-xs text-slate-400">
        Territoire
        <select
          aria-label="Territoire"
          className={control}
          value={first?.code ?? ''}
          onChange={(e) => {
            const code = e.target.value
            onChange({ level, codes: code ? [code, ...codes.slice(1).filter((c) => c !== code)] : [] })
          }}
        >
          <option value="">Toute la France</option>
          {all.map((t) => (
            <option key={t.code} value={t.code}>
              {t.nom}
            </option>
          ))}
        </select>
      </label>
      {first && (
        <label className="flex flex-col gap-1 text-xs text-slate-400">
          Comparer avec
          <select
            aria-label="Comparer avec"
            className={control}
            value=""
            onChange={(e) => e.target.value && onChange({ level, codes: [...codes, e.target.value] })}
          >
            <option value="">Ajouter un territoire…</option>
            {all
              .filter((t) => !codes.includes(t.code))
              .map((t) => (
                <option key={t.code} value={t.code}>
                  {t.nom}
                </option>
              ))}
          </select>
        </label>
      )}
      {chosen.slice(1).map((t) => (
        <button
          key={t.code}
          type="button"
          className={control}
          aria-label={`Retirer ${t.nom} de la comparaison`}
          onClick={() => onChange({ level, codes: codes.filter((c) => c !== t.code) })}
        >
          {t.nom} <span aria-hidden>×</span>
        </button>
      ))}
    </div>
  )
}

/** The same indicators, one column per territory. */
function Comparison({ territories, indicators }: { territories: StatsTerritory[]; indicators: Indicator[] }) {
  return (
    <div className="overflow-x-auto">
      <table aria-label="Comparaison des territoires" className="w-full min-w-[32rem] border-collapse text-sm">
        <thead>
          <tr className="border-b border-slate-700 text-left text-slate-400">
            <th scope="col" className="py-2 pr-4 font-medium">
              Indicateur
            </th>
            {territories.map((t) => (
              <th key={t.code} scope="col" className="px-3 py-2 text-right font-medium text-slate-200">
                {t.nom}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {indicators.map((i) => (
            <tr key={i.id} className="border-b border-slate-800 align-top">
              <th scope="row" className="py-2 pr-4 text-left font-normal">
                <span className="block text-slate-200">{i.label}</span>
                <span className="block text-xs text-slate-400">
                  {i.unit} · {formatPeriod(i.period)}
                </span>
                <SourceList sources={i.sources} />
              </th>
              {territories.map((t) => {
                const value = t.indicators.find((x) => x.id === i.id)?.value
                return (
                  <td key={t.code} className="px-3 py-2 text-right whitespace-nowrap text-slate-100">
                    {value === undefined ? '—' : formatIndicatorValue(value)} <span className="text-xs text-slate-400">{i.unit}</span>
                  </td>
                )
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function FamilySections({
  families,
  indicators,
  territories,
  chosen,
  by,
}: {
  families: Catalog['families']
  indicators: Indicator[]
  territories: StatsTerritory[]
  chosen: string | undefined
  by: string
}) {
  const groups = families
    .map((family) => ({ family, indicators: indicators.filter((i) => i.family === family.id) }))
    .filter((g) => g.indicators.length > 0)
  if (groups.length === 0) return <p className="text-sm text-slate-400">Aucune donnée publiée pour le moment.</p>
  return groups.map(({ family, indicators }) => (
    <section key={family.id} aria-labelledby={`stats-${family.id}`} className="mb-8">
      <h3 id={`stats-${family.id}`} className="mb-3 flex items-center gap-2 text-sm font-semibold tracking-wide text-slate-300 uppercase">
        <span aria-hidden className="inline-block size-3 rounded-full" style={{ backgroundColor: family.color }} />
        {family.label}
      </h3>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {indicators.map((i) => (
          <KpiCard key={i.id} indicator={i} />
        ))}
      </div>
      <div className="mt-4 grid gap-4 xl:grid-cols-2">
        {indicators.map((i) => (
          <Charts key={i.id} indicator={i} color={family.color} territories={territories} chosen={chosen} by={by} />
        ))}
      </div>
    </section>
  ))
}

function Message({ children, alert }: { children: React.ReactNode; alert?: boolean }) {
  return (
    <section aria-label="Dashboard" className="flex-1 p-6">
      <p role={alert ? 'alert' : 'status'} className={`text-sm ${alert ? 'text-red-200' : 'text-slate-400'}`}>
        {children}
      </p>
    </section>
  )
}

/** A figure with everything needed to read it: unit, period, sources and limits. */
export function KpiCard({ indicator: i }: { indicator: Indicator }) {
  const id = `kpi-${i.id.replace(/[^a-z0-9-]/gi, '-')}`
  return (
    <article aria-labelledby={id} className="flex flex-col gap-1 rounded border border-slate-800 bg-slate-900 p-3">
      <h4 id={id} className="text-sm text-slate-400">
        {i.label}
      </h4>
      <p className="text-2xl font-semibold text-slate-100">
        {formatIndicatorValue(i.value)} <span className="text-sm font-normal text-slate-400">{i.unit}</span>
      </p>
      <p className="text-xs text-slate-400">{formatPeriod(i.period)}</p>
      <SourceList sources={i.sources} />
      <p className="text-xs text-slate-500">{i.limitations}</p>
    </article>
  )
}

export function SourceList({ sources }: { sources: Indicator['sources'] }) {
  return (
    <ul aria-label="Sources" className="text-xs text-slate-400">
      {sources.map((s) => (
        <li key={s.id}>
          Source :{' '}
          <a href={s.sourceUrl} target="_blank" rel="noreferrer" className="text-sky-300 underline-offset-2 hover:underline">
            {s.publisher}
          </a>{' '}
          —{' '}
          <a href={s.licenseUrl} target="_blank" rel="noreferrer" className="underline-offset-2 hover:underline">
            {s.license}
          </a>
        </li>
      ))}
    </ul>
  )
}

const axis = { fill: '#94a3b8', fontSize: 11 }
const tooltipStyle = { backgroundColor: '#0f172a', border: '1px solid #334155', fontSize: 12 }

/** Territories drawn in a distribution chart, beyond the chosen one. */
const MAX_BARS = 15

/** The breakdown by category and the distribution by territory of one indicator. */
function Charts({
  indicator: i,
  color,
  territories,
  chosen,
  by,
}: {
  indicator: Indicator
  color: string
  territories: StatsTerritory[]
  chosen: string | undefined
  by: string
}) {
  const parts = (i.breakdown ?? []).filter((p) => p.value > 0)
  const ranked = territories
    .map((r) => ({ code: r.code, label: r.nom, value: r.indicators.find((x) => x.id === i.id)?.value ?? 0 }))
    .sort((a, b) => b.value - a.value)
  // Many départements: the largest, and the chosen one wherever it ranks.
  const byRegion = ranked.filter((r, rank) => rank < MAX_BARS || r.code === chosen)
  const format = (v: unknown) => `${formatIndicatorValue(Number(v))} ${i.unit}`
  return (
    <>
      {parts.length > 1 && (
        <ChartFigure title={`${i.label} par catégorie`} indicator={i} rows={parts.length}>
          <BarChart data={parts} layout="vertical" margin={{ left: 8, right: 16 }}>
            <XAxis type="number" tick={axis} tickFormatter={(v: number) => formatIndicatorValue(v)} />
            <YAxis type="category" dataKey="label" width={150} tick={axis} />
            <Tooltip formatter={format} contentStyle={tooltipStyle} cursor={{ fill: '#1e293b' }} />
            <Bar dataKey="value" name={i.label} fill={color} isAnimationActive={false} />
          </BarChart>
        </ChartFigure>
      )}
      {byRegion.length > 1 && (
        <ChartFigure
          title={`${i.label} ${by}${ranked.length > byRegion.length ? ` (${MAX_BARS} premiers)` : ''}`}
          indicator={i}
          rows={byRegion.length}
        >
          <BarChart data={byRegion} layout="vertical" margin={{ left: 8, right: 16 }}>
            <XAxis type="number" tick={axis} tickFormatter={(v: number) => formatIndicatorValue(v)} />
            <YAxis type="category" dataKey="label" width={150} tick={axis} />
            <Tooltip formatter={format} contentStyle={tooltipStyle} cursor={{ fill: '#1e293b' }} />
            <Bar dataKey="value" name={i.label} isAnimationActive={false}>
              {byRegion.map((r) => (
                <Cell key={r.code} fill={color} fillOpacity={chosen === undefined || chosen === r.code ? 1 : 0.35} />
              ))}
            </Bar>
          </BarChart>
        </ChartFigure>
      )}
    </>
  )
}

function ChartFigure({
  title,
  indicator,
  rows,
  children,
}: {
  title: string
  indicator: Indicator
  rows: number
  children: React.ReactElement
}) {
  return (
    <figure aria-label={title} className="rounded border border-slate-800 bg-slate-900 p-3">
      <figcaption className="mb-2 text-sm text-slate-300">
        {title} <span className="text-xs text-slate-500">({indicator.unit} · {formatPeriod(indicator.period)})</span>
      </figcaption>
      <div style={{ height: Math.max(120, rows * 26 + 40) }}>
        <ResponsiveContainer width="100%" height="100%">
          {children}
        </ResponsiveContainer>
      </div>
    </figure>
  )
}

type Forecasts = ApiState<AnalysisResult<ForecastRow> | null>

/** The forecasts, or null while the analysis has never been computed (404). */
const loadForecasts = (signal: AbortSignal) =>
  fetchAnalysis<ForecastRow>(FORECAST_ANALYSIS, signal).catch((err: unknown) => {
    if (err instanceof ApiError && err.status === 404) return null
    throw err
  })

/** Historical series of the territory, as published (nothing interpolated), and their forecasts. */
function SeriesSection({
  series,
  families,
  territory,
  territoryCode,
}: {
  series: Series[]
  families: Catalog['families']
  territory: string
  /** '' for France. */
  territoryCode: string
}) {
  const forecasts = useApi(loadForecasts)
  return (
    <section aria-labelledby="stats-series" className="mb-8">
      <h3 id="stats-series" className="mb-3 text-sm font-semibold tracking-wide text-slate-300 uppercase">
        Évolution
      </h3>
      {series.length === 0 ? (
        <p className="text-sm text-slate-400">Aucune série historique publiée pour {territory}.</p>
      ) : (
        <>
          <p className="mb-3 text-xs text-slate-400">
            Prévisions indicatives : séries annuelles courtes (le nombre d'années d'apprentissage est indiqué sous
            chaque courbe) et modèles simples (tendance linéaire ou quadratique, lissage de Holt, ARIMA). Une projection
            prolonge le passé ; elle ignore les décisions et ruptures à venir. Le backtest ne mesure que l'erreur à un
            an : au-delà, l'incertitude est plus grande que ne le suggèrent les bandes.
          </p>
          <div className="grid gap-4 xl:grid-cols-2">
            {series.map((s) => (
              <SeriesChart
                key={s.id}
                series={s}
                color={families.find((f) => f.id === s.family)?.color ?? '#94a3b8'}
                territory={territoryCode}
                forecasts={forecasts}
              />
            ))}
          </div>
        </>
      )}
    </section>
  )
}

function SeriesChart({
  series: s,
  color,
  territory,
  forecasts,
}: {
  series: Series
  color: string
  territory: string
  forecasts: Forecasts
}) {
  const parts = components(s)
  const [chosen, setChosen] = useState('')
  // A filière the territory does not publish falls back to the total.
  const key = parts.some((p) => p.key === chosen) ? chosen : ''
  const label = key === '' ? s.label : `${s.label} — ${parts.find((p) => p.key === key)?.label ?? key}`
  const points = componentPoints(s, key)
  const forecast = forecasts.status === 'ready' && forecasts.data ? findForecast(forecasts.data.rows, s.id, territory, key) : undefined
  const rows = chartRows(points, forecast)
  const projected = rows.some((r) => r.forecast !== undefined)
  const format = (v: unknown) =>
    Array.isArray(v)
      ? `${formatIndicatorValue(Number(v[0]))} – ${formatIndicatorValue(Number(v[1]))} ${s.unit}`
      : `${formatIndicatorValue(Number(v))} ${s.unit}`
  return (
    <figure aria-label={`Évolution — ${s.label}`} className="rounded border border-slate-800 bg-slate-900 p-3">
      <figcaption className="mb-2 flex flex-wrap items-center gap-2 text-sm text-slate-300">
        <span className="mr-auto">
          {s.label} <span className="text-xs text-slate-500">({s.unit} · {formatPeriod(s.period)})</span>
        </span>
        {parts.length > 0 && (
          <select aria-label={`Filière — ${s.label}`} className={control} value={key} onChange={(e) => setChosen(e.target.value)}>
            <option value="">Total</option>
            {parts.map((p) => (
              <option key={p.key} value={p.key}>
                {p.label}
              </option>
            ))}
          </select>
        )}
      </figcaption>
      <div style={{ height: 220 }}>
        <ResponsiveContainer width="100%" height="100%">
          <ComposedChart data={rows} margin={{ left: 8, right: 16, top: 8 }}>
            <CartesianGrid stroke="#1e293b" vertical={false} />
            <XAxis dataKey="period" tick={axis} />
            <YAxis tick={axis} width={64} tickFormatter={(v: number) => formatIndicatorValue(v)} />
            <Tooltip formatter={format} contentStyle={tooltipStyle} />
            {projected && (
              <Area dataKey="band95" name="Intervalle à 95 %" stroke="none" fill={color} fillOpacity={0.12} isAnimationActive={false} />
            )}
            {projected && (
              <Area dataKey="band80" name="Intervalle à 80 %" stroke="none" fill={color} fillOpacity={0.25} isAnimationActive={false} />
            )}
            {/* Years without a value are gaps, never joined. */}
            <Line dataKey="value" name={label} stroke={color} strokeWidth={2} dot={{ r: 2 }} isAnimationActive={false} />
            {projected && (
              <Line
                dataKey="forecast"
                name="Prévision"
                stroke={color}
                strokeWidth={2}
                strokeDasharray="5 4"
                dot={false}
                isAnimationActive={false}
              />
            )}
          </ComposedChart>
        </ResponsiveContainer>
      </div>
      <ForecastNote forecasts={forecasts} forecast={forecast} points={points} unit={s.unit} />
      <div className="mt-2 flex flex-col gap-1">
        <SourceList sources={s.sources} />
        <p className="text-xs text-slate-500">{s.limitations}</p>
      </div>
    </figure>
  )
}

/** What the projection rests on: model, training points and backtest, or why there is none. */
function ForecastNote({
  forecasts,
  forecast: f,
  points,
  unit,
}: {
  forecasts: Forecasts
  forecast: ForecastRow | undefined
  points: { period: string }[]
  unit: string
}) {
  const value = (v: number | null) => (v === null ? '—' : `${formatIndicatorValue(v)} ${unit}`)
  let text: React.ReactNode
  if (forecasts.status === 'loading') text = 'Chargement des prévisions…'
  else if (forecasts.status === 'error') text = `Prévisions indisponibles : ${forecasts.message}`
  else if (forecasts.data === null) text = 'Prévisions pas encore calculées.'
  else if (f === undefined) text = 'Pas de prévision calculée pour cette série.'
  else if (!isCurrent(points, f))
    text = `Pas de prévision affichée : calculée sur les données jusqu'à ${f.derniereAnnee}, antérieures à la dernière année publiée.`
  else if (f.statut === 'donnees_insuffisantes')
    text = `Pas de prévision : ${f.points} années publiées, trop peu pour valider un modèle par backtest.`
  else if (f.statut === 'repli_baseline')
    text = (
      <>
        Pas de prévision : aucun modèle ne fait nettement mieux que la baseline (dernière valeur reconduite) en backtest
        sur {f.plis} années (MAE de la baseline : {value(f.maeBaseline)}). {f.points} années d'apprentissage.
      </>
    )
  else
    text = (
      <>
        Prévision {f.projection[0]?.annee} – {f.projection.at(-1)?.annee} (tirets ; bandes : intervalles de prédiction à
        80 % et 95 %). Modèle retenu : {modelLabel(f.modele ?? '')} ; {f.points} années d'apprentissage ({f.premiereAnnee} –{' '}
        {f.derniereAnnee}). Backtest walk-forward à un an sur {f.plis} années : MAE {value(f.mae)}, RMSE {value(f.rmse)}, MAPE{' '}
        {formatShare(f.mape)} ; baseline : MAE {value(f.maeBaseline)}.
      </>
    )
  return (
    <div className="mt-2 text-xs text-slate-400">
      <p role="note" aria-label="Prévision">
        {text}
      </p>
      {forecasts.status === 'ready' && forecasts.data && f && f.modeles.length > 0 && (
        <details className="mt-1">
          <summary className="cursor-pointer text-slate-400 hover:text-slate-200">Modèles comparés</summary>
          <div className="overflow-x-auto">
            <table aria-label="Modèles comparés" className="mt-1 w-full border-collapse">
              <thead>
                <tr className="text-left text-slate-500">
                  <th scope="col" className="py-1 pr-2 font-normal">
                    Modèle
                  </th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">
                    MAE
                  </th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">
                    RMSE
                  </th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">
                    MAPE
                  </th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">
                    Couverture 80 % / 95 %
                  </th>
                </tr>
              </thead>
              <tbody>
                {f.modeles.map((m) => (
                  <tr key={m.modele} className={m.modele === f.modele ? 'text-slate-200' : undefined}>
                    <th scope="row" className="py-1 pr-2 text-left font-normal first-letter:uppercase">
                      {modelLabel(m.modele)}
                      {m.modele === f.modele && f.statut === 'prevision' ? ' (retenu)' : ''}
                    </th>
                    <td className="px-2 py-1 text-right whitespace-nowrap">{formatIndicatorValue(m.mae)}</td>
                    <td className="px-2 py-1 text-right whitespace-nowrap">{formatIndicatorValue(m.rmse)}</td>
                    <td className="px-2 py-1 text-right whitespace-nowrap">{formatShare(m.mape)}</td>
                    <td className="px-2 py-1 text-right whitespace-nowrap">
                      {formatShare(m.couverture80)} / {formatShare(m.couverture95)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="mt-1 text-slate-500">
            Erreurs à un an en {unit}, sur les mêmes années pour chaque modèle ; la couverture est la part des années
            tombées dans l'intervalle annoncé. Calcul du {new Date(forecasts.data.run.computedAt).toLocaleDateString('fr-FR')}.
          </p>
        </details>
      )}
    </div>
  )
}

function PdfButton({ summary }: { summary: Summary }) {
  const [state, setState] = useState<'busy' | 'error'>()
  const save = async () => {
    setState('busy')
    try {
      download(await summaryPdf(summary), `synthese-${slug(summary.territory)}.pdf`)
      setState(undefined)
    } catch {
      setState('error')
    }
  }
  return (
    <>
      <button type="button" className={control} disabled={state === 'busy'} onClick={() => void save()}>
        Télécharger la synthèse PDF
      </button>
      {state === 'error' && (
        <p role="alert" className="w-full text-xs text-red-300">
          Synthèse PDF impossible.
        </p>
      )}
    </>
  )
}
