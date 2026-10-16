import { useEffect, useId, useRef, useState } from 'react'
import { search } from '../api/client'
import type { InfrastructureResult, PlaceResult } from '../api/types'

const TYPE_LABEL: Record<PlaceResult['type'] | 'infrastructure', string> = {
  region: 'Région',
  departement: 'Département',
  commune: 'Commune',
  infrastructure: 'Infrastructure',
}

type Results =
  | { status: 'idle' }
  | { status: 'loading' }
  | { status: 'error'; message: string }
  | { status: 'ready'; query: string; results: Option[] }

type Option = { kind: 'place'; place: PlaceResult } | { kind: 'infrastructure'; infrastructure: InfrastructureResult }

interface Props {
  onPlace: (place: PlaceResult) => void
  onInfrastructure: (infrastructure: InfrastructureResult) => void
}

/** Search of places (communes, départements, régions) and infrastructures by name, as an accessible combobox. */
export function Search({ onPlace, onInfrastructure }: Props) {
  const [query, setQuery] = useState('')
  const [results, setResults] = useState<Results>({ status: 'idle' })
  const [open, setOpen] = useState(false)
  const [highlighted, setHighlighted] = useState(0)
  const listId = useId()
  // The query typed by the user; choosing a result fills the input without searching again.
  const lastTyped = useRef('')

  useEffect(() => {
    const q = query.trim()
    if (q !== lastTyped.current || q.length < 2) {
      return
    }
    const controller = new AbortController()
    const timer = setTimeout(() => {
      setResults({ status: 'loading' })
      search(q, controller.signal)
        .then((found) => {
          setResults({
            status: 'ready',
            query: q,
            results: [
              ...found.places.map((place): Option => ({ kind: 'place', place })),
              ...found.infrastructures.map((infrastructure): Option => ({ kind: 'infrastructure', infrastructure })),
            ],
          })
          setHighlighted(0)
        })
        .catch((err: unknown) => {
          if (controller.signal.aborted) return
          setResults({ status: 'error', message: err instanceof Error ? err.message : String(err) })
        })
    }, 200)
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [query])

  // Results of an older query (the debounce has not fired yet) are not offered.
  const options = results.status === 'ready' && results.query === query.trim() ? results.results : []
  const choose = (option: Option) => {
    setOpen(false)
    if (option.kind === 'place') {
      setQuery(option.place.label)
      onPlace(option.place)
    } else {
      setQuery(option.infrastructure.label)
      onInfrastructure(option.infrastructure)
    }
  }

  return (
    <div className="relative w-full">
      <input
        type="search"
        role="combobox"
        aria-label="Rechercher un lieu ou une infrastructure"
        aria-expanded={open}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-activedescendant={open && options[highlighted] ? `${listId}-${highlighted}` : undefined}
        placeholder="Commune, région, centrale, gare…"
        className="w-full rounded border border-slate-700 bg-slate-900 px-3 py-1.5 text-sm text-slate-100 placeholder:text-slate-500 focus:border-sky-500 focus:outline-none"
        value={query}
        onChange={(e) => {
          lastTyped.current = e.target.value.trim()
          setQuery(e.target.value)
          setOpen(e.target.value.trim().length >= 2)
          if (e.target.value.trim().length < 2) setResults({ status: 'idle' })
        }}
        onKeyDown={(e) => {
          if (e.key === 'Escape') {
            // Handled here: the page's Escape (closing panels) must not run too.
            if (open) e.preventDefault()
            setOpen(false)
          } else if (e.key === 'ArrowDown' && options.length > 0) {
            e.preventDefault()
            setOpen(true)
            setHighlighted((i) => (i + 1) % options.length)
          } else if (e.key === 'ArrowUp' && options.length > 0) {
            e.preventDefault()
            setHighlighted((i) => (i - 1 + options.length) % options.length)
          } else if (e.key === 'Enter' && open && options[highlighted]) {
            e.preventDefault()
            choose(options[highlighted])
          }
        }}
        onBlur={() => setOpen(false)}
      />
      {open && (
        <div className="absolute top-full right-0 left-0 z-20 mt-1 rounded border border-slate-700 bg-slate-900 shadow-lg">
          {results.status === 'loading' && <p className="px-3 py-2 text-sm text-slate-400">Recherche…</p>}
          {results.status === 'error' && (
            <p role="alert" className="px-3 py-2 text-sm text-red-300">
              Recherche impossible : {results.message}
            </p>
          )}
          {results.status === 'ready' && results.query === query.trim() && options.length === 0 && (
            <p className="px-3 py-2 text-sm text-slate-400">Aucun résultat.</p>
          )}
          <ul id={listId} role="listbox" aria-label="Résultats de recherche" hidden={options.length === 0}>
            {options.map((option, i) => (
              <li
                key={option.kind === 'place' ? `${option.place.type}-${option.place.code}` : option.infrastructure.id}
                id={`${listId}-${i}`}
                role="option"
                aria-selected={i === highlighted}
                className={`cursor-pointer px-3 py-2 text-sm ${i === highlighted ? 'bg-slate-800' : ''}`}
                // mousedown, not click: it fires before the input's blur closes the list.
                onMouseDown={(e) => {
                  e.preventDefault()
                  choose(option)
                }}
                onMouseEnter={() => setHighlighted(i)}
              >
                <OptionText option={option} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}

function OptionText({ option }: { option: Option }) {
  const { label, context } = option.kind === 'place' ? option.place : option.infrastructure
  const type = option.kind === 'place' ? option.place.type : 'infrastructure'
  return (
    <>
      <span className="text-slate-100">{label}</span>
      <span className="ml-2 text-xs text-slate-500">{TYPE_LABEL[type]}</span>
      {context && <span className="block text-xs text-slate-400">{context}</span>}
    </>
  )
}
