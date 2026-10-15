package httpapi_test

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/odre"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/wikidata"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

func loadTestCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	cat, err := catalog.Load("testdata/catalog-infrastructures.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestDedupODREWikidata(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	cat := loadTestCatalog(t)

	if _, err := ingestion.Run(t.Context(), db.Pool,
		odreAdapter(t, "testdata/odre/registre.json"), ingestion.WithCatalog(cat)); err != nil {
		t.Fatal(err)
	}
	result, err := ingestion.Run(t.Context(), db.Pool,
		wikidata.NewPlantsAdapter(serveFile(t, "testdata/wikidata/centrales.json")), ingestion.WithCatalog(cat))
	if err != nil {
		t.Fatalf("import wikidata: %v", err)
	}

	t.Run("wikidata plants are imported, former plants and projects skipped", func(t *testing.T) {
		if result.Imported != 4 || result.Skipped != 2 {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("the import job records how many records were merged", func(t *testing.T) {
		if result.Merged != 2 {
			t.Fatalf("merged = %d, want 2 (Cattenom, wind farm)", result.Merged)
		}
		var merged int
		_ = db.Pool.QueryRow(t.Context(), `SELECT merged FROM import_jobs WHERE id = $1`, result.JobID).Scan(&merged)
		if merged != 2 {
			t.Fatalf("job merged = %d", merged)
		}
	})

	names := func(t *testing.T) []string {
		t.Helper()
		fc, res := listInfrastructures(t, srv, url.Values{"layer": {"production-installations"}})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d", res.StatusCode)
		}
		var out []string
		for _, f := range fc.Features {
			out = append(out, f.Properties["name"].(string))
		}
		slices.Sort(out)
		return out
	}

	t.Run("an installation described by both sources is served once, at the precise position", func(t *testing.T) {
		want := []string{
			"CHAUFFERIE GRENELLE",
			"CRUA5N01 - GROUPE 01 DE LA CENTRALE NUCLEAIRE DE CRUAS",
			"centrale hydroélectrique de Grand-Maison",
			"centrale nucléaire de Cattenom",
			"parc éolien de la Rance",
			"usine marémotrice de la Rance",
		}
		if got := names(t); !slices.Equal(got, want) {
			t.Fatalf("names = %v\nwant    %v", got, want)
		}
	})

	t.Run("the sheet cites both datasets", func(t *testing.T) {
		var d struct {
			Dataset struct{ ID string } `json:"dataset"`
			Merged  []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Dataset struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"dataset"`
				Properties map[string]any `json:"properties"`
			} `json:"merged"`
		}
		res := getJSON(t, srv.URL+"/api/v1/infrastructures/"+url.PathEscape("wikidata-centrales:Q1048396"), &d)
		if res.StatusCode != http.StatusOK || d.Dataset.ID != "wikidata-centrales" || len(d.Merged) != 1 {
			t.Fatalf("got %d %+v", res.StatusCode, d)
		}
		m := d.Merged[0]
		if m.ID != "odre-registre-production:17W100P100P0262G" ||
			m.Dataset.ID != "odre-registre-production" || m.Dataset.Name == "" || m.Properties["statut"] != "En service" {
			t.Fatalf("merged = %+v", m)
		}
	})

	t.Run("an absorbed record is no longer served on its own", func(t *testing.T) {
		var body errorBody
		res := getJSON(t, srv.URL+"/api/v1/infrastructures/"+url.PathEscape("odre-registre-production:17W100P100P0262G"), &body)
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d", res.StatusCode)
		}
	})

	t.Run("merges follow later imports of either source", func(t *testing.T) {
		// Without the wind farm in Wikidata, the ODRE record is served again.
		if _, err := ingestion.Run(t.Context(), db.Pool,
			wikidata.NewPlantsAdapter(serveFile(t, "testdata/wikidata/centrales-sans-eolien.json")),
			ingestion.WithCatalog(cat)); err != nil {
			t.Fatal(err)
		}
		if got := names(t); !slices.Contains(got, "PARC EOLIEN DE LA RANCE") || slices.Contains(got, "parc éolien de la Rance") {
			t.Fatalf("after re-import: %v", got)
		}
	})
}

func plant(id, kind string, lon, lat, mw float64) ingestion.Record {
	return ingestion.Record{
		SourceID: id, Name: id, Layer: "test-plants", Subcategory: kind,
		Geometry:   []byte(`{"type":"Point","coordinates":[` + ftoa(lon) + `,` + ftoa(lat) + `]}`),
		Attributes: map[string]any{"puissance_mw": mw},
	}
}

func plants(id string, records ...ingestion.Record) memAdapter {
	return memAdapter{
		meta: ingestion.Dataset{
			ID: id, Name: id, Publisher: "Tests", License: "CC0", LicenseURL: "https://example.org",
			SourceURL: "https://example.org", ValidationStatus: ingestion.Approved, Attributes: []string{"puissance_mw"},
		},
		records: records,
	}
}

func TestDedupRules(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	cat := loadTestCatalog(t)

	// Units: four 900 MW reactors at one site, a 50 MW hydro unit 1 km away,
	// a 1300 MW reactor 20 km away.
	units := plants("test-plants-units",
		plant("u1", "nucleaire", 4.76, 44.63, 900), plant("u2", "nucleaire", 4.76, 44.63, 900),
		plant("u3", "nucleaire", 4.76, 44.63, 900), plant("u4", "nucleaire", 4.76, 44.63, 900),
		plant("h1", "hydraulique", 4.77, 44.63, 50),
		plant("far", "nucleaire", 5.02, 44.63, 1300),
	)
	// Precise plants: the 3600 MW site (sum of its units), a 50 MW nuclear
	// plant that must not take the hydro unit, a 1300 MW plant with no unit nearby.
	precise := plants("test-plants-precise",
		plant("site", "nucleaire", 4.755, 44.632, 3600),
		plant("small", "nucleaire", 4.771, 44.631, 50),
		plant("lonely", "nucleaire", 3.0, 46.0, 1300),
	)
	for _, a := range []memAdapter{units, precise} {
		if _, err := ingestion.Run(t.Context(), db.Pool, a, ingestion.WithCatalog(cat)); err != nil {
			t.Fatal(err)
		}
	}

	fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"test-plants"}})
	var got []string
	for _, f := range fc.Features {
		got = append(got, f.ID)
	}
	slices.Sort(got)
	want := []string{
		"test-plants-precise:lonely", "test-plants-precise:site", "test-plants-precise:small",
		"test-plants-units:far", "test-plants-units:h1",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("served = %v\nwant     %v", got, want)
	}
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func odreAdapter(t *testing.T, fixture string) ingestion.Adapter {
	t.Helper()
	return odre.NewProductionAdapter(serveFile(t, fixture))
}
