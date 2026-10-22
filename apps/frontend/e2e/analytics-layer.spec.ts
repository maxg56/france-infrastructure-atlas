import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { jumpTo, mapIdle, renderedSource, screenPoint } from './map'
import { fixture, mockApi } from './mock-api'

// The fixtures come from a run of the typologie analysis on a synthetic grid
// of 96 départements (one square each); the Lot (46) covers Lyon's position.
const LYON: [number, number] = [4.85, 45.75]
const TILE = readFileSync(new URL('./fixtures/typologie-6-32-22.mvt', import.meta.url))
const LAYER = 'typologie-departements'

async function setup(page: Page, query = '') {
  const regions = fixture('regions.json') as { regions: unknown[]; departements: unknown[] }
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-typologie.json'),
    '/api/v1/analytics/typologie': fixture('typologie.json'),
    '/api/v1/regions': {
      ...regions,
      departements: [...regions.departements, { code: '46', nom: 'Lot', region: '76', bbox: [4.6, 45.45, 5.8, 46.6] }],
    },
  })
  const tiles: URL[] = []
  // Registered after mockApi, so it takes precedence for tiles.
  await page.route('**/api/v1/tiles/**', (route) => {
    const url = new URL(route.request().url())
    tiles.push(url)
    return url.pathname === `/api/v1/tiles/${LAYER}/6/32/22`
      ? route.fulfill({ body: TILE, contentType: 'application/vnd.mapbox-vector-tile' })
      : route.fulfill({ status: 204 })
  })
  await page.goto(`/${query}`)
  await mapIdle(page)
  return tiles
}

const panel = (page: Page) => page.getByRole('complementary', { name: 'Couches' })
const item = (page: Page) =>
  page.getByRole('group', { name: 'Analyses territoriales' }).getByRole('listitem').filter({ hasText: 'Typologie des départements' })
const sheet = (page: Page) => page.getByRole('complementary', { name: 'Détails' })

async function showLayer(page: Page) {
  await panel(page).getByRole('checkbox', { name: 'Typologie des départements' }).check()
  await jumpTo(page, LYON, 6)
  await expect.poll(async () => (await renderedSource(page, `layer:${LAYER}`, LAYER))?.points).toBeGreaterThan(0)
}

test('the typology is a choropleth of tiles, with its run, its sources and its groups in the legend', async ({ page }) => {
  const tiles = await setup(page)
  await showLayer(page)

  expect(tiles.some((u) => u.pathname === `/api/v1/tiles/${LAYER}/6/32/22`)).toBe(true)
  await expect(item(page)).toContainText('Analyse calculée le 22/10/2026 (méthode v1)')
  await expect(item(page)).toContainText('Source : ODRE (RTE, Enedis et gestionnaires de réseaux)')
  const groups = page.getByRole('list', { name: 'Symboles de Typologie des départements' }).getByRole('listitem')
  await expect(groups).toHaveText(['Profil industriel et routier', 'Profil solaire', 'Profil éolien', 'Profil ferroviaire et routier'])
  const fill = await page.evaluate((id) => window.__atlasMap!.getPaintProperty(id, 'fill-color'), `layer:${LAYER}:fill`)
  expect(JSON.stringify(fill)).toContain('#009e73')
  await expect(page.getByRole('list', { name: 'Sources des données affichées' })).toContainText('analyse de l\'atlas')
})

test('filtering by group reloads the tiles, filters the map and goes in the view link', async ({ page }) => {
  const tiles = await setup(page)
  await showLayer(page)

  await item(page).getByRole('group', { name: 'Groupe' }).getByRole('checkbox', { name: 'Profil éolien' }).check()

  await expect.poll(() => tiles.some((u) => u.searchParams.get('attr.groupe') === '3')).toBe(true)
  const filter = await page.evaluate((id) => window.__atlasMap!.getFilter(id), `layer:${LAYER}:fill`)
  expect(JSON.stringify(filter)).toContain('"3"')
  await expect.poll(() => new URL(page.url()).searchParams.get(`f.${LAYER}`)).toBe('groupe:e:3')
})

test('clicking a département opens its group sheet: profile, typical départements and sources', async ({ page }) => {
  await setup(page)
  await showLayer(page)
  await mapIdle(page)

  const { x, y } = await screenPoint(page, LYON)
  await page.mouse.click(x, y)

  await expect(sheet(page).getByRole('heading', { level: 2 })).toHaveText('Lot (46)')
  await expect.poll(() => new URL(page.url()).searchParams.get('sel')).toBe(`${LAYER}:46`)
  const group = sheet(page).getByRole('region', { name: 'Groupe' })
  await expect(group.getByRole('heading', { level: 3 })).toHaveText('Groupe 3 · Profil éolien')
  await expect(group).toContainText('densité d\'installations éoliennes (+1,7)')
  await expect(group).toContainText('24 territoires dans ce groupe.')
  const profile = group.getByRole('table', { name: 'Profil du groupe' })
  await expect(profile.getByRole('row', { name: /Installations éoliennes/ })).toBeVisible()
  await expect(profile.getByRole('row', { name: /Port de commerce/ })).toContainText('% oui')
  await expect(sheet(page).getByRole('region', { name: 'Valeurs du territoire' })).toContainText('Aéroport')
  const source = sheet(page).getByRole('region', { name: 'Source' })
  await expect(source).toContainText('Analyse « typologie » de l\'atlas, méthode v1, calculée le 22 octobre 2026')
  await expect(source).toContainText('Données publiées lues :')
  await expect(source).toContainText('Licence Ouverte')

  // The most typical département of the group opens in turn.
  const typical = group.getByRole('list', { name: 'Territoires typiques' }).getByRole('button').first()
  const name = await typical.textContent()
  await typical.click()
  await expect(sheet(page).getByRole('heading', { level: 2 })).toHaveText(name!)
})

test('a shared link restores the layer, the group filter and the open sheet', async ({ page }) => {
  await setup(page, `?c=4.85,45.75&z=6&couches=${LAYER}&f.${LAYER}=groupe:e:3&sel=${LAYER}:46`)

  await expect(item(page).getByRole('checkbox', { name: 'Profil éolien' })).toBeChecked()
  await expect(sheet(page).getByRole('heading', { level: 2 })).toHaveText('Lot (46)')
})

test('the export menu explains that an analysis is not exported', async ({ page }) => {
  await setup(page)
  await showLayer(page)
  await page.getByRole('button', { name: 'Exporter' }).click()
  const dialog = page.getByRole('dialog', { name: 'Exporter les données' })
  await expect(dialog).toContainText('Résultats d\'une analyse, dérivés de ses sources')
  await expect(dialog.getByRole('link', { name: /Typologie/ })).toHaveCount(0)
})

test('before the analysis is computed, the sheet says so', async ({ page }) => {
  await mockApi(page, { '/api/v1/layers': fixture('catalog-typologie.json') })
  await page.route('**/api/v1/tiles/**', (route) => route.fulfill({ status: 204 }))
  await page.goto(`/?c=4.85,45.75&z=6&couches=${LAYER}&sel=${LAYER}:46`)

  await expect(sheet(page)).toContainText('Analyse pas encore calculée : pas de fiche pour ce territoire.')
})
