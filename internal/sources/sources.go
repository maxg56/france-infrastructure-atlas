// Package sources is the registry of import adapters known to the worker.
package sources

import (
	"slices"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/odre"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/rrn"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/sncf"
)

// All returns every registered adapter, keyed by dataset id.
func All() map[string]ingestion.Adapter {
	adapters := []ingestion.Adapter{
		odre.NewProductionAdapter(odre.PortalURL),
		sncf.NewLinesAdapter(sncf.PortalURL),
		sncf.NewStationsAdapter(sncf.PortalURL),
		rrn.NewAdapter(rrn.DataGouvURL),
	}
	m := make(map[string]ingestion.Adapter, len(adapters))
	for _, a := range adapters {
		m[a.Dataset().ID] = a
	}
	return m
}

// IDs lists the registered dataset ids, sorted.
func IDs() []string {
	ids := make([]string, 0)
	for id := range All() {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
