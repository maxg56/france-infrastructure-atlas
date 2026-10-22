// Continuous colour ramps of the catalog (style.colorRamp): the map
// expression, the colour of one value and the legend's stops.
import type { ExpressionSpecification } from 'maplibre-gl'
import type { ColorRamp, Layer } from '../api/types'

const rgb = (hex: string): [number, number, number] => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)) as [number, number, number]
const hex = (channels: number[]) => `#${channels.map((c) => Math.round(c).toString(16).padStart(2, '0')).join('')}`

/**
 * The colour of a value: linear interpolation between the stops around it,
 * channel by channel in RGB as the map's `interpolate` does; the colour of
 * the first or last stop beyond them, and the no-data colour for anything
 * but a finite number.
 */
export function rampColor(ramp: ColorRamp, value: unknown): string {
  if (typeof value !== 'number' || !Number.isFinite(value)) return ramp.noDataColor
  const { stops } = ramp
  const first = stops[0]
  const last = stops[stops.length - 1]
  if (!first || !last) return ramp.noDataColor
  if (value <= first.value) return first.color
  if (value >= last.value) return last.color
  const i = stops.findIndex((s) => s.value >= value)
  const low = stops[i - 1]
  const high = stops[i]
  if (!low || !high) return ramp.noDataColor
  const t = (value - low.value) / (high.value - low.value)
  const a = rgb(low.color)
  const b = rgb(high.color)
  return hex(a.map((c, k) => c + ((b[k] ?? c) - c) * t))
}

/** The map expression of a ramp: interpolated colour of a number, else the no-data colour. */
export function rampExpression(ramp: ColorRamp): ExpressionSpecification {
  const value: ExpressionSpecification = ['get', ramp.attribute]
  return [
    'case',
    ['==', ['typeof', value], 'number'],
    ['interpolate', ['linear'], value, ...ramp.stops.flatMap((s) => [s.value, s.color])],
    ramp.noDataColor,
  ] as unknown as ExpressionSpecification
}

/**
 * A map expression choosing, per feature, between values computed for each
 * stop: the value of the nearest stop (steps at the midpoints between stops),
 * the no-data value without a number. Used for what cannot be interpolated
 * (the colour of an icon on a disc).
 */
export function rampStepExpression(ramp: ColorRamp, of: (color: string) => string): ExpressionSpecification {
  const value: ExpressionSpecification = ['get', ramp.attribute]
  const [first, ...rest] = ramp.stops
  if (!first) return of(ramp.noDataColor) as unknown as ExpressionSpecification
  // Each later stop takes over halfway from the one before it.
  const steps = rest.flatMap((s, i) => [((ramp.stops[i]?.value ?? s.value) + s.value) / 2, of(s.color)])
  return [
    'case',
    ['==', ['typeof', value], 'number'],
    ['step', value, of(first.color), ...steps],
    of(ramp.noDataColor),
  ] as unknown as ExpressionSpecification
}

const number = new Intl.NumberFormat('fr-FR', { maximumFractionDigits: 2 })

/** A legend line of a ramp: a stop, or the features without value. */
export interface RampStopLabel {
  color: string
  label: string
  /** Position along the legend's bar, from 0 to 1; absent for the no-data line. */
  position?: number
}

/**
 * The labels of a ramp's stops, with the unit of its filter: "≤ first",
 * the inner stops (the center of a diverging ramp marked "neutre"), "≥ last",
 * then the no-data colour.
 */
export function rampStops(layer: Layer, ramp: ColorRamp): RampStopLabel[] {
  const unit = layer.filters.find((f) => f.attribute === ramp.attribute)?.unit
  const first = ramp.stops[0]?.value ?? 0
  const span = (ramp.stops[ramp.stops.length - 1]?.value ?? first) - first || 1
  const lines: RampStopLabel[] = ramp.stops.map((s, i) => {
    const prefix = i === 0 ? '≤ ' : i === ramp.stops.length - 1 ? '≥ ' : ''
    const neutral = ramp.kind === 'diverging' && s.value === ramp.center ? ' (neutre)' : ''
    return {
      color: s.color,
      label: `${prefix}${number.format(s.value)}${unit ? ` ${unit}` : ''}${neutral}`,
      position: (s.value - first) / span,
    }
  })
  return [...lines, { color: ramp.noDataColor, label: 'Sans valeur' }]
}

/** The CSS gradient of a ramp, stops placed by value. */
export function rampGradient(layer: Layer, ramp: ColorRamp): string {
  const stops = rampStops(layer, ramp).filter((s) => s.position !== undefined)
  return `linear-gradient(to right, ${stops.map((s) => `${s.color} ${Math.round((s.position ?? 0) * 1000) / 10}%`).join(', ')})`
}
