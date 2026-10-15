/** A small label following the pointer over a map feature. */
export function Tooltip({ x, y, title, subtitle }: { x: number; y: number; title: string; subtitle: string }) {
  return (
    <div
      role="tooltip"
      className="pointer-events-none absolute z-10 max-w-64 -translate-x-1/2 -translate-y-full rounded bg-slate-950/95 px-2 py-1 text-xs shadow-lg ring-1 ring-slate-700"
      style={{ left: x, top: y - 12 }}
    >
      <p className="font-medium text-slate-100">{title}</p>
      {subtitle && <p className="text-slate-400">{subtitle}</p>}
    </div>
  )
}
