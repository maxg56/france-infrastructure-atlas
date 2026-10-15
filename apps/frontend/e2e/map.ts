import type { Page } from '@playwright/test'
import type { Map as MapLibreMap } from 'maplibre-gl'

declare global {
  interface Window {
    __atlasMap?: MapLibreMap
  }
}

/** Waits until the map exists and has finished rendering its current state. */
export async function mapIdle(page: Page): Promise<void> {
  await page.waitForFunction(() => window.__atlasMap?.loaded() === true)
  await page.evaluate(
    () =>
      new Promise<void>((resolve) => {
        const map = window.__atlasMap!
        map.once('idle', () => resolve())
        map.triggerRepaint()
      }),
  )
}

export async function jumpTo(page: Page, center: [number, number], zoom: number): Promise<void> {
  await page.waitForFunction(() => window.__atlasMap?.loaded() === true)
  await page.evaluate(([c, z]) => window.__atlasMap!.jumpTo({ center: c, zoom: z }), [center, zoom] as const)
  await mapIdle(page)
}

/** Features of a source as currently rendered: clusters and single features. */
export async function renderedSource(page: Page, sourceId: string, sourceLayer?: string) {
  return page.evaluate(([id, layer]) => {
    const map = window.__atlasMap!
    if (!map.getSource(id)) return null
    const features = map.querySourceFeatures(id, layer ? { sourceLayer: layer } : {})
    return {
      clusters: features.filter((f) => f.properties.cluster).length,
      points: features.filter((f) => !f.properties.cluster).length,
    }
  }, [sourceId, sourceLayer] as const)
}

/** Page coordinates of a geographic position on the map. */
export async function screenPoint(page: Page, lngLat: [number, number]) {
  const projected = await page.evaluate((ll) => {
    const p = window.__atlasMap!.project(ll)
    return { x: p.x, y: p.y }
  }, lngLat)
  const box = await page.locator('canvas.maplibregl-canvas').boundingBox()
  return { x: box!.x + projected.x, y: box!.y + projected.y }
}
