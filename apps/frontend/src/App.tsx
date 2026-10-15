import { LayerPanel } from './layers/LayerPanel'
import { useCatalog } from './layers/useCatalog'
import { AtlasMap } from './map/AtlasMap'
import { DetailsPanel } from './shell/DetailsPanel'
import { TopBar } from './shell/TopBar'

export function App() {
  const catalog = useCatalog()
  return (
    <div className="flex h-dvh flex-col bg-slate-950 text-slate-100">
      <TopBar />
      <main className="flex min-h-0 flex-1">
        <LayerPanel state={catalog} />
        <AtlasMap />
        <DetailsPanel />
      </main>
    </div>
  )
}
