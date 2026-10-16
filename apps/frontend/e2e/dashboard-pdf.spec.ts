import { expect, test } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { fixture, mockApi } from './mock-api'

test("a région's PDF summary holds its KPIs, with units and periods, and the list of sources", async ({ page }) => {
  await mockApi(page, {
    '/api/v1/layers': fixture('catalog-features.json'),
    '/api/v1/stats/overview': fixture('stats-overview.json'),
    '/api/v1/stats/regions': fixture('stats-regions.json'),
  })
  await page.goto('/?v=dashboard&cmp=84')
  await expect(page.getByRole('heading', { name: 'Auvergne-Rhône-Alpes' })).toBeVisible()

  const [file] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Télécharger la synthèse PDF' }).click(),
  ])
  expect(file.suggestedFilename()).toBe('synthese-auvergne-rhone-alpes.pdf')
  // Uncompressed PDF text, in the standard fonts' Windows-1252 encoding;
  // parentheses are escaped in PDF strings.
  const pdf = new TextDecoder('windows-1252').decode(readFileSync((await file.path())!)).replaceAll(/\\([()])/g, '$1')
  expect(pdf.startsWith('%PDF-')).toBe(true)
  for (const text of [
    'Auvergne-Rhône-Alpes',
    'Puissance installée',
    '26 600 MW',
    'Installations de production',
    '1 290 installations',
    'État au 15/10/2026',
    'Production d\'électricité',
    '2008 – 2025',
    'Sources et licences',
    'ODRE (RTE, Enedis et gestionnaires de réseaux)',
    'Licence Ouverte v2.0 (Etalab)',
    'SNCF Gares & Connexions',
  ]) {
    expect(pdf, text).toContain(text)
  }
})
