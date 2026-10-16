import { expect, test, type Page } from '@playwright/test'
import { jumpTo, mapIdle, renderedSource, screenPoint } from './map'
import { fixture, infrastructuresByLayer, mockApi, type Reply } from './mock-api'

const CRUAS: [number, number] = [4.7597, 44.6578]

async function setup(page: Page, detail: Reply = fixture('detail-cruas.json')) {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/datasets': fixture('datasets.json'),
    '/api/v1/infrastructures': infrastructuresByLayer({
      'production-installations': fixture('production.json'),
      gares: fixture('gares.json'),
    }),
    '/api/v1/infrastructures/odre-registre-production:cruas': detail,
    '/api/v1/infrastructures/odre-registre-production:lyon-0': {
      ...(fixture('detail-cruas.json') as Record<string, unknown>),
      id: 'odre-registre-production:lyon-0',
      properties: { name: 'Centrale Lyon 0', dataset: 'odre-registre-production', subcategory: 'hydraulique' },
    },
  })
  await page.goto('/')
  await mapIdle(page)
  await page.getByRole('checkbox', { name: 'Installations de production' }).check()
  // Above clusterMaxZoom (12): stacked points are drawn on top of each other.
  await jumpTo(page, CRUAS, 13)
  await expect
    .poll(async () => (await renderedSource(page, 'layer:production-installations'))?.points)
    .toBeGreaterThan(0)
  await mapIdle(page)
}

const details = (page: Page) => page.getByRole('complementary', { name: 'Détails' })

test('hovering an installation shows its name and category', async ({ page }) => {
  await setup(page)
  const { x, y } = await screenPoint(page, CRUAS)
  await page.mouse.move(x, y)

  const tooltip = page.getByRole('tooltip')
  await expect(tooltip).toContainText('Cruas')
  await expect(tooltip).toContainText('Nucléaire')

  await page.mouse.move(x + 200, y + 200)
  await expect(tooltip).toBeHidden()
})

async function openCruas(page: Page) {
  const { x, y } = await screenPoint(page, CRUAS)
  await page.mouse.click(x, y)
  await details(page).getByRole('button', { name: 'Cruas', exact: true }).click()
}

test('clicking an installation opens its sheet, with source and licence', async ({ page }) => {
  await setup(page)
  await openCruas(page)

  const sheet = details(page)
  await expect(sheet.getByRole('heading', { name: 'Cruas' })).toBeVisible()
  await expect(sheet).toContainText('Nucléaire')
  await expect(sheet.getByRole('term').filter({ hasText: 'Puissance installée' })).toBeVisible()
  await expect(sheet).toContainText('915 MW')
  await expect(sheet).toContainText('3e sur 961 en Auvergne-Rhône-Alpes')
  await expect(sheet).toContainText('Ardèche')

  const source = sheet.getByRole('link', { name: 'Voir la source officielle' })
  await expect(source).toHaveAttribute('href', 'https://odre.opendatasoft.com/explore/dataset/registre/')
  await expect(source).toHaveAttribute('target', '_blank')
  await expect(sheet.getByRole('region', { name: 'Source', exact: true }).getByRole('link', { name: 'Licence Ouverte v2.0 (Etalab)' })).toBeVisible()
  await expect(sheet).toContainText('15 octobre 2026')
  // The same plant in another source (dedup).
  const others = sheet.getByRole('region', { name: 'Autres sources' })
  await expect(others).toContainText('Également décrit par ODRE (RTE, Enedis et gestionnaires de réseaux) (2 enregistrements)')
  await expect(others.getByRole('listitem')).toHaveText(['CRUA5N01 - GROUPE 01 — 915 MW', 'CRUA5N02 - GROUPE 02 — 915 MW'])

  await sheet.getByRole('button', { name: 'Fermer la fiche' }).click()
  await expect(sheet).toContainText('Sélectionnez un élément')
})

test('a single installation opens directly', async ({ page }) => {
  await setup(page)
  await jumpTo(page, [4.8, 45.74], 15)
  await mapIdle(page)
  const { x, y } = await screenPoint(page, [4.8, 45.74])
  await page.mouse.click(x, y)
  await expect(details(page).getByRole('heading', { name: 'Centrale Lyon 0' })).toBeVisible()
})

test('a sheet that cannot be loaded says so', async ({ page }) => {
  await setup(page, { status: 500, body: { error: { code: 'internal', message: 'boom' } } })
  await openCruas(page)

  await expect(details(page).getByRole('alert')).toContainText('Impossible de charger la fiche')
})

test('each layer shows its source, licence and update date', async ({ page }) => {
  await setup(page)
  const item = page
    .getByRole('group', { name: 'Production énergétique' })
    .getByRole('listitem')
    .filter({ hasText: 'Installations de production' })
  await expect(item).toContainText('Source : ODRE (RTE, Enedis et gestionnaires de réseaux)')
  await expect(item).toContainText('Licence Ouverte v2.0 (Etalab)')
  await expect(item).toContainText('mis à jour le 15/10/2026')
  // The last import failed: the previous data is kept, and the panel says so.
  await expect(item).toContainText('Dernière mise à jour en échec le 14/10/2026')
})

test('installations stacked at the same place are listed to choose from', async ({ page }) => {
  await setup(page)
  const { x, y } = await screenPoint(page, CRUAS)
  await page.mouse.click(x, y)

  const sheet = details(page)
  await expect(sheet).toContainText('2 éléments à cet endroit')
  const choices = sheet.getByRole('list', { name: 'Éléments à cet endroit' }).getByRole('button')
  await expect(choices).toHaveText(['Cruas', 'Cruas groupe 2'])

  await choices.first().click()
  await expect(sheet.getByRole('heading', { name: 'Cruas' })).toBeVisible()
  await sheet.getByRole('button', { name: 'Retour à la liste' }).click()
  await expect(choices).toHaveCount(2)
})

test('the sheet of a generalized layer says its position is approximate', async ({ page }) => {
  const catalog = fixture('catalog-features.json') as { layers: Record<string, unknown>[] }
  catalog.layers = catalog.layers.map((l) => (l.id === 'production-installations' ? { ...l, geometryPrecision: 0.01 } : l))
  await mockApi(page, {
    '/api/v1/layers': catalog,
    '/api/v1/infrastructures': infrastructuresByLayer({ 'production-installations': fixture('production.json') }),
    '/api/v1/infrastructures/odre-registre-production:cruas': fixture('detail-cruas.json'),
  })
  await page.goto('/?couches=production-installations&sel=odre-registre-production:cruas')
  await expect(details(page).getByRole('heading', { name: 'Cruas' })).toBeVisible()
  await expect(details(page)).toContainText('Position généralisée à environ 1 km.')
})
