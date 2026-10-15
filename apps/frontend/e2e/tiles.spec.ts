import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { jumpTo, mapIdle, renderedSource, screenPoint } from './map'
import { fixture, mockApi } from './mock-api'

const LYON: [number, number] = [4.85, 45.75]
// A real tile of the rail network around Lyon (SNCF Réseau, ODbL).
const LYON_TILE = readFileSync(new URL('./fixtures/rail-lyon-8.mvt', import.meta.url))

async function setup(page: Page) {
  await mockApi(page, { '/api/v1/layers': fixture('catalog-rail.json') })
  const tiles: URL[] = []
  // Registered after mockApi, so it takes precedence for tiles.
  await page.route('**/api/v1/tiles/**', (route) => {
    const url = new URL(route.request().url())
    tiles.push(url)
    return url.pathname === '/api/v1/tiles/rail-lignes/8/131/91'
      ? route.fulfill({ body: LYON_TILE, contentType: 'application/vnd.mapbox-vector-tile' })
      : route.fulfill({ status: 204 })
  })
  await page.route('**/api/v1/infrastructures/sncf-lignes*', (route) =>
    route.fulfill({
      json: {
        ...(fixture('detail-cruas.json') as Record<string, unknown>),
        id: 'sncf-lignes:x',
        layer: 'rail-lignes',
        properties: { name: 'Ligne de test', dataset: 'sncf-lignes', subcategory: 'classique', code_ligne: '830000' },
        context: null,
      },
    }),
  )
  await page.goto('/')
  await mapIdle(page)
  return tiles
}

const panel = (page: Page) => page.getByRole('complementary', { name: 'Couches' })
const railItem = (page: Page) =>
  page.getByRole('group', { name: 'Réseau ferroviaire' }).getByRole('listitem').filter({ hasText: 'Lignes ferroviaires' })

test('a tiled layer asks to zoom in below its minimum zoom, without requesting tiles', async ({ page }) => {
  const tiles = await setup(page)
  await jumpTo(page, LYON, 4)
  await panel(page).getByRole('checkbox', { name: 'Lignes ferroviaires' }).check()

  await expect(railItem(page)).toContainText('Zoomez pour afficher cette couche (niveau 5 minimum)')
  await mapIdle(page)
  expect(tiles).toHaveLength(0)
})

test('zooming in loads vector tiles and draws the lines, coloured by electrification', async ({ page }) => {
  const tiles = await setup(page)
  await panel(page).getByRole('checkbox', { name: 'Lignes ferroviaires' }).check()
  await jumpTo(page, LYON, 8)

  await expect.poll(() => tiles.some((u) => u.pathname === '/api/v1/tiles/rail-lignes/8/131/91')).toBe(true)
  await expect
    .poll(async () => (await renderedSource(page, 'layer:rail-lignes', 'rail-lignes'))?.points)
    .toBeGreaterThan(0)
  await expect(railItem(page)).not.toContainText('Zoomez')

  const colours = page.getByRole('list', { name: 'Couleurs de Lignes ferroviaires' }).getByRole('listitem')
  await expect(colours).toHaveText(['25 kV alternatif', '1,5 kV continu', 'Non électrifiée'])
})

test('filters from the catalog reload the tiles and filter what is drawn', async ({ page }) => {
  const tiles = await setup(page)
  await panel(page).getByRole('checkbox', { name: 'Lignes ferroviaires' }).check()
  await jumpTo(page, LYON, 8)

  const item = railItem(page)
  await expect(item.getByRole('group', { name: 'Type de ligne' }).getByRole('checkbox')).toHaveCount(2)
  await expect(item.getByRole('group', { name: 'Statut d\'exploitation' }).getByRole('checkbox')).toHaveCount(2)

  await item.getByRole('group', { name: 'Électrification' }).getByRole('checkbox', { name: '25 kV alternatif' }).check()

  await expect
    .poll(() => tiles.some((u) => u.searchParams.get('attr.electrification') === '25kv-ac'))
    .toBe(true)
  const filter = await page.evaluate(() => window.__atlasMap!.getFilter('layer:rail-lignes:lines'))
  expect(JSON.stringify(filter)).toContain('25kv-ac')
})

test('clicking a line opens its sheet', async ({ page }) => {
  await setup(page)
  await panel(page).getByRole('checkbox', { name: 'Lignes ferroviaires' }).check()
  await jumpTo(page, LYON, 8)
  await expect
    .poll(async () => (await renderedSource(page, 'layer:rail-lignes', 'rail-lignes'))?.points)
    .toBeGreaterThan(0)
  await mapIdle(page)

  // A vertex of a rendered line, inside the view.
  const vertex = await page.evaluate(() => {
    const map = window.__atlasMap!
    const b = map.getBounds()
    for (const f of map.queryRenderedFeatures({ layers: ['layer:rail-lignes:lines'] })) {
      const coords = (f.geometry.type === 'LineString' ? [f.geometry.coordinates] : f.geometry.type === 'MultiLineString' ? f.geometry.coordinates : []) as [number, number][][]
      for (const line of coords) for (const c of line) if (b.contains(c)) return c
    }
    return null
  })
  expect(vertex).not.toBeNull()
  const { x, y } = await screenPoint(page, vertex!)
  await page.mouse.click(x, y)

  const sheet = page.getByRole('complementary', { name: 'Détails' })
  await expect(sheet.getByRole('heading', { level: 2 }).or(sheet.getByText('éléments à cet endroit'))).toBeVisible()
})

test('the source attribution shows while the layer is active', async ({ page }) => {
  await setup(page)
  const attribution = page.getByRole('list', { name: 'Sources des données affichées' })
  const checkbox = panel(page).getByRole('checkbox', { name: 'Lignes ferroviaires' })

  await checkbox.check()
  await jumpTo(page, LYON, 8)
  await expect(attribution).toContainText('© SNCF Réseau — ODbL')

  await checkbox.uncheck()
  await expect(attribution).toBeHidden()
})
