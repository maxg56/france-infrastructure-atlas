import { expect, test } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { readPngText } from '../src/export/png'
import { mapIdle } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

test('the PNG of the map holds the legend and the attributions of the visible layers', async ({ page }) => {
  const catalog = fixture('catalog-features.json') as { layers: Record<string, unknown>[] }
  catalog.layers = catalog.layers.map((l) =>
    l.id === 'production-installations' ? { ...l, attribution: 'Installations de production : © ODRE — Licence Ouverte' } : l,
  )
  await mockApi(page, {
    '/api/v1/layers': catalog,
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
  })
  await page.goto('/?couches=production-installations&c=4.83,45.75&z=9')
  await mapIdle(page)
  const canvasHeight = await page.evaluate(() => window.__atlasMap!.getCanvas().height)

  await page.getByRole('button', { name: 'Exporter' }).click()
  const [file] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Image PNG de la carte' }).click(),
  ])
  expect(file.suggestedFilename()).toBe('atlas-carte.png')
  const png = new Uint8Array(readFileSync((await file.path())!))

  const text = readPngText(png)
  expect(text.Description).toContain('Installations de production')
  expect(text.Copyright).toContain('Installations de production : © ODRE')
  // The legend and attributions are drawn in a band below the map.
  const height = new DataView(png.buffer).getUint32(20)
  expect(height).toBeGreaterThan(canvasHeight)
})

test('layers not drawn at the current zoom are left out of the image legend', async ({ page }) => {
  const catalog = fixture('catalog-features.json') as { layers: Record<string, unknown>[] }
  catalog.layers = catalog.layers.map((l) => (l.id === 'gares' ? { ...l, minZoom: 12 } : l))
  await mockApi(page, {
    '/api/v1/layers': catalog,
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
  })
  await page.goto('/?couches=production-installations,gares&c=4.83,45.75&z=9')
  await mapIdle(page)
  await page.getByRole('button', { name: 'Exporter' }).click()
  const [file] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Image PNG de la carte' }).click(),
  ])
  const text = readPngText(new Uint8Array(readFileSync((await file.path())!)))
  expect(text.Description).toContain('Installations de production')
  expect(text.Description).not.toContain('Gares')
})
