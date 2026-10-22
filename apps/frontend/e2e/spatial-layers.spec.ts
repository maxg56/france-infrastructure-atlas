import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { readPngText } from '../src/export/png'
import { jumpTo, mapIdle, renderedSource, screenPoint } from './map'
import { fixture, mockApi } from './mock-api'

// The fixtures come from runs of the three spatial analyses on synthetic data
// at the scale of metropolitan France (35 000 square communes, 96 square
// départements), served by the API: tiles and results as it returns them.
const TILES: Record<string, string> = {
  '/api/v1/tiles/accessibilite-communes/9/262/182': 'accessibilite-9-262-182.mvt',
  '/api/v1/tiles/regroupements-production/6/32/23': 'regroupements-6-32-23.mvt',
  '/api/v1/tiles/zones-eolien/6/32/22': 'zones-eolien-6-32-22.mvt',
}
const ACCESS = 'accessibilite-communes'
const CLUSTERS = 'regroupements-production'
const ZONES = 'zones-eolien'
// The centre of the commune 14957 of the fixture, near Lyon.
const COMMUNE: [number, number] = [4.8524, 45.7654]
// The second solar cluster, and the centre of the département 69 (a hot zone).
const SOLAR_2: [number, number] = [4.210881, 43.794634]
const DEP_69: [number, number] = [4.408, 48.35]

async function setup(page: Page, query = '') {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-spatial.json'),
    '/api/v1/analytics/accessibilite': fixture('accessibilite.json'),
    '/api/v1/analytics/regroupements': fixture('regroupements.json'),
    '/api/v1/analytics/autocorrelation': fixture('autocorrelation.json'),
  })
  const tiles: URL[] = []
  // Registered after mockApi, so it takes precedence for tiles.
  await page.route('**/api/v1/tiles/**', (route) => {
    const url = new URL(route.request().url())
    tiles.push(url)
    const file = TILES[url.pathname]
    return file
      ? route.fulfill({ body: readFileSync(new URL(`./fixtures/${file}`, import.meta.url)), contentType: 'application/vnd.mapbox-vector-tile' })
      : route.fulfill({ status: 204 })
  })
  await page.goto(`/${query}`)
  await mapIdle(page)
  return tiles
}

const panel = (page: Page) => page.getByRole('complementary', { name: 'Couches' })
const item = (page: Page, label: string) =>
  page.getByRole('group', { name: 'Analyses territoriales' }).getByRole('listitem').filter({ hasText: label })
const sheet = (page: Page) => page.getByRole('complementary', { name: 'Détails' })

/**
 * Clicks a position on the map and opens the sheet of the named feature: the
 * synthetic communes overlap, so a click can find several features.
 */
async function open(page: Page, at: [number, number], name: string) {
  const { x, y } = await screenPoint(page, at)
  await page.mouse.click(x, y)
  const choices = sheet(page).getByRole('list', { name: 'Éléments à cet endroit' })
  await expect(choices.or(sheet(page).getByRole('heading', { level: 2 }))).toBeVisible()
  if (await choices.isVisible()) await choices.getByRole('button', { name, exact: true }).click()
}

async function show(page: Page, label: string, layer: string, at: [number, number], zoom: number) {
  await panel(page).getByRole('checkbox', { name: label }).check()
  await jumpTo(page, at, zoom)
  await expect.poll(async () => (await renderedSource(page, `layer:${layer}`, layer))?.points).toBeGreaterThan(0)
}

test('the accessibility of the communes is a choropleth coloured by a continuous ramp, with its legend', async ({ page }) => {
  await setup(page)
  await show(page, 'Accessibilité des communes', ACCESS, COMMUNE, 9)

  const fill = JSON.stringify(await page.evaluate((id) => window.__atlasMap!.getPaintProperty(id, 'fill-color'), `layer:${ACCESS}:fill`))
  expect(fill).toContain('"interpolate"')
  expect(fill).toContain('"score"')
  expect(fill).toContain('#440154')
  const stops = page.getByRole('list', { name: 'Couleurs de Accessibilité des communes' }).getByRole('listitem')
  await expect(stops).toHaveText(['≤ 0', '25', '50', '75', '≥ 100', 'Sans valeur'])
  await expect(item(page, 'Accessibilité des communes')).toContainText('Analyse calculée le 22/10/2026 (méthode v1)')
})

test('filtering the score reloads the tiles with the bound', async ({ page }) => {
  const tiles = await setup(page)
  await show(page, 'Accessibilité des communes', ACCESS, COMMUNE, 9)

  await item(page, 'Accessibilité des communes').getByRole('spinbutton', { name: "Score d'accessibilité (sur 100) minimum" }).fill('60')

  await expect.poll(() => tiles.some((u) => u.pathname.includes(ACCESS) && u.searchParams.get('attr.score.min') === '60')).toBe(true)
})

test('clicking a commune opens its sheet: distances, nearest equipment and limitations', async ({ page }) => {
  await setup(page)
  await show(page, 'Accessibilité des communes', ACCESS, COMMUNE, 9)
  await mapIdle(page)

  await open(page, COMMUNE, 'Commune 14957')

  // The name column titles the sheet.
  await expect(sheet(page).getByRole('heading', { level: 2 })).toHaveText('Commune 14957 (45)')
  const values = sheet(page).getByRole('region', { name: 'Valeurs du territoire' })
  await expect(values).toContainText('Gare de voyageurs la plus proche')
  await expect(values).toContainText('rail-gares 2971')
  await expect(values).toContainText('6,95 km')
  const source = sheet(page).getByRole('region', { name: 'Source' })
  await expect(source).toContainText('Analyse « accessibilite » de l\'atlas, méthode v1')
  await expect(source).toContainText("Distances à vol d'oiseau depuis le centre de la commune")
})

test('the clusters are points of their own, sized by power and coloured by energy', async ({ page }) => {
  await setup(page)
  await show(page, 'Regroupements éoliens et solaires', CLUSTERS, SOLAR_2, 6)

  const radius = JSON.stringify(await page.evaluate((id) => window.__atlasMap!.getPaintProperty(id, 'circle-radius'), `layer:${CLUSTERS}:points`))
  expect(radius).toContain('puissance_mw')
  const energies = page.getByRole('list', { name: 'Symboles de Regroupements éoliens et solaires' }).getByRole('listitem')
  await expect(energies).toHaveText(['Éolien', 'Solaire'])

  await mapIdle(page)
  await open(page, SOLAR_2, 'Regroupement solaire 2 · Département 21')
  await expect(sheet(page).getByRole('heading', { level: 2 })).toHaveText('Regroupement solaire 2 · Département 21')
  await expect.poll(() => new URL(page.url()).searchParams.get('sel')).toBe(`${CLUSTERS}:solaire-2`)
  await expect(sheet(page).getByRole('region', { name: "Valeurs de l'objet" })).toContainText('Installations regroupées')
})

test('hot and cold zones colour the départements by their local Moran zone', async ({ page }) => {
  await setup(page)
  await show(page, "Zones chaudes et froides de l'éolien", ZONES, [4.85, 45.75], 6)

  const zones = page.getByRole('list', { name: "Symboles de Zones chaudes et froides de l'éolien" }).getByRole('listitem')
  await expect(zones).toHaveText([
    'Zone chaude (fort entouré de forts)',
    'Zone froide (faible entouré de faibles)',
    'Fort entouré de faibles',
    'Faible entouré de forts',
    'Non significatif',
  ])
  await jumpTo(page, DEP_69, 6)
  await open(page, DEP_69, 'Département 69')
  await expect(sheet(page).getByRole('heading', { level: 2 })).toHaveText('Rhône (69)')
  await expect(sheet(page).getByRole('region', { name: 'Valeurs du territoire' })).toContainText('Indice de Moran global (France)')
})

test('the PNG of the map lists the stops of the ramp', async ({ page }) => {
  await setup(page, `?couches=${ACCESS}&c=${COMMUNE.join(',')}&z=9`)
  await page.getByRole('button', { name: 'Exporter' }).click()
  const [file] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Image PNG de la carte' }).click()])
  const text = readPngText(new Uint8Array(readFileSync((await file.path())!)))
  expect(text.Description).toContain('Accessibilité des communes ; ≤ 0 ; 25 ; 50 ; 75 ; ≥ 100 ; Sans valeur')
  expect(text.Copyright).toContain('Accessibilité : analyse de l\'atlas')
})
