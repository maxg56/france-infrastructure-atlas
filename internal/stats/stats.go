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

// Territory is a région (or département) with its indicators and series.
type Territory struct {
	Code       string      `json:"code"`
	Nom        string      `json:"nom"`
	Indicators []Indicator `json:"indicators"`
	// Series holds the territory's published series; none is ever derived.
	Series []Series `json:"series"`
}

// National is the whole of France: indicators and national series (regional
// values are never summed into a national series).
type National struct {
	Indicators []Indicator `json:"indicators"`
	Series     []Series    `json:"series"`
}

// Service computes indicators for the catalog's layers.
type Service struct {
	Pool    *pgxpool.Pool
	Catalog *catalog.Catalog
	// Cache keeps computed figures until a Dataset publishes a new version
	// (lengths clip every line by every territory: worth keeping). Optional.
	Cache *Cache
}

// Level is the territorial level indicators are computed for.
type Level string

const (
	Country      Level = ""
	Regions      Level = "regions"
	Departements Level = "departements"
)

// column is the Infrastructure column holding the level's territory code.
func (l Level) column() string {
	if l == Departements {
		return "departement"
	}
	return "region"
}

// row is an aggregate of one layer for one territory and subcategory.
type row struct {
	territory, subcategory string
	count, sum, lengthKm   float64
}

// layerData is what the indicators of one layer are built from.
type layerData struct {
	layer   catalog.Layer
	sources []Source
	period  string
	rows    []row
}

// figures is everything computed for one level.
type figures struct {
	layers []layerData
	// areas in km² by territory code ("" for the whole of France).
	areas map[string]float64
}

// Overview returns the national indicators and series.
func (s Service) Overview(ctx context.Context) (National, error) {
	f, err := s.figures(ctx, Country)
	if err != nil {
		return National{}, err
	}
	out := National{Indicators: []Indicator{}}
	for _, d := range f.layers {
		out.Indicators = append(out.Indicators, d.indicators(f.areas[""], func(row) bool { return true })...)
	}
	series, err := s.series(ctx)
	if err != nil {
		return National{}, err
	}
	out.Series = series[""]
	if out.Series == nil {
		out.Series = []Series{}
	}
	return out, nil
}

// Territories returns the indicators of every région or département of
// the level, or of the one whose code is given.
func (s Service) Territories(ctx context.Context, level Level, code string) ([]Territory, error) {
	territories, err := s.territories(ctx, string(level), code)
	if err != nil {
		return nil, err
	}
	f, err := s.figures(ctx, level)
	if err != nil {
		return nil, err
	}
	series, err := s.series(ctx)
	if err != nil {
		return nil, err
	}
	for i := range territories {
		t := &territories[i]
		t.Series = []Series{}
		if level == Regions && series[t.Code] != nil {
			t.Series = series[t.Code]
		}
		t.Indicators = []Indicator{}
		for _, d := range f.layers {
			t.Indicators = append(t.Indicators, d.indicators(f.areas[t.Code], func(r row) bool { return r.territory == t.Code })...)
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

func (s Service) figures(ctx context.Context, level Level) (figures, error) {
	if s.Cache == nil {
		return s.compute(ctx, level)
	}
	return s.Cache.get(ctx, s.Pool, level, func() (figures, error) { return s.compute(ctx, level) })
}

// compute aggregates every catalog layer with published data at the level.
func (s Service) compute(ctx context.Context, level Level) (figures, error) {
	published, err := s.publishedSources(ctx)
	if err != nil {
		return figures{}, err
	}
	areas, err := s.areas(ctx, level)
	if err != nil {
		return figures{}, err
	}
	f := figures{areas: areas}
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
		if d.rows, err = s.aggregate(ctx, layer, level); err != nil {
			return figures{}, err
		}
		f.layers = append(f.layers, d)
	}
	return f, nil
}

// aggregate counts and sums a layer by territory and subcategory and, for
// lines, measures their length on the ellipsoid: in a territory, only the
// part of each line inside it counts.
func (s Service) aggregate(ctx context.Context, layer catalog.Layer, level Level) ([]row, error) {
	territory := "''"
	if level != Country {
		territory = "coalesce(" + level.column() + ", '')"
	}
	sumAttr := ""
	if sb := layer.Style.SizeBy; sb != nil {
		sumAttr = sb.Attribute
	}
	byKey := map[[2]string]*row{}
	var order [][2]string
	at := func(territory, sub string) *row {
		k := [2]string{territory, sub}
		r, ok := byKey[k]
		if !ok {
			r = &row{territory: territory, subcategory: sub}
			byKey[k] = r
			order = append(order, k)
		}
		return r
	}
	scan := func(sql string, args []any, into func(*row, float64, float64)) error {
		rows, err := s.Pool.Query(ctx, sql, args...)
		if err != nil {
			return fmt.Errorf("aggregate %s: %w", layer.ID, err)
		}
		defer rows.Close()
		for rows.Next() {
			var t, sub string
			var a, b float64
			if err := rows.Scan(&t, &sub, &a, &b); err != nil {
				return err
			}
			into(at(t, sub), a, b)
		}
		return rows.Err()
	}
	err := scan(`
		SELECT `+territory+`, coalesce(subcategory, ''), count(*),
			coalesce(sum(CASE WHEN jsonb_typeof(attributes -> $2) = 'number' THEN (attributes ->> $2)::float8 END), 0)
		FROM published_infrastructures
		WHERE layer = $1
		GROUP BY 1, 2`, []any{layer.ID, sumAttr},
		func(r *row, count, sum float64) { r.count, r.sum = count, sum })
	if err != nil || layer.GeometryType != catalog.GeometryLine {
		return collect(byKey, order), err
	}
	lengthSQL := `
		SELECT '', coalesce(subcategory, ''), coalesce(sum(ST_Length(geom::geography)), 0) / 1000, 0
		FROM published_infrastructures
		WHERE layer = $1
		GROUP BY 1, 2`
	if level != Country {
		lengthSQL = `
			SELECT t.code, coalesce(i.subcategory, ''),
				coalesce(sum(ST_Length(ST_Intersection(i.geom, t.geom)::geography)), 0) / 1000, 0
			FROM published_infrastructures i
			JOIN ` + string(level) + ` t ON ST_Intersects(i.geom, t.geom)
			WHERE i.layer = $1
			GROUP BY 1, 2`
	}
	err = scan(lengthSQL, []any{layer.ID}, func(r *row, km, _ float64) { r.lengthKm = km })
	return collect(byKey, order), err
}

func collect(byKey map[[2]string]*row, order [][2]string) []row {
	out := make([]row, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out
}

// areas returns the area of each territory of the level in km², on the
// ellipsoid; the national area is that of all régions.
func (s Service) areas(ctx context.Context, level Level) (map[string]float64, error) {
	sql := `SELECT '', coalesce(sum(ST_Area(geom::geography)), 0) / 1e6 FROM regions`
	if level != Country {
		sql = `SELECT code, ST_Area(geom::geography) / 1e6 FROM ` + string(level)
	}
	rows, err := s.Pool.Query(ctx, sql)
	if err != nil {
		return nil, fmt.Errorf("territory areas: %w", err)
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var code string
		var km2 float64
		if err := rows.Scan(&code, &km2); err != nil {
			return nil, err
		}
		out[code] = km2
	}
	return out, rows.Err()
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
	sumLimitations    = " Somme des valeurs publiées : un objet sans valeur n'y contribue pas."
	lengthLimitations = " Longueur géodésique (ellipsoïde WGS 84) des tracés publiés ; " +
		"dans un territoire, seule la partie de chaque tracé à l'intérieur compte. " +
		"Les voies parallèles d'un même tracé ne sont comptées qu'une fois."
	densityLimitations = " Densité : longueur rapportée à la surface du territoire (IGN Admin Express)."
)

// indicators builds the layer's indicators from the rows keep selects, in a
// territory of areaKm2.
func (d layerData) indicators(areaKm2 float64, keep func(row) bool) []Indicator {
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

	if l.GeometryType == catalog.GeometryLine {
		length := base
		length.ID, length.Label, length.Unit = l.ID+":length", "Longueur — "+l.Label, "km"
		length.Limitations = limitations + lengthLimitations
		var exact float64
		for _, r := range d.rows {
			if keep(r) {
				exact += r.lengthKm
			}
		}
		length.Value, length.Breakdown = d.total(keep, func(r row) float64 { return r.lengthKm })
		out = append(out, length)

		if areaKm2 > 0 {
			density := base
			density.ID, density.Label, density.Unit = l.ID+":density", "Densité — "+l.Label, "km/km²"
			density.Limitations = limitations + lengthLimitations + densityLimitations
			density.Value = significant(exact / areaKm2)
			out = append(out, density)
		}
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

// significant keeps four significant digits of a small ratio.
func significant(v float64) float64 {
	if v == 0 {
		return 0
	}
	scale := math.Pow(10, 3-math.Floor(math.Log10(math.Abs(v))))
	return math.Round(v*scale) / scale
}
