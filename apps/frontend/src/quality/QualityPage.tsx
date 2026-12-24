import { useState } from 'react'
import { CartesianGrid, Line, LineChart, ReferenceArea, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { type AnalysisResult, fetchAnalysis } from '../api/analysis'
import type { Catalog, DatasetInfo } from '../api/types'
import { type ApiState, useApi } from '../api/useApi'
import {
  alerts,
  compareWithCurrentRule,
  type Completeness,
  completenessBySource,
  type ControlChart,
  type ControlPoint,
  controlCharts,
  formatIndicator,
  formatShare,
  INDICATORS,
  type Outlier,
  outlierAgreement,
  rankOutliers,
  RULES,
} from './quality'

interface Props {
  catalog: Catalog | undefined
  datasets: DatasetInfo[]
}

const loadImports = (signal: AbortSignal) => fetchAnalysis<ControlPoint>('qualite_imports', signal)
const loadOutliers = (signal: AbortSignal) => fetchAnalysis<Outlier>('qualite_aberrations', signal)
const loadCompleteness = (signal: AbortSignal) => fetchAnalysis<Completeness>('qualite_completude', signal)

/** Alerts and outliers listed before "and N more". */
const MAX_ALERTS = 20
const MAX_OUTLIERS = 50

const control =
  'rounded border border-slate-700 bg-slate-900 px-2 py-1.5 text-sm text-slate-200 hover:border-slate-500 focus:border-sky-500 focus:outline-none'
const axis = { fill: '#94a3b8', fontSize: 11 }
const tooltipStyle = { backgroundColor: '#0f172a', border: '1px solid #334155', fontSize: 12 }
const day = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'short', timeZone: 'UTC' })
const dateTime = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'long', timeStyle: 'short', timeZone: 'UTC' })
const number = new Intl.NumberFormat('fr-FR', { maximumSignificantDigits: 4 })

/** The data quality page: control charts of the imports, alerts, outliers and completeness. */
export function QualityPage({ catalog, datasets }: Props) {
  const imports = useApi(loadImports)
  const outliers = useApi(loadOutliers)
  const completeness = useApi(loadCompleteness)
  const names = new Map(datasets.map((d) => [d.id, d.name]))
  const source = (id: string) => names.get(id) ?? id
  const layer = (id: string) => catalog?.layers.find((l) => l.id === id)?.label ?? id
  const field = (layerId: string, attribute: string) => {
    if (attribute === 'subcategory') return 'Sous-catégorie'
    if (attribute === 'departement') return 'Département'
    const l = catalog?.layers.find((x) => x.id === layerId)
    return l?.attributes?.find((a) => a.attribute === attribute)?.label ?? l?.filters.find((f) => f.attribute === attribute)?.label ?? attribute
  }

  return (
    <section aria-label="Qualité des données" className="min-h-0 flex-1 overflow-y-auto px-4 py-4 lg:px-8">
      <h2 className="mb-1 text-xl font-semibold text-slate-100">Qualité des données</h2>
      <p className="mb-6 max-w-3xl text-sm text-slate-400">
        Contrôle statistique des imports de chaque source, valeurs numériques suspectes et complétude des attributs publiés. Les
        alertes sont des signaux à examiner : elles ne bloquent aucune publication.
      </p>
      <Analysis state={imports} name="qualite_imports" title="Imports">
        {(result) => <Imports result={result} source={source} />}
      </Analysis>
      <Analysis state={outliers} name="qualite_aberrations" title="Valeurs aberrantes">
        {(result) => <Outliers result={result} source={source} layer={layer} field={field} />}
      </Analysis>
      <Analysis state={completeness} name="qualite_completude" title="Complétude">
        {(result) => <CompletenessTable result={result} source={source} layer={layer} field={field} />}
      </Analysis>
    </section>
  )
}

/** A section fed by one analysis: loading, error, not computed yet, or its result with the date of the run. */
function Analysis<Row>({
  state,
  name,
  title,
  children,
}: {
  state: ApiState<AnalysisResult<Row> | null>
  name: string
  title: string
  children: (result: AnalysisResult<Row>) => React.ReactNode
}) {
  const id = `qualite-${name}`
  return (
    <section aria-labelledby={id} className="mb-10">
      <h3 id={id} className="mb-1 text-sm font-semibold tracking-wide text-slate-300 uppercase">
        {title}
      </h3>
      {state.status === 'loading' && (
        <p role="status" className="text-sm text-slate-400">
          Chargement…
        </p>
      )}
      {state.status === 'error' && (
        <p role="alert" className="text-sm text-red-200">
          Impossible de charger l'analyse. <span className="text-xs text-red-300">{state.message}</span>
        </p>
      )}
      {state.status === 'ready' && state.data === null && (
        <p className="text-sm text-slate-400">
          Analyse pas encore calculée : <code className="text-slate-300">docker compose run --rm analytics {name}</code>
        </p>
      )}
      {state.status === 'ready' && state.data !== null && (
        <>
          <p className="mb-3 text-xs text-slate-500">
            Calculé le {dateTime.format(new Date(state.data.run.computedAt))} · méthode v{state.data.run.version} ·{' '}
            {state.data.run.inputRows} lignes lues
          </p>
          {children(state.data)}
        </>
      )}
    </section>
  )
}

function Imports({ result, source }: { result: AnalysisResult<ControlPoint>; source: (id: string) => string }) {
  const charts = controlCharts(result.rows)
  const ids = [...charts.keys()]
  const flagged = alerts(result.rows)
  // The first source with an alert, else the first one.
  const [chosen, setChosen] = useState<string>()
  const shown = chosen ?? flagged[0]?.datasetId ?? ids[0]
  if (ids.length === 0) return <p className="text-sm text-slate-400">Aucun import réussi pour le moment.</p>
  const comparison = compareWithCurrentRule(result.rows)

  return (
    <>
      <p className="mb-3 max-w-3xl text-sm text-slate-300">
        Sur le volume importé, la règle actuelle (baisse de plus de 50 % d'un import à l'autre) signale {comparison.rule}{' '}
        import{comparison.rule > 1 ? 's' : ''} ; les cartes de contrôle en signalent {comparison.spc}, dont{' '}
        <strong className="text-slate-100">{comparison.spcOnly} que la règle ne voit pas</strong>.
      </p>
      <h4 className="mb-2 text-sm text-slate-300">Alertes ({flagged.length})</h4>
      {flagged.length === 0 ? (
        <p className="mb-6 text-sm text-slate-400">Aucune dérive détectée.</p>
      ) : (
        <ul aria-label="Alertes" className="mb-6 flex flex-col gap-1 text-sm">
          {flagged.slice(0, MAX_ALERTS).map((p) => (
            <li key={`${p.datasetId}-${p.indicateur}-${p.jobId}`} className="rounded border border-amber-800/60 bg-slate-900 px-3 py-1.5">
              <span className="text-slate-100">{source(p.datasetId)}</span> · {INDICATORS[p.indicateur]} ·{' '}
              {day.format(new Date(p.debut))} : <span className="text-slate-100">{formatIndicator(p.indicateur, p.valeur)}</span>
              <span className="block text-xs text-amber-200">
                {p.regles.map((r) => RULES[r] ?? r).join(' ; ')}
                {p.indicateur === 'volume' && p.regleActuelle !== true && ' — non signalé par la règle des 50 %'}
              </span>
            </li>
          ))}
          {flagged.length > MAX_ALERTS && <li className="text-xs text-slate-400">et {flagged.length - MAX_ALERTS} autres</li>}
        </ul>
      )}
      <label className="mb-3 flex flex-col gap-1 text-xs text-slate-400">
        Source
        <select aria-label="Source" className={`${control} max-w-md`} value={shown} onChange={(e) => setChosen(e.target.value)}>
          {ids.map((id) => (
            <option key={id} value={id}>
              {source(id)}
            </option>
          ))}
        </select>
      </label>
      <div className="grid gap-4 xl:grid-cols-2">
        {(charts.get(shown ?? '') ?? []).map((chart) => (
          <ControlChartFigure key={chart.indicator} chart={chart} />
        ))}
      </div>
    </>
  )
}

function ControlChartFigure({ chart }: { chart: ControlChart }) {
  const { limits, indicator } = chart
  const format = (v: unknown) => formatIndicator(indicator, Number(v))
  const data = chart.points.map((p) => ({
    date: day.format(new Date(p.debut)),
    valeur: p.valeur,
    moyenne: p.moyenneMobile,
    alerte: p.regles.length > 0 ? p.valeur : null,
  }))
  const title = `Carte de contrôle — ${INDICATORS[indicator]}`
  return (
    <figure aria-label={title} className="rounded border border-slate-800 bg-slate-900 p-3">
      <figcaption className="mb-2 text-sm text-slate-300">{title}</figcaption>
      <div style={{ height: 240 }}>
        <ResponsiveContainer width="100%" height="100%">
          <LineChart data={data} margin={{ left: 8, right: 16, top: 8 }}>
            <CartesianGrid stroke="#1e293b" vertical={false} />
            <XAxis dataKey="date" tick={axis} />
            <YAxis tick={axis} width={72} tickFormatter={format} domain={indicator === 'volume' ? ['auto', 'auto'] : [(min: number) => Math.min(min, 0), (max: number) => Math.max(max, 0.01)]} />
            <Tooltip formatter={format} contentStyle={tooltipStyle} />
            {limits && (
              <>
                {/* Where each limit may lie, given the uncertainty of sigma. */}
                <ReferenceArea y1={limits.centre + 3 * limits.sigmaBas} y2={limits.centre + 3 * limits.sigmaHaut} fill="#f87171" fillOpacity={0.08} />
                <ReferenceArea y1={limits.centre - 3 * limits.sigmaHaut} y2={limits.centre - 3 * limits.sigmaBas} fill="#f87171" fillOpacity={0.08} />
                <ReferenceLine y={limits.centre} stroke="#64748b" />
                <ReferenceLine y={limits.haute} ifOverflow="extendDomain" stroke="#f87171" strokeDasharray="4 3" />
                <ReferenceLine y={limits.basse} ifOverflow="extendDomain" stroke="#f87171" strokeDasharray="4 3" />
              </>
            )}
            <Line dataKey="valeur" name={INDICATORS[indicator]} stroke="#38bdf8" strokeWidth={2} dot={{ r: 2 }} isAnimationActive={false} />
            <Line dataKey="moyenne" name="Moyenne mobile" stroke="#a78bfa" strokeDasharray="3 3" dot={false} isAnimationActive={false} />
            <Line dataKey="alerte" name="Alerte" stroke="none" dot={{ r: 4, fill: '#fbbf24', stroke: '#fbbf24' }} legendType="none" isAnimationActive={false} />
          </LineChart>
        </ResponsiveContainer>
      </div>
      <p className="mt-2 text-xs text-slate-400">
        {limits ? (
          <>
            {chart.points.length} imports · limites (pointillés) à 3 σ autour du centre, estimées sur {chart.reference} points ; σ ={' '}
            {formatIndicator(indicator, limits.sigma)}, entre {formatIndicator(indicator, limits.sigmaBas)} et{' '}
            {formatIndicator(indicator, limits.sigmaHaut)} (IC 95 %, zones colorées).
          </>
        ) : (
          <>
            Historique insuffisant : {chart.reference} import{chart.reference > 1 ? 's' : ''}, il en faut au moins 5 pour estimer des
            limites.
          </>
        )}
      </p>
    </figure>
  )
}

function Outliers({
  result,
  source,
  layer,
  field,
}: {
  result: AnalysisResult<Outlier>
  source: (id: string) => string
  layer: (id: string) => string
  field: (layer: string, attribute: string) => string
}) {
  const agreement = outlierAgreement(result.rows)
  const ranked = rankOutliers(result.rows)
  if (ranked.length === 0) return <p className="text-sm text-slate-400">Aucune valeur aberrante détectée.</p>
  return (
    <>
      <p className="mb-3 max-w-3xl text-sm text-slate-300">
        {ranked.length} valeur{ranked.length > 1 ? 's' : ''} signalée{ranked.length > 1 ? 's' : ''} : {agreement.both} par les deux
        méthodes, {agreement.iqrOnly} par l'IQR seule (retenue pour les alertes), {agreement.ifOnly} par l'Isolation Forest seule.
        Chaque valeur est comparée aux objets de la même source, couche et sous-catégorie.
      </p>
      <div className="overflow-x-auto">
        <table aria-label="Valeurs aberrantes" className="w-full min-w-[40rem] border-collapse text-sm">
          <thead>
            <tr className="border-b border-slate-700 text-left text-slate-400">
              <th scope="col" className="py-2 pr-3 font-medium">Objet</th>
              <th scope="col" className="px-3 py-2 font-medium">Attribut</th>
              <th scope="col" className="px-3 py-2 text-right font-medium">Valeur</th>
              <th scope="col" className="px-3 py-2 text-right font-medium">Bornes IQR</th>
              <th scope="col" className="px-3 py-2 text-right font-medium">Score IF</th>
              <th scope="col" className="px-3 py-2 font-medium">Méthodes</th>
            </tr>
          </thead>
          <tbody>
            {ranked.slice(0, MAX_OUTLIERS).map((o) => (
              <tr key={`${o.attribut}-${o.infrastructureId}`} className="border-b border-slate-800 align-top">
                <th scope="row" className="py-2 pr-3 text-left font-normal">
                  <span className="block text-slate-100">{o.nom}</span>
                  <span className="block text-xs text-slate-400">
                    {source(o.datasetId)} · {layer(o.layer)}
                    {o.subcategory && ` · ${o.subcategory}`} ({o.effectif} valeurs)
                  </span>
                </th>
                <td className="px-3 py-2">{field(o.layer, o.attribut)}</td>
                <td className="px-3 py-2 text-right whitespace-nowrap text-slate-100">{number.format(o.valeur)}</td>
                <td className="px-3 py-2 text-right whitespace-nowrap">
                  {number.format(o.borneBasse)} – {number.format(o.borneHaute)}
                  {o.echelle === 'log' && <span className="block text-xs text-slate-500">échelle log</span>}
                </td>
                <td className="px-3 py-2 text-right">{number.format(o.scoreIf)}</td>
                <td className="px-3 py-2">{[o.aberrantIqr && 'IQR', o.aberrantIf && 'Isolation Forest'].filter(Boolean).join(', ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {ranked.length > MAX_OUTLIERS && <p className="mt-2 text-xs text-slate-400">et {ranked.length - MAX_OUTLIERS} autres</p>}
    </>
  )
}

function CompletenessTable({
  result,
  source,
  layer,
  field,
}: {
  result: AnalysisResult<Completeness>
  source: (id: string) => string
  layer: (id: string) => string
  field: (layer: string, attribute: string) => string
}) {
  const sources = completenessBySource(result.rows)
  if (sources.length === 0) return <p className="text-sm text-slate-400">Aucune Infrastructure publiée.</p>
  return (
    <>
      <p className="mb-3 max-w-3xl text-sm text-slate-300">
        Part des objets publiés qui renseignent chaque champ ; le score d'une source est la moyenne de ses champs. Un attribut que
        la source ne fournit jamais n'est pas évalué.
      </p>
      <div className="overflow-x-auto">
        <table aria-label="Complétude" className="w-full min-w-[32rem] border-collapse text-sm">
          <thead>
            <tr className="border-b border-slate-700 text-left text-slate-400">
              <th scope="col" className="py-2 pr-3 font-medium">Champ</th>
              <th scope="col" className="px-3 py-2 text-right font-medium">Objets renseignés</th>
              <th scope="col" className="px-3 py-2 text-right font-medium">Complétude</th>
            </tr>
          </thead>
          {sources.map((s) => (
            <tbody key={`${s.datasetId}-${s.layer}`}>
              <tr className="border-b border-slate-700 bg-slate-900">
                <th scope="rowgroup" colSpan={2} className="py-2 pr-3 text-left font-medium text-slate-100">
                  {source(s.datasetId)} <span className="text-xs font-normal text-slate-400">· {layer(s.layer)} · {s.objets} objets</span>
                </th>
                <td className="px-3 py-2 text-right font-medium text-slate-100">Score {formatShare(s.score)}</td>
              </tr>
              {s.fields.map((f) => (
                <tr key={f.attribut} className="border-b border-slate-800">
                  <th scope="row" className="py-1.5 pr-3 pl-3 text-left font-normal">
                    {field(f.layer, f.attribut)}
                  </th>
                  <td className="px-3 py-1.5 text-right">
                    {f.renseignes} / {f.objets}
                  </td>
                  <td className="px-3 py-1.5 text-right">
                    <span className="inline-flex items-center gap-2">
                      <span aria-hidden className="inline-block h-1.5 w-16 rounded bg-slate-800">
                        <span className="block h-1.5 rounded bg-sky-500" style={{ width: `${f.completude * 100}%` }} />
                      </span>
                      {formatShare(f.completude)}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          ))}
        </table>
      </div>
    </>
  )
}
