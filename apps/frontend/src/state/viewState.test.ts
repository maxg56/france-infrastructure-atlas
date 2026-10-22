import { describe, expect, it } from 'vitest'
import { DEFAULT_VIEW, parseView, serializeView, type ViewState } from './viewState'

const full: ViewState = {
  view: 'carte',
  camera: { center: [4.83456, 45.75012], zoom: 8.25 },
  basemap: 'clair',
  layers: ['production-installations', 'rail-lignes'],
  filters: {
    'production-installations': {
      subcategory: { kind: 'enum', values: ['nucleaire', 'eolien'] },
      puissance_mw: { kind: 'range', min: 10, max: 900 },
    },
    'rail-lignes': {
      electrification: { kind: 'enum', values: ['25kv-ac'] },
      en_service: { kind: 'boolean', value: false },
      vitesse: { kind: 'range', min: 160 },
    },
  },
  territory: { region: '84', departement: '69' },
  selected: 'odre-registre-production:17W100P100P0291B',
  stats: { level: 'departement', codes: ['69', '2A'] },
}

describe('view state in the URL', () => {
  it('round-trips a full state exactly', () => {
    expect(parseView(serializeView(full))).toEqual(full)
  })

  it('round-trips the default state, and the default state has an empty URL', () => {
    expect(serializeView(DEFAULT_VIEW)).toBe('')
    expect(parseView('')).toEqual(DEFAULT_VIEW)
  })

  it('is deterministic: the same state always gives the same URL', () => {
    const reordered: ViewState = {
      ...full,
      filters: { 'rail-lignes': full.filters['rail-lignes']!, 'production-installations': full.filters['production-installations']! },
    }
    expect(serializeView(reordered)).toBe(serializeView(full))
  })

  it('rounds the camera to a useful precision', () => {
    const query = serializeView({ ...DEFAULT_VIEW, camera: { center: [4.834567891, 45.750123456], zoom: 8.256789 } })
    expect(new URLSearchParams(query).get('c')).toBe('4.83457,45.75012')
    expect(new URLSearchParams(query).get('z')).toBe('8.26')
  })

  it('drops neutral filters and filters of inactive layers', () => {
    const query = serializeView({
      ...DEFAULT_VIEW,
      layers: ['a'],
      filters: { a: { x: { kind: 'enum', values: [] }, y: { kind: 'range' } }, b: { x: { kind: 'enum', values: ['v'] } } },
    })
    expect(parseView(query).filters).toEqual({})
  })

  it('ignores malformed values instead of failing', () => {
    expect(parseView('c=abc&z=99&fond=inconnu&v=nope&region=xx;&dep=1234')).toEqual(DEFAULT_VIEW)
    expect(parseView('c=,&z=5').camera).toBeUndefined()
    expect(parseView('c=4,45&z=').camera).toBeUndefined()
    expect(parseView('couches=a&f.a=subcategory:&f.b=x:1').filters).toEqual({})
  })

  it('names each view but the map in the URL', () => {
    for (const view of ['dashboard', 'qualite'] as const) {
      expect(serializeView({ ...DEFAULT_VIEW, view })).toBe(`v=${view}`)
      expect(parseView(`v=${view}`).view).toBe(view)
    }
    expect(parseView('v=carte').view).toBe('carte')
  })

  it('keeps the dashboard territories, valid codes only, without duplicates', () => {
    expect(parseView('v=dashboard&cmp=84,53,84,xx').stats).toEqual({ level: 'region', codes: ['84', '53'] })
    expect(parseView('niveau=dep&cmp=07').stats).toEqual({ level: 'departement', codes: ['07'] })
    expect(new URLSearchParams(serializeView({ ...DEFAULT_VIEW, stats: { level: 'region', codes: ['53'] } })).toString()).toBe('cmp=53')
  })
})
