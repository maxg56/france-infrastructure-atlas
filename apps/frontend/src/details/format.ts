import type { DisplayAttribute } from '../api/types'

const numberFormat = new Intl.NumberFormat('fr-FR', { maximumFractionDigits: 2 })
const longDate = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'long', timeZone: 'Europe/Paris' })
const shortDate = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'short', timeZone: 'Europe/Paris' })

/** Formats an attribute value for display, or undefined when there is none. */
export function formatValue(attr: DisplayAttribute, value: unknown): string | undefined {
  if (value === undefined || value === null || value === '') return undefined
  const unit = attr.unit ? ` ${attr.unit}` : ''
  switch (attr.kind) {
    case 'number':
      return typeof value === 'number' ? numberFormat.format(value) + unit : `${String(value)}${unit}`
    case 'date':
      return formatDate(String(value))
    case 'text':
      // Yes/no attributes (an analysis's presence columns) read as words.
      if (typeof value === 'boolean') return value ? 'Oui' : 'Non'
      return String(value) + unit
  }
}

const monthYear = new Intl.DateTimeFormat('fr-FR', { month: 'long', year: 'numeric', timeZone: 'UTC' })

/** Shows a date with the precision it has: "1984", "avril 1984" or "2 avril 1984". */
export function formatDate(s: string): string {
  if (/^\d{4}$/.test(s)) return s
  const month = /^(\d{4})-(\d{2})$/.exec(s)
  if (month) return monthYear.format(new Date(Date.UTC(Number(month[1]), Number(month[2]) - 1, 1)))
  const day = /^(\d{4})-(\d{2})-(\d{2})/.exec(s)
  if (day) return longDate.format(new Date(Date.UTC(Number(day[1]), Number(day[2]) - 1, Number(day[3]), 12)))
  return s
}

export const formatLongDate = (iso: string) => longDate.format(new Date(iso))
export const formatShortDate = (iso: string) => shortDate.format(new Date(iso))

/** "1er", "2e", "3e"… */
export const ordinal = (n: number) => (n === 1 ? '1er' : `${n}e`)
