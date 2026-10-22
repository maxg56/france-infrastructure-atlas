import { ICON_GRID, ICON_GRID_SHARE, ICONS } from './icons/drawings'
import type { Swatch } from './symbol'

/**
 * A point symbol as on the map: the disc, with its icon when it has one. The
 * icon is named for assistive technologies; a plain disc is decoration.
 */
export function SymbolSwatch({ swatch, size = 16 }: { swatch: Swatch; size?: number }) {
  const { color, icon, iconColor } = swatch
  if (!icon) {
    return (
      <span
        aria-hidden
        className="inline-block size-3 shrink-0 rounded-full border border-slate-900"
        style={{ backgroundColor: color }}
      />
    )
  }
  // The silhouette fills the disc as on the map.
  const inset = (ICON_GRID / ICON_GRID_SHARE - ICON_GRID) / 2
  return (
    <svg
      role="img"
      aria-label={`Icône ${ICONS[icon].label.toLowerCase()}`}
      viewBox={`${-inset} ${-inset} ${ICON_GRID + 2 * inset} ${ICON_GRID + 2 * inset}`}
      width={size}
      height={size}
      className="shrink-0"
    >
      <circle
        cx={ICON_GRID / 2}
        cy={ICON_GRID / 2}
        r={ICON_GRID / 2 + inset - 0.75}
        fill={color}
        stroke="#0f172a"
        strokeWidth={1.5}
      />
      <path d={ICONS[icon].path} fill={iconColor} />
    </svg>
  )
}
