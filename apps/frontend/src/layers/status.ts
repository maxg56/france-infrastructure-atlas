/** Loading state of one active layer, shown next to it in the layer panel. */
export type LayerStatus =
  | { kind: 'zoom'; minZoom: number }
  | { kind: 'loading' }
  | { kind: 'ready'; complete: boolean }
  | { kind: 'error'; message: string }

export type LayerStatuses = Readonly<Record<string, LayerStatus>>
