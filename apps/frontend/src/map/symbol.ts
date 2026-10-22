import type { ExpressionSpecification } from 'maplibre-gl'
import type { Family, Layer } from '../api/types'
import { type IconName, isIconName } from './icons/drawings'
import { rampColor, rampExpression, rampStepExpression } from './ramp'

/** Radius of a point symbol without a size attribute (sizes by value are shares of it). */
export const DEFAULT_RADIUS = 6
/** Prefix of the map image ids of the icons. */
const ICON_IMAGE_PREFIX = 'atlas-icon:'
/**
 * The icon images are drawn on a square twice the default radius at size 1,
 * so a symbol's icon size is its radius over the default one.
 */
const ICON_SIZE_PER_RADIUS = 1 / DEFAULT_RADIUS

const LIGHT_ICON = '#ffffff'
const DARK_ICON = '#0f172a'

type Value = ExpressionSpecification | string
type Size = ExpressionSpecification | number

/** How a catalog layer's points are drawn: a disc and, when declared, an icon on it. */
export interface PointSymbol {
  color: Value
  radius: Size
  icon?: { image: Value; color: Value; size: Size }
}

/** The colour, icon and icon colour of one feature or one legend entry. */
export interface Swatch {
  color: string
  icon?: IconName
  iconColor: string
}

/** A legend line for a value of the layer's colour or icon attribute. */
export interface ValueSwatch extends Swatch {
  value: string
  label: string
}

/** The colour of the layer's Famille. */
export function colorOfFamily(families: readonly Family[], layer: Layer): string {
  return families.find((f) => f.id === layer.family)?.color ?? '#94a3b8'
}

// The spread "label, output" pairs are beyond what the expression type can describe.
const match = (attribute: string, pairs: [string, string | number][], fallback: string | number) =>
  ['match', ['get', attribute], ...pairs.flat(), fallback] as unknown as ExpressionSpecification

const imageId = (icon: IconName) => `${ICON_IMAGE_PREFIX}${icon}`

/** The icon name of a map image id, if it is one of the icons. */
export function iconOfImage(id: string): IconName | undefined {
  const name = id.startsWith(ICON_IMAGE_PREFIX) ? id.slice(ICON_IMAGE_PREFIX.length) : undefined
  return isIconName(name) ? name : undefined
}

/** Relative luminance of a #rrggbb colour (WCAG). */
function luminance(hex: string): number {
  const channel = (i: number) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  }
  return 0.2126 * channel(1) + 0.7152 * channel(3) + 0.0722 * channel(5)
}

/**
 * White on the disc, unless it falls below the 3:1 contrast of graphical
 * objects (WCAG 1.4.11): light discs get a dark icon.
 */
export function iconColor(disc: string): string {
  return 1.05 / (luminance(disc) + 0.05) >= 3 ? LIGHT_ICON : DARK_ICON
}

/** Colour of a value of the colorBy attribute (the family colour for others), or of the ramp. */
function colorOf(layer: Layer, familyColor: string, properties: Record<string, unknown>): string {
  const { colorBy, colorRamp } = layer.style ?? {}
  if (colorRamp) return rampColor(colorRamp, properties[colorRamp.attribute])
  return colorBy?.colors.find((c) => c.value === properties[colorBy.attribute])?.color ?? familyColor
}

/** Icon of a value of the iconBy attribute (the layer's icon for others). */
function iconOf(layer: Layer, value: unknown): IconName | undefined {
  const icon = layer.style?.iconBy?.icons.find((i) => i.value === value)?.icon ?? layer.style?.icon
  return isIconName(icon) ? icon : undefined
}

/** Whether the layer's points are drawn with an icon. */
export function hasIcon(layer: Layer): boolean {
  return layer.geometryType === 'point' && iconOf(layer, undefined) !== undefined
}

/** The symbol of a feature, from its properties. */
export function featureSwatch(layer: Layer, familyColor: string, properties: Record<string, unknown>): Swatch {
  const { iconBy } = layer.style ?? {}
  const color = colorOf(layer, familyColor, properties)
  const icon = hasIcon(layer) ? iconOf(layer, iconBy && properties[iconBy.attribute]) : undefined
  return { color, iconColor: iconColor(color), ...(icon ? { icon } : {}) }
}

/** The symbol of the layer itself, for its legend line. */
export function layerSwatch(layer: Layer, familyColor: string): Swatch {
  return featureSwatch(layer, familyColor, {})
}

/**
 * The legend lines of the values that change the symbol: those of the
 * colour attribute, then those of the icon attribute (one line per value
 * when both are the same attribute).
 */
export function valueSwatches(layer: Layer, familyColor: string): ValueSwatch[] {
  const { colorBy, iconBy } = layer.style ?? {}
  const byAttribute = new Map<string, string[]>()
  const add = (attribute: string, values: string[]) =>
    byAttribute.set(attribute, [...new Set([...(byAttribute.get(attribute) ?? []), ...values])])
  if (colorBy) add(colorBy.attribute, colorBy.colors.map((c) => c.value))
  if (iconBy && hasIcon(layer)) add(iconBy.attribute, iconBy.icons.map((i) => i.value))
  return [...byAttribute].flatMap(([attribute, values]) => {
    const labels = layer.filters.find((f) => f.attribute === attribute)?.values ?? []
    return values.map((value) => ({
      value,
      label: labels.find((v) => v.value === value)?.label ?? value,
      ...featureSwatch(layer, familyColor, { [attribute]: value }),
    }))
  })
}

/** Feature colour: by the catalog's ramp, by value of its colorBy attribute, else the family colour. */
export function colorExpression(layer: Layer, familyColor: string): Value {
  const { colorBy, colorRamp } = layer.style ?? {}
  if (colorRamp) return rampExpression(colorRamp)
  if (!colorBy || colorBy.colors.length === 0) return familyColor
  return match(colorBy.attribute, colorBy.colors.map((c) => [c.value, c.color]), familyColor)
}

/**
 * Point radius: area proportional to a numeric attribute (radius ∝ √value),
 * or a share of the default radius by value of an enum attribute.
 */
function radiusExpression(layer: Layer): Size {
  const sizeBy = layer.style?.sizeBy
  if (!sizeBy) return DEFAULT_RADIUS
  if ('sizes' in sizeBy) {
    return match(sizeBy.attribute, sizeBy.sizes.map((s) => [s.value, DEFAULT_RADIUS * s.scale]), DEFAULT_RADIUS)
  }
  return [
    'interpolate',
    ['linear'],
    ['sqrt', ['max', ['to-number', ['get', sizeBy.attribute], 0], 0]],
    0,
    4,
    Math.sqrt(sizeBy.max),
    20,
  ]
}

/** The icon image of each feature, if the layer declares icons. */
function imageExpression(layer: Layer): Value | undefined {
  const icon = hasIcon(layer) ? iconOf(layer, undefined) : undefined
  if (!icon) return undefined
  const iconBy = layer.style?.iconBy
  const pairs = (iconBy?.icons ?? []).flatMap((i): [string, string][] => (isIconName(i.icon) ? [[i.value, imageId(i.icon)]] : []))
  return iconBy && pairs.length > 0 ? match(iconBy.attribute, pairs, imageId(icon)) : imageId(icon)
}

/** Icon colour following the disc colour, value by value. */
function iconColorExpression(layer: Layer, familyColor: string): Value {
  const { colorBy, colorRamp } = layer.style ?? {}
  if (colorRamp) return rampStepExpression(colorRamp, iconColor)
  if (!colorBy || colorBy.colors.length === 0) return iconColor(familyColor)
  return match(colorBy.attribute, colorBy.colors.map((c) => [c.value, iconColor(c.color)]), iconColor(familyColor))
}

/** Translates a point layer's catalog style into what the map draws. */
export function pointSymbol(layer: Layer, familyColor: string): PointSymbol {
  const radius = radiusExpression(layer)
  const image = imageExpression(layer)
  const symbol: PointSymbol = { color: colorExpression(layer, familyColor), radius }
  if (!image) return symbol
  const size: Size = typeof radius === 'number' ? radius * ICON_SIZE_PER_RADIUS : ['*', radius, ICON_SIZE_PER_RADIUS]
  return { ...symbol, icon: { image, color: iconColorExpression(layer, familyColor), size } }
}
