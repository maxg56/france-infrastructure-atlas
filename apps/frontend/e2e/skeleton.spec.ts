import { expect, test } from '@playwright/test'
import { fixture, mockApi } from './mock-api'

test('shows the app shell and a map of France', async ({ page }) => {
  await mockApi(page, { '/api/v1/layers': fixture('catalog.json') })
  await page.goto('/')

  await expect(page.getByRole('banner')).toContainText('France Infrastructure Atlas')
  const map = page.getByRole('region', { name: 'Carte' })
  await expect(map.locator('canvas.maplibregl-canvas')).toBeVisible()
  // The map must fill its area, not collapse to a sliver.
  const box = await map.locator('canvas.maplibregl-canvas').boundingBox()
  const area = await map.boundingBox()
  expect(box!.height).toBeGreaterThan(area!.height * 0.9)
  await expect(map.getByRole('button', { name: 'Zoom in' })).toBeInViewport()
  await expect(page.getByRole('complementary', { name: 'Détails' })).toContainText(
    'Sélectionnez un élément',
  )
})

test('builds the layer panel from the catalog, grouped by family', async ({ page }) => {
  await mockApi(page, { '/api/v1/layers': fixture('catalog.json') })
  await page.goto('/')

  const panel = page.getByRole('complementary', { name: 'Couches' })
  const electricite = panel.getByRole('group', { name: 'Réseau électrique' })
  await expect(electricite.getByRole('listitem')).toHaveText(['Lignes 400 kV', 'Lignes 225 kV'])
  const ferroviaire = panel.getByRole('group', { name: 'Réseau ferroviaire' })
  await expect(ferroviaire.getByRole('listitem')).toHaveText(['Lignes à grande vitesse'])
})

test('says so when the catalog has no layers', async ({ page }) => {
  await mockApi(page, { '/api/v1/layers': { families: [], layers: [] } })
  await page.goto('/')

  await expect(page.getByRole('complementary', { name: 'Couches' })).toContainText(
    'Aucune couche disponible',
  )
})

test('shows an explicit error when the catalog cannot be loaded, and keeps the map', async ({
  page,
}) => {
  await mockApi(page, {
    '/api/v1/layers': {
      status: 500,
      body: { error: { code: 'internal', message: 'boom' } },
    },
  })
  await page.goto('/')

  await expect(page.getByRole('complementary', { name: 'Couches' }).getByRole('alert')).toContainText(
    'Impossible de charger le catalogue des couches',
  )
  await expect(page.getByRole('region', { name: 'Carte' }).locator('canvas')).toBeVisible()
})

test('reports a non-uniform error body (e.g. from a proxy) without crashing', async ({ page }) => {
  await mockApi(page, { '/api/v1/layers': { status: 502, body: { message: 'Bad Gateway' } } })
  await page.goto('/')

  const alert = page.getByRole('complementary', { name: 'Couches' }).getByRole('alert')
  await expect(alert).toContainText('Impossible de charger le catalogue des couches')
  await expect(alert).toContainText('HTTP 502')
})
