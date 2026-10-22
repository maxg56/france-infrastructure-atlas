import { useCallback } from 'react'
import { fetchAnalysis } from '../api/analysis'
import type { AnalyticsSource, DatasetInfo, Layer, Territories } from '../api/types'
import { useApi } from '../api/useApi'
import { cell, featureRow, groupSummary, keyColumn, type ProfileLine, type Row } from '../analytics/results'
import { formatLongDate, formatValue } from './format'

const percent = new Intl.NumberFormat('fr-FR', { style: 'percent', maximumFractionDigits: 0 })

/**
 * The name of a row: its name column when the layer declares one, else
 * "Rhône (69)" for a département, the région's name, or the code alone
 * where names are unknown.
 */
function rowName(source: AnalyticsSource, territories: Territories | undefined, code: string, row: Row | undefined): string {
  const named = source.name && row ? cell(row, source.name) : undefined
  if (typeof named === 'string' && named !== '') return named
  if (source.territory === 'departement') {
    const d = territories?.departements.find((t) => t.code === code)
    return d ? `${d.nom} (${code})` : code
  }
  if (source.territory === 'region') return territories?.regions.find((t) => t.code === code)?.nom ?? code
  return code
}

/**
 * The sheet of a feature of an analytics layer (a territory, or an object of
 * the analysis): its values, and for a typology its group (description,
 * profile against France, most typical territories), with the run, the
 * Datasets the analysis read and its limitations.
 */
export function AnalyticsSheet({
  layer,
  source,
  code,
  territories,
  datasets,
  onChoose,
}: {
  layer: Layer
  source: AnalyticsSource
  code: string
  territories: Territories | undefined
  datasets: DatasetInfo[]
  /** Opens the sheet of another feature of the layer. */
  onChoose: (id: string) => void
}) {
  const load = useCallback((signal: AbortSignal) => fetchAnalysis<Row>(source.analysis, signal), [source.analysis])
  const state = useApi(load, source.analysis)
  // Territories, or objects with their own geometry.
  const [valuesOf, thisOne] = source.territory ? ['Valeurs du territoire', 'ce territoire'] : ["Valeurs de l'objet", 'cet objet']

  if (state.status === 'loading') {
    return (
      <p role="status" className="text-sm text-slate-400">
        Chargement de la fiche…
      </p>
    )
  }
  if (state.status === 'error') {
    return (
      <p role="alert" className="rounded border border-red-900 bg-red-950 p-3 text-sm text-red-200">
        Impossible de charger les résultats de l'analyse.
        <span className="mt-1 block text-xs text-red-300">{state.message}</span>
      </p>
    )
  }
  if (state.data === null) {
    return <p className="text-sm text-slate-400">Analyse pas encore calculée : pas de fiche pour {thisOne}.</p>
  }
  const { analysis, run, rows } = state.data
  const row = featureRow(layer, rows, code)
  const key = keyColumn(layer)
  const name = (c: string) => rowName(source, territories, c, featureRow(layer, rows, c))
  const values = row
    ? (layer.attributes ?? [])
        .map((attr) => ({ attr, value: formatValue(attr, cell(row, attr.attribute)) }))
        .filter((r): r is { attr: typeof r.attr; value: string } => r.value !== undefined)
    : []
  const groupValue = row && source.groups ? cell(row, source.groups.attribute) : undefined
  const group = typeof groupValue === 'string' ? groupSummary(layer, rows, groupValue) : undefined
  const read = datasets.filter((d) => layer.datasets.includes(d.id) && d.id in run.dataVersions)

  return (
    <>
      <header>
        <h2 className="text-lg font-semibold text-slate-100">{name(code)}</h2>
        <p className="text-sm text-slate-400">{layer.label}</p>
      </header>

      {row === undefined && <p className="text-sm text-slate-400">Pas de résultat pour {thisOne} dans le dernier calcul.</p>}

      {group && (
        <GroupSection
          layer={layer}
          group={group}
          color={layer.style?.colorBy?.colors.find((c) => c.value === group.value)?.color}
          current={code}
          keyColumn={key ?? ''}
          name={name}
          onChoose={onChoose}
        />
      )}

      {values.length > 0 && (
        <section aria-label={valuesOf}>
          <h3 className="mb-1 text-sm font-medium text-slate-200">{valuesOf}</h3>
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
            {values.map(({ attr, value }) => (
              <div key={attr.attribute} className="contents">
                <dt className="text-slate-400">{attr.label}</dt>
                <dd className="text-slate-100">{value}</dd>
              </div>
            ))}
          </dl>
        </section>
      )}

      <section aria-label="Source" className="border-t border-slate-800 pt-3 text-xs text-slate-400">
        <p>
          Analyse « {analysis} » de l'atlas, méthode v{run.version}, calculée le {formatLongDate(run.computedAt)}.
        </p>
        {read.length > 0 && (
          <>
            <p className="mt-1">Données publiées lues :</p>
            <ul className="mt-0.5 flex flex-col gap-0.5">
              {read.map((d) => (
                <li key={d.id}>
                  {d.publisher} — {d.name} (
                  <a className="text-sky-400 hover:underline" href={d.licenseUrl} target="_blank" rel="noopener noreferrer">
                    {d.license}
                  </a>
                  )
                </li>
              ))}
            </ul>
          </>
        )}
        {source.limitations && <p className="mt-2 text-slate-300">{source.limitations}</p>}
        <p className="mt-2">
          Résultats calculés automatiquement à partir de sources ouvertes aux couvertures inégales : un repère de lecture, pas
          une donnée officielle. Méthode et limites : analytics/{analysis}/methode.ipynb.
        </p>
      </section>
    </>
  )
}

function GroupSection({
  layer,
  group,
  color,
  current,
  keyColumn,
  name,
  onChoose,
}: {
  layer: Layer
  group: NonNullable<ReturnType<typeof groupSummary>>
  color: string | undefined
  current: string
  keyColumn: string
  name: (code: string) => string
  onChoose: (id: string) => void
}) {
  const typical = group.members.slice(0, 3)
  return (
    <section aria-label="Groupe" className="flex flex-col gap-2 rounded bg-slate-800/60 p-3">
      <h3 className="flex items-center gap-2 text-sm font-medium text-slate-100">
        <span aria-hidden className="inline-block size-3 shrink-0 rounded-sm" style={{ backgroundColor: color }} />
        Groupe {group.value} · {group.label}
      </h3>
      {group.description && <p className="text-xs text-slate-300">{group.description}</p>}
      <p className="text-xs text-slate-400">{group.members.length.toLocaleString('fr-FR')} territoires dans ce groupe.</p>
      <table aria-label="Profil du groupe" className="text-xs">
        <thead>
          <tr className="text-slate-400">
            <th className="text-left font-normal">Profil (médiane)</th>
            <th className="px-1 text-right font-normal">Groupe</th>
            <th className="text-right font-normal">Ensemble</th>
          </tr>
        </thead>
        <tbody>
          {group.profile.map((line) => (
            <tr key={line.attribute.attribute}>
              <th scope="row" className="pr-2 text-left font-normal text-slate-300">
                {line.attribute.label}
              </th>
              <td className="px-1 text-right text-slate-100">{profileValue(line, line.group)}</td>
              <td className="text-right text-slate-400">{profileValue(line, line.all)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <div>
        <h4 className="text-xs text-slate-400">Les plus typiques du groupe</h4>
        <ul aria-label="Territoires typiques" className="flex flex-col">
          {typical.map((r: Row) => {
            const code = String(cell(r, keyColumn))
            return (
              <li key={code}>
                {code === current ? (
                  <span className="text-sm text-slate-100">{name(code)}</span>
                ) : (
                  <button
                    type="button"
                    className="text-left text-sm text-sky-300 hover:underline"
                    onClick={() => onChoose(`${layer.id}:${code}`)}
                  >
                    {name(code)}
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      </div>
    </section>
  )
}

/** A median with the attribute's unit, or a share of "yes" as a percentage. */
function profileValue(line: ProfileLine, value: number | undefined): string {
  if (value === undefined) return '—'
  if (line.share) return `${percent.format(value)} oui`
  return formatValue({ ...line.attribute, kind: 'number' }, value) ?? '—'
}
