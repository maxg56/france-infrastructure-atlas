import { describe, expect, it } from 'vitest'
import type { Catalog, Layer } from '../api/types'
import { analyticsFeature, columnKey, featureRow, groupSummary, keyColumn } from './results'

const run = { version: '1', computedAt: '2026-10-22T08:00:00Z' }

/** A layer of Infrastructures. */
const stations: Layer = {
  id: 'rail-gares',
  family: 'analyses',
  label: 'Typologie des départements',
  geometryType: 'polygon',
  renderMode: 'tiles',
  minZoom: 3,
  maxZoom: 24,
  datasets: ['sncf-gares'],
  exportAllowed: false,
  filters: [{ attribute: 'groupe', label: 'Groupe', kind: 'enum' }],
  attributes: [
    { attribute: 'gares_densite', label: 'Gares', kind: 'number' },
    { attribute: 'port', label: 'Port', kind: 'text' },
  ],
}

const typology: Layer = {
  ...stations,
  id: 'typologie-departements',
  analytics: {
    analysis: 'typologie',
    territory: 'departement',
    groups: { attribute: 'groupe', label: 'groupe_libelle', description: 'groupe_description', rank: 'rang_typique' },
    run,
  },
}

const row = (departement: string, groupe: string, rang: number, gares: number | null, port: boolean | null) => ({
  departement,
  groupe,
  groupeLibelle: `Profil ${groupe}`,
  groupeDescription: `Description ${groupe}`,
  rangTypique: rang,
  garesDensite: gares,
  port,
})

const rows = [
  row('69', '1', 2, 10, false),
  row('07', '1', 1, 4, true),
  row('38', '1', 3, 7, false),
  row('75', '2', 1, 90, null),
  row('92', '2', 2, 40, true),
]

describe('columnKey', () => {
  it('renames snake_case columns like the API', () => {
    expect(columnKey('groupe_libelle')).toBe('groupeLibelle')
    expect(columnKey('borne_80_basse')).toBe('borne80Basse')
    expect(columnKey('groupe')).toBe('groupe')
  })
})

describe('analyticsFeature', () => {
  const catalog: Catalog = { families: [], layers: [stations, typology] }

  it('finds the analytics layer and territory of a feature id', () => {
    expect(analyticsFeature(catalog, 'typologie-departements:2A')).toEqual({ layer: typology, code: '2A' })
  })

  it('leaves the ids of Infrastructures alone', () => {
    expect(analyticsFeature(catalog, 'rail-gares:87723197')).toBeUndefined()
    expect(analyticsFeature(catalog, 'sncf-gares:87723197')).toBeUndefined()
  })
})

describe('featureRow', () => {
  it('finds the row of a territory by its code', () => {
    expect(featureRow(typology, rows, '07')?.rangTypique).toBe(1)
    expect(featureRow(typology, rows, '13')).toBeUndefined()
  })

  it('finds the row of an object with its own geometry by its key', () => {
    const points: Layer = {
      ...stations,
      id: 'regroupements',
      geometryType: 'point',
      analytics: { analysis: 'regroupements', geometry: 'geom', key: 'regroupement', name: 'libelle', run },
    }
    const objects = [
      { regroupement: 'eolien-1', libelle: 'Regroupement éolien 1' },
      { regroupement: 'eolien-2', libelle: 'Regroupement éolien 2' },
    ]
    expect(keyColumn(points)).toBe('regroupement')
    expect(keyColumn(typology)).toBe('departement')
    expect(keyColumn(stations)).toBeUndefined()
    expect(featureRow(points, objects, 'eolien-2')?.libelle).toBe('Regroupement éolien 2')
    expect(featureRow(stations, objects, 'eolien-2')).toBeUndefined()
  })
})

describe('groupSummary', () => {
  it('lists the members most typical first, with the group label and description', () => {
    const g = groupSummary(typology, rows, '1')!
    expect(g.label).toBe('Profil 1')
    expect(g.description).toBe('Description 1')
    expect(g.members.map((r) => r.departement)).toEqual(['07', '69', '38'])
  })

  it('profiles the group against all rows: medians, and shares of yes for yes/no values', () => {
    const g = groupSummary(typology, rows, '2')!
    expect(g.profile).toEqual([
      { attribute: typology.attributes![0], group: 65, all: 10, share: false },
      // A missing value is left out: one port out of one known in the group.
      { attribute: typology.attributes![1], group: 1, all: 0.5, share: true },
    ])
  })

  it('is undefined for an unknown group or a layer without groups', () => {
    expect(groupSummary(typology, rows, '9')).toBeUndefined()
    const ungrouped: Layer = { ...typology, analytics: { analysis: 'typologie', territory: 'departement', run } }
    expect(groupSummary(ungrouped, rows, '1')).toBeUndefined()
  })
})
