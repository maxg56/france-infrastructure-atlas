import { describe, expect, it } from 'vitest'
import type { Catalog, Layer } from '../api/types'
import { imageCaption, legendText } from './mapImage'

const base = { geometryType: 'point', renderMode: 'features', minZoom: 0, maxZoom: 24, exportAllowed: true, filters: [] } satisfies Partial<Layer>

const rail: Layer = {
  ...base,
  id: 'rail',
  family: 'fer',
  label: 'Lignes',
  geometryType: 'line',
  datasets: [],
  attribution: '© SNCF Réseau — ODbL',
  filters: [
    {
      attribute: 'electrification',
      label: 'Électrification',
      kind: 'enum',
      values: [
        { value: '25kv', label: '25 kV' },
        { value: 'aucune', label: 'Non électrifiée' },
      ],
    },
  ],
  style: { colorBy: { attribute: 'electrification', colors: [{ value: '25kv', color: '#a78bfa' }, { value: 'aucune', color: '#64748b' }] } },
}
const plants: Layer = { ...base, filters: [], id: 'plants', family: 'prod', label: 'Centrales', datasets: [], attribution: '© ODRE — Licence Ouverte' }
const catalog: Catalog = {
  families: [
    { id: 'fer', label: 'Fer', color: '#a78bfa' },
    { id: 'prod', label: 'Production', color: '#f5a524' },
  ],
  layers: [plants, rail],
}

describe('map image caption', () => {
  it('lists the active layers with their colours, values included, and every attribution once', () => {
    const caption = imageCaption(catalog, [rail, plants, plants], '© OpenStreetMap')
    expect(caption.legend).toEqual([
      { label: 'Centrales', color: '#f5a524', line: false, indent: false },
      { label: 'Lignes', color: '#a78bfa', line: true, indent: false },
      { label: '25 kV', color: '#a78bfa', line: true, indent: true },
      { label: 'Non électrifiée', color: '#64748b', line: true, indent: true },
    ])
    expect(caption.attributions).toEqual(['© ODRE — Licence Ouverte', '© SNCF Réseau — ODbL', 'Fond de carte : © OpenStreetMap'])
  })

  it('has an empty legend without layers', () => {
    expect(imageCaption(catalog, [], undefined)).toEqual({ legend: [], attributions: [] })
    // The basemap is always credited.
    expect(imageCaption(catalog, [], '© IGN').attributions).toEqual(['Fond de carte : © IGN'])
  })

  it('names the icons of point layers and of their values', () => {
    const iconic: Layer = {
      ...plants,
      filters: [{ attribute: 'subcategory', label: 'Filière', kind: 'enum', values: [{ value: 'nucleaire', label: 'Nucléaire' }] }],
      style: { icon: 'centrale', iconBy: { attribute: 'subcategory', icons: [{ value: 'nucleaire', icon: 'nucleaire' }] } },
    }
    const { legend } = imageCaption({ ...catalog, layers: [iconic] }, [iconic], undefined)
    expect(legend.map((e) => [legendText(e), e.icon?.name, e.indent])).toEqual([
      ['Centrales (icône centrale électrique)', 'centrale', false],
      ['Nucléaire (icône nucléaire)', 'nucleaire', true],
    ])
  })

  it('lists the stops of a colour ramp, then the colour of missing values', () => {
    const access: Layer = {
      ...base,
      id: 'acces',
      family: 'prod',
      label: 'Accessibilité',
      geometryType: 'polygon',
      datasets: [],
      filters: [{ attribute: 'distance_km', label: 'Distance', kind: 'range', unit: 'km' }],
      style: {
        colorRamp: {
          attribute: 'distance_km',
          kind: 'continuous',
          stops: [
            { value: 0, color: '#ffffcc' },
            { value: 20, color: '#253494' },
          ],
          noDataColor: '#94a3b8',
        },
      },
    }
    const { legend } = imageCaption({ ...catalog, layers: [access] }, [access], undefined)
    expect(legend).toEqual([
      { label: 'Accessibilité', color: '#ffffcc', line: false, indent: false },
      { label: '≤ 0 km', color: '#ffffcc', line: false, indent: true },
      { label: '≥ 20 km', color: '#253494', line: false, indent: true },
      { label: 'Sans valeur', color: '#94a3b8', line: false, indent: true },
    ])
  })
})
