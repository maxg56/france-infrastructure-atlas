package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/geo"
)

// Analytics layers are catalog layers fed by the latest run of an analysis
// (catalog.AnalyticsSource): the list, the tiles and the filters read the
// analysis's rows, drawn as territories, through the same routes as the
// Infrastructures (docs/adr/0003-couches-analytics.md).

// CheckAnalyticsLayers verifies, at start-up and after the migrations, that
// the results table of every analytics layer exists with the columns the
// layer reads, and that a geometry column has the layer's geometry type, in
// EPSG:4326, with a spatial index.
func CheckAnalyticsLayers(ctx context.Context, pool *pgxpool.Pool, c *catalog.Catalog) error {
	store := geo.Store{Pool: pool}
	var errs []error
	for _, l := range c.Layers {
		a := l.Analytics
		if a == nil {
			continue
		}
		err := store.CheckAnalysisColumns(ctx, a.Analysis, a.Columns(l))
		if err == nil && a.Geometry != "" {
			err = store.CheckAnalysisGeometry(ctx, a.Analysis, a.Geometry, geometryTypes[l.GeometryType])
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("layer %q: %w", l.ID, err))
		}
	}
	return errors.Join(errs...)
}

// geometryTypes are the PostGIS geometry types a layer of each type draws.
var geometryTypes = map[catalog.GeometryType][]string{
	catalog.GeometryPoint:   {"Point", "MultiPoint"},
	catalog.GeometryLine:    {"LineString", "MultiLineString"},
	catalog.GeometryPolygon: {"Polygon", "MultiPolygon"},
}

// analyticsSource is where the geo queries read an analytics layer (nil for
// a layer of Infrastructures).
func analyticsSource(l catalog.Layer) *geo.AnalyticsSource {
	if l.Analytics == nil {
		return nil
	}
	a := l.Analytics
	return &geo.AnalyticsSource{
		Analysis: a.Analysis, Territory: string(a.Territory), Geometry: a.Geometry, Key: a.Key, Name: a.Name,
	}
}

// servedCatalog is the catalog as served: each analytics layer carries its
// latest run and, for a typology, the groups of that run as filter values and
// colours. A run that cannot be read is logged and the layer served as not
// computed: the rest of the catalog stays available.
func (d Deps) servedCatalog(ctx context.Context) *catalog.Catalog {
	served := *d.Catalog
	served.Layers = slices.Clone(d.Catalog.Layers)
	for i, l := range served.Layers {
		if l.Analytics == nil {
			continue
		}
		run, groups, err := d.analyticsRun(ctx, l)
		if err != nil {
			slog.WarnContext(ctx, "analytics layer: run unavailable", "layer", l.ID, "error", err)
			run, groups = nil, nil
		}
		served.Layers[i] = l.WithRun(run, groups)
	}
	return &served
}

func (d Deps) analyticsRun(ctx context.Context, l catalog.Layer) (*catalog.AnalyticsRun, []catalog.FilterValue, error) {
	store := geo.Store{Pool: d.DB}
	a := l.Analytics
	run, err := store.LatestRun(ctx, a.Analysis)
	if err != nil || run == nil {
		return nil, nil, err
	}
	var groups []catalog.FilterValue
	if g := a.Groups; g != nil {
		found, err := store.Groups(ctx, a.Analysis, run.ID, g.Attribute, g.Label)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range found {
			groups = append(groups, catalog.FilterValue{Value: f.Value, Label: f.Label})
		}
	}
	return &catalog.AnalyticsRun{Version: run.Version, ComputedAt: run.ComputedAt}, groups, nil
}

// analyticsVersion identifies the run an analytics layer's tiles come from,
// so their ETag changes with a new run.
func analyticsVersion(ctx context.Context, store geo.Store, a *catalog.AnalyticsSource) (string, error) {
	run, err := store.LatestRun(ctx, a.Analysis)
	if err != nil || run == nil {
		return "-", err
	}
	return fmt.Sprintf("%d@%d", run.ID, run.ComputedAt.UnixMicro()), nil
}
