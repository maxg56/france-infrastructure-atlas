// Package sources is the registry of import adapters known to the worker,
// with their refresh period and their safety minimum.
package sources

import (
	"slices"
	"sync"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/georisques"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/insee"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/odre"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/ourairports"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/rrn"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/sncf"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/wikidata"
)

const (
	day   = 24 * time.Hour
	week  = 7 * day
	month = 30 * day
)

// All returns the registered sources, in import order. Periods follow each
// source's publication rhythm; minimum counts reject an obviously truncated
// download (well below what the source has always published).
func All() []ingestion.Scheduled { return registry() }

var registry = sync.OnceValue(func() []ingestion.Scheduled {
	return []ingestion.Scheduled{
		// Monthly registry: checked weekly.
		{Adapter: odre.NewProductionAdapter(odre.PortalURL), Every: week, Options: []ingestion.Option{ingestion.MinCount(5000)}},
		// Precise positions of the large plants, merged with the registry.
		{Adapter: wikidata.NewPlantsAdapter(wikidata.SPARQLURL), Every: week, Options: []ingestion.Option{ingestion.MinCount(200)}},
		// Rarely updated (last in 2022).
		{Adapter: sncf.NewLinesAdapter(sncf.PortalURL), Every: month, Options: []ingestion.Option{ingestion.MinCount(1000)}},
		// Updated daily, changes slowly.
		{Adapter: sncf.NewStationsAdapter(sncf.PortalURL), Every: week, Options: []ingestion.Option{ingestion.MinCount(2000)}},
		// Yearly reference.
		{Adapter: rrn.NewAdapter(rrn.DataGouvURL), Every: month, Options: []ingestion.Option{ingestion.MinCount(400)}},
		// Industry and logistics.
		{Adapter: georisques.NewAdapter(georisques.APIURL), Every: week, Options: []ingestion.Option{ingestion.MinCount(200)}},
		{Adapter: wikidata.NewPortsAdapter(wikidata.SPARQLURL), Every: week, Options: []ingestion.Option{ingestion.MinCount(30)}},
		{Adapter: ourairports.NewAdapter(ourairports.DataURL), Every: month, Options: []ingestion.Option{ingestion.MinCount(30)}},
		// Yearly electricity statistics (series of the dashboard).
		{Adapter: odre.NewSeriesAdapter(odre.PortalURL, odre.RegionalProduction), Every: month, Options: []ingestion.Option{ingestion.MinCount(500)}},
		{Adapter: odre.NewSeriesAdapter(odre.PortalURL, odre.RegionalConsumption), Every: month, Options: []ingestion.Option{ingestion.MinCount(100)}},
		{Adapter: odre.NewSeriesAdapter(odre.PortalURL, odre.NationalConsumption), Every: month, Options: []ingestion.Option{ingestion.MinCount(15)}},
		{Adapter: odre.NewSeriesAdapter(odre.PortalURL, odre.NationalCapacity), Every: month, Options: []ingestion.Option{ingestion.MinCount(50)}},
		{Adapter: odre.NewSeriesAdapter(odre.PortalURL, odre.RegionalCapacity), Every: month, Options: []ingestion.Option{ingestion.MinCount(300)}},
		// Yearly population reference (96 metropolitan départements).
		{Adapter: insee.NewAdapter(insee.FileURL, insee.Vintage), Every: month, Options: []ingestion.Option{ingestion.MinCount(90)}},
	}
})

// ByID returns the registered source of a dataset.
func ByID(id string) (ingestion.Scheduled, bool) {
	for _, s := range All() {
		if s.Adapter.Dataset().ID == id {
			return s, true
		}
	}
	return ingestion.Scheduled{}, false
}

// IDs lists the registered dataset ids, sorted.
func IDs() []string {
	var ids []string
	for _, s := range All() {
		ids = append(ids, s.Adapter.Dataset().ID)
	}
	slices.Sort(ids)
	return ids
}
