package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/odre"
	"github.com/maxg56/france-infrastructure-atlas/internal/territories"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// France métropolitaine, Corse comprise.
const franceBBox = "-5.5,41.2,10,51.3"

type featureCollection struct {
	Type       string    `json:"type"`
	Features   []feature `json:"features"`
	NextCursor *string   `json:"nextCursor"`
	Total      *int      `json:"total"`
}

type feature struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Geometry struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	} `json:"geometry"`
	Properties map[string]any `json:"properties"`
}

// serveFile serves a fixture file over HTTP, as an upstream open-data portal would.
func serveFile(t *testing.T, path string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f, err := os.Open(path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.Copy(w, f)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// loadTerritories loads the territory fixtures (gzipped GeoJSON, as published by Etalab).
func loadTerritories(t *testing.T, db *testkit.PostGIS) {
	t.Helper()
	open := func(name string) io.Reader {
		f, err := os.Open("testdata/territoires/" + name + ".geojson.gz")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	err := territories.Load(t.Context(), db.Pool, territories.Files{
		Regions: open("regions"), Departements: open("departements"), Communes: open("communes"),
	})
	if err != nil {
		t.Fatalf("load territories: %v", err)
	}
}

func importODRE(t *testing.T, db *testkit.PostGIS, fixture string) (ingestion.Result, error) {
	t.Helper()
	return ingestion.Run(t.Context(), db.Pool, odre.NewProductionAdapter(serveFile(t, fixture)))
}

func listInfrastructures(t *testing.T, srv *httptest.Server, params url.Values) (featureCollection, *http.Response) {
	t.Helper()
	var fc featureCollection
	res := getJSON(t, srv.URL+"/api/v1/infrastructures?"+params.Encode(), &fc)
	return fc, res
}

func ids(fc featureCollection) []string {
	out := make([]string, 0, len(fc.Features))
	for _, f := range fc.Features {
		out = append(out, f.ID)
	}
	slices.Sort(out)
	return out
}

func TestProductionImport(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")

	result, err := importODRE(t, db, "testdata/odre/registre.json")
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	t.Run("the import job reports what was imported, skipped and rejected", func(t *testing.T) {
		// 4 installations ≥ 1 MW; aggregated, < 1 MW and overseas rows
		// skipped; unknown commune and duplicate rejected.
		if result.Imported != 4 || result.Skipped != 3 || result.Rejected != 2 {
			t.Fatalf("result = %+v, want imported 4, skipped 3, rejected 2", result)
		}
		var status string
		if err := db.Pool.QueryRow(t.Context(), "SELECT status FROM import_jobs WHERE id = $1", result.JobID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != "succeeded" {
			t.Fatalf("job status = %q", status)
		}
	})

	t.Run("installations are served as GeoJSON within the bounding box", func(t *testing.T) {
		fc, res := listInfrastructures(t, srv, url.Values{"layer": {"production-installations"}, "bbox": {franceBBox}})
		if res.StatusCode != http.StatusOK || fc.Type != "FeatureCollection" || fc.Total == nil || *fc.Total != 4 || len(fc.Features) != 4 {
			t.Fatalf("got %d, %+v", res.StatusCode, fc)
		}
		if fc.NextCursor != nil {
			t.Fatalf("nextCursor = %q, want null on the last page", *fc.NextCursor)
		}
	})

	t.Run("an installation carries normalized public attributes, located at its commune", func(t *testing.T) {
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"production-installations"}, "bbox": {"4.5,44.5,5,44.8"}})
		if len(fc.Features) != 1 {
			t.Fatalf("features = %+v, want Cruas only", fc.Features)
		}
		f := fc.Features[0]
		p := f.Properties
		if f.ID != "odre-registre-production:17W100P100P0291B" || f.Geometry.Type != "Point" ||
			string(f.Geometry.Coordinates) != "[4.7597,44.6578]" {
			t.Fatalf("feature = %+v", f)
		}
		if p["name"] != "CRUA5N01 - GROUPE 01 DE LA CENTRALE NUCLEAIRE DE CRUAS" || p["subcategory"] != "nucleaire" ||
			p["filiere"] != "Nucléaire" || p["puissance_mw"] != 915.0 || p["statut"] != "En service" ||
			p["date_mise_en_service"] != "1984-04-02" || p["region"] != "84" || p["departement"] != "07" ||
			p["dataset"] != "odre-registre-production" {
			t.Fatalf("properties = %v", p)
		}
	})

	t.Run("attributes outside the whitelist are never served", func(t *testing.T) {
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"production-installations"}, "bbox": {franceBBox}})
		for _, f := range fc.Features {
			for _, forbidden := range []string{"postesource", "poste_source", "tensionraccordement", "moderaccordement", "gestionnaire"} {
				if _, ok := f.Properties[forbidden]; ok {
					t.Fatalf("%s exposes %q: %v", f.ID, forbidden, f.Properties)
				}
			}
		}
	})

	t.Run("pages follow the cursor without gaps or duplicates", func(t *testing.T) {
		var seen []string
		params := url.Values{"layer": {"production-installations"}, "bbox": {franceBBox}, "limit": {"1"}}
		for page := 0; page < 10; page++ {
			fc, res := listInfrastructures(t, srv, params)
			if res.StatusCode != http.StatusOK || len(fc.Features) != 1 {
				t.Fatalf("page %d: %d %+v", page, res.StatusCode, fc)
			}
			// The total is counted once, on the first page only.
			if (page == 0) != (fc.Total != nil) || (fc.Total != nil && *fc.Total != 4) {
				t.Fatalf("page %d: total = %v", page, fc.Total)
			}
			seen = append(seen, fc.Features[0].ID)
			if fc.NextCursor == nil {
				break
			}
			params.Set("cursor", *fc.NextCursor)
		}
		all, _ := listInfrastructures(t, srv, url.Values{"layer": {"production-installations"}, "bbox": {franceBBox}})
		slices.Sort(seen)
		if !slices.Equal(seen, ids(all)) {
			t.Fatalf("paged ids %v != all ids %v", seen, ids(all))
		}
	})

	t.Run("invalid requests are rejected with 400", func(t *testing.T) {
		for name, q := range map[string]url.Values{
			"missing layer":  {"bbox": {franceBBox}},
			"unknown layer":  {"layer": {"nope"}, "bbox": {franceBBox}},
			"malformed bbox": {"layer": {"production-installations"}, "bbox": {"1,2,3"}},
			"inverted bbox":  {"layer": {"production-installations"}, "bbox": {"10,51,-5,41"}},
			"NaN bbox":       {"layer": {"production-installations"}, "bbox": {"NaN,NaN,NaN,NaN"}},
			"Inf bbox":       {"layer": {"production-installations"}, "bbox": {"-Inf,41,Inf,51"}},
			"bad limit":      {"layer": {"production-installations"}, "limit": {"0"}},
			"bad cursor":     {"layer": {"production-installations"}, "cursor": {"%%%"}},
		} {
			t.Run(name, func(t *testing.T) {
				var body errorBody
				res := getJSON(t, srv.URL+"/api/v1/infrastructures?"+q.Encode(), &body)
				if res.StatusCode != http.StatusBadRequest || body.Error.Code != "invalid_parameter" {
					t.Fatalf("got %d %+v", res.StatusCode, body)
				}
			})
		}
	})

	t.Run("re-importing replaces the published version", func(t *testing.T) {
		// A forced import: the new version is much smaller than the previous one.
		if _, err := ingestion.Run(t.Context(), db.Pool,
			odre.NewProductionAdapter(serveFile(t, "testdata/odre/registre-v2.json")), ingestion.Force()); err != nil {
			t.Fatalf("import v2: %v", err)
		}
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"production-installations"}, "bbox": {franceBBox}})
		if got := ids(fc); !slices.Equal(got, []string{"odre-registre-production:17W100P100P0291B"}) {
			t.Fatalf("ids = %v, want only Cruas from v2", got)
		}
	})

	t.Run("a corrupted source fails the job and keeps the previous version", func(t *testing.T) {
		result, err := importODRE(t, db, "testdata/odre/registre-corrompu.json")
		if err == nil {
			t.Fatal("import of a corrupted file succeeded")
		}
		var status string
		var errs []string
		if err := db.Pool.QueryRow(t.Context(), "SELECT status, errors FROM import_jobs WHERE id = $1", result.JobID).Scan(&status, &errs); err != nil {
			t.Fatal(err)
		}
		if status != "failed" || len(errs) == 0 {
			t.Fatalf("job status = %q, errors = %v", status, errs)
		}
		fc, _ := listInfrastructures(t, srv, url.Values{"layer": {"production-installations"}, "bbox": {franceBBox}})
		if len(fc.Features) != 1 {
			t.Fatalf("features after failed import = %d, want the previous version (1)", len(fc.Features))
		}
	})
}

// memAdapter is an in-memory source used to exercise the generic pipeline
// steps (licence gate, reprojection, geometry repair) independently of ODRE.
type memAdapter struct {
	meta    ingestion.Dataset
	records []ingestion.Record
}

func (a memAdapter) Dataset() ingestion.Dataset { return a.meta }
func (a memAdapter) Fetch(_ context.Context, w io.Writer) error {
	_, err := w.Write([]byte("{}"))
	return err
}
func (a memAdapter) Parse(_ io.Reader, sink ingestion.Sink) error {
	for _, r := range a.records {
		if err := sink.Emit(r); err != nil {
			return err
		}
	}
	return nil
}

func testZones(status ingestion.ValidationStatus, records ...ingestion.Record) memAdapter {
	return memAdapter{
		meta: ingestion.Dataset{
			ID: "test-zones", Name: "Zones de test", Publisher: "Tests", License: "Licence Ouverte v2.0",
			LicenseURL: "https://example.org/licence", SourceURL: "https://example.org/zones",
			ValidationStatus: status, Attributes: []string{"kept"},
		},
		records: records,
	}
}

func zone(id, geometry string, srid int) ingestion.Record {
	return ingestion.Record{
		SourceID: id, Name: "Zone " + id, Layer: "test-zones", Subcategory: "zone",
		Geometry: json.RawMessage(geometry), SRID: srid,
		Attributes: map[string]any{"kept": "oui", "dropped": "secret"},
	}
}

func TestPipelineGenericSteps(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	query := url.Values{"layer": {"test-zones"}, "bbox": {franceBBox}}

	t.Run("a dataset whose licence is not approved is never published", func(t *testing.T) {
		_, err := ingestion.Run(t.Context(), db.Pool, testZones(ingestion.Pending,
			zone("a", `{"type":"Point","coordinates":[2.35,48.85]}`, 4326)))
		if err == nil || !strings.Contains(err.Error(), "licence") {
			t.Fatalf("err = %v, want a licence error", err)
		}
		fc, _ := listInfrastructures(t, srv, query)
		if len(fc.Features) != 0 {
			t.Fatalf("features = %d, want 0", len(fc.Features))
		}
	})

	t.Run("geometries are reprojected, repaired or rejected", func(t *testing.T) {
		result, err := ingestion.Run(t.Context(), db.Pool, testZones(ingestion.Approved,
			// Notre-Dame de Paris in Lambert-93.
			zone("lambert", `{"type":"Point","coordinates":[652470,6861680]}`, 2154),
			// Self-intersecting "bow tie" polygon.
			zone("bowtie", `{"type":"Polygon","coordinates":[[[2,46],[3,47],[3,46],[2,47],[2,46]]]}`, 4326),
			zone("empty", `{"type":"Point","coordinates":[]}`, 4326),
			zone("garbage", `{"type":"Banana"}`, 4326),
			// Just off the Ille-et-Vilaine coast, and far out in the Atlantic.
			zone("offshore", `{"type":"Point","coordinates":[-2.3,48.7]}`, 4326),
			zone("atlantic", `{"type":"Point","coordinates":[-12,45]}`, 4326),
		))
		if err != nil {
			t.Fatalf("import: %v", err)
		}
		if result.Imported != 4 || result.Repaired != 1 || result.Rejected != 2 {
			t.Fatalf("result = %+v, want imported 4, repaired 1, rejected 2", result)
		}

		fc, _ := listInfrastructures(t, srv, query)
		byID := map[string]feature{}
		for _, f := range fc.Features {
			byID[f.ID] = f
		}
		var lonLat [2]float64
		if err := json.Unmarshal(byID["test-zones:lambert"].Geometry.Coordinates, &lonLat); err != nil {
			t.Fatalf("lambert point: %v", err)
		}
		if lonLat[0] < 2.34 || lonLat[0] > 2.36 || lonLat[1] < 48.84 || lonLat[1] > 48.86 {
			t.Fatalf("reprojected point = %v, want ≈ [2.35, 48.85]", lonLat)
		}
		if g := byID["test-zones:bowtie"].Geometry.Type; g != "MultiPolygon" {
			t.Fatalf("repaired bow tie geometry = %q, want MultiPolygon", g)
		}
		if p := byID["test-zones:bowtie"].Properties; p["kept"] != "oui" || p["dropped"] != nil {
			t.Fatalf("properties = %v, want whitelist applied", p)
		}

		// Territorial attachment by spatial join, with a fallback to the
		// nearest département for coastal and offshore objects.
		for id, want := range map[string][2]any{
			"test-zones:lambert":  {"11", "75"},
			"test-zones:offshore": {"53", "35"},
			"test-zones:atlantic": {nil, nil},
		} {
			p := byID[id].Properties
			if p["region"] != want[0] || p["departement"] != want[1] {
				t.Errorf("%s: region/departement = %v/%v, want %v/%v", id, p["region"], p["departement"], want[0], want[1])
			}
		}
	})
}
