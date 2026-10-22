import { useEffect, useId, useRef, useState } from 'react'
import type { Map as MapLibreMap } from 'maplibre-gl'
import { exportUrl, type ExportFormat } from '../api/client'
import type { BBox, Catalog } from '../api/types'
import type { LayerRequest } from '../map/featureLayers'
import { basemapAttribution, captureMap, download } from './captureMap'
import { imageCaption } from './mapImage'

const FORMATS: [ExportFormat, string][] = [
  ['csv', 'CSV'],
  ['geojson', 'GeoJSON'],
]

const control =
  'rounded border border-slate-700 bg-slate-900 px-2 py-1.5 text-sm text-slate-200 hover:border-slate-500 focus:border-sky-500 focus:outline-none'

/**
 * Downloads of the active layers for the visible extent and the active
 * filters; layers whose licence forbids redistribution are greyed out.
 */
export function ExportMenu({
  requests,
  bbox,
  map,
  catalog,
}: {
  requests: LayerRequest[]
  bbox: BBox | undefined
  map: MapLibreMap | undefined
  catalog: Catalog | undefined
}) {
  const [open, setOpen] = useState(false)
  const [image, setImage] = useState<'busy' | 'error'>()

  const saveImage = async () => {
    if (!map || !catalog) return
    setImage('busy')
    try {
      // Only the layers drawn at this zoom appear in the image.
      const zoom = map.getZoom()
      const shown = requests.map((r) => r.layer).filter((l) => zoom >= l.minZoom && zoom <= l.maxZoom)
      const caption = imageCaption(catalog, shown, basemapAttribution(map))
      download(await captureMap(map, caption), 'atlas-carte.png')
      setImage(undefined)
    } catch {
      setImage('error')
    }
  }
  const id = useId()
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (!open) return
    // Capture: Escape closes this menu before the page closes its panels.
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      setOpen(false)
      button.current?.focus()
    }
    const onDown = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('keydown', onKey, true)
    document.addEventListener('mousedown', onDown)
    return () => {
      document.removeEventListener('keydown', onKey, true)
      document.removeEventListener('mousedown', onDown)
    }
  }, [open])

  return (
    <div ref={root} className="relative">
      <button
        ref={button}
        type="button"
        className={control}
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((o) => !o)}
      >
        Exporter
      </button>
      {open && (
        <div
          id={id}
          role="dialog"
          aria-label="Exporter les données"
          className="absolute top-full right-0 z-30 mt-1 w-80 max-w-[90vw] rounded border border-slate-700 bg-slate-900 p-3 text-sm shadow-xl"
        >
          <button
            type="button"
            className={`${control} mb-3 w-full`}
            disabled={!map || !catalog || image === 'busy'}
            onClick={() => void saveImage()}
          >
            Image PNG de la carte
          </button>
          {image === 'error' && (
            <p role="alert" className="mb-2 text-xs text-red-300">
              Capture de la carte impossible.
            </p>
          )}
          <p className="mb-2 text-xs text-slate-400">
            Données : objets de la zone visible, avec les filtres actifs. Chaque fichier mentionne ses sources et licences.
          </p>
          {requests.length === 0 ? (
            <p className="text-slate-400">Activez une couche pour l’exporter.</p>
          ) : (
            <ul className="flex flex-col gap-2">
              {requests.map(({ layer, params }) => (
                <li key={layer.id} className={layer.exportAllowed ? 'text-slate-200' : 'text-slate-500'}>
                  <span className="block">{layer.label}</span>
                  {layer.exportAllowed ? (
                    <span className="flex gap-3 text-xs">
                      {FORMATS.map(([format, label]) => (
                        <a
                          key={format}
                          href={exportUrl(layer.id, format, bbox, params)}
                          download
                          aria-label={`${label} — ${layer.label}`}
                          className="text-sky-300 underline-offset-2 hover:underline"
                        >
                          {label}
                        </a>
                      ))}
                    </span>
                  ) : layer.analytics ? (
                    <span className="block text-xs">
                      Résultats d'une analyse, dérivés de ses sources : consultables sur la carte et dans la fiche, sans export.
                    </span>
                  ) : (
                    <span className="block text-xs">La licence de cette couche n'autorise pas la redistribution : export indisponible.</span>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}
