import { expect, test, type Page } from '@playwright/test'
import { mapIdle } from './map'
import { fixture, mockApi } from './mock-api'

async function setup(page: Page, path = '/') {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/stats/overview': fixture('stats-overview.json'),
    '/api/v1/stats/regions': fixture('stats-regions.json'),
  })
  await page.goto(path)
}

const kpi = (page: Page, name: string) => page.getByRole('article', { name })

test('the dashboard shows national KPIs, each with its unit, period and source', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Dashboard' }).click()

  await expect(page.getByRole('heading', { name: 'France métropolitaine' })).toBeVisible()
  const power = kpi(page, 'Puissance installée')
  await expect(power).toContainText(/61\s370/)
  await expect(power).toContainText('MW')
  await expect(power).toContainText('État au 15/10/2026')
  await expect(power.getByRole('link', { name: /ODRE/ })).toHaveAttribute('href', /odre\.opendatasoft\.com/)
  await expect(power).toContainText('Licence Ouverte v2.0')
  await expect(power).toContainText('Installations de 1 MW et plus.')

  const gares = kpi(page, 'Gares de voyageurs')
  await expect(gares).toContainText(/2\s850/)
  await expect(gares).toContainText('gares')
  await expect(gares.getByRole('link', { name: /SNCF Gares & Connexions/ })).toBeVisible()

  // Charts: the breakdown by filière and the regional distribution.
  await expect(page.getByRole('figure', { name: /Puissance installée par catégorie/ })).toBeVisible()
  await expect(page.getByRole('figure', { name: /Puissance installée par région/ })).toBeVisible()
  expect(new URL(page.url()).searchParams.get('v')).toBe('dashboard')
})

test('choosing a région updates the figures, and its map link opens the map on it', async ({ page }) => {
  await setup(page, '/?v=dashboard')

  await page.getByRole('combobox', { name: 'Territoire' }).selectOption({ label: 'Bretagne' })
  await expect(page.getByRole('heading', { name: 'Bretagne' })).toBeVisible()
  await expect(kpi(page, 'Puissance installée')).toContainText(/1\s520/)
  await expect(kpi(page, 'Installations de production')).toContainText('410')
  await expect(kpi(page, 'Puissance installée')).toContainText('État au 15/10/2026')

  await page.getByRole('button', { name: 'Voir Bretagne sur la carte' }).click()
  await mapIdle(page)
  await expect
    .poll(() =>
      page.evaluate(() => {
        const c = window.__atlasMap!.getCenter()
        return c.lng > -5.2 && c.lng < -1 && c.lat > 47.2 && c.lat < 48.95
      }),
    )
    .toBe(true)
  expect(new URL(page.url()).searchParams.get('v')).toBeNull()
})

test('the chosen région is part of the link', async ({ page }) => {
  await setup(page, '/?v=dashboard&cmp=84')
  await expect(page.getByRole('heading', { name: 'Auvergne-Rhône-Alpes' })).toBeVisible()
  await expect(kpi(page, 'Puissance installée')).toContainText(/26\s600/)
})
