package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/odre"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

type series struct {
	ID          string       `json:"id"`
	Family      string       `json:"family"`
	Label       string       `json:"label"`
	Unit        string       `json:"unit"`
	Period      string       `json:"period"`
	Sources     []statSource `json:"sources"`
	Limitations string       `json:"limitations"`
	Points      []struct {
		Period    string  `json:"period"`
		Value     float64 `json:"value"`
		Breakdown []struct {
			Key   string  `json:"key"`
			Label string  `json:"label"`
			Value float64 `json:"value"`
		} `json:"breakdown"`
	} `json:"points"`
}

func seriesByID(list []series) map[string]series {
	m := map[string]series{}
	for _, s := range list {
		m[s.ID] = s
	}
	return m
}

func TestElectricitySeries(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")

	production, err := ingestion.Run(t.Context(), db.Pool,
		odre.NewSeriesAdapter(serveFile(t, "testdata/odre/prod-region-annuelle-filiere.json"), odre.RegionalProduction))
	if err != nil {
		t.Fatalf("import production: %v", err)
	}
	if _, err := ingestion.Run(t.Context(), db.Pool,
		odre.NewSeriesAdapter(serveFile(t, "testdata/odre/parc-prod-par-filiere.json"), odre.NationalCapacity)); err != nil {
		t.Fatalf("import capacity: %v", err)
	}

	t.Run("the import counts the values published, rejected and skipped", func(t *testing.T) {
		// 84: 2 years × 6 filières, 11: 5 filières (nuclear is null); the
		// repeated 11 row is rejected, the empty 44 row skipped.
		if production.Imported != 17 || production.Rejected != 5 || production.Skipped != 1 {
			t.Fatalf("result = %+v", production)
		}
	})

	type territory struct {
		Code   string   `json:"code"`
		Series []series `json:"series"`
	}
	regions := func(t *testing.T, code string) territory {
		t.Helper()
		var body struct {
			Regions []territory `json:"regions"`
		}
		res := getJSON(t, srv.URL+"/api/v1/stats/regions?region="+code, &body)
		if res.StatusCode != http.StatusOK || len(body.Regions) != 1 {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
		return body.Regions[0]
	}

	t.Run("a regional series is served with its dates, unit and source", func(t *testing.T) {
		s := seriesByID(regions(t, "84").Series)["production-electrique"]
		if s.Unit != "GWh" || s.Period != "2022/2023" || s.Family != "production" || s.Limitations == "" ||
			len(s.Sources) != 1 || s.Sources[0].ID != "odre-production-regionale" || s.Sources[0].License == "" {
			t.Fatalf("series = %+v", s)
		}
		if len(s.Points) != 2 || s.Points[0].Period != "2022" || s.Points[0].Value != 96650 ||
			s.Points[1].Period != "2023" || s.Points[1].Value != 107200 {
			t.Fatalf("points = %+v", s.Points)
		}
		b := s.Points[1].Breakdown
		if len(b) != 6 || b[0].Key != "nucleaire" || b[0].Label != "Nucléaire" || b[0].Value != 76000 {
			t.Fatalf("breakdown = %+v", b)
		}
	})

	t.Run("a missing value is left out, never invented", func(t *testing.T) {
		s := seriesByID(regions(t, "11").Series)["production-electrique"]
		if len(s.Points) != 1 || s.Points[0].Value != 2902 || len(s.Points[0].Breakdown) != 5 {
			t.Fatalf("Île-de-France = %+v", s)
		}
		for _, p := range s.Points[0].Breakdown {
			if p.Key == "nucleaire" {
				t.Fatalf("nuclear invented: %+v", s.Points[0].Breakdown)
			}
		}
	})

	t.Run("a territory without a series has none", func(t *testing.T) {
		if s := regions(t, "53").Series; s == nil || len(s) != 0 {
			t.Fatalf("Bretagne series = %+v, want []", s)
		}
	})

	t.Run("national series come from national data", func(t *testing.T) {
		var body struct {
			Series []series `json:"series"`
		}
		getJSON(t, srv.URL+"/api/v1/stats/overview", &body)
		all := seriesByID(body.Series)
		if _, ok := all["production-electrique"]; ok {
			t.Fatalf("regional production summed into a national series: %+v", all["production-electrique"])
		}
		capacity := all["parc-installe"]
		if capacity.Unit != "MW" || capacity.Period != "2024/2025" || len(capacity.Points) != 2 ||
			capacity.Points[1].Value != 164518.43 || capacity.Sources[0].ID != "odre-parc-national" {
			t.Fatalf("capacity = %+v", capacity)
		}
	})
}
