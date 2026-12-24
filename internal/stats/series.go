package stats

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
)

// Series is a statistical series of one territory, as published: a year
// without a value has no point, a component without a value no part.
type Series struct {
	ID     string `json:"id"`
	Family string `json:"family"`
	Label  string `json:"label"`
	Unit   string `json:"unit"`
	// Period is the interval "first/last" covered by the points.
	Period      string        `json:"period"`
	Sources     []Source      `json:"sources"`
	Limitations string        `json:"limitations"`
	Points      []SeriesPoint `json:"points"`
}

// SeriesPoint is the value of one period, with its published components.
type SeriesPoint struct {
	Period    string  `json:"period"`
	Value     float64 `json:"value"`
	Breakdown []Part  `json:"breakdown,omitempty"`
}

// series returns the catalog's series by région code ("" for France). Series
// by département are left out: their codes would be read as those of régions.
func (s Service) series(ctx context.Context) (map[string][]Series, error) {
	published, err := s.publishedSources(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT series, territory, period, key, value, dataset_id
		FROM published_series_points
		ORDER BY series, territory, period`)
	if err != nil {
		return nil, fmt.Errorf("series: %w", err)
	}
	defer rows.Close()

	type key struct{ series, territory string }
	type acc struct {
		sources map[string]bool
		points  map[string]map[string]float64
		periods []string
	}
	found := map[key]*acc{}
	for rows.Next() {
		var k key
		var period, part, dataset string
		var value float64
		if err := rows.Scan(&k.series, &k.territory, &period, &part, &value, &dataset); err != nil {
			return nil, err
		}
		def, ok := s.seriesDef(k.series)
		if !ok || def.Territory != "" || !slices.Contains(def.Datasets, dataset) {
			continue
		}
		a, ok := found[k]
		if !ok {
			a = &acc{sources: map[string]bool{}, points: map[string]map[string]float64{}}
			found[k] = a
		}
		a.sources[dataset] = true
		if a.points[period] == nil {
			a.points[period] = map[string]float64{}
			a.periods = append(a.periods, period)
		}
		a.points[period][part] = value
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := map[string][]Series{}
	for _, def := range s.Catalog.Series {
		var territories []string
		for k := range found {
			if k.series == def.ID {
				territories = append(territories, k.territory)
			}
		}
		slices.Sort(territories)
		for _, t := range territories {
			a := found[key{def.ID, t}]
			sr := Series{ID: def.ID, Family: def.Family, Label: def.Label, Unit: def.Unit, Limitations: def.Limitations}
			for _, id := range def.Datasets {
				if a.sources[id] {
					sr.Sources = append(sr.Sources, published[id].Source)
				}
			}
			slices.Sort(a.periods)
			sr.Period = a.periods[0] + "/" + a.periods[len(a.periods)-1]
			for _, period := range a.periods {
				sr.Points = append(sr.Points, point(def, period, a.points[period]))
			}
			out[t] = append(out[t], sr)
		}
	}
	return out, nil
}

func (s Service) seriesDef(id string) (catalog.Series, bool) {
	for _, sr := range s.Catalog.Series {
		if sr.ID == id {
			return sr, true
		}
	}
	return catalog.Series{}, false
}

// point sums the published components of a period, in catalog order.
func point(def catalog.Series, period string, parts map[string]float64) SeriesPoint {
	p := SeriesPoint{Period: period}
	labels := map[string]string{}
	order := map[string]int{}
	for i, k := range def.Breakdown {
		labels[k.Key], order[k.Key] = k.Label, i
	}
	for k, v := range parts {
		p.Value += v
		if k == "" {
			continue
		}
		p.Breakdown = append(p.Breakdown, Part{Key: k, Label: cmp.Or(labels[k], k), Value: round(v)})
	}
	slices.SortFunc(p.Breakdown, func(a, b Part) int {
		ia, oka := order[a.Key]
		ib, okb := order[b.Key]
		switch {
		case oka && okb:
			return cmp.Compare(ia, ib)
		case oka != okb:
			if oka {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Key, b.Key)
	})
	p.Value = round(p.Value)
	return p
}
