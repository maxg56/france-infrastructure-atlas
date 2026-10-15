import { expect, test } from '@playwright/test'
import { jumpTo, renderedSource } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

test('an unreachable basemap does not prevent the layers from working', async ({ page }) => {
  await mockApi(
    page,
    {
      '/api/v1/layers': fixture('catalog-features.json'),
      '/api/v1/infrastructures': infrastructuresByLayer({ 'production-installations': fixture('production.json') }),
    },
    { basemap: false },
  )
  await page.goto('/')

  await expect(page.getByRole('region', { name: 'Carte' })).toContainText('Fond de carte indisponible')
  await page.getByRole('checkbox', { name: 'Installations de production' }).check()
  await jumpTo(page, [4.83, 45.75], 9)
  await expect
    .poll(async () => {
      const rendered = await renderedSource(page, 'layer:production-installations')
      return (rendered?.points ?? 0) + (rendered?.clusters ?? 0)
    })
    .toBeGreaterThan(0)
})
