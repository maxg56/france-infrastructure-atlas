import { describe, expect, it } from 'vitest'
import { formatDate, formatValue, ordinal } from './format'

describe('formatDate', () => {
  it('keeps the precision of the source', () => {
    expect(formatDate('1984')).toBe('1984')
    expect(formatDate('1984-04')).toBe('avril 1984')
    expect(formatDate('1984-04-02')).toBe('2 avril 1984')
  })

  it('shows unparsed values as they are', () => {
    expect(formatDate('02/04/1984')).toBe('02/04/1984')
  })
})

describe('formatValue', () => {
  it('shows yes/no values as words', () => {
    expect(formatValue({ attribute: 'port', label: 'Port', kind: 'text' }, true)).toBe('Oui')
    expect(formatValue({ attribute: 'port', label: 'Port', kind: 'text' }, false)).toBe('Non')
  })

  it('formats numbers in French with their unit', () => {
    expect(formatValue({ attribute: 'p', label: 'P', kind: 'number', unit: 'MW' }, 1234.5)).toBe('1\u202f234,5 MW')
  })

  it('formats year-only dates without inventing a day', () => {
    expect(formatValue({ attribute: 'd', label: 'D', kind: 'date' }, 1984)).toBe('1984')
  })

  it('has nothing to show for empty values', () => {
    expect(formatValue({ attribute: 't', label: 'T', kind: 'text' }, '')).toBeUndefined()
  })
})

describe('ordinal', () => {
  it('uses French ordinals', () => {
    expect(ordinal(1)).toBe('1er')
    expect(ordinal(3)).toBe('3e')
  })
})
