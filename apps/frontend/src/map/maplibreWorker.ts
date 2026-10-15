import { setWorkerUrl } from 'maplibre-gl'
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url'

// MapLibre resolves its worker next to its own module, which does not exist
// once bundled: let Vite bundle the worker and hand MapLibre its URL.
// Without this, every GeoJSON source fails to load.
setWorkerUrl(workerUrl)
