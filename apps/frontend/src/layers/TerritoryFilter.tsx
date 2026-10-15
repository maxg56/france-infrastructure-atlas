import type { Territory } from '../api/types'
import type { TerritoriesState } from './useTerritories'

export interface TerritorySelection {
  region?: string
  departement?: string
}

interface Props {
  state: TerritoriesState
  value: TerritorySelection
  /** Called with the new selection and the territory to zoom to (none = all of France). */
  onChange: (value: TerritorySelection, focus: Territory | undefined) => void
}

const selectClass =
  'w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-sm text-slate-200 disabled:opacity-50'

export function TerritoryFilter({ state, value, onChange }: Props) {
  if (state.status === 'error') {
    return (
      <p role="alert" className="text-xs text-red-300">
        Territoires indisponibles : {state.message}
      </p>
    )
  }
  const territories = state.status === 'ready' ? state.territories : { regions: [], departements: [] }
  const departements = territories.departements.filter((d) => d.region === value.region)

  return (
    <fieldset className="flex flex-col gap-2" disabled={state.status === 'loading'}>
      <legend className="mb-1 text-sm font-semibold tracking-wide text-slate-400 uppercase">Territoire</legend>
      <label className="flex flex-col gap-1 text-xs text-slate-400">
        Région
        <select
          className={selectClass}
          value={value.region ?? ''}
          onChange={(e) => {
            const region = territories.regions.find((r) => r.code === e.target.value)
            onChange(region ? { region: region.code } : {}, region)
          }}
        >
          <option value="">Toute la France</option>
          {territories.regions.map((r) => (
            <option key={r.code} value={r.code}>
              {r.nom}
            </option>
          ))}
        </select>
      </label>
      <label className="flex flex-col gap-1 text-xs text-slate-400">
        Département
        <select
          className={selectClass}
          value={value.departement ?? ''}
          disabled={!value.region}
          onChange={(e) => {
            const dep = departements.find((d) => d.code === e.target.value)
            const region = territories.regions.find((r) => r.code === value.region)
            onChange(
              { ...(value.region ? { region: value.region } : {}), ...(dep ? { departement: dep.code } : {}) },
              dep ?? region,
            )
          }}
        >
          <option value="">Tous les départements</option>
          {departements.map((d) => (
            <option key={d.code} value={d.code}>
              {d.nom}
            </option>
          ))}
        </select>
      </label>
    </fieldset>
  )
}
