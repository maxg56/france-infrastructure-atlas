import { expect, test, type Page } from '@playwright/test'
import { jumpTo, mapIdle } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

const LYON: [number, number] = [4.83, 45.75]

async function setup(page: Page) {
  const requested = await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
  })
  await page.goto('/')
  await mapIdle(page)
  await page.getByRole('checkbox', { name: 'Installations de production' }).check()
  await jumpTo(page, LYON, 9)
  return requested
}

const layerItem = (page: Page) =>
  page
    .getByRole('complementary', { name: 'Couches' })
    .getByRole('listitem')
    .filter({ hasText: 'Installations de production' })

const lastRequest = (requested: URL[]) =>
  requested.filter((u) => u.searchParams.get('layer') === 'production-installations').at(-1)!

test('filter controls come from the catalog, and the count covers the visible area', async ({ page }) => {
  await setup(page)
  const item = layerItem(page)

  const filiere = item.getByRole('group', { name: 'Filière' })
  await expect(filiere.getByRole('checkbox')).toHaveCount(3)
  await expect(item.getByRole('spinbutton', { name: 'Puissance installée minimum (MW)' })).toBeVisible()
  await expect(item.getByRole('spinbutton', { name: 'Puissance installée maximum (MW)' })).toBeVisible()
  // The 12 Lyon installations; Cruas and the Rance are out of view.
  await expect(item.getByText('12 dans la vue')).toBeVisible()
})

test('changing a filter reloads with attr.* parameters and updates the count', async ({ page }) => {
  const requested = await setup(page)
  const item = layerItem(page)

  await item.getByRole('group', { name: 'Filière' }).getByRole('checkbox', { name: 'Nucléaire' }).check()
  await expect.poll(() => lastRequest(requested).searchParams.get('attr.subcategory')).toBe('nucleaire')
  await expect(item.getByText('0 dans la vue')).toBeVisible()

  await item.getByRole('group', { name: 'Filière' }).getByRole('checkbox', { name: 'Hydraulique' }).check()
  await expect
    .poll(() => lastRequest(requested).searchParams.get('attr.subcategory'))
    .toBe('nucleaire,hydraulique')
  await expect(item.getByText('12 dans la vue')).toBeVisible()

  await item.getByRole('spinbutton', { name: 'Puissance installée minimum (MW)' }).fill('15')
  await expect.poll(() => lastRequest(requested).searchParams.get('attr.puissance_mw.min')).toBe('15')
  // Lyon installations are 10 to 21 MW.
  await expect(item.getByText('7 dans la vue')).toBeVisible()
})

test('resetting the filters returns to the neutral state', async ({ page }) => {
  const requested = await setup(page)
  const item = layerItem(page)
  await expect(item.getByRole('button', { name: 'Réinitialiser les filtres' })).toBeHidden()

  await item.getByRole('spinbutton', { name: 'Puissance installée maximum (MW)' }).fill('12')
  await expect(item.getByText('3 dans la vue')).toBeVisible()

  await item.getByRole('button', { name: 'Réinitialiser les filtres' }).click()

  await expect(item.getByRole('spinbutton', { name: 'Puissance installée maximum (MW)' })).toHaveValue('')
  await expect(item.getByText('12 dans la vue')).toBeVisible()
  const last = lastRequest(requested)
  expect([...last.searchParams.keys()].filter((k) => k.startsWith('attr.'))).toEqual([])
  await expect(item.getByRole('button', { name: 'Réinitialiser les filtres' })).toBeHidden()
})

test('points are sized by installed power', async ({ page }) => {
  await setup(page)
  const radius = await page.evaluate(() =>
    window.__atlasMap!.getPaintProperty('layer:production-installations:points', 'circle-radius'),
  )
  expect(JSON.stringify(radius)).toContain('puissance_mw')
})

test('emptying a bound removes it', async ({ page }) => {
  const requested = await setup(page)
  const item = layerItem(page)
  const min = item.getByRole('spinbutton', { name: 'Puissance installée minimum (MW)' })

  await min.fill('15')
  await expect(item.getByText('7 dans la vue')).toBeVisible()
  await min.fill('')

  await expect(item.getByText('12 dans la vue')).toBeVisible()
  expect(lastRequest(requested).searchParams.has('attr.puissance_mw.min')).toBe(false)
})

test('a minimum above the maximum is flagged instead of breaking the layer', async ({ page }) => {
  await setup(page)
  const item = layerItem(page)

  await item.getByRole('spinbutton', { name: 'Puissance installée minimum (MW)' }).fill('500')
  await item.getByRole('spinbutton', { name: 'Puissance installée maximum (MW)' }).fill('50')

  await expect(item.getByRole('alert')).toHaveText('Le minimum dépasse le maximum : filtre ignoré.')
  await expect(item.getByText('12 dans la vue')).toBeVisible()
})
