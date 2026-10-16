import { expect, test } from '@playwright/test'
import { jumpTo, mapIdle } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

test('the export uses the current view and filters, and greys out layers that cannot be exported', async ({ page }) => {
  const catalog = fixture('catalog-features.json') as { layers: Record<string, unknown>[] }
  // The stations' licence does not allow redistribution, in this test.
  catalog.layers = catalog.layers.map((l) => (l.id === 'gares' ? { ...l, exportAllowed: false } : l))
  await mockApi(page, {
    '/api/v1/layers': catalog,
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
  })
  await page.goto('/?couches=production-installations,gares&f.production-installations=subcategory:e:nucleaire&region=84')
  await mapIdle(page)
  await jumpTo(page, [4.83, 45.75], 9)

  await page.getByRole('button', { name: 'Exporter' }).click()
  const menu = page.getByRole('dialog', { name: 'Exporter les données' })

  const csv = menu.getByRole('link', { name: 'CSV — Installations de production' })
  const href = new URL((await csv.getAttribute('href'))!, page.url())
  expect(href.pathname).toBe('/api/v1/export')
  expect(href.searchParams.get('layer')).toBe('production-installations')
  expect(href.searchParams.get('format')).toBe('csv')
  expect(href.searchParams.get('attr.subcategory')).toBe('nucleaire')
  expect(href.searchParams.get('region')).toBe('84')
  const [minLon, minLat, maxLon, maxLat] = href.searchParams.get('bbox')!.split(',').map(Number)
  expect(minLon! < 4.83 && maxLon! > 4.83 && minLat! < 45.75 && maxLat! > 45.75 && maxLon! - minLon! < 5).toBe(true)
  await expect(menu.getByRole('link', { name: 'GeoJSON — Installations de production' })).toHaveAttribute(
    'href',
    /format=geojson/,
  )

  const gares = menu.getByRole('listitem').filter({ hasText: 'Gares' })
  await expect(gares.getByRole('link')).toHaveCount(0)
  await expect(gares).toContainText("La licence de cette couche n'autorise pas la redistribution")
  await expect(menu).toContainText('Chaque fichier mentionne ses sources et licences.')

  await page.keyboard.press('Escape')
  await expect(menu).toBeHidden()
})

test('without an active layer, the export says what to do', async ({ page }) => {
  await mockApi(page, { '/api/v1/layers': fixture('catalog-features.json') })
  await page.goto('/')
  await page.getByRole('button', { name: 'Exporter' }).click()
  await expect(page.getByRole('dialog', { name: 'Exporter les données' })).toContainText('Activez une couche pour l’exporter.')
})
