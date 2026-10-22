import { expect, test, type Page } from '@playwright/test'
import { fixture, mockApi, type Reply } from './mock-api'

async function setup(page: Page, path: string, forecasts: Reply = fixture('analytics-previsions.json')) {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/stats/overview': fixture('stats-overview.json'),
    '/api/v1/stats/regions': fixture('stats-regions.json'),
    '/api/v1/stats/departements': fixture('stats-departements.json'),
    '/api/v1/analytics/previsions': forecasts,
  })
  await page.goto(path)
}

const evolution = (page: Page, name: string) => page.getByRole('figure', { name: `Évolution — ${name}` })
// The projection is the only dashed line of a chart.
const projection = (page: Page, name: string) => evolution(page, name).locator('path[stroke-dasharray="5 4"]')

test('a forecast is drawn under its series with its model, training points and backtest', async ({ page }) => {
  await setup(page, '/?v=dashboard&cmp=84')
  const chart = evolution(page, "Production d'électricité")
  const note = chart.getByRole('note', { name: 'Prévision' })
  await expect(note).toContainText('Prévision 2026 – 2028')
  await expect(note).toContainText('Modèle retenu : régression linéaire sur le temps ; 11 années d\'apprentissage (2008 – 2025)')
  await expect(note).toContainText('Backtest walk-forward à un an sur 8 années : MAE 812 GWh')
  await expect(note).toContainText(/baseline : MAE 1\s350 GWh/)
  await expect(projection(page, "Production d'électricité")).toHaveCount(1)
  // The limits are said once for every chart.
  await expect(page.getByText(/Prévisions indicatives : séries annuelles courtes/)).toBeVisible()

  await chart.getByText('Modèles comparés').click()
  const models = chart.getByRole('table', { name: 'Modèles comparés' })
  await expect(models.getByRole('row')).toHaveCount(4)
  await expect(models.getByRole('row', { name: /retenu/ })).toContainText('régression linéaire sur le temps')
})

test('each filière has its own forecast, or says why it has none', async ({ page }) => {
  await setup(page, '/?v=dashboard&cmp=84')
  const name = "Production d'électricité"
  const note = evolution(page, name).getByRole('note', { name: 'Prévision' })
  const filiere = page.getByRole('combobox', { name: `Filière — ${name}` })

  await filiere.selectOption({ label: 'Solaire' })
  await expect(note).toContainText('MAE 119 GWh')
  await expect(projection(page, name)).toHaveCount(1)

  // A model that does not beat the baseline is not shown as a forecast.
  await filiere.selectOption({ label: 'Hydraulique' })
  await expect(note).toContainText('Pas de prévision : aucun modèle ne fait nettement mieux que la baseline')
  await expect(note).toContainText('sur 8 années (MAE de la baseline : 613 GWh)')
  await expect(projection(page, name)).toHaveCount(0)

  // A forecast computed before the last published year is not drawn.
  await filiere.selectOption({ label: 'Nucléaire' })
  await expect(note).toContainText("calculée sur les données jusqu'à 2024")
  await expect(projection(page, name)).toHaveCount(0)
})

test('a series too short for a backtest has no forecast', async ({ page }) => {
  await setup(page, '/?v=dashboard')
  const name = 'Puissance installée par filière'
  await expect(evolution(page, name).getByRole('note', { name: 'Prévision' })).toContainText(
    'Pas de prévision : 3 années publiées, trop peu pour valider un modèle par backtest.',
  )
  await expect(projection(page, name)).toHaveCount(0)
})

test('forecasts not computed yet leave the series as published', async ({ page }) => {
  await setup(page, '/?v=dashboard&cmp=84', {
    status: 404,
    body: { error: { code: 'not_found', message: 'analyse inconnue ou pas encore calculée : previsions' } },
  })
  const name = "Production d'électricité"
  await expect(evolution(page, name).getByRole('note', { name: 'Prévision' })).toHaveText('Prévisions pas encore calculées.')
  await expect(evolution(page, name)).toContainText('2008 – 2025')
  await expect(projection(page, name)).toHaveCount(0)
})
