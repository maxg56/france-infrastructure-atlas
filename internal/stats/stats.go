// Package stats computes the dashboard indicators from the published
// Infrastructures. Every indicator states its value, unit, period, sources
// and limitations; a layer with nothing published has no indicator.
package stats

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
)

// ErrNotFound is returned for a territory that does not exist.
var ErrNotFound = errors.New("not found")

// Source is a Dataset an indicator is computed from.
type Source struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Publisher  string `json:"publisher"`
	License    string `json:"license"`
	LicenseURL string `json:"licenseUrl"`
	SourceURL  string `json:"sourceUrl"`
}

// Part is one share of an indicator (a filière, a category…).
type Part struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Value float64 `json:"value"`
}

// Indicator is one figure of the dashboard.
type Indicator struct {
	ID     string  `json:"id"`
	Layer  string  `json:"layer"`
	Family string  `json:"family"`
	Label  string  `json:"label"`
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	// Period is ISO 8601: a date (state of the data on that day), a year, or
	// an interval "2010/2023".
	Period      string   `json:"period"`
	Sources     []Source `json:"sources"`
	Limitations string   `json:"limitations"`
	// Breakdown splits the value by subcategory, in catalog order.
	Breakdown []Part `json:"breakdown,omitempty"`
}

// Territory is a région (or département) with its indicators.
type Territory struct {
	Code       string      `json:"code"`
	Nom        string      `json:"nom"`
	Indicators []Indicator `json:"indicators"`
}

// Service computes indicators for the catalog's layers.
type Service struct {
	Pool    *pgxpool.Pool
	Catalog *catalog.Catalog
}

// row is an aggregate of one layer for one territory and subcategory.
type row struct {
	territory, subcategory string
	count                  float64
	sum                    float64
}

// layerData is what the indicators of one layer are built from.
type layerData struct {
	layer   catalog.Layer
	sources []Source
	period  string
	rows    []row
}

// Overview returns the national indicators.
func (s Service) Overview(ctx context.Context) ([]Indicator, error) {
	data, err := s.load(ctx, "region")
	if err != nil {
		return nil, err
	}
	out := []Indicator{}
	for _, d := range data {
		out = append(out, d.indicators(func(row) bool { return true })...)
	}
	return out, nil
}

// Regions returns the indicators of every région, or of one when code is set.
func (s Service) Regions(ctx context.Context, code string) ([]Territory, error) {
	territories, err := s.territories(ctx, "regions", code)
	if err != nil {
		return nil, err
	}
	data, err := s.load(ctx, "region")
	if err != nil {
		return nil, err
	}
	for i := range territories {
		t := &territories[i]
		t.Indicators = []Indicator{}
		for _, d := range data {
			t.Indicators = append(t.Indicators, d.indicators(func(r row) bool { return r.territory == t.Code })...)
		}
	}
	return territories, nil
}

func (s Service) territories(ctx context.Context, table, code string) ([]Territory, error) {
	rows, err := s.Pool.Query(ctx, `SELECT code, nom FROM `+table+` WHERE $1 = '' OR code = $1 ORDER BY code`, code)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", table, err)
	}
	defer rows.Close()
	out := []Territory{}
	for rows.Next() {
		var t Territory
		if err := rows.Scan(&t.Code, &t.Nom); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if code != "" && len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

// load aggregates every catalog layer with published data, by territory
// column ("region" or "departement") and subcategory.
func (s Service) load(ctx context.Context, by string) ([]layerData, error) {
	published, err := s.publishedSources(ctx)
	if err != nil {
		return nil, err
	}
	var out []layerData
	for _, layer := range s.Catalog.Layers {
		d := layerData{layer: layer}
		var oldest time.Time
		for _, id := range layer.Datasets {
			if p, ok := published[id]; ok {
				d.sources = append(d.sources, p.Source)
				if oldest.IsZero() || p.importedAt.Before(oldest) {
					oldest = p.importedAt
				}
			}
		}
		if len(d.sources) == 0 {
			continue
		}
		d.period = oldest.UTC().Format(time.DateOnly)
		sumAttr := ""
		if sb := layer.Style.SizeBy; sb != nil {
			sumAttr = sb.Attribute
		}
		rows, err := s.Pool.Query(ctx, `
			SELECT coalesce(`+by+`, ''), coalesce(subcategory, ''), count(*),
				coalesce(sum(CASE WHEN jsonb_typeof(attributes -> $2) = 'number' THEN (attributes ->> $2)::float8 END), 0)
			FROM published_infrastructures
			WHERE layer = $1
			GROUP BY 1, 2`, layer.ID, sumAttr)
		if err != nil {
			return nil, fmt.Errorf("aggregate %s: %w", layer.ID, err)
		}
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.territory, &r.subcategory, &r.count, &r.sum); err != nil {
				rows.Close()
				return nil, err
			}
			d.rows = append(d.rows, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

type publishedSource struct {
	Source
	importedAt time.Time
}

func (s Service) publishedSources(ctx context.Context) (map[string]publishedSource, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT d.id, d.name, d.publisher, d.license, d.license_url, d.source_url, v.imported_at
		FROM datasets d JOIN dataset_versions v ON v.id = d.published_version_id
		WHERE d.validation_status = 'approved'`)
	if err != nil {
		return nil, fmt.Errorf("published datasets: %w", err)
	}
	defer rows.Close()
	out := map[string]publishedSource{}
	for rows.Next() {
		var p publishedSource
		if err := rows.Scan(&p.ID, &p.Name, &p.Publisher, &p.License, &p.LicenseURL, &p.SourceURL, &p.importedAt); err != nil {
			return nil, err
		}
		out[p.ID] = p
	}
	return out, rows.Err()
}

const (
	defaultCountUnit   = "objets"
	defaultLimitations = "Objets publiés par les sources de la couche, après dédoublonnage. " +
		"Un objet sans rattachement territorial n'est compté qu'au niveau national."
	sumLimitations = " Somme des valeurs publiées : un objet sans valeur n'y contribue pas."
)

// indicators builds the layer's indicators from the rows keep selects.
func (d layerData) indicators(keep func(row) bool) []Indicator {
	l := d.layer
	unit := cmp.Or(l.Stats.CountUnit, defaultCountUnit)
	limitations := cmp.Or(l.Stats.Limitations, defaultLimitations)
	base := Indicator{Layer: l.ID, Family: l.Family, Period: d.period, Sources: d.sources}

	count := base
	count.ID, count.Label, count.Unit, count.Limitations = l.ID+":count", l.Label, unit, limitations
	count.Value, count.Breakdown = d.total(keep, func(r row) float64 { return r.count })
	out := []Indicator{count}

	if sb := l.Style.SizeBy; sb != nil {
		sum := base
		sum.ID, sum.Label, sum.Limitations = l.ID+":"+sb.Attribute, sb.Attribute, limitations+sumLimitations
		for _, a := range l.Attributes {
			if a.Attribute == sb.Attribute {
				sum.Label, sum.Unit = a.Label, a.Unit
			}
		}
		sum.Value, sum.Breakdown = d.total(keep, func(r row) float64 { return r.sum })
		out = append(out, sum)
	}
	return out
}

// total sums value over the kept rows, and by subcategory when the layer
// declares a subcategory filter: every declared value, then any other.
func (d layerData) total(keep func(row) bool, value func(row) float64) (float64, []Part) {
	var total float64
	bySub := map[string]float64{}
	for _, r := range d.rows {
		if keep(r) {
			total += value(r)
			bySub[r.subcategory] += value(r)
		}
	}
	f, ok := d.layer.Filter("subcategory")
	if !ok {
		return round(total), nil
	}
	parts := []Part{}
	for _, v := range f.Values {
		parts = append(parts, Part{Key: v.Value, Label: v.Label, Value: round(bySub[v.Value])})
		delete(bySub, v.Value)
	}
	extra := []Part{}
	for k, v := range bySub {
		label := k
		if k == "" {
			label = "Non renseigné"
		}
		extra = append(extra, Part{Key: k, Label: label, Value: round(v)})
	}
	slices.SortFunc(extra, func(a, b Part) int { return cmp.Compare(a.Key, b.Key) })
	return round(total), append(parts, extra...)
}

// round drops float noise from sums (MW, km) at a hundredth.
func round(v float64) float64 { return math.Round(v*100) / 100 }
