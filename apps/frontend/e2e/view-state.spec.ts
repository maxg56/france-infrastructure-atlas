import { expect, test, type Page } from '@playwright/test'
import { jumpTo, mapIdle } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

async function mock(page: Page) {
  return mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
    '/api/v1/infrastructures/odre-registre-production:cruas': fixture('detail-cruas.json'),
  })
}

const panel = (page: Page) => page.getByRole('complementary', { name: 'Couches' })
const production = (page: Page) => panel(page).getByRole('checkbox', { name: 'Installations de production' })
const nucleaire = (page: Page) =>
  panel(page).getByRole('group', { name: 'Filière' }).getByRole('checkbox', { name: 'Nucléaire' })
const query = (page: Page) => new URL(page.url()).searchParams

test('a shared URL restores position, layers, filters and the open sheet', async ({ page }) => {
  const requested = await mock(page)
  await page.goto(
    '/?c=4.7597,44.6578&z=11&couches=production-installations' +
      '&f.production-installations=subcategory:e:nucleaire&sel=odre-registre-production:cruas',
  )
  await mapIdle(page)

  const camera = await page.evaluate(() => ({
    center: window.__atlasMap!.getCenter().toArray(),
    zoom: window.__atlasMap!.getZoom(),
  }))
  expect(camera.center[0]).toBeCloseTo(4.7597, 3)
  expect(camera.center[1]).toBeCloseTo(44.6578, 3)
  expect(camera.zoom).toBeCloseTo(11, 1)

  await expect(production(page)).toBeChecked()
  await expect(nucleaire(page)).toBeChecked()
  await expect
    .poll(() => requested.some((u) => u.searchParams.get('attr.subcategory') === 'nucleaire'))
    .toBe(true)
  await expect(page.getByRole('complementary', { name: 'Détails' }).getByRole('heading', { name: 'Cruas' })).toBeVisible()
})

test('changes go into the history; Back restores the previous view', async ({ page }) => {
  await mock(page)
  await page.goto('/')
  await mapIdle(page)

  await production(page).check()
  await expect.poll(() => query(page).get('couches')).toBe('production-installations')
  await nucleaire(page).check()
  await expect.poll(() => query(page).get('f.production-installations')).toBe('subcategory:e:nucleaire')

  await page.goBack()
  await expect(nucleaire(page)).not.toBeChecked()
  await expect(production(page)).toBeChecked()

  await page.goBack()
  await expect(production(page)).not.toBeChecked()
  await page.goForward()
  await expect(production(page)).toBeChecked()
})

test('moving the map updates the URL without adding history entries', async ({ page }) => {
  await mock(page)
  await page.goto('/')
  await mapIdle(page)
  await production(page).check()
  await expect.poll(() => query(page).get('couches')).toBe('production-installations')

  await jumpTo(page, [4.83, 45.75], 9)
  await expect.poll(() => query(page).get('c')).toBe('4.83,45.75')
  expect(query(page).get('z')).toBe('9')
  await jumpTo(page, [2.35, 48.85], 10)
  await expect.poll(() => query(page).get('c')).toBe('2.35,48.85')

  await page.goBack()
  await expect(production(page)).not.toBeChecked()
})

test('the link of the view can be copied', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await mock(page)
  await page.goto('/?couches=production-installations')
  await mapIdle(page)

  await page.getByRole('button', { name: 'Copier le lien de la vue' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Lien copié' })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(page.url())
})

test('the light theme is remembered after a reload', async ({ page }) => {
  await mock(page)
  await page.goto('/')
  const toggle = page.getByRole('button', { name: 'Thème clair' })
  await expect(toggle).toHaveAttribute('aria-pressed', 'false')

  await toggle.click()
  await expect(page.locator('html')).toHaveClass(/light/)
  await expect(page.getByRole('combobox', { name: 'Fond de carte' })).toHaveValue('clair')

  await page.reload()
  await expect(page.locator('html')).toHaveClass(/light/)
  await expect(page.getByRole('button', { name: 'Thème clair' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('combobox', { name: 'Fond de carte' })).toHaveValue('clair')
})

test('changing the basemap keeps the data layers', async ({ page }) => {
  await mock(page)
  await page.goto('/?couches=production-installations&c=4.83,45.75&z=9')
  await mapIdle(page)
  await expect.poll(() => page.evaluate(() => Boolean(window.__atlasMap!.getSource('layer:production-installations')))).toBe(true)

  await page.getByRole('combobox', { name: 'Fond de carte' }).selectOption({ label: 'Plan IGN' })

  await expect.poll(() => query(page).get('fond')).toBe('plan-ign')
  await expect
    .poll(() => page.evaluate(() => Object.keys(window.__atlasMap!.getStyle().sources)))
    .toEqual(expect.arrayContaining(['plan-ign', 'layer:production-installations']))
})

test('Back to an entry without a camera shows the whole of France again', async ({ page }) => {
  await mock(page)
  await page.goto('/')
  await mapIdle(page)
  await production(page).check()
  await jumpTo(page, [4.83, 45.75], 10)
  await expect.poll(() => query(page).get('z')).toBe('10')

  await page.goBack()
  await expect(production(page)).not.toBeChecked()
  await expect.poll(() => page.evaluate(() => window.__atlasMap!.getZoom())).toBeLessThan(6)
})

test('a basemap that fails to load falls back, and the layers keep working', async ({ page }) => {
  await mock(page)
  // Registered after mockApi: the light basemap is unreachable.
  await page.route('**/positron-gl-style/style.json', (route) => route.abort())
  await page.goto('/?c=4.83,45.75&z=9')
  await mapIdle(page)

  await page.getByRole('combobox', { name: 'Fond de carte' }).selectOption({ label: 'Clair' })
  await expect(page.getByRole('region', { name: 'Carte' })).toContainText('Fond de carte indisponible')

  await production(page).check()
  await expect
    .poll(() => page.evaluate(() => Boolean(window.__atlasMap!.getSource('layer:production-installations'))))
    .toBe(true)
})
