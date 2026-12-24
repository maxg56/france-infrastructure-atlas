import { describe, expect, it } from 'vitest'
import { formatIndicatorValue, formatPeriod, pdfText, withGaps } from './format'

describe('indicator formatting', () => {
  it('words the period with the precision it has', () => {
    expect(formatPeriod('2026-10-15')).toBe('État au 15/10/2026')
    expect(formatPeriod('2023')).toBe('Année 2023')
    expect(formatPeriod('2010/2023')).toBe('2010 – 2023')
    expect(formatPeriod('2024-01/2024-06')).toBe('janvier 2024 – juin 2024')
  })

  it('formats values in French, with large values rounded', () => {
    expect(formatIndicatorValue(61370).replace(/\s/g, ' ')).toBe('61 370')
    expect(formatIndicatorValue(12.345)).toBe('12,3')
    expect(formatIndicatorValue(0.5)).toBe('0,5')
  })
})

describe('yearly series', () => {
  it('shows a missing year as a gap, never an interpolated value', () => {
    expect(
      withGaps([
        { period: '2019', value: 1 },
        { period: '2021', value: 3 },
      ]),
    ).toEqual([
      { period: '2019', value: 1 },
      { period: '2020', value: null },
      { period: '2021', value: 3 },
    ])
  })

  it('leaves non-yearly periods as they are', () => {
    const monthly = [{ period: '2024-01', value: 1 }, { period: '2024-03', value: 2 }]
    expect(withGaps(monthly)).toEqual(monthly)
  })
})

describe('text of the PDF summary', () => {
  it('keeps to the characters of the standard PDF fonts', () => {
    expect(pdfText('Installations de production (≥ 1 MW) : 32\u202f973 MW')).toBe('Installations de production (au moins 1 MW) : 32 973 MW')
  })
})
