import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { readPngText } from '../src/export/png'
import { jumpTo, mapIdle, screenPoint } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

const PART_DIEU: [number, number] = [4.8597, 45.7606]
const LYON_PLANTS: [number, number] = [4.818, 45.752]

async function setup(page: Page, view: string) {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
    '/api/v1/infrastructures/sncf-gares:lyon-part-dieu': {
      ...(fixture('detail-cruas.json') as Record<string, unknown>),
      id: 'sncf-gares:lyon-part-dieu',
      layer: 'gares',
      properties: { name: 'Lyon Part-Dieu', dataset: 'sncf-gares', subcategory: 'gare-nationale' },
      context: null,
      merged: [],
    },
  })
  await page.goto(view)
  await mapIdle(page)
}

/** Icons drawn on the map for a layer. */
const renderedIcons = (page: Page, layer: string) =>
  page.evaluate((id) => {
    const map = window.__atlasMap!
    return map.getLayer(id) ? map.queryRenderedFeatures({ layers: [id] }).length : 0
  }, `layer:${layer}:icons`)

const atPartDieu = '/?couches=gares&c=4.8597,45.7606&z=14'
const details = (page: Page) => page.getByRole('complementary', { name: 'Détails' })

test('the legend shows the icon of each active layer and of each value with an icon', async ({ page }) => {
  await setup(page, '/?couches=production-installations,gares')
  const legend = page.getByRole('region', { name: 'Légende' })

  await expect(legend.getByRole('listitem').filter({ hasText: 'Gares' }).getByRole('img', { name: 'Icône gare' })).toBeVisible()
  await expect(legend.getByRole('img', { name: 'Icône centrale électrique' })).toBeVisible()
  const values = legend.getByRole('list', { name: 'Symboles de Installations de production' })
  await expect(values.getByRole('listitem')).toHaveText(['Nucléaire', 'Hydraulique'])
  await expect(values.getByRole('img', { name: 'Icône nucléaire' })).toBeVisible()
  await expect(values.getByRole('img', { name: 'Icône hydraulique' })).toBeVisible()
})

test('hovering a station shows its icon next to its name; clicking opens its sheet', async ({ page }) => {
  await setup(page, atPartDieu)
  await expect.poll(() => renderedIcons(page, 'gares')).toBe(1)
  const { x, y } = await screenPoint(page, PART_DIEU)

  await page.mouse.move(x, y)
  const tooltip = page.getByRole('tooltip')
  await expect(tooltip).toContainText('Lyon Part-Dieu')
  await expect(tooltip).toContainText('Nationale (A)')
  await expect(tooltip.getByRole('img', { name: 'Icône gare' })).toBeVisible()

  await page.mouse.click(x, y)
  await expect(details(page).getByRole('heading', { name: 'Lyon Part-Dieu' })).toBeVisible()
})

test('the keyboard crosshair opens a station', async ({ page }) => {
  await setup(page, atPartDieu)
  await expect.poll(() => renderedIcons(page, 'gares')).toBe(1)

  await page.locator('canvas.maplibregl-canvas').focus()
  await page.keyboard.press('Enter')
  await expect(details(page).getByRole('heading', { name: 'Lyon Part-Dieu' })).toBeVisible()
})

test('after a basemap change, the icons are still drawn and clickable', async ({ page }) => {
  await setup(page, atPartDieu)
  await expect.poll(() => renderedIcons(page, 'gares')).toBe(1)

  await page.getByRole('combobox', { name: 'Fond de carte' }).selectOption({ label: 'Plan IGN' })
  await expect.poll(() => new URL(page.url()).searchParams.get('fond')).toBe('plan-ign')
  await mapIdle(page)
  await expect.poll(() => renderedIcons(page, 'gares')).toBe(1)

  const { x, y } = await screenPoint(page, PART_DIEU)
  await page.mouse.click(x, y)
  await expect(details(page).getByRole('heading', { name: 'Lyon Part-Dieu' })).toBeVisible()
})

test('the filière filter updates the icons drawn at once', async ({ page }) => {
  await setup(page, '/?couches=production-installations')
  // Above the cluster radius: the 12 Lyon installations are single icons.
  await jumpTo(page, LYON_PLANTS, 13)
  await expect.poll(() => renderedIcons(page, 'production-installations')).toBe(12)

  await page.getByRole('group', { name: 'Filière' }).getByRole('checkbox', { name: 'Nucléaire' }).check()
  await expect.poll(() => renderedIcons(page, 'production-installations')).toBe(0)
})

test('the PNG of the map names the icons in its legend', async ({ page }) => {
  await setup(page, '/?couches=production-installations,gares&c=4.83,45.75&z=9')
  await page.getByRole('button', { name: 'Exporter' }).click()
  const [file] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Image PNG de la carte' }).click(),
  ])
  const text = readPngText(new Uint8Array(readFileSync((await file.path())!)))
  expect(text.Description).toContain('Installations de production (icône centrale électrique)')
  expect(text.Description).toContain('Nucléaire (icône nucléaire)')
  expect(text.Description).toContain('Gares (icône gare)')
})
