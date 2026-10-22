import { describe, expect, it } from 'vitest'
import { signedDistanceField } from './raster'

describe('signedDistanceField', () => {
  it('is high inside the mask, at the cutoff on its edge and zero far outside', () => {
    const size = 32
    // A square from 8 to 23.
    const field = signedDistanceField((x, y) => x >= 8 && x < 24 && y >= 8 && y < 24, size)
    const at = (x: number, y: number) => field[y * size + x]!
    expect(at(16, 16)).toBe(255)
    // The edge lies between pixels 7 and 8, around 192.
    expect(at(8, 16)).toBeGreaterThan(192)
    expect(at(7, 16)).toBeLessThan(192)
    expect(at(0, 0)).toBe(0)
  })
})
