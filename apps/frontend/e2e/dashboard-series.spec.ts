import { expect, test, type Page } from '@playwright/test'
import { fixture, mockApi } from './mock-api'

async function setup(page: Page, path: string) {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/stats/overview': fixture('stats-overview.json'),
    '/api/v1/stats/regions': fixture('stats-regions.json'),
    '/api/v1/stats/departements': fixture('stats-departements.json'),
  })
  await page.goto(path)
}

const evolution = (page: Page, name: string) => page.getByRole('figure', { name: `Évolution — ${name}` })

test('a historical series shows its period, unit and source', async ({ page }) => {
  await setup(page, '/?v=dashboard&cmp=84')
  const chart = evolution(page, "Production d'électricité")
  await expect(chart).toBeVisible()
  await expect(chart).toContainText('2008 – 2025')
  await expect(chart).toContainText('GWh')
  await expect(chart.getByRole('link', { name: /ODRE/ })).toHaveAttribute('href', /prod-region-annuelle-filiere/)
  await expect(chart).toContainText('Production annuelle par région.')
  // The national view has its own series.
  await page.getByRole('combobox', { name: 'Territoire' }).selectOption({ label: 'Toute la France' })
  await expect(evolution(page, 'Puissance installée par filière')).toContainText('2023 – 2025')
})

test('a territory without a series says so', async ({ page }) => {
  await setup(page, '/?v=dashboard&cmp=53')
  await expect(page.getByText('Aucune série historique publiée pour Bretagne.')).toBeVisible()
  await expect(page.getByRole('figure', { name: /^Évolution/ })).toHaveCount(0)
})
