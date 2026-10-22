import { DEFAULT_RADIUS } from '../symbol'
import { ICON_GRID, ICON_GRID_SHARE, ICONS, type IconName } from './drawings'

/** Raster pixels per CSS pixel: sharp on high-density screens and when scaled up. */
export const ICON_PIXEL_RATIO = 4
/** The image is the disc's square at the default radius. */
const SIZE = 2 * DEFAULT_RADIUS * ICON_PIXEL_RATIO
/** Distance (in raster pixels) over which the field goes from inside to outside. */
const SDF_RADIUS = 6
/** Field value at the edge, as MapLibre expects it: 1 - 0.25 (192/255). */
const SDF_CUTOFF = 0.25

/**
 * Signed distance field of a mask, in the encoding of MapLibre's SDF images:
 * 192/255 at the edge, more inside, down to 0 at SDF_RADIUS outside. Pixels
 * beyond the image are outside.
 */
export function signedDistanceField(inside: (x: number, y: number) => boolean, size: number): Uint8ClampedArray {
  const field = new Uint8ClampedArray(size * size)
  const isInside = (x: number, y: number) => x >= 0 && y >= 0 && x < size && y < size && inside(x, y)
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      const self = isInside(x, y)
      let nearest = SDF_RADIUS
      for (let dy = -SDF_RADIUS; dy <= SDF_RADIUS; dy++) {
        for (let dx = -SDF_RADIUS; dx <= SDF_RADIUS; dx++) {
          if (isInside(x + dx, y + dy) !== self) nearest = Math.min(nearest, Math.hypot(dx, dy))
        }
      }
      // The edge lies half-way between a pixel and its nearest opposite one.
      const distance = (self ? -1 : 1) * (nearest - 0.5)
      field[y * size + x] = Math.round(255 - 255 * (distance / SDF_RADIUS + SDF_CUTOFF))
    }
  }
  return field
}

const cache = new Map<IconName, ImageData>()

/** The icon as an SDF image for map.addImage (tinted on the map with icon-color). */
export function iconImage(name: IconName): ImageData {
  const cached = cache.get(name)
  if (cached) return cached
  const canvas = document.createElement('canvas')
  canvas.width = SIZE
  canvas.height = SIZE
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('canvas 2D indisponible')
  const scale = (SIZE * ICON_GRID_SHARE) / ICON_GRID
  const offset = (SIZE * (1 - ICON_GRID_SHARE)) / 2
  ctx.setTransform(scale, 0, 0, scale, offset, offset)
  ctx.fill(new Path2D(ICONS[name].path))
  const pixels = ctx.getImageData(0, 0, SIZE, SIZE).data
  const field = signedDistanceField((x, y) => (pixels[(y * SIZE + x) * 4 + 3] ?? 0) >= 128, SIZE)
  const image = new ImageData(SIZE, SIZE)
  field.forEach((value, i) => (image.data[i * 4 + 3] = value))
  cache.set(name, image)
  return image
}
