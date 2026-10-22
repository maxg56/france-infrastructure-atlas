import type { Map as MapLibreMap } from 'maplibre-gl'
import { ICON_GRID, ICON_GRID_SHARE, ICONS } from '../map/icons/drawings'
import { type ImageCaption, legendText } from './mapImage'
import { withPngText } from './png'

/** Attributions of the basemap sources, as plain text. */
export function basemapAttribution(map: MapLibreMap): string | undefined {
  const sources = map.getStyle()?.sources ?? {}
  const texts = Object.entries(sources)
    .filter(([id]) => !id.startsWith('layer:'))
    .map(([, s]) => ('attribution' in s && typeof s.attribution === 'string' ? s.attribution : ''))
    .map((html) => new DOMParser().parseFromString(html, 'text/html').body.textContent?.trim() ?? '')
    .filter(Boolean)
  return texts.length > 0 ? [...new Set(texts)].join(' ') : undefined
}

/**
 * A PNG of the map as shown, with a band below listing the legend and the
 * attributions; both are also written in the file's text metadata.
 */
export async function captureMap(map: MapLibreMap, caption: ImageCaption): Promise<Blob> {
  const source = map.getCanvas()
  const ratio = source.width / Math.max(1, source.clientWidth)
  const line = Math.round(18 * ratio)
  const pad = Math.round(12 * ratio)
  const canvas = document.createElement('canvas')
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('canvas 2D indisponible')
  const smallFont = `${Math.round(11 * ratio)}px system-ui, sans-serif`
  // Attributions wrap to the image width (narrow screens).
  ctx.font = smallFont
  const attributionLines = caption.attributions.flatMap((t) => wrap(ctx, t, source.width - 2 * pad))
  const rows = caption.legend.length + attributionLines.length + (caption.legend.length > 0 ? 1 : 0)
  const band = rows === 0 ? 0 : pad * 2 + rows * line
  canvas.width = source.width
  canvas.height = source.height + band

  // The WebGL drawing buffer is only readable during the frame that drew it.
  await new Promise<void>((resolve) => {
    map.once('render', () => {
      ctx.drawImage(source, 0, 0)
      resolve()
    })
    map.triggerRepaint()
  })

  ctx.fillStyle = '#0f172a'
  ctx.fillRect(0, source.height, canvas.width, band)
  ctx.textBaseline = 'middle'
  let y = source.height + pad + line / 2
  ctx.font = `${Math.round(12 * ratio)}px system-ui, sans-serif`
  for (const entry of caption.legend) {
    const x = pad + (entry.indent ? 20 * ratio : 0)
    ctx.fillStyle = entry.color
    if (entry.line) ctx.fillRect(x, y - 2 * ratio, 16 * ratio, 4 * ratio)
    else {
      ctx.beginPath()
      ctx.arc(x + 6 * ratio, y, 6 * ratio, 0, 2 * Math.PI)
      ctx.fill()
      if (entry.icon) {
        // The icon on the dot, as on the map.
        const side = 12 * ratio * ICON_GRID_SHARE
        ctx.save()
        ctx.translate(x + 6 * ratio - side / 2, y - side / 2)
        ctx.scale(side / ICON_GRID, side / ICON_GRID)
        ctx.fillStyle = entry.icon.color
        ctx.fill(new Path2D(ICONS[entry.icon.name].path))
        ctx.restore()
      }
    }
    ctx.fillStyle = '#e2e8f0'
    ctx.fillText(entry.label, x + 24 * ratio, y)
    y += line
  }
  if (caption.legend.length > 0) y += line
  ctx.font = smallFont
  ctx.fillStyle = '#94a3b8'
  for (const text of attributionLines) {
    ctx.fillText(text, pad, y)
    y += line
  }

  const blob = await new Promise<Blob>((resolve, reject) =>
    canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('export PNG impossible'))), 'image/png'),
  )
  const png = withPngText(new Uint8Array(await blob.arrayBuffer()), {
    Title: 'France Infrastructure Atlas',
    Description: `Légende : ${caption.legend.map(legendText).join(' ; ') || 'aucune couche active'}`,
    Copyright: caption.attributions.join(' ; '),
  })
  return new Blob([png as Uint8Array<ArrayBuffer>], { type: 'image/png' })
}

/** Splits text into lines that fit width, at spaces. */
function wrap(ctx: CanvasRenderingContext2D, text: string, width: number): string[] {
  const lines: string[] = []
  let current = ''
  for (const word of text.split(' ')) {
    const next = current ? `${current} ${word}` : word
    if (current && ctx.measureText(next).width > width) {
      lines.push(current)
      current = word
    } else current = next
  }
  if (current) lines.push(current)
  return lines
}

/** Saves a blob under a file name, through a temporary link. */
export function download(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.append(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
