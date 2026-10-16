import { describe, expect, it } from 'vitest'
import { readPngText, withPngText } from './png'

// A valid 1×1 transparent PNG.
const PIXEL = Uint8Array.from(
  atob('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYGBgAAAABQABpfZFQAAAAABJRU5ErkJggg=='),
  (c) => c.charCodeAt(0),
)

describe('PNG text metadata', () => {
  it('round-trips UTF-8 text entries, before the image data', () => {
    const png = withPngText(PIXEL, { Copyright: '© ODRE — Licence Ouverte', Description: 'Légende : Nucléaire' })
    expect(readPngText(png)).toEqual({ Copyright: '© ODRE — Licence Ouverte', Description: 'Légende : Nucléaire' })
    // Still a PNG: same signature, and the original chunks follow.
    expect([...png.slice(0, 8)]).toEqual([...PIXEL.slice(0, 8)])
    expect(png.length).toBeGreaterThan(PIXEL.length)
  })

  it('writes correct chunk checksums', () => {
    const png = withPngText(PIXEL, { Title: 'Atlas' })
    // IHDR (13 bytes) then our iTXt chunk.
    const view = new DataView(png.buffer)
    const at = 8 + 12 + 13
    const length = view.getUint32(at)
    const type = new TextDecoder().decode(png.slice(at + 4, at + 8))
    expect(type).toBe('iTXt')
    const crc = view.getUint32(at + 8 + length)
    expect(crc).toBe(crc32(png.slice(at + 4, at + 8 + length)))
  })
})

// Reference CRC-32 (bitwise), independent from the implementation's table.
function crc32(bytes: Uint8Array): number {
  let c = 0xffffffff
  for (const b of bytes) {
    c ^= b
    for (let k = 0; k < 8; k++) c = c & 1 ? (c >>> 1) ^ 0xedb88320 : c >>> 1
  }
  return (c ^ 0xffffffff) >>> 0
}
