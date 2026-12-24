import { type ReactNode, type RefObject, useEffect, useRef, useState } from 'react'
import type { InfrastructureResult, PlaceResult } from '../api/types'
import { BASEMAPS } from '../map/basemaps'
import type { Theme } from '../state/theme'
import type { BasemapId, ViewState } from '../state/viewState'
import { Search } from './Search'

interface Props {
  layersToggle: RefObject<HTMLButtonElement | null>
  layersOpen: boolean
  onLayers: () => void
  onPlace: (place: PlaceResult) => void
  onInfrastructure: (infrastructure: InfrastructureResult) => void
  view: ViewState['view']
  /** Map-only tools (export…). */
  mapTools?: ReactNode
  onView: (view: ViewState['view']) => void
  basemap: BasemapId
  onBasemap: (basemap: BasemapId) => void
  theme: Theme
  onTheme: (theme: Theme) => void
}

const control =
  'rounded border border-slate-700 bg-slate-900 px-2 py-1.5 text-sm text-slate-200 hover:border-slate-500 focus:border-sky-500 focus:outline-none'

export function TopBar({ layersToggle, layersOpen, onLayers, onPlace, onInfrastructure, view, onView, mapTools, basemap, onBasemap, theme, onTheme }: Props) {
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
    <header className="flex shrink-0 flex-wrap items-center gap-2 border-b border-slate-800 bg-slate-950 px-3 py-2 lg:h-12 lg:flex-nowrap lg:gap-3 lg:px-4 lg:py-0">
      <h1 className="sr-only shrink-0 text-base font-semibold text-slate-100 sm:not-sr-only">France Infrastructure Atlas</h1>
      <nav aria-label="Vues" className="flex gap-1">
        {(
          [
            ['carte', 'Carte'],
            ['dashboard', 'Dashboard'],
            ['qualite', 'Qualité des données'],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            aria-pressed={view === id}
            className={`${control} ${view === id ? 'border-sky-600 text-sky-200' : ''}`}
            onClick={() => onView(id)}
          >
            {label}
          </button>
        ))}
      </nav>
      <button
        ref={layersToggle}
        type="button"
        hidden={view !== 'carte'}
        className={`${control} lg:hidden`}
        aria-expanded={layersOpen}
        aria-controls="layers-panel"
        onClick={onLayers}
      >
        Couches
      </button>
      <div className="min-w-40 flex-1 lg:max-w-sm lg:min-w-0">
        <Search onPlace={onPlace} onInfrastructure={onInfrastructure} />
      </div>
      <div className="flex w-full items-center gap-2 lg:ml-auto lg:w-auto">
        <select
          aria-label="Fond de carte"
          className={`${control} min-w-0 flex-1 lg:flex-none`}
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
          aria-label="Thème clair"
          onClick={() => onTheme(theme === 'clair' ? 'sombre' : 'clair')}
        >
          <span className="lg:hidden">Clair</span>
          <span className="hidden lg:inline">Thème clair</span>
        </button>
        {view === 'carte' && mapTools}
        <button type="button" className={control} aria-label="Copier le lien de la vue" onClick={() => void copyLink()}>
          <span className="lg:hidden">Lien</span>
          <span className="hidden lg:inline">Copier le lien de la vue</span>
        </button>
        <span role="status" className="text-xs text-slate-400">
          {copied === 'ok' && 'Lien copié'}
          {copied === 'error' && 'Copie impossible'}
        </span>
      </div>
    </header>
  )
}
