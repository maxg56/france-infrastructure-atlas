import { useEffect, useRef, useState } from 'react'
import type { Layer, LayerFilter } from '../api/types'
import { type FilterValue, isNeutral, isValidRange, type LayerFilterValues } from './filters'

interface Props {
  layer: Layer
  values: LayerFilterValues
  onChange: (values: LayerFilterValues) => void
}

/** The filter controls a layer declares in the catalog. */
export function LayerFilters({ layer, values, onChange }: Props) {
  if (layer.filters.length === 0) return null
  const set = (attribute: string, value: FilterValue) => onChange({ ...values, [attribute]: value })

  return (
    <div className="mt-2 flex flex-col gap-3 pl-6">
      {layer.filters.map((decl) => (
        <FilterControl key={decl.attribute} decl={decl} value={values[decl.attribute]} onChange={(v) => set(decl.attribute, v)} />
      ))}
      {!isNeutral(layer, values) && (
        <button
          type="button"
          className="self-start text-xs text-sky-400 underline-offset-2 hover:underline"
          onClick={() => onChange({})}
        >
          Réinitialiser les filtres
        </button>
      )}
    </div>
  )
}

function FilterControl({
  decl,
  value,
  onChange,
}: {
  decl: LayerFilter
  value: FilterValue | undefined
  onChange: (v: FilterValue) => void
}) {
  switch (decl.kind) {
    case 'enum': {
      const selected = value?.kind === 'enum' ? value.values : []
      return (
        <fieldset>
          <legend className="mb-1 text-xs text-slate-400">{decl.label}</legend>
          <div className="flex flex-col gap-0.5">
            {decl.values?.map((v) => (
              <label key={v.value} className="flex items-center gap-2 text-xs text-slate-300">
                <input
                  type="checkbox"
                  className="accent-sky-500"
                  checked={selected.includes(v.value)}
                  onChange={(e) =>
                    onChange({
                      kind: 'enum',
                      // Keep the catalog order so the request is stable.
                      values: (decl.values ?? [])
                        .map((d) => d.value)
                        .filter((x) => (x === v.value ? e.target.checked : selected.includes(x))),
                    })
                  }
                />
                {v.label}
              </label>
            ))}
          </div>
        </fieldset>
      )
    }
    case 'range': {
      const range = value?.kind === 'range' ? value : { kind: 'range' as const }
      const unit = decl.unit ? ` (${decl.unit})` : ''
      return (
        <fieldset>
          <legend className="mb-1 text-xs text-slate-400">
            {decl.label}
            {unit}
          </legend>
          <div className="flex gap-2">
            <NumberInput
              label={`${decl.label} minimum${unit}`}
              placeholder="min"
              value={range.min}
              onCommit={(min) => onChange(withBound(range, 'min', min))}
            />
            <NumberInput
              label={`${decl.label} maximum${unit}`}
              placeholder="max"
              value={range.max}
              onCommit={(max) => onChange(withBound(range, 'max', max))}
            />
          </div>
          {!isValidRange(range) && (
            <p role="alert" className="mt-1 text-xs text-amber-300">
              Le minimum dépasse le maximum : filtre ignoré.
            </p>
          )}
        </fieldset>
      )
    }
    case 'boolean': {
      const current = value?.kind === 'boolean' ? value.value : undefined
      return (
        <label className="flex flex-col gap-1 text-xs text-slate-400">
          {decl.label}
          <select
            className="rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-slate-200"
            value={current === undefined ? '' : String(current)}
            onChange={(e) =>
              onChange(e.target.value === '' ? { kind: 'boolean' } : { kind: 'boolean', value: e.target.value === 'true' })
            }
          >
            <option value="">Tous</option>
            <option value="true">Oui</option>
            <option value="false">Non</option>
          </select>
        </label>
      )
    }
  }
}

/** The range with one bound set, or removed when v is undefined. */
function withBound(range: { min?: number; max?: number }, key: 'min' | 'max', v: number | undefined): FilterValue {
  const next: { kind: 'range'; min?: number; max?: number } = { kind: 'range' }
  const other = key === 'min' ? 'max' : 'min'
  if (range[other] !== undefined) next[other] = range[other]
  if (v !== undefined) next[key] = v
  return next
}

/** A number field that commits after a short pause in typing. */
function NumberInput({
  label,
  placeholder,
  value,
  onCommit,
}: {
  label: string
  placeholder: string
  value: number | undefined
  onCommit: (v: number | undefined) => void
}) {
  const [text, setText] = useState(value === undefined ? '' : String(value))
  // Follow external changes (reset), adjusting state during render.
  const [shown, setShown] = useState(value)
  if (shown !== value) {
    setShown(value)
    setText(value === undefined ? '' : String(value))
  }

  // The parent passes a new callback on every render: read it through a ref so
  // re-renders (e.g. layer status updates) don't restart the debounce.
  const commit = useRef(onCommit)
  useEffect(() => {
    commit.current = onCommit
  })

  useEffect(() => {
    const parsed = text.trim() === '' ? undefined : Number(text)
    if (parsed !== undefined && !Number.isFinite(parsed)) return
    if (parsed === value) return
    const timer = setTimeout(() => commit.current(parsed), 400)
    return () => clearTimeout(timer)
  }, [text, value])

  return (
    <input
      type="number"
      aria-label={label}
      placeholder={placeholder}
      min={0}
      className="w-20 rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-slate-200"
      value={text}
      onChange={(e) => setText(e.target.value)}
    />
  )
}
