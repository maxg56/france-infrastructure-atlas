import { expect, test, type Page } from '@playwright/test'
import { jumpTo, mapIdle } from './map'
import { fixture, infrastructuresByLayer, mockApi } from './mock-api'

async function setup(page: Page) {
  const requested = await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/regions': fixture('regions.json'),
    '/api/v1/search': (url) =>
      url.searchParams.get('q')?.toLowerCase().startsWith('lyon')
        ? fixture('search-lyon.json')
        : { results: [] },
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
  })
  await page.goto('/')
  await mapIdle(page)
  return requested
}

const mapCenter = (page: Page) =>
  page.evaluate(() => {
    const c = window.__atlasMap!.getCenter()
    return { lng: c.lng, lat: c.lat, zoom: window.__atlasMap!.getZoom() }
  })

const search = (page: Page) => page.getByRole('combobox', { name: 'Rechercher un lieu' })

test('searching a commune and picking it zooms the map onto it', async ({ page }) => {
  await setup(page)

  await search(page).fill('lyon')
  const options = page.getByRole('listbox', { name: 'Résultats de recherche' }).getByRole('option')
  await expect(options).toHaveCount(2)
  await expect(options.first()).toContainText('Lyon')
  await expect(options.first()).toContainText('Rhône · Auvergne-Rhône-Alpes')

  await options.first().click()

  await expect(page.getByRole('listbox')).toBeHidden()
  await expect(search(page)).toHaveValue('Lyon')
  await expect
    .poll(async () => {
      const c = await mapCenter(page)
      return c.lng > 4.77 && c.lng < 4.9 && c.lat > 45.7 && c.lat < 45.81 && c.zoom > 9
    })
    .toBe(true)
})

test('search results can be chosen with the keyboard', async ({ page }) => {
  await setup(page)

  await search(page).fill('lyon')
  const results = page.getByRole('listbox', { name: 'Résultats de recherche' })
  await expect(results.getByRole('option')).toHaveCount(2)
  await search(page).press('ArrowDown')
  await expect(results.getByRole('option', { name: /Lyons-la-Forêt/ })).toHaveAttribute('aria-selected', 'true')
  await search(page).press('Enter')

  await expect(search(page)).toHaveValue('Lyons-la-Forêt')
  await expect.poll(async () => (await mapCenter(page)).lat).toBeGreaterThan(49.3)
})

test('a search without results says so, and Escape closes the list', async ({ page }) => {
  await setup(page)

  await search(page).fill('zzz')
  await expect(page.getByText('Aucun résultat')).toBeVisible()
  await search(page).press('Escape')
  await expect(page.getByText('Aucun résultat')).toBeHidden()
})

test('filtering by région and département zooms there and filters the layers', async ({ page }) => {
  const requested = await setup(page)
  const panel = page.getByRole('complementary', { name: 'Couches' })
  await panel.getByRole('checkbox', { name: 'Installations de production' }).check()

  await panel.getByRole('combobox', { name: 'Région' }).selectOption({ label: 'Bretagne' })
  await expect.poll(async () => (await mapCenter(page)).lng).toBeLessThan(-2)
  await expect
    .poll(() => requested.filter((u) => u.searchParams.get('region') === '53').length)
    .toBeGreaterThan(0)

  const departement = panel.getByRole('combobox', { name: 'Département' })
  await expect(departement.getByRole('option')).toHaveText(['Tous les départements', 'Finistère', 'Ille-et-Vilaine'])
  await departement.selectOption({ label: 'Ille-et-Vilaine' })
  await expect
    .poll(() => requested.filter((u) => u.searchParams.get('departement') === '35').length)
    .toBeGreaterThan(0)

  await panel.getByRole('combobox', { name: 'Région' }).selectOption({ label: 'Toute la France' })
  await expect(departement).toBeDisabled()
  const before = requested.length
  await jumpTo(page, [4.83, 45.75], 8)
  await expect
    .poll(() => requested.slice(before).filter((u) => u.pathname === '/api/v1/infrastructures').length)
    .toBeGreaterThan(0)
  const latest = requested.filter((u) => u.pathname === '/api/v1/infrastructures').at(-1)!
  expect(latest.searchParams.has('region') || latest.searchParams.has('departement')).toBe(false)
})
