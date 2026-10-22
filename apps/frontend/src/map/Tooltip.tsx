import type { Swatch } from './symbol'
import { SymbolSwatch } from './SymbolSwatch'

/** A small label following the pointer over a map feature, with its icon when it has one. */
export function Tooltip({ x, y, title, subtitle, swatch }: { x: number; y: number; title: string; subtitle: string; swatch: Swatch }) {
  return (
    <div
      role="tooltip"
      className="pointer-events-none absolute z-10 max-w-64 -translate-x-1/2 -translate-y-full rounded bg-slate-950/95 px-2 py-1 text-xs shadow-lg ring-1 ring-slate-700"
      style={{ left: x, top: y - 12 }}
    >
      <p className="flex items-center gap-1.5 font-medium text-slate-100">
        {swatch.icon && <SymbolSwatch swatch={swatch} />}
        {title}
      </p>
      {subtitle && <p className="text-slate-400">{subtitle}</p>}
    </div>
  )
}
