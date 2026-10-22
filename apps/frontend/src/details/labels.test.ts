import { describe, expect, it } from 'vitest'
import type { Catalog, Layer } from '../api/types'
import { featureSubtitle } from './labels'

const stations: Layer = {
  id: 'rail-gares',
  family: 'ferroviaire',
  label: 'Gares de voyageurs',
  geometryType: 'point',
  renderMode: 'features',
  minZoom: 7,
  maxZoom: 24,
  datasets: ['sncf-gares'],
  exportAllowed: true,
  filters: [{ attribute: 'subcategory', label: 'Catégorie', kind: 'enum', values: [{ value: 'gare-locale', label: 'Locale (C)' }] }],
}

const typology: Layer = {
  ...stations,
  id: 'typologie-departements',
  label: 'Typologie des départements',
  geometryType: 'polygon',
  filters: [],
  analytics: {
    analysis: 'typologie',
    territory: 'departement',
    groups: { attribute: 'groupe', label: 'groupe_libelle' },
    run: null,
  },
}

const catalog: Catalog = { families: [{ id: 'ferroviaire', label: 'Réseau ferroviaire', color: '#a78bfa' }], layers: [stations, typology] }

describe('featureSubtitle', () => {
  it('names the category of an Infrastructure', () => {
    expect(featureSubtitle(catalog, stations, { subcategory: 'gare-locale' })).toBe('Réseau ferroviaire · Locale (C)')
  })

  it('names the group of a territory on a typology', () => {
    expect(featureSubtitle(catalog, typology, { groupe: '2', groupe_libelle: 'Profil éolien' })).toBe(
      'Typologie des départements · Profil éolien',
    )
    expect(featureSubtitle(catalog, typology, {})).toBe('Typologie des départements')
  })
})
