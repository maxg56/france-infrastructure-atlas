/** Loading state of one active layer, shown next to it in the layer panel. */
export type LayerStatus =
  | { kind: 'zoom'; minZoom: number }
  | { kind: 'loading' }
  /** inView: loaded features inside the visible area (features layers only). */
  | { kind: 'ready'; complete: boolean; inView?: number }
  | { kind: 'error'; message: string }

export type LayerStatuses = Readonly<Record<string, LayerStatus>>
