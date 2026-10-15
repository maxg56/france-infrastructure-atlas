import type { ExpressionSpecification } from 'maplibre-gl'
import type { Layer } from '../api/types'

/** The value chosen for one filter. An empty enum or an unbounded range is neutral. */
export type FilterValue =
  | { kind: 'enum'; values: string[] }
  | { kind: 'range'; min?: number; max?: number }
  | { kind: 'boolean'; value?: boolean }

/** Filter values of one layer, by attribute. */
export type LayerFilterValues = Readonly<Record<string, FilterValue>>

/** The values that actually restrict the layer, checked against the catalog. */
function* effective(layer: Layer, values: LayerFilterValues) {
  for (const decl of layer.filters) {
    const v = values[decl.attribute]
    if (!v || v.kind !== decl.kind) continue
    if (v.kind === 'enum' && v.values.length > 0) yield { attribute: decl.attribute, v }
    if (v.kind === 'range' && (v.min !== undefined || v.max !== undefined) && isValidRange(v))
      yield { attribute: decl.attribute, v }
    if (v.kind === 'boolean' && v.value !== undefined) yield { attribute: decl.attribute, v }
  }
}

/** A range whose minimum exceeds its maximum restricts nothing (and is flagged in the UI). */
export function isValidRange(v: { min?: number; max?: number }): boolean {
  return v.min === undefined || v.max === undefined || v.min <= v.max
}

export function isNeutral(layer: Layer, values: LayerFilterValues): boolean {
  return effective(layer, values).next().done === true
}

/** The attr.* query parameters of the API. */
export function toQueryParams(layer: Layer, values: LayerFilterValues): Record<string, string> {
  const params: Record<string, string> = {}
  for (const { attribute, v } of effective(layer, values)) {
    if (v.kind === 'enum') params[`attr.${attribute}`] = v.values.join(',')
    if (v.kind === 'range') {
      if (v.min !== undefined) params[`attr.${attribute}.min`] = String(v.min)
      if (v.max !== undefined) params[`attr.${attribute}.max`] = String(v.max)
    }
    if (v.kind === 'boolean' && v.value !== undefined) params[`attr.${attribute}`] = String(v.value)
  }
  return params
}

/**
 * The same restriction as a MapLibre expression on feature properties, so the
 * map reflects a filter change at once, before the reload completes. As in the
 * API, only actual numbers match a range: a missing value, null or a numeric
 * string never does.
 */
export function toMapLibreFilter(layer: Layer, values: LayerFilterValues): ExpressionSpecification | null {
  const clauses: ExpressionSpecification[] = []
  for (const { attribute, v } of effective(layer, values)) {
    const get: ExpressionSpecification = ['get', attribute]
    if (v.kind === 'enum') clauses.push(['in', get, ['literal', v.values]])
    if (v.kind === 'range') {
      clauses.push(['==', ['typeof', get], 'number'])
      if (v.min !== undefined) clauses.push(['>=', ['to-number', get], v.min])
      if (v.max !== undefined) clauses.push(['<=', ['to-number', get], v.max])
    }
    if (v.kind === 'boolean' && v.value !== undefined) clauses.push(['==', get, v.value])
  }
  return clauses.length === 0 ? null : ['all', ...clauses]
}
