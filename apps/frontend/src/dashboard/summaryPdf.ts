import type { Catalog, Indicator, Series, StatSource } from '../api/types'
import { formatIndicatorValue, formatPeriod, withGaps } from './format'

export interface Summary {
  territory: string
  indicators: Indicator[]
  series: Series[]
  families: Catalog['families']
}

// The standard PDF fonts only know Windows-1252: French number grouping uses
// narrow no-break spaces, written as plain spaces.
const pdfText = (s: string) => s.replace(/[\u202f\u00a0]/g, ' ')
const value = (v: number, unit: string) => pdfText(`${formatIndicatorValue(v)} ${unit}`)

/** "Auvergne-Rhône-Alpes" → "auvergne-rhone-alpes". */
export function slug(s: string): string {
  return s
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '')
}

/**
 * The printable summary of a territory: its KPIs with unit, period and
 * limits, bar charts of their breakdowns, its series, and its sources and
 * licences. jsPDF is loaded on demand.
 */
export async function summaryPdf(s: Summary): Promise<Blob> {
  const { jsPDF } = await import('jspdf')
  const doc = new jsPDF({ unit: 'mm', format: 'a4' })
  const left = 15
  const width = 180
  let y = 18
  const room = (h: number) => {
    if (y + h > 282) {
      doc.addPage()
      y = 18
    }
  }
  const write = (text: string, size: number, color = '#0f172a', style: 'normal' | 'bold' = 'normal') => {
    doc.setFont('helvetica', style).setFontSize(size).setTextColor(color)
    const lines = doc.splitTextToSize(pdfText(text), width) as string[]
    room(lines.length * size * 0.45)
    doc.text(lines, left, y)
    y += lines.length * size * 0.45 + 1.5
  }

  write('France Infrastructure Atlas', 10, '#64748b')
  write(`Synthèse : ${s.territory}`, 18, '#0f172a', 'bold')
  write(`Document généré le ${new Date().toLocaleDateString('fr-FR')}`, 9, '#64748b')
  y += 3

  for (const family of s.families) {
    const indicators = s.indicators.filter((i) => i.family === family.id)
    if (indicators.length === 0) continue
    room(14)
    doc.setFillColor(family.color).circle(left + 1.5, y - 1.5, 1.5, 'F')
    doc.setFont('helvetica', 'bold').setFontSize(13).setTextColor('#0f172a').text(pdfText(family.label), left + 5, y)
    y += 7
    for (const i of indicators) {
      write(`${i.label} : ${value(i.value, i.unit)}`, 11, '#0f172a', 'bold')
      write(`${formatPeriod(i.period)} · ${i.limitations}`, 8, '#475569')
      const parts = (i.breakdown ?? []).filter((p) => p.value > 0)
      if (parts.length > 1) bars(parts, i.unit, family.color)
      y += 2
    }
  }

  if (s.series.length > 0) {
    room(12)
    write('Évolution', 13, '#0f172a', 'bold')
    for (const sr of s.series) {
      const last = sr.points.at(-1)
      write(`${sr.label} (${sr.unit}) : ${formatPeriod(sr.period)}`, 11, '#0f172a', 'bold')
      if (last) write(`Dernière valeur publiée (${last.period}) : ${value(last.value, sr.unit)}`, 9)
      write(sr.limitations, 8, '#475569')
      if (sr.points.length > 1) curve(sr, s.families.find((f) => f.id === sr.family)?.color ?? '#475569')
      y += 2
    }
  }

  const sources = new Map<string, StatSource>()
  for (const x of [...s.indicators, ...s.series]) for (const src of x.sources) sources.set(src.id, src)
  room(14)
  y += 2
  write('Sources et licences', 13, '#0f172a', 'bold')
  for (const src of sources.values()) {
    write(`${src.publisher} — ${src.name}`, 9, '#0f172a')
    write(`Licence : ${src.license} (${src.licenseUrl}) · ${src.sourceUrl}`, 8, '#475569')
  }
  return doc.output('blob')

  /** The series as a line, years on the x axis; a missing year is a gap. */
  function curve(sr: Series, color: string) {
    const h = 30
    room(h + 8)
    const points = withGaps(sr.points)
    const values = points.flatMap((p) => (p.value === null ? [] : [p.value]))
    const max = Math.max(...values)
    const x = (i: number) => left + 2 + (i / Math.max(1, points.length - 1)) * (width - 30)
    const yOf = (v: number) => y + h - (v / max) * h
    doc.setDrawColor('#cbd5e1').setLineWidth(0.2).line(left + 2, y + h, left + width - 28, y + h)
    doc.setDrawColor(color).setLineWidth(0.6)
    points.forEach((p, i) => {
      const prev = points[i - 1]
      if (prev && prev.value !== null && p.value !== null) doc.line(x(i - 1), yOf(prev.value), x(i), yOf(p.value))
    })
    doc.setFont('helvetica', 'normal').setFontSize(7).setTextColor('#475569')
    doc.text(points[0]?.period ?? '', left + 2, y + h + 4)
    doc.text(points.at(-1)?.period ?? '', x(points.length - 1), y + h + 4, { align: 'right' })
    doc.text(value(max, sr.unit), left + width - 26, y + 2)
    y += h + 7
  }

  /** A horizontal bar chart of a breakdown. */
  function bars(parts: { label: string; value: number }[], unit: string, color: string) {
    const max = Math.max(...parts.map((p) => p.value))
    const labelWidth = 45
    const barWidth = width - labelWidth - 35
    for (const p of parts) {
      room(5)
      doc.setFont('helvetica', 'normal').setFontSize(8).setTextColor('#334155')
      doc.text(pdfText(p.label), left + 2, y)
      doc.setFillColor(color).rect(left + labelWidth, y - 2.6, Math.max(0.5, (p.value / max) * barWidth), 3, 'F')
      doc.text(value(p.value, unit), left + labelWidth + barWidth + 2, y)
      y += 4.5
    }
  }
}
