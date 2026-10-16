import { describe, expect, it } from 'vitest'
import { formatIndicatorValue, formatPeriod } from './format'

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
