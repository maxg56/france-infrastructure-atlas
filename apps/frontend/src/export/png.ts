// PNG text metadata (iTXt chunks): the map image carries its attributions
// and legend in the file itself, as well as drawn on it.

const CRC_TABLE = (() => {
  const t = new Uint32Array(256)
  for (let n = 0; n < 256; n++) {
    let c = n
    for (let k = 0; k < 8; k++) c = c & 1 ? (c >>> 1) ^ 0xedb88320 : c >>> 1
    t[n] = c >>> 0
  }
  return t
})()

function crc32(bytes: Uint8Array): number {
  let c = 0xffffffff
  for (const b of bytes) c = (CRC_TABLE[(c ^ b) & 0xff] ?? 0) ^ (c >>> 8)
  return (c ^ 0xffffffff) >>> 0
}

const SIGNATURE = 8
const encoder = new TextEncoder()

function chunk(type: string, data: Uint8Array): Uint8Array {
  const out = new Uint8Array(12 + data.length)
  const view = new DataView(out.buffer)
  view.setUint32(0, data.length)
  out.set(encoder.encode(type), 4)
  out.set(data, 8)
  view.setUint32(8 + data.length, crc32(out.subarray(4, 8 + data.length)))
  return out
}

/** The PNG with UTF-8 text entries (iTXt, uncompressed) right after its header. */
export function withPngText(png: Uint8Array, entries: Readonly<Record<string, string>>): Uint8Array {
  const view = new DataView(png.buffer, png.byteOffset, png.byteLength)
  const afterHeader = SIGNATURE + 12 + view.getUint32(SIGNATURE)
  const chunks = Object.entries(entries).map(([keyword, text]) => {
    // keyword \0, no compression (0, 0), no language \0, no translation \0, text.
    const head = encoder.encode(keyword)
    const body = encoder.encode(text)
    const data = new Uint8Array(head.length + 5 + body.length)
    data.set(head)
    data.set(body, head.length + 5)
    return chunk('iTXt', data)
  })
  const size = chunks.reduce((n, c) => n + c.length, png.length)
  const out = new Uint8Array(size)
  out.set(png.subarray(0, afterHeader))
  let at = afterHeader
  for (const c of chunks) {
    out.set(c, at)
    at += c.length
  }
  out.set(png.subarray(afterHeader), at)
  return out
}

/** The uncompressed iTXt entries of a PNG. */
export function readPngText(png: Uint8Array): Record<string, string> {
  const view = new DataView(png.buffer, png.byteOffset, png.byteLength)
  const decoder = new TextDecoder()
  const out: Record<string, string> = {}
  for (let at = SIGNATURE; at + 8 <= png.length; ) {
    const length = view.getUint32(at)
    const type = decoder.decode(png.subarray(at + 4, at + 8))
    if (type === 'iTXt') {
      const data = png.subarray(at + 8, at + 8 + length)
      const end = data.indexOf(0)
      if (end > 0 && data[end + 1] === 0) {
        let p = end + 3
        p = data.indexOf(0, p) + 1 // language
        p = data.indexOf(0, p) + 1 // translated keyword
        out[decoder.decode(data.subarray(0, end))] = decoder.decode(data.subarray(p))
      }
    }
    at += 12 + length
  }
  return out
}
