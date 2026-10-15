import { useEffect, useRef, useState } from 'react'
import type { PlaceResult } from '../api/types'
import { BASEMAPS } from '../map/basemaps'
import type { Theme } from '../state/theme'
import type { BasemapId } from '../state/viewState'
import { PlaceSearch } from './PlaceSearch'

interface Props {
  onPlace: (place: PlaceResult) => void
  basemap: BasemapId
  onBasemap: (basemap: BasemapId) => void
  theme: Theme
  onTheme: (theme: Theme) => void
}

const control =
  'rounded border border-slate-700 bg-slate-900 px-2 py-1.5 text-sm text-slate-200 hover:border-slate-500 focus:border-sky-500 focus:outline-none'

export function TopBar({ onPlace, basemap, onBasemap, theme, onTheme }: Props) {
  const [copied, setCopied] = useState<'ok' | 'error'>()
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(window.location.href)
      setCopied('ok')
    } catch {
      setCopied('error')
    }
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setCopied(undefined), 2500)
  }

  return (
    <header className="flex h-12 shrink-0 items-center gap-3 border-b border-slate-800 bg-slate-950 px-4">
      <h1 className="shrink-0 text-base font-semibold text-slate-100">France Infrastructure Atlas</h1>
      <PlaceSearch onSelect={onPlace} />
      <div className="ml-auto flex items-center gap-2">
        <select
          aria-label="Fond de carte"
          className={control}
          value={basemap}
          onChange={(e) => onBasemap(e.target.value as BasemapId)}
        >
          {BASEMAPS.map((b) => (
            <option key={b.id} value={b.id}>
              {b.label}
            </option>
          ))}
        </select>
        <button
          type="button"
          className={control}
          aria-pressed={theme === 'clair'}
          onClick={() => onTheme(theme === 'clair' ? 'sombre' : 'clair')}
        >
          Thème clair
        </button>
        <button type="button" className={control} onClick={() => void copyLink()}>
          Copier le lien de la vue
        </button>
        <span role="status" className="text-xs text-slate-400">
          {copied === 'ok' && 'Lien copié'}
          {copied === 'error' && 'Copie impossible'}
        </span>
      </div>
    </header>
  )
}
