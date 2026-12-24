const shortDate = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'short', timeZone: 'UTC' })
const monthYear = new Intl.DateTimeFormat('fr-FR', { month: 'long', year: 'numeric', timeZone: 'UTC' })

function formatPoint(s: string): string {
  const day = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s)
  if (day) return shortDate.format(new Date(Date.UTC(Number(day[1]), Number(day[2]) - 1, Number(day[3]))))
  const month = /^(\d{4})-(\d{2})$/.exec(s)
  if (month) return monthYear.format(new Date(Date.UTC(Number(month[1]), Number(month[2]) - 1, 1)))
  return s
}

/**
 * The reference period of an indicator (ISO 8601): a date is the state of
 * the data on that day, a year a yearly figure, "a/b" an interval.
 */
export function formatPeriod(period: string): string {
  const [start, end] = period.split('/')
  if (start !== undefined && end !== undefined) return `${formatPoint(start)} – ${formatPoint(end)}`
  if (/^\d{4}$/.test(period)) return `Année ${period}`
  if (/^\d{4}-\d{2}-\d{2}$/.test(period)) return `État au ${formatPoint(period)}`
  return formatPoint(period)
}

const large = new Intl.NumberFormat('fr-FR', { maximumFractionDigits: 0 })
const small = new Intl.NumberFormat('fr-FR', { maximumSignificantDigits: 3 })

/** A figure in French: whole above 100, three significant digits below. */
export function formatIndicatorValue(value: number): string {
  return Math.abs(value) >= 100 ? large.format(value) : small.format(value)
}

/** Yearly points with every missing year in between as null: a gap in the chart. */
export function withGaps<P extends { period: string; value: number }>(points: P[]): { period: string; value: number | null }[] {
  if (!points.every((p) => /^\d{4}$/.test(p.period))) return points
  const out: { period: string; value: number | null }[] = []
  for (const p of points) {
    const last = out.at(-1)
    for (let year = last ? Number(last.period) + 1 : Number(p.period); year < Number(p.period); year++) {
      out.push({ period: String(year), value: null })
    }
    out.push({ period: p.period, value: p.value })
  }
  return out
}

/**
 * Text for the standard PDF fonts, which only know Windows-1252: narrow
 * no-break spaces (French number grouping) become plain ones, « ≥ » words.
 */
export function pdfText(s: string): string {
  return s.replace(/[\u202f\u00a0]/g, ' ').replace(/≥ ?/g, 'au moins ')
}
