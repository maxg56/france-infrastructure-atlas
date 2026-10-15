import { expect, test, type Page } from '@playwright/test'
import { jumpTo, mapIdle, renderedSource } from './map'
import { fixture, infrastructuresByLayer, mockApi, type Reply } from './mock-api'

const LYON: [number, number] = [4.83, 45.75]
const BRETAGNE: [number, number] = [-2.02, 48.62]

function infrastructureRequests(requested: URL[], layer: string) {
  return requested.filter(
    (u) => u.pathname === '/api/v1/infrastructures' && u.searchParams.get('layer') === layer,
  )
}

async function setup(page: Page, production: Reply = fixture('production.json')) {
  const requested = await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': production,
      gares: fixture('gares.json'),
    }),
  })
  await page.goto('/')
  await mapIdle(page)
  return requested
}

const layersPanel = (page: Page) => page.getByRole('complementary', { name: 'Couches' })
const legend = (page: Page) => page.getByRole('region', { name: 'Légende' })
const toggle = (page: Page, name: string) => layersPanel(page).getByRole('checkbox', { name })

test('a layer is off by default, then asks to zoom in before loading anything', async ({ page }) => {
  const requested = await setup(page)

  await expect(toggle(page, 'Installations de production')).not.toBeChecked()
  await expect(legend(page)).not.toContainText('Installations de production')

  await toggle(page, 'Installations de production').check()

  await expect(legend(page)).toContainText('Installations de production')
  await expect(layersPanel(page)).toContainText('Zoomez pour afficher cette couche')
  expect(infrastructureRequests(requested, 'production-installations')).toHaveLength(0)
})

test('zooming in loads the visible area and clusters nearby points', async ({ page }) => {
  const requested = await setup(page)
  await toggle(page, 'Installations de production').check()

  await jumpTo(page, LYON, 7)

  await expect(layersPanel(page)).not.toContainText('Zoomez pour afficher cette couche')
  const [first] = infrastructureRequests(requested, 'production-installations')
  expect(first, 'a request for the visible area').toBeDefined()
  const [minLon, minLat, maxLon, maxLat] = first!.searchParams.get('bbox')!.split(',').map(Number)
  expect(minLon! < LYON[0] && LYON[0] < maxLon! && minLat! < LYON[1] && LYON[1] < maxLat!).toBe(true)
  expect(maxLon! - minLon!, 'not the whole of France').toBeLessThan(15)

  await expect
    .poll(async () => (await renderedSource(page, 'layer:production-installations'))?.clusters)
    .toBeGreaterThan(0)

  await jumpTo(page, [4.818, 45.752], 15)
  await expect
    .poll(async () => (await renderedSource(page, 'layer:production-installations'))?.clusters)
    .toBe(0)
  await expect
    .poll(async () => (await renderedSource(page, 'layer:production-installations'))?.points)
    .toBeGreaterThan(0)
})

test('small pans reuse what was loaded; leaving the area loads the new view only', async ({ page }) => {
  const requested = await setup(page)
  await toggle(page, 'Installations de production').check()
  await jumpTo(page, LYON, 8)
  await expect.poll(() => infrastructureRequests(requested, 'production-installations').length).toBe(1)

  await jumpTo(page, [LYON[0] + 0.05, LYON[1] + 0.03], 8)
  await mapIdle(page)
  expect(infrastructureRequests(requested, 'production-installations')).toHaveLength(1)

  await jumpTo(page, BRETAGNE, 8)
  await expect.poll(() => infrastructureRequests(requested, 'production-installations').length).toBe(2)
  const bbox = infrastructureRequests(requested, 'production-installations')[1]!
    .searchParams.get('bbox')!
    .split(',')
    .map(Number)
  expect(bbox[0]! < BRETAGNE[0] && BRETAGNE[0] < bbox[2]!).toBe(true)
  expect(bbox[0]! > LYON[0] || bbox[2]! < LYON[0], 'Lyon is not part of the new request').toBe(true)
})

test('unchecking a layer removes it from the map and the legend', async ({ page }) => {
  await setup(page)
  await toggle(page, 'Installations de production').check()
  await jumpTo(page, LYON, 8)
  await expect.poll(() => renderedSource(page, 'layer:production-installations')).not.toBeNull()

  await toggle(page, 'Installations de production').uncheck()

  await expect(legend(page)).not.toContainText('Installations de production')
  await expect.poll(() => renderedSource(page, 'layer:production-installations')).toBeNull()
})

test('a failing layer shows its own error while the others keep working', async ({ page }) => {
  await setup(page, { status: 500, body: { error: { code: 'internal', message: 'boom' } } })
  await toggle(page, 'Installations de production').check()
  await toggle(page, 'Gares').check()
  await jumpTo(page, LYON, 8)

  const production = layersPanel(page).getByRole('listitem').filter({ hasText: 'Installations de production' })
  await expect(production.getByRole('alert')).toContainText('Chargement impossible')
  const gares = layersPanel(page).getByRole('listitem').filter({ hasText: 'Gares' })
  await expect(gares.getByRole('alert')).toHaveCount(0)
  await expect
    .poll(async () => (await renderedSource(page, 'layer:gares'))?.points)
    .toBeGreaterThan(0)
})
