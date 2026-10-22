import { expect, test, type Page } from '@playwright/test'
import { fixture, mockApi } from './mock-api'

async function setup(page: Page, path = '/', analyses: Record<string, string> = {}) {
  const routes = {
    'qualite_imports': 'analytics-qualite-imports.json',
    'qualite_aberrations': 'analytics-qualite-aberrations.json',
    'qualite_completude': 'analytics-qualite-completude.json',
    ...analyses,
  }
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    ...Object.fromEntries(Object.entries(routes).filter(([, file]) => file !== '').map(([name, file]) => [`/api/v1/analytics/${name}`, fixture(file)])),
  })
  await page.goto(path)
}

const section = (page: Page, name: string) => page.getByRole('region', { name })

test('the data quality page lists the drifts the current rule does not see', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Qualité des données' }).click()
  expect(new URL(page.url()).searchParams.get('v')).toBe('qualite')

  const imports = section(page, 'Imports')
  await expect(imports).toContainText('la règle actuelle (baisse de plus de 50 % d\'un import à l\'autre) signale 1 import')
  await expect(imports).toContainText('les cartes de contrôle en signalent 20, dont 20 que la règle ne voit pas')
  const alerts = imports.getByRole('list', { name: 'Alertes' }).getByRole('listitem')
  // The most recent first: the slow decline of the registre, with its source name.
  await expect(alerts.first()).toContainText('Registre national des installations de production')
  await expect(alerts.first()).toContainText('Volume importé · 05/10/2026 : 6 868')
  await expect(alerts.first()).toContainText('un point au-delà de 3 σ')
  await expect(alerts.first()).toContainText('non signalé par la règle des 50 %')
  await expect(imports.getByText('et 2 autres')).toBeVisible()

  // The chart of the source with the latest alert, its limits and their uncertainty.
  const volume = imports.getByRole('figure', { name: 'Carte de contrôle — Volume importé' })
  await expect(volume).toContainText('32 imports')
  await expect(volume).toContainText('estimées sur 20 points')
  await expect(volume).toContainText('(IC 95 %, zones colorées)')
  await expect(volume.locator('.recharts-reference-line')).toHaveCount(3)
})

test('each source has its control charts, and a short history has no limits', async ({ page }) => {
  await setup(page, '/?v=qualite')
  const imports = section(page, 'Imports')
  const source = imports.getByRole('combobox', { name: 'Source' })

  await source.selectOption('sncf-gares')
  const rejects = imports.getByRole('figure', { name: 'Carte de contrôle — Taux de rejet' })
  await expect(rejects).toContainText('estimées sur 9 points')

  await source.selectOption('wikidata-ports')
  const ports = imports.getByRole('figure', { name: 'Carte de contrôle — Volume importé' })
  await expect(ports).toContainText('Historique insuffisant : 3 imports, il en faut au moins 5')
  await expect(ports.locator('.recharts-reference-line')).toHaveCount(0)
})

test('outliers are compared by method, and completeness is shown by source and field', async ({ page }) => {
  await setup(page, '/?v=qualite')

  const outliers = section(page, 'Valeurs aberrantes')
  await expect(outliers).toContainText('3 valeurs signalées : 2 par les deux méthodes, 0 par l\'IQR seule')
  const rows = outliers.getByRole('table', { name: 'Valeurs aberrantes' }).getByRole('row')
  // Header, then the IQR alerts first.
  await expect(rows).toHaveCount(4)
  await expect(rows.nth(1)).toContainText('Puissance installée')
  await expect(rows.nth(1)).toContainText('IQR, Isolation Forest')
  await expect(rows.nth(3)).toContainText('nucleaire')

  const table = section(page, 'Complétude').getByRole('table', { name: 'Complétude' })
  await expect(table.getByRole('rowgroup').filter({ hasText: 'sncf-gares' })).toContainText('Score 83 %')
  await expect(table.getByRole('row', { name: /^exploitant/ })).toContainText('113 / 340')
  await expect(table.getByRole('row', { name: /^exploitant/ })).toContainText('33 %')
  const registre = table.getByRole('rowgroup').filter({ hasText: 'Registre national' })
  await expect(registre.getByRole('row', { name: /^Département/ })).toContainText('334 / 340')
  // 98.2 %, rounded down.
  await expect(registre.getByRole('row', { name: /^Département/ })).toContainText('98 %')
})

test('an analysis not computed yet says how to compute it', async ({ page }) => {
  await setup(page, '/?v=qualite', { qualite_aberrations: '' })
  await expect(section(page, 'Valeurs aberrantes')).toContainText(
    'Analyse pas encore calculée : docker compose run --rm analytics qualite_aberrations',
  )
  await expect(section(page, 'Imports').getByRole('list', { name: 'Alertes' })).toBeVisible()
})
