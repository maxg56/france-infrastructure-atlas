import { Bar, BarChart, Cell, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { fetchStatsOverview, fetchStatsRegions } from '../api/client'
import type { Catalog, Indicator, StatsTerritory } from '../api/types'
import { useApi } from '../api/useApi'
import { formatIndicatorValue, formatPeriod } from './format'

interface Props {
  catalog: Catalog | undefined
  /** The chosen région (none: the whole of France). */
  region: string | undefined
  onRegion: (code: string | undefined) => void
  onShowOnMap: (code: string) => void
}

export function Dashboard({ catalog, region, onRegion, onShowOnMap }: Props) {
  const overview = useApi(fetchStatsOverview)
  const regions = useApi(fetchStatsRegions)

  if (overview.status === 'loading' || regions.status === 'loading') {
    return <Message>Chargement des indicateurs…</Message>
  }
  if (overview.status === 'error' || regions.status === 'error') {
    const message = overview.status === 'error' ? overview.message : regions.status === 'error' ? regions.message : ''
    return (
      <Message alert>
        Impossible de charger les indicateurs.
        <span className="mt-1 block text-xs text-red-300">{message}</span>
      </Message>
    )
  }

  const chosen = regions.data.find((r) => r.code === region)
  const indicators = chosen ? chosen.indicators : overview.data
  const families = catalog?.families ?? []
  const groups = families
    .map((family) => ({ family, indicators: indicators.filter((i) => i.family === family.id) }))
    .filter((g) => g.indicators.length > 0)

  return (
    <section aria-label="Dashboard" className="min-h-0 flex-1 overflow-y-auto px-4 py-4 lg:px-8">
      <div className="mb-6 flex flex-wrap items-end gap-3">
        <h2 className="mr-auto text-xl font-semibold text-slate-100">{chosen ? chosen.nom : 'France métropolitaine'}</h2>
        <label className="flex flex-col gap-1 text-xs text-slate-400">
          Territoire
          <select
            aria-label="Territoire"
            className="rounded border border-slate-700 bg-slate-900 px-2 py-1.5 text-sm text-slate-200 focus:border-sky-500 focus:outline-none"
            value={chosen?.code ?? ''}
            onChange={(e) => onRegion(e.target.value || undefined)}
          >
            <option value="">Toute la France</option>
            {regions.data.map((r) => (
              <option key={r.code} value={r.code}>
                {r.nom}
              </option>
            ))}
          </select>
        </label>
        {chosen && (
          <button
            type="button"
            className="rounded border border-slate-700 bg-slate-900 px-2 py-1.5 text-sm text-slate-200 hover:border-slate-500 focus:border-sky-500 focus:outline-none"
            onClick={() => onShowOnMap(chosen.code)}
          >
            Voir {chosen.nom} sur la carte
          </button>
        )}
      </div>
      {groups.length === 0 && <p className="text-sm text-slate-400">Aucune donnée publiée pour le moment.</p>}
      {groups.map(({ family, indicators }) => (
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
              <Charts key={i.id} indicator={i} color={family.color} regions={regions.data} chosen={chosen?.code} />
            ))}
          </div>
        </section>
      ))}
    </section>
  )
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

/** The breakdown by category and the distribution by région of one indicator. */
function Charts({
  indicator: i,
  color,
  regions,
  chosen,
}: {
  indicator: Indicator
  color: string
  regions: StatsTerritory[]
  chosen: string | undefined
}) {
  const parts = (i.breakdown ?? []).filter((p) => p.value > 0)
  const byRegion = regions
    .map((r) => ({ code: r.code, label: r.nom, value: r.indicators.find((x) => x.id === i.id)?.value ?? 0 }))
    .sort((a, b) => b.value - a.value)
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
        <ChartFigure title={`${i.label} par région`} indicator={i} rows={byRegion.length}>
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
