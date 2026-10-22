import { useCallback, useEffect, useRef } from 'react'
import { fetchInfrastructure } from '../api/client'
import type { Catalog, DatasetInfo, InfrastructureDetail, Layer, MergedRecord, Territories } from '../api/types'
import { useApi } from '../api/useApi'
import { analyticsFeature } from '../analytics/results'
import { AnalyticsSheet } from './AnalyticsSheet'
import { formatLongDate, formatValue, ordinal } from './format'
import { categoryLabel } from './labels'

/** What the user clicked: one or several features (stacked at one place), and the one opened. */
export interface Selection {
  candidates: { id: string; name: string }[]
  chosen?: string | undefined
  /** Selected with the keyboard: the choices take the focus. */
  viaKeyboard?: boolean
}

interface Props {
  selection: Selection | undefined
  catalog: Catalog | undefined
  territories: Territories | undefined
  /** Datasets with a validated licence, cited by the sheets of analytics layers. */
  datasets: DatasetInfo[]
  onChoose: (id: string | undefined) => void
  onClose: () => void
}

export function DetailsPanel({ selection, catalog, territories, datasets, onChoose, onClose }: Props) {
  const single = selection?.candidates.length === 1 ? selection.candidates[0]?.id : undefined
  const id = selection?.chosen ?? single
  return (
    <aside
      aria-label="Détails"
      // Below lg, the panel only appears (over the map) once something is selected.
      className={`${selection ? 'absolute inset-y-0 right-0 z-20 block shadow-xl' : 'hidden'} w-80 max-w-full shrink-0 overflow-y-auto border-l border-slate-800 bg-slate-900 p-4 lg:static lg:block lg:shadow-none`}
    >
      {selection === undefined ? (
        <p className="text-sm text-slate-400">Sélectionnez un élément sur la carte pour afficher sa fiche.</p>
      ) : id === undefined ? (
        <Choices
          candidates={selection.candidates}
          focus={selection.viaKeyboard === true}
          onChoose={onChoose}
          onClose={onClose}
        />
      ) : (
        <Sheet
          key={id}
          id={id}
          catalog={catalog}
          territories={territories}
          datasets={datasets}
          onChoose={onChoose}
          onClose={onClose}
          {...(single === undefined ? { onBack: () => onChoose(undefined) } : {})}
        />
      )}
    </aside>
  )
}

function CloseButton({ onClose }: { onClose: () => void }) {
  return (
    <button
      type="button"
      onClick={onClose}
      aria-label="Fermer la fiche"
      className="self-end rounded px-2 text-lg leading-none text-slate-400 hover:bg-slate-800 hover:text-slate-100"
    >
      ×
    </button>
  )
}

function Choices({
  candidates,
  focus,
  onChoose,
  onClose,
}: {
  candidates: Selection['candidates']
  focus: boolean
  onChoose: (id: string) => void
  onClose: () => void
}) {
  // Keyboard users land on the first choice (a pointer user keeps the map).
  const first = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (focus) first.current?.focus()
  }, [focus, candidates])
  return (
    <div className="flex flex-col gap-3">
      <CloseButton onClose={onClose} />
      <p className="text-sm text-slate-300">{candidates.length} éléments à cet endroit</p>
      <ul aria-label="Éléments à cet endroit" className="flex flex-col gap-1">
        {candidates.map((c, i) => (
          <li key={c.id}>
            <button
              ref={i === 0 ? first : undefined}
              type="button"
              className="w-full rounded px-2 py-1 text-left text-sm text-sky-300 hover:bg-slate-800"
              onClick={() => onChoose(c.id)}
            >
              {c.name}
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}

function Sheet({
  id,
  catalog,
  territories,
  datasets,
  onChoose,
  onClose,
  onBack,
}: {
  id: string
  catalog: Catalog | undefined
  territories: Territories | undefined
  datasets: DatasetInfo[]
  onChoose: (id: string) => void
  onClose: () => void
  onBack?: () => void
}) {
  // A territory of an analytics layer ("<layer>:<code>"), or an Infrastructure.
  const target = catalog ? analyticsFeature(catalog, id) : undefined
  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center justify-between">
        {onBack ? (
          <button type="button" onClick={onBack} className="text-xs text-sky-400 hover:underline">
            ← Retour à la liste
          </button>
        ) : (
          <span />
        )}
        <CloseButton onClose={onClose} />
      </div>
      {target?.layer.analytics ? (
        <AnalyticsSheet
          layer={target.layer}
          source={target.layer.analytics}
          code={target.code}
          territories={territories}
          datasets={datasets}
          onChoose={onChoose}
        />
      ) : catalog ? (
        <InfrastructureSheet id={id} catalog={catalog} territories={territories} />
      ) : (
        <p role="status" className="text-sm text-slate-400">
          Chargement de la fiche…
        </p>
      )}
    </div>
  )
}

function InfrastructureSheet({ id, catalog, territories }: { id: string; catalog: Catalog; territories: Territories | undefined }) {
  const load = useCallback((signal: AbortSignal) => fetchInfrastructure(id, signal), [id])
  const state = useApi(load, id)
  return (
    <>
      {state.status === 'loading' && (
        <p role="status" className="text-sm text-slate-400">
          Chargement de la fiche…
        </p>
      )}
      {state.status === 'error' && (
        <p role="alert" className="rounded border border-red-900 bg-red-950 p-3 text-sm text-red-200">
          Impossible de charger la fiche.
          <span className="mt-1 block text-xs text-red-300">{state.message}</span>
        </p>
      )}
      {state.status === 'ready' && <SheetContent detail={state.data} catalog={catalog} territories={territories} />}
    </>
  )
}

function SheetContent({
  detail,
  catalog,
  territories,
}: {
  detail: InfrastructureDetail
  catalog: Catalog | undefined
  territories: Territories | undefined
}) {
  const p = detail.properties
  const layer = catalog?.layers.find((l) => l.id === detail.layer)
  const rows = (layer?.attributes ?? [])
    .map((attr) => ({ attr, value: formatValue(attr, p[attr.attribute]) }))
    .filter((r): r is { attr: typeof r.attr; value: string } => r.value !== undefined)
  const departement = territories?.departements.find((d) => d.code === p.departement)
  const region = territories?.regions.find((r) => r.code === p.region)
  const rankLabel = detail.context
    ? layer?.attributes?.find((a) => a.attribute === detail.context?.attribute)?.label
    : undefined

  return (
    <>
      <header>
        <h2 className="text-lg font-semibold text-slate-100">{p.name}</h2>
        {catalog && <p className="text-sm text-slate-400">{categoryLabel(catalog, layer, p.subcategory)}</p>}
        {(departement || region) && (
          <p className="text-sm text-slate-400">
            {[departement && `${departement.nom} (${departement.code})`, region?.nom].filter(Boolean).join(', ')}
          </p>
        )}
      </header>

      {rows.length > 0 && (
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
          {rows.map(({ attr, value }) => (
            <div key={attr.attribute} className="contents">
              <dt className="text-slate-400">{attr.label}</dt>
              <dd className="text-slate-100">{value}</dd>
            </div>
          ))}
        </dl>
      )}

      {detail.context && (
        <p className="rounded bg-slate-800 p-2 text-sm text-slate-300">
          {rankLabel ?? detail.context.attribute} : {ordinal(detail.context.rank)} sur{' '}
          {detail.context.of.toLocaleString('fr-FR')} en {detail.context.scope}
        </p>
      )}

      {layer?.geometryPrecision ? (
        <p className="text-xs text-slate-400">
          Position généralisée à environ {formatPrecision(layer.geometryPrecision)}.
        </p>
      ) : null}

      {detail.merged && detail.merged.length > 0 && <OtherSources layer={layer} records={detail.merged} />}

      <section aria-label="Source" className="border-t border-slate-800 pt-3 text-xs text-slate-400">
        <p>
          Source : {detail.dataset.publisher} — {detail.dataset.name}
        </p>
        <p className="mt-1">
          Licence :{' '}
          <a className="text-sky-400 hover:underline" href={detail.dataset.licenseUrl} target="_blank" rel="noopener noreferrer">
            {detail.dataset.license}
          </a>
        </p>
        {detail.dataset.updatedAt && <p className="mt-1">Mis à jour le {formatLongDate(detail.dataset.updatedAt)}</p>}
        <a
          className="mt-2 inline-block text-sky-400 hover:underline"
          href={detail.dataset.sourceUrl}
          target="_blank"
          rel="noopener noreferrer"
        >
          Voir la source officielle
        </a>
      </section>
    </>
  )
}

/** Records of other datasets merged into this object, by dataset, with their source. */
function OtherSources({ layer, records }: { layer: Layer | undefined; records: MergedRecord[] }) {
  const sizeBy = layer?.style?.sizeBy
  const sizeAttr = sizeBy && layer?.attributes?.find((a) => a.attribute === sizeBy.attribute)
  const byDataset = new Map<string, { dataset: MergedRecord['dataset']; records: MergedRecord[] }>()
  for (const r of records) {
    const group = byDataset.get(r.dataset.id) ?? { dataset: r.dataset, records: [] }
    group.records.push(r)
    byDataset.set(r.dataset.id, group)
  }
  return (
    <section aria-label="Autres sources" className="border-t border-slate-800 pt-3 text-xs text-slate-400">
      {[...byDataset.values()].map(({ dataset, records: group }) => {
        return (
          <div key={dataset.id} className="mb-2">
            <h3 className="mb-1 font-medium text-slate-300">
              Également décrit par {dataset.publisher}
              {group.length > 1 ? ` (${group.length} enregistrements)` : ''}
            </h3>
            <ul className="flex flex-col gap-0.5">
              {group.map((r) => {
                const size = sizeAttr && formatValue(sizeAttr, r.properties[sizeAttr.attribute])
                return (
                  <li key={r.id}>
                    {r.name}
                    {size && <span className="text-slate-500"> — {size}</span>}
                  </li>
                )
              })}
            </ul>
            <p className="mt-1">
              Licence :{' '}
              <a className="text-sky-400 hover:underline" href={dataset.licenseUrl} target="_blank" rel="noopener noreferrer">
                {dataset.license}
              </a>
            </p>
          </div>
        )
      })}
    </section>
  )
}

/** A grid step in degrees as a rough distance (1° of latitude ≈ 111 km). */
function formatPrecision(degrees: number): string {
  const km = degrees * 111
  return km >= 1 ? `${Math.round(km)} km` : `${Math.round(km * 10) * 100} m`
}
