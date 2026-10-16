import { expect, test, type Page } from '@playwright/test'
import { fixture, mockApi } from './mock-api'

async function setup(page: Page, path: string) {
  const requested = await mockApi(page, {
    '/api/v1/layers': fixture('catalog-rail.json'),
    '/api/v1/stats/overview': fixture('stats-overview.json'),
    '/api/v1/stats/regions': fixture('stats-regions.json'),
    '/api/v1/stats/departements': fixture('stats-departements.json'),
  })
  await page.goto(path)
  return requested
}

const comparison = (page: Page) => page.getByRole('table', { name: 'Comparaison des territoires' })

test('two régions can be compared side by side, with the same indicators and units', async ({ page }) => {
  await setup(page, '/?v=dashboard')

  await page.getByRole('combobox', { name: 'Territoire' }).selectOption({ label: 'Bretagne' })
  await page.getByRole('combobox', { name: 'Comparer avec' }).selectOption({ label: 'Auvergne-Rhône-Alpes' })

  const table = comparison(page)
  await expect(table.getByRole('columnheader')).toHaveText(['Indicateur', 'Bretagne', 'Auvergne-Rhône-Alpes'])
  const length = table.getByRole('row', { name: /Longueur — Lignes ferroviaires/ })
  await expect(length).toContainText('km')
  await expect(length.getByRole('cell').nth(0)).toContainText(/1\s841/)
  await expect(length.getByRole('cell').nth(1)).toContainText(/5\s321/)
  const density = table.getByRole('row', { name: /Densité — Lignes ferroviaires/ })
  await expect(density).toContainText('km/km²')
  await expect(density).toContainText('0,0676')
  await expect(density).toContainText('0,0761')
  // Period and source of each row.
  await expect(length).toContainText('État au 15/10/2026')
  await expect(length.getByRole('link', { name: 'SNCF Réseau' })).toBeVisible()
  expect(new URL(page.url()).searchParams.get('cmp')).toBe('53,84')

  await page.getByRole('button', { name: 'Retirer Auvergne-Rhône-Alpes de la comparaison' }).click()
  await expect(table).toBeHidden()
  await expect(page.getByRole('heading', { name: 'Bretagne' })).toBeVisible()
})

test('départements can be compared too', async ({ page }) => {
  const requested = await setup(page, '/?v=dashboard')
  await page.getByRole('combobox', { name: 'Niveau' }).selectOption({ label: 'Départements' })
  await page.getByRole('combobox', { name: 'Territoire' }).selectOption({ label: 'Rhône' })
  await page.getByRole('combobox', { name: 'Comparer avec' }).selectOption({ label: 'Ardèche' })

  await expect(comparison(page).getByRole('columnheader')).toHaveText(['Indicateur', 'Rhône', 'Ardèche'])
  await expect(comparison(page).getByRole('row', { name: /Densité/ })).toContainText('0,127')
  expect(requested.some((u) => u.pathname === '/api/v1/stats/departements')).toBe(true)
  const params = new URL(page.url()).searchParams
  expect([params.get('niveau'), params.get('cmp')]).toEqual(['dep', '69,07'])
})
