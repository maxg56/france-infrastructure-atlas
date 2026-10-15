import type { Page, Route } from '@playwright/test'
import { readFileSync } from 'node:fs'

type Json = Record<string, unknown> | unknown[]

/** Loads a JSON fixture from e2e/fixtures. */
export function fixture(name: string): Json {
  return JSON.parse(readFileSync(new URL(`./fixtures/${name}`, import.meta.url), 'utf8')) as Json
}

/** Minimal style so MapLibre renders without reaching the real basemap. */
const basemapStyle = {
  version: 8,
  sources: {},
  layers: [{ id: 'background', type: 'background', paint: { 'background-color': '#0b1220' } }],
}

export type ApiRoutes = Record<string, Json | { status: number; body: Json }>

/**
 * Serves /api/** from the given routes (keyed by path, e.g. "/api/v1/layers")
 * and keeps the test offline: the basemap style is stubbed, any other
 * external request is aborted, and unknown API routes fail with 404.
 */
export async function mockApi(page: Page, routes: ApiRoutes): Promise<void> {
  await page.route(
    (url) => url.hostname !== 'localhost',
    (route: Route) =>
      route.request().url().endsWith('style.json')
        ? route.fulfill({ json: basemapStyle })
        : route.abort(),
  )
  await page.route('**/api/**', (route: Route) => {
    const path = new URL(route.request().url()).pathname
    const entry = routes[path]
    if (entry === undefined) {
      return route.fulfill({
        status: 404,
        json: { error: { code: 'not_found', message: `no fixture for ${path}` } },
      })
    }
    if (!Array.isArray(entry) && typeof entry.status === 'number' && 'body' in entry) {
      return route.fulfill({ status: entry.status, json: entry.body })
    }
    return route.fulfill({ json: entry })
  })
}
