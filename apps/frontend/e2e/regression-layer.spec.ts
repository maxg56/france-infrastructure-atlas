import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { readPngText } from '../src/export/png'
import { jumpTo, mapIdle, renderedSource, screenPoint } from './map'
import { fixture, mockApi } from './mock-api'

// The fixtures come from a run of the regression analysis on synthetic data
// (96 square départements), served by the API: the catalog, a tile and some
// rows of the results as it returns them.
const LAYER = 'regression-residus'
const LABEL = 'Résidus de la régression'
// The centre of the département 73 of the fixture: far above the model's
// expectation (studentized residual +3,2), influential.
const DEP_73: [number, number] = [-3, 47.3]

// The territories of the default fixture, and Savoie (73) for its sheet's title.
function regions() {
  const r = fixture('regions.json') as { departements: unknown[] }
  return { ...r, departements: [...r.departements, { code: '73', nom: 'Savoie', region: '84', bbox: [5.62, 45.05, 7.19, 45.94] }] }
}

async function setup(page: Page, query = '') {
  await mockApi(page, {
    '/api/v1/regions': regions(),
    '/api/v1/layers': fixture('catalog-regression.json'),
    '/api/v1/analytics/regression': fixture('regression.json'),
    '/api/v1/datasets': fixture('datasets-regression.json'),
  })
  await page.route('**/api/v1/tiles/**', (route) => {
    const url = new URL(route.request().url())
    return url.pathname === `/api/v1/tiles/${LAYER}/6/31/22`
      ? route.fulfill({
          body: readFileSync(new URL('./fixtures/regression-residus-6-31-22.mvt', import.meta.url)),
          contentType: 'application/vnd.mapbox-vector-tile',
        })
      : route.fulfill({ status: 204 })
  })
  await page.goto(`/${query}`)
  await mapIdle(page)
}

const panel = (page: Page) => page.getByRole('complementary', { name: 'Couches' })
const item = (page: Page) =>
  page.getByRole('group', { name: 'Analyses territoriales' }).getByRole('listitem').filter({ hasText: LABEL })
const sheet = (page: Page) => page.getByRole('complementary', { name: 'Détails' })

async function show(page: Page) {
  await panel(page).getByRole('checkbox', { name: LABEL }).check()
  await jumpTo(page, DEP_73, 6)
  await expect.poll(async () => (await renderedSource(page, `layer:${LAYER}`, LAYER))?.points).toBeGreaterThan(0)
}

test('the residuals colour the départements by a diverging ramp centred on 0, with its legend', async ({ page }) => {
  await setup(page)
  await show(page)

  const fill = JSON.stringify(await page.evaluate((id) => window.__atlasMap!.getPaintProperty(id, 'fill-color'), `layer:${LAYER}:fill`))
  expect(fill).toContain('"interpolate"')
  expect(fill).toContain('"residu_studentise"')
  expect(fill).toContain('#2166ac')
  expect(fill).toContain('#f7f7f7')
  expect(fill).toContain('#b2182b')
  const stops = page.getByRole('list', { name: `Couleurs de ${LABEL}` }).getByRole('listitem')
  await expect(stops).toHaveText(['≤ -2', '-1', '0 (neutre)', '1', '≥ 2', 'Sans valeur'])
  await expect(item(page)).toContainText('Analyse calculée le 22/10/2026 (méthode v1)')
})

test("a département's sheet gives its residual, the model's expectation and the limitations", async ({ page }) => {
  await setup(page)
  await show(page)
  await mapIdle(page)

  const { x, y } = await screenPoint(page, DEP_73)
  await page.mouse.click(x, y)

  await expect(sheet(page).getByRole('heading', { level: 2 })).toHaveText('Savoie (73)')
  const values = sheet(page).getByRole('region', { name: 'Valeurs du territoire' })
  await expect(values).toContainText('Capacité renouvelable installée')
  await expect(values).toContainText('386,96 MW')
  await expect(values).toContainText('Capacité attendue par le modèle')
  await expect(values).toContainText('61,8 MW')
  await expect(values).toContainText('Résidu studentisé')
  await expect(values).toContainText('3,15')
  await expect(values).toContainText('Département influent')
  const source = sheet(page).getByRole('region', { name: 'Source' })
  await expect(source).toContainText('Analyse « regression » de l\'atlas, méthode v1')
  await expect(source).toContainText('INSEE (recensement de la population) — Populations légales des départements')
  await expect(source).toContainText('Association statistique, pas causalité')
})

test('filtering the studentized residual reloads the tiles with the bound', async ({ page }) => {
  await setup(page)
  const tiles: URL[] = []
  page.on('request', (r) => {
    if (r.url().includes(`/api/v1/tiles/${LAYER}/`)) tiles.push(new URL(r.url()))
  })
  await show(page)

  await item(page).getByRole('spinbutton', { name: 'Résidu studentisé minimum' }).fill('2')

  await expect.poll(() => tiles.some((u) => u.searchParams.get('attr.residu_studentise.min') === '2')).toBe(true)
})

test('the residuals are not exported as a file, and the PNG lists the stops of the ramp', async ({ page }) => {
  await setup(page, `?couches=${LAYER}&c=${DEP_73.join(',')}&z=6`)
  await page.getByRole('button', { name: 'Exporter' }).click()
  const dialog = page.getByRole('dialog', { name: 'Exporter les données' })
  await expect(dialog).toContainText("Résultats d'une analyse, dérivés de ses sources")
  await expect(dialog.getByRole('link', { name: new RegExp(LABEL) })).toHaveCount(0)

  const [file] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Image PNG de la carte' }).click()])
  const text = readPngText(new Uint8Array(readFileSync((await file.path())!)))
  expect(text.Description).toContain(`${LABEL} ; ≤ -2 ; -1 ; 0 (neutre) ; 1 ; ≥ 2 ; Sans valeur`)
  expect(text.Copyright).toContain("Résidus : analyse de l'atlas")
})
