/** [minLon, minLat, maxLon, maxLat] in EPSG:4326. */
export type BBox = [number, number, number, number]

/** What a layer last loaded, and whether that load got every feature in it. */
export interface LoadedArea {
  bbox: BBox
  complete: boolean
  /** Zoom at which the load was made. */
  zoom: number
}

const clamp = (v: number, min: number, max: number) => Math.min(max, Math.max(min, v))

/** Extends each side by `ratio` of the box's span, so small pans reuse the load. */
export function padBBox([minLon, minLat, maxLon, maxLat]: BBox, ratio: number): BBox {
  const dLon = (maxLon - minLon) * ratio
  const dLat = (maxLat - minLat) * ratio
  return [
    clamp(minLon - dLon, -180, 180),
    clamp(minLat - dLat, -90, 90),
    clamp(maxLon + dLon, -180, 180),
    clamp(maxLat + dLat, -90, 90),
  ]
}

export function containsBBox(outer: BBox, inner: BBox): boolean {
  return outer[0] <= inner[0] && outer[1] <= inner[1] && outer[2] >= inner[2] && outer[3] >= inner[3]
}

/**
 * A view needs a request unless an earlier load covers it. A truncated load is
 * reused while panning, but reloaded once the user zooms in to see what was cut.
 */
export function shouldFetch(loaded: LoadedArea | undefined, view: BBox, zoom: number): boolean {
  if (!loaded || !containsBBox(loaded.bbox, view)) return true
  return !loaded.complete && zoom >= loaded.zoom + 0.5
}
