import { describe, expect, it } from 'vitest'
import { type BBox, containsBBox, padBBox, shouldFetch } from './viewport'

const lyon: BBox = [4.7, 45.7, 4.9, 45.8]

describe('padBBox', () => {
  it('extends each side by the given ratio of the span', () => {
    expect(padBBox([0, 40, 2, 42], 0.5)).toEqual([-1, 39, 3, 43])
  })

  it('stays within valid lon/lat bounds', () => {
    expect(padBBox([-179, -89, 179, 89], 1)).toEqual([-180, -90, 180, 90])
  })
})

describe('containsBBox', () => {
  it('is true for an inner box and false for one that sticks out', () => {
    expect(containsBBox([4, 45, 5, 46], lyon)).toBe(true)
    expect(containsBBox([4.8, 45, 5, 46], lyon)).toBe(false)
  })
})

describe('shouldFetch', () => {
  it('fetches when nothing is loaded yet', () => {
    expect(shouldFetch(undefined, lyon, 8)).toBe(true)
  })

  it('reuses a complete load that covers the view', () => {
    expect(shouldFetch({ bbox: [4, 45, 5, 46], complete: true, zoom: 8 }, lyon, 11)).toBe(false)
  })

  it('fetches again when the view leaves the loaded area', () => {
    expect(shouldFetch({ bbox: [4, 45, 4.8, 46], complete: true, zoom: 8 }, lyon, 8)).toBe(true)
  })

  it('reuses a truncated load while panning at the same zoom', () => {
    expect(shouldFetch({ bbox: [4, 45, 5, 46], complete: false, zoom: 8 }, lyon, 8.3)).toBe(false)
  })

  it('reloads a truncated load after zooming in, to show what was cut', () => {
    expect(shouldFetch({ bbox: [4, 45, 5, 46], complete: false, zoom: 8 }, lyon, 9)).toBe(true)
  })
})
