import { describe, expect, it } from 'vitest'
import goIcons from '../../../../internal/catalog/icons.go?raw'
import type { Layer } from '../api/types'
import { ICONS } from './icons/drawings'
import { featureSwatch, iconColor, iconOfImage, layerSwatch, pointSymbol, valueSwatches } from './symbol'

const ORANGE = '#f5a524'
const filiere = {
  attribute: 'subcategory',
  label: 'Filière',
  kind: 'enum',
  values: [
    { value: 'nucleaire', label: 'Nucléaire' },
    { value: 'eolien', label: 'Éolien' },
    { value: 'geothermie', label: 'Géothermie' },
  ],
} as const

const plants: Layer = {
  id: 'production',
  family: 'production',
  label: 'Production',
  geometryType: 'point',
  renderMode: 'features',
  minZoom: 6,
  maxZoom: 24,
  datasets: [],
  exportAllowed: true,
  filters: [{ ...filiere, values: [...filiere.values] }],
  style: {
    sizeBy: { attribute: 'puissance_mw', max: 1600 },
    icon: 'centrale',
    iconBy: {
      attribute: 'subcategory',
      icons: [
        { value: 'nucleaire', icon: 'nucleaire' },
        { value: 'eolien', icon: 'eolien' },
      ],
    },
  },
}

const stations: Layer = {
  ...plants,
  id: 'gares',
  family: 'ferroviaire',
  label: 'Gares',
  filters: [
    {
      attribute: 'subcategory',
      label: 'Catégorie',
      kind: 'enum',
      values: [
        { value: 'gare-nationale', label: 'Nationale' },
        { value: 'gare-locale', label: 'Locale' },
      ],
    },
  ],
  style: {
    icon: 'gare',
    sizeBy: {
      attribute: 'subcategory',
      sizes: [
        { value: 'gare-nationale', scale: 1 },
        { value: 'gare-locale', scale: 0.5 },
      ],
    },
  },
}

describe('pointSymbol', () => {
  it('draws a plain disc for a layer without icon', () => {
    expect(pointSymbol({ ...plants, style: {} }, ORANGE)).toEqual({ color: ORANGE, radius: 6 })
  })

  it('gives each value its icon, and the layer icon to the others', () => {
    expect(pointSymbol(plants, ORANGE).icon?.image).toEqual([
      'match',
      ['get', 'subcategory'],
      'nucleaire',
      'atlas-icon:nucleaire',
      'eolien',
      'atlas-icon:eolien',
      'atlas-icon:centrale',
    ])
    expect(pointSymbol({ ...stations, style: { icon: 'gare' } }, ORANGE).icon).toEqual({
      image: 'atlas-icon:gare',
      color: iconColor(ORANGE),
      size: 1,
    })
  })

  it('sizes the disc by value, and the icon with it', () => {
    const symbol = pointSymbol(stations, ORANGE)
    const radius = ['match', ['get', 'subcategory'], 'gare-nationale', 6, 'gare-locale', 3, 6]
    expect(symbol.radius).toEqual(radius)
    expect(symbol.icon?.size).toEqual(['*', radius, 1 / 6])
  })

  it('keeps the area proportional to a numeric size attribute', () => {
    expect(pointSymbol(plants, ORANGE).radius).toEqual([
      'interpolate',
      ['linear'],
      ['sqrt', ['max', ['to-number', ['get', 'puissance_mw'], 0], 0]],
      0,
      4,
      40,
      20,
    ])
  })

  it('tints the icon against the disc colour, value by value', () => {
    const coloured: Layer = {
      ...plants,
      style: {
        icon: 'centrale',
        colorBy: {
          attribute: 'subcategory',
          colors: [
            { value: 'nucleaire', color: '#1e3a8a' },
            { value: 'eolien', color: '#e9d5ff' },
          ],
        },
      },
    }
    expect(pointSymbol(coloured, '#334155').icon?.color).toEqual([
      'match',
      ['get', 'subcategory'],
      'nucleaire',
      '#ffffff',
      'eolien',
      '#0f172a',
      '#ffffff',
    ])
  })

  it('ignores icons on lines and icons it has no drawing for', () => {
    expect(pointSymbol({ ...plants, geometryType: 'line', style: { icon: 'gare' } }, ORANGE).icon).toBeUndefined()
    expect(pointSymbol({ ...plants, style: { icon: 'fusee' } }, ORANGE).icon).toBeUndefined()
  })
})

describe('swatches', () => {
  it('describe a feature by its properties', () => {
    expect(featureSwatch(plants, ORANGE, { subcategory: 'eolien' })).toEqual({ color: ORANGE, icon: 'eolien', iconColor: iconColor(ORANGE) })
    expect(featureSwatch(plants, ORANGE, { subcategory: 'geothermie' }).icon).toBe('centrale')
    expect(layerSwatch(plants, ORANGE).icon).toBe('centrale')
  })

  it('list the values with an icon, labelled', () => {
    expect(valueSwatches(plants, ORANGE).map((v) => [v.label, v.icon])).toEqual([
      ['Nucléaire', 'nucleaire'],
      ['Éolien', 'eolien'],
    ])
    expect(valueSwatches(stations, ORANGE)).toEqual([])
  })

  it('follow a colour ramp, with no value line', () => {
    const ramped: Layer = {
      ...plants,
      filters: [{ attribute: 'puissance_mw', label: 'Puissance', kind: 'range', unit: 'MW' }],
      style: {
        colorRamp: {
          attribute: 'puissance_mw',
          kind: 'continuous',
          stops: [
            { value: 0, color: '#000000' },
            { value: 100, color: '#ffffff' },
          ],
          noDataColor: '#94a3b8',
        },
      },
    }
    expect(featureSwatch(ramped, ORANGE, { puissance_mw: 100 })).toEqual({ color: '#ffffff', iconColor: iconColor('#ffffff') })
    expect(featureSwatch(ramped, ORANGE, {}).color).toBe('#94a3b8')
    expect(pointSymbol(ramped, ORANGE).color).toEqual([
      'case',
      ['==', ['typeof', ['get', 'puissance_mw']], 'number'],
      ['interpolate', ['linear'], ['get', 'puissance_mw'], 0, '#000000', 100, '#ffffff'],
      '#94a3b8',
    ])
    expect(valueSwatches(ramped, ORANGE)).toEqual([])
  })
})

describe('icons', () => {
  it('are white on dark discs and dark on light ones', () => {
    expect(iconColor('#1e3a8a')).toBe('#ffffff')
    expect(iconColor('#e9d5ff')).toBe('#0f172a')
  })

  it('are named by their map image ids', () => {
    expect(iconOfImage('atlas-icon:gare')).toBe('gare')
    expect(iconOfImage('atlas-icon:fusee')).toBeUndefined()
    expect(iconOfImage('gare')).toBeUndefined()
  })

  it('have a drawing for each name the API accepts, and no other', () => {
    const accepted = [...goIcons.matchAll(/^\t"([a-z-]+)",$/gm)].map((m) => m[1])
    expect(Object.keys(ICONS).sort()).toEqual(accepted.sort())
  })
})
