import { expect, test } from '@playwright/test'
import { mapIdle } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

test('choosing an infrastructure in the search centres the map on it and opens its sheet', async ({ page }) => {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/search': () => fixture('search-cruas.json'),
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
    '/api/v1/infrastructures/odre-registre-production:cruas': fixture('detail-cruas.json'),
  })
  await page.goto('/')
  await mapIdle(page)

  await page.getByRole('combobox', { name: 'Rechercher un lieu ou une infrastructure' }).fill('cruas')
  const listbox = page.getByRole('listbox', { name: 'Résultats de recherche' })
  await expect(listbox.getByRole('option')).toHaveCount(2)
  const infrastructure = listbox.getByRole('option', { name: /Infrastructure/ })
  await expect(infrastructure).toContainText('Installations de production · Auvergne-Rhône-Alpes')
  await infrastructure.click()

  const sheet = page.getByRole('complementary', { name: 'Détails' })
  await expect(sheet.getByRole('heading', { name: 'Cruas' })).toBeVisible()
  // Its layer is turned on, so the object can be seen where the map went.
  await expect(page.getByRole('checkbox', { name: 'Installations de production' })).toBeChecked()
  await expect
    .poll(() =>
      page.evaluate(() => {
        const map = window.__atlasMap!
        const c = map.getCenter()
        return Math.abs(c.lng - 4.7597) < 0.01 && Math.abs(c.lat - 44.6578) < 0.01 && map.getZoom() >= 11
      }),
    )
    .toBe(true)
  expect(new URL(page.url()).searchParams.get('sel')).toBe('odre-registre-production:cruas')
})
