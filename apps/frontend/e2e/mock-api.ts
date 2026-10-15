import type { Page, Route } from '@playwright/test'
import { readFileSync } from 'node:fs'

type Json = Record<string, unknown> | unknown[]
export type Reply = Json | { status: number; body: Json }

/** Loads a JSON fixture from e2e/fixtures. */
export function fixture(name: string): Json {
  return JSON.parse(readFileSync(new URL(`./fixtures/${name}`, import.meta.url), 'utf8')) as Json
}

/** Minimal style so MapLibre renders without reaching the real basemap. */
const basemapStyle = {
  version: 8,
  glyphs: 'https://glyphs.invalid/{fontstack}/{range}.pbf',
  sources: {},
  layers: [{ id: 'background', type: 'background', paint: { 'background-color': '#0b1220' } }],
}

/** A route is a fixed reply, or a function of the request URL. */
export type ApiRoutes = Record<string, Reply | ((url: URL) => Reply)>

function isStatusReply(r: Reply): r is { status: number; body: Json } {
  return !Array.isArray(r) && typeof r.status === 'number' && 'body' in r
}

/**
 * Serves /api/** from the given routes (keyed by path, e.g. "/api/v1/layers")
 * and keeps the test offline: the basemap style and glyphs are stubbed, any other
 * external request is aborted, and unknown API routes fail with 404.
 * Reference data every page loads (territories, datasets) has a default fixture.
 * Returns the list of API URLs requested, in order.
 */
export async function mockApi(
  page: Page,
  overrides: ApiRoutes,
  { basemap = true }: { basemap?: boolean } = {},
): Promise<URL[]> {
  const routes: ApiRoutes = {
    '/api/v1/regions': fixture('regions.json'),
    '/api/v1/datasets': fixture('datasets.json'),
    ...overrides,
  }
  const requested: URL[] = []
  await page.route(
    (url) => url.hostname !== 'localhost',
    (route: Route) => {
      const url = route.request().url()
      if (url.endsWith('style.json')) return basemap ? route.fulfill({ json: basemapStyle }) : route.abort()
      // An empty glyph range is valid: labels render as nothing, tiles still complete.
      if (url.startsWith('https://glyphs.invalid/')) {
        return route.fulfill({ body: Buffer.alloc(0), contentType: 'application/x-protobuf' })
      }
      return route.abort()
    },
  )
  await page.route('**/api/**', (route: Route) => {
    const url = new URL(route.request().url())
    requested.push(url)
    // Routes are keyed by decoded path (ids contain ':', which the client encodes).
    const entry = routes[decodeURIComponent(url.pathname)]
    if (entry === undefined) {
      return route.fulfill({
        status: 404,
        json: { error: { code: 'not_found', message: `no fixture for ${url.pathname}` } },
      })
    }
    const reply = typeof entry === 'function' ? entry(url) : entry
    return isStatusReply(reply)
      ? route.fulfill({ status: reply.status, json: reply.body })
      : route.fulfill({ json: reply })
  })
  return requested
}

type FixtureFeature = { geometry: { coordinates: [number, number] }; properties: Record<string, unknown> }

/** Applies the API's attr.* filters to a fixture feature, like the real API. */
function matchesAttributes(f: FixtureFeature, params: URLSearchParams): boolean {
  for (const [key, value] of params) {
    if (!key.startsWith('attr.')) continue
    const [attr, bound] = key.slice(5).split('.') as [string, string | undefined]
    const actual = f.properties[attr]
    if (bound === 'min' && !(typeof actual === 'number' && actual >= Number(value))) return false
    if (bound === 'max' && !(typeof actual === 'number' && actual <= Number(value))) return false
    if (bound === undefined && !value.split(',').includes(String(actual))) return false
  }
  return true
}

/** Answers /api/v1/infrastructures per layer, filtering fixtures by bbox and attributes. */
export function infrastructuresByLayer(layers: Record<string, Reply>) {
  return (url: URL): Reply => {
    const reply = layers[url.searchParams.get('layer') ?? '']
    if (reply === undefined) return { status: 400, body: { error: { code: 'invalid_parameter', message: 'layer' } } }
    if (isStatusReply(reply) || Array.isArray(reply)) return reply
    const bbox = url.searchParams.get('bbox')?.split(',').map(Number)
    const features = (reply.features as FixtureFeature[]).filter(
      (f) =>
        matchesAttributes(f, url.searchParams) &&
        (!bbox ||
          (f.geometry.coordinates[0] >= bbox[0]! &&
            f.geometry.coordinates[1] >= bbox[1]! &&
            f.geometry.coordinates[0] <= bbox[2]! &&
            f.geometry.coordinates[1] <= bbox[3]!)),
    )
    return { type: 'FeatureCollection', features, nextCursor: null, total: features.length }
  }
}
