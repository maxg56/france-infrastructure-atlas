// Reading the results of an analysis for an analytics layer's sheet.
import type { Catalog, DisplayAttribute, Layer } from '../api/types'

/** A row of GET /api/v1/analytics/{analysis}. */
export type Row = Record<string, unknown>

/** The key of a table column in the API's rows: camelCase, as the API renames them. */
export function columnKey(column: string): string {
  return column
    .split('_')
    .map((part, i) => (i === 0 ? part : part.charAt(0).toUpperCase() + part.slice(1)))
    .join('')
}

/** The value of a catalog column (snake_case) in a row. */
export const cell = (row: Row, column: string): unknown => row[columnKey(column)]

/** The analytics layer and row key (territory code or key) a feature id ("<layer>:<key>") designates, if any. */
export function analyticsFeature(catalog: Catalog, id: string): { layer: Layer; code: string } | undefined {
  for (const layer of catalog.layers) {
    if (layer.analytics && id.startsWith(`${layer.id}:`)) return { layer, code: id.slice(layer.id.length + 1) }
  }
  return undefined
}

/** The column identifying a row of an analytics layer: its key, or its territory code. */
export function keyColumn(layer: Layer): string | undefined {
  const a = layer.analytics
  return a?.geometry ? a.key : a?.territory
}

/** The row of a feature, by its key (or territory code). */
export function featureRow(layer: Layer, rows: Row[], code: string): Row | undefined {
  const key = keyColumn(layer)
  return key ? rows.find((r) => String(cell(r, key)) === code) : undefined
}

function median(values: number[]): number | undefined {
  const sorted = [...values].sort((a, b) => a - b)
  // The middle value, or the mean of the two middle ones.
  const low = sorted[Math.floor((sorted.length - 1) / 2)]
  const high = sorted[Math.floor(sorted.length / 2)]
  return low === undefined || high === undefined ? undefined : (low + high) / 2
}

/**
 * Summary of one attribute over rows: the median of its numbers, or for
 * yes/no values the share of "yes"; undefined when no row has a value.
 */
function summarize(rows: Row[], column: string): { value: number; share: boolean } | undefined {
  const values = rows.map((r) => cell(r, column))
  const flags = values.filter((v): v is boolean => typeof v === 'boolean')
  if (flags.length > 0) return { value: flags.filter(Boolean).length / flags.length, share: true }
  const m = median(values.filter((v): v is number => typeof v === 'number'))
  return m === undefined ? undefined : { value: m, share: false }
}

export interface ProfileLine {
  attribute: DisplayAttribute
  /** Median (or share of "yes", from 0 to 1) in the group and in all rows. */
  group: number | undefined
  all: number | undefined
  share: boolean
}

export interface GroupSummary {
  value: string
  label: string
  description: string | undefined
  /** Rows of the group, most typical first (by the rank column, else by key). */
  members: Row[]
  /** One line per attribute of the layer's sheet, in catalog order. */
  profile: ProfileLine[]
}

/** The group of a typology layer with this value: its members and its profile against all rows. */
export function groupSummary(layer: Layer, rows: Row[], value: string): GroupSummary | undefined {
  const groups = layer.analytics?.groups
  const key = keyColumn(layer)
  if (!groups || !key) return undefined
  const rank = (r: Row) => {
    const v = groups.rank ? cell(r, groups.rank) : undefined
    return typeof v === 'number' ? v : Infinity
  }
  const members = rows
    .filter((r) => cell(r, groups.attribute) === value)
    .sort((a, b) => rank(a) - rank(b) || String(cell(a, key)).localeCompare(String(cell(b, key))))
  const first = members[0]
  if (!first) return undefined
  const description = groups.description ? cell(first, groups.description) : undefined
  return {
    value,
    label: String(cell(first, groups.label) ?? value),
    description: typeof description === 'string' ? description : undefined,
    members,
    profile: (layer.attributes ?? []).map((attribute) => {
      const inGroup = summarize(members, attribute.attribute)
      const overall = summarize(rows, attribute.attribute)
      return { attribute, group: inGroup?.value, all: overall?.value, share: (inGroup ?? overall)?.share ?? false }
    }),
  }
}
