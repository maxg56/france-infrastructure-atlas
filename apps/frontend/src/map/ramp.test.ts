import { describe, expect, it } from 'vitest'
import type { ColorRamp, Layer } from '../api/types'
import { rampColor, rampExpression, rampGradient, rampStepExpression, rampStops } from './ramp'

const distance: ColorRamp = {
  attribute: 'distance_km',
  kind: 'continuous',
  stops: [
    { value: 0, color: '#ffffff' },
    { value: 10, color: '#000000' },
    { value: 30, color: '#ff0000' },
  ],
  noDataColor: '#94a3b8',
}

const residual: ColorRamp = {
  attribute: 'residu',
  kind: 'diverging',
  center: 0,
  stops: [
    { value: -2, color: '#2166ac' },
    { value: 0, color: '#f7f7f7' },
    { value: 2, color: '#b2182b' },
  ],
  noDataColor: '#cccccc',
}

const layer = (ramp: ColorRamp, unit?: string): Layer => ({
  id: 'l',
  family: 'f',
  label: 'Couche',
  geometryType: 'polygon',
  renderMode: 'tiles',
  minZoom: 0,
  maxZoom: 24,
  datasets: [],
  exportAllowed: false,
  filters: [{ attribute: ramp.attribute, label: 'Valeur', kind: 'range', ...(unit ? { unit } : {}) }],
  style: { colorRamp: ramp },
})

describe('rampColor', () => {
  it('interpolates channel by channel between the stops around the value', () => {
    expect(rampColor(distance, 0)).toBe('#ffffff')
    expect(rampColor(distance, 5)).toBe('#808080')
    expect(rampColor(distance, 10)).toBe('#000000')
    // A quarter of the way from black to red.
    expect(rampColor(distance, 15)).toBe('#400000')
  })

  it('takes the colour of the first or last stop beyond them', () => {
    expect(rampColor(distance, -3)).toBe('#ffffff')
    expect(rampColor(distance, 1000)).toBe('#ff0000')
  })

  it('gives the no-data colour to anything but a finite number', () => {
    for (const v of [undefined, null, '5', Number.NaN, Number.POSITIVE_INFINITY]) expect(rampColor(distance, v)).toBe('#94a3b8')
  })

  it('is neutral at the center of a diverging ramp', () => {
    expect(rampColor(residual, 0)).toBe('#f7f7f7')
    expect(rampColor(residual, -1)).toBe('#8cafd2')
    expect(rampColor(residual, 1)).toBe('#d58891')
  })
})

describe('map expressions', () => {
  it('interpolates numbers linearly and colours the others as missing', () => {
    expect(rampExpression(distance)).toEqual([
      'case',
      ['==', ['typeof', ['get', 'distance_km']], 'number'],
      ['interpolate', ['linear'], ['get', 'distance_km'], 0, '#ffffff', 10, '#000000', 30, '#ff0000'],
      '#94a3b8',
    ])
  })

  it('steps halfway between stops for what cannot be interpolated', () => {
    expect(rampStepExpression(distance, (c) => `icône ${c}`)).toEqual([
      'case',
      ['==', ['typeof', ['get', 'distance_km']], 'number'],
      ['step', ['get', 'distance_km'], 'icône #ffffff', 5, 'icône #000000', 20, 'icône #ff0000'],
      'icône #94a3b8',
    ])
  })
})

describe('legend', () => {
  it('labels the stops with the unit of the filter, the ends as bounds, then missing values', () => {
    expect(rampStops(layer(distance, 'km'), distance)).toEqual([
      { color: '#ffffff', label: '≤ 0 km', position: 0 },
      { color: '#000000', label: '10 km', position: 1 / 3 },
      { color: '#ff0000', label: '≥ 30 km', position: 1 },
      { color: '#94a3b8', label: 'Sans valeur' },
    ])
  })

  it('marks the center of a diverging ramp', () => {
    expect(rampStops(layer(residual), residual).map((s) => s.label)).toEqual(['≤ -2', '0 (neutre)', '≥ 2', 'Sans valeur'])
  })

  it('places the stops of the gradient by value', () => {
    expect(rampGradient(layer(distance), distance)).toBe('linear-gradient(to right, #ffffff 0%, #000000 33.3%, #ff0000 100%)')
  })
})
