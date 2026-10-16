import { expect, test, type Locator, type Page } from '@playwright/test'
import { mapIdle, screenPoint } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

const CRUAS: [number, number] = [4.7597, 44.6578]

async function mock(page: Page) {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
    '/api/v1/infrastructures/odre-registre-production:cruas': fixture('detail-cruas.json'),
    '/api/v1/search': {
      results: [
        { type: 'commune', code: '07076', label: 'Cruas', context: 'Ardèche · Auvergne-Rhône-Alpes', bbox: [4.7587, 44.6568, 4.7607, 44.6588] },
      ],
    },
  })
}

/** Presses Tab until the locator has the focus, as a keyboard user would. */
async function tabTo(page: Page, target: Locator, max = 60) {
  for (let i = 0; i < max; i++) {
    if (await target.evaluate((el) => el === document.activeElement)) return
    await page.keyboard.press('Tab')
  }
  throw new Error('not reachable with Tab')
}

test.describe('on a smartphone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })

  test('the layers drawer opens over the map, and a feature sheet can be read', async ({ page }) => {
    await mock(page)
    await page.goto('/?c=4.7597,44.6578&z=13')
    await mapIdle(page)

    // On a phone, the open panel is a modal dialog.
    const layers = page.getByRole('dialog', { name: 'Couches' })
    await expect(page.locator('#layers-panel')).toBeHidden()
    await expect(page.locator('canvas.maplibregl-canvas')).toBeInViewport()

    await page.getByRole('button', { name: 'Couches' }).click()
    await expect(layers).toBeVisible()
    await layers.getByRole('checkbox', { name: 'Installations de production' }).check()
    await layers.getByRole('button', { name: 'Fermer le panneau des couches' }).click()
    await expect(page.locator('#layers-panel')).toBeHidden()
    await expect(page.getByRole('button', { name: 'Couches' })).toBeFocused()

    await expect
      .poll(() => page.evaluate(() => window.__atlasMap!.queryRenderedFeatures({ layers: ['layer:production-installations:points'] }).length))
      .toBeGreaterThan(0)
    const { x, y } = await screenPoint(page, CRUAS)
    await page.touchscreen.tap(x, y)

    const details = page.getByRole('complementary', { name: 'Détails' })
    await expect(details).toBeInViewport()
    await details.getByRole('button', { name: 'Cruas', exact: true }).click()
    await expect(details.getByRole('heading', { name: 'Cruas' })).toBeVisible()
    await details.getByRole('button', { name: 'Fermer la fiche' }).click()
    await expect(details).toBeHidden()
  })

  test('Escape closes the drawer', async ({ page }) => {
    await mock(page)
    await page.goto('/')
    await page.getByRole('button', { name: 'Couches' }).click()
    await expect(page.getByRole('dialog', { name: 'Couches' })).toBeVisible()
    // The page behind is inert while the dialog is open.
    await expect(page.locator('[inert] input[aria-label="Rechercher un lieu ou une infrastructure"]')).toHaveCount(1)
    await page.keyboard.press('Escape')
    await expect(page.locator('#layers-panel')).toBeHidden()
  })
})

test('search, layer and sheet with the keyboard alone', async ({ page }) => {
  await mock(page)
  await page.goto('/')
  await mapIdle(page)

  // Search: type, choose with the keyboard; the map centres on the place.
  const search = page.getByRole('combobox', { name: 'Rechercher un lieu' })
  await tabTo(page, search)
  await page.keyboard.type('cruas')
  await expect(page.getByRole('listbox', { name: 'Résultats de recherche' }).getByRole('option')).toHaveCount(1)
  await page.keyboard.press('Enter')
  await expect.poll(() => page.evaluate(() => window.__atlasMap!.getZoom())).toBeGreaterThan(12)
  await mapIdle(page)

  // Layer: reach the checkbox with Tab, toggle it with Space.
  const checkbox = page.getByRole('checkbox', { name: 'Installations de production' })
  await tabTo(page, checkbox)
  await page.keyboard.press('Space')
  await expect(checkbox).toBeChecked()

  // Map: focus it, Enter opens what is under the centre crosshair.
  await tabTo(page, page.locator('canvas.maplibregl-canvas'))
  await expect(page.getByTestId('crosshair')).toBeVisible()
  await expect
    .poll(() => page.evaluate(() => window.__atlasMap!.queryRenderedFeatures({ layers: ['layer:production-installations:points'] }).length))
    .toBeGreaterThan(0)
  await page.keyboard.press('Enter')

  const details = page.getByRole('complementary', { name: 'Détails' })
  const cruas = details.getByRole('button', { name: 'Cruas', exact: true })
  await expect(cruas).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(details.getByRole('heading', { name: 'Cruas' })).toBeVisible()

  // Escape closes the sheet, and the focus returns to the map.
  await page.keyboard.press('Escape')
  await expect(details).toContainText('Sélectionnez un élément')
  await expect(page.locator('canvas.maplibregl-canvas')).toBeFocused()
})

test('focus is visible', async ({ page }) => {
  await mock(page)
  await page.goto('/')
  const search = page.getByRole('combobox', { name: 'Rechercher un lieu' })
  await tabTo(page, search)
  const outline = await search.evaluate((el) => getComputedStyle(el).outlineStyle)
  expect(outline).not.toBe('none')
})
