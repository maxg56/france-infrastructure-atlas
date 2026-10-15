import type { PlaceResult } from '../api/types'
import { PlaceSearch } from './PlaceSearch'

export function TopBar({ onPlace }: { onPlace: (place: PlaceResult) => void }) {
  return (
    <header className="flex h-12 shrink-0 items-center gap-4 border-b border-slate-800 bg-slate-950 px-4">
      <h1 className="shrink-0 text-base font-semibold text-slate-100">France Infrastructure Atlas</h1>
      <PlaceSearch onSelect={onPlace} />
    </header>
  )
}
