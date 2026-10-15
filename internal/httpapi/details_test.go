package httpapi_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

type detail struct {
	feature
	Layer   string `json:"layer"`
	Dataset struct {
		ID         string    `json:"id"`
		Name       string    `json:"name"`
		Publisher  string    `json:"publisher"`
		License    string    `json:"license"`
		LicenseURL string    `json:"licenseUrl"`
		SourceURL  string    `json:"sourceUrl"`
		UpdatedAt  time.Time `json:"updatedAt"`
	} `json:"dataset"`
	Context *struct {
		Attribute string `json:"attribute"`
		Rank      int    `json:"rank"`
		Of        int    `json:"of"`
		Scope     string `json:"scope"`
	} `json:"context"`
}

func TestDetailsAndDatasets(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	before := time.Now().Add(-time.Minute)
	if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
		t.Fatalf("import: %v", err)
	}

	get := func(t *testing.T, id string) (detail, *http.Response) {
		t.Helper()
		var d detail
		res := getJSON(t, srv.URL+"/api/v1/infrastructures/"+url.PathEscape(id), &d)
		return d, res
	}

	t.Run("the detail sheet has the public attributes, the source and its licence", func(t *testing.T) {
		d, res := get(t, "odre-registre-production:17W100P100P0291B")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", res.StatusCode)
		}
		p := d.Properties
		if d.ID != "odre-registre-production:17W100P100P0291B" || d.Layer != "production-installations" ||
			p["puissance_mw"] != 915.0 || p["technologie"] != "Fission nucléaire" || p["postesource"] != nil {
			t.Fatalf("detail = %+v", d)
		}
		ds := d.Dataset
		if ds.ID != "odre-registre-production" || ds.License != "Licence Ouverte v2.0 (Etalab)" ||
			ds.LicenseURL == "" || ds.SourceURL == "" || ds.Publisher == "" || ds.UpdatedAt.Before(before) {
			t.Fatalf("dataset = %+v", ds)
		}
	})

	t.Run("the sheet ranks the installation within its région by the layer's size attribute", func(t *testing.T) {
		// Région 84 has Cruas only (the other fixture installations are elsewhere).
		d, _ := get(t, "odre-registre-production:17W100P100P0291B")
		if d.Context == nil || d.Context.Attribute != "puissance_mw" || d.Context.Rank != 1 || d.Context.Of != 1 ||
			d.Context.Scope != "Auvergne-Rhône-Alpes" {
			t.Fatalf("context = %+v", d.Context)
		}
	})

	t.Run("ids may be percent-encoded, as browsers' encodeURIComponent does", func(t *testing.T) {
		var d detail
		res := getJSON(t, srv.URL+"/api/v1/infrastructures/odre-registre-production%3A17W100P100P0291B", &d)
		if res.StatusCode != http.StatusOK || d.ID != "odre-registre-production:17W100P100P0291B" {
			t.Fatalf("got %d %+v", res.StatusCode, d.ID)
		}
	})

	t.Run("an unknown id is a 404 in the uniform error format", func(t *testing.T) {
		var body errorBody
		res := getJSON(t, srv.URL+"/api/v1/infrastructures/"+url.PathEscape("odre-registre-production:nope"), &body)
		if res.StatusCode != http.StatusNotFound || body.Error.Code != "not_found" {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
	})

	t.Run("datasets lists published sources with their licence and dates", func(t *testing.T) {
		var body struct {
			Datasets []struct {
				ID         string    `json:"id"`
				Name       string    `json:"name"`
				Publisher  string    `json:"publisher"`
				License    string    `json:"license"`
				LicenseURL string    `json:"licenseUrl"`
				SourceURL  string    `json:"sourceUrl"`
				UpdatedAt  time.Time `json:"updatedAt"`
				Count      int       `json:"count"`
			} `json:"datasets"`
		}
		res := getJSON(t, srv.URL+"/api/v1/datasets", &body)
		if res.StatusCode != http.StatusOK || len(body.Datasets) != 1 {
			t.Fatalf("got %d %+v", res.StatusCode, body)
		}
		ds := body.Datasets[0]
		if ds.ID != "odre-registre-production" || ds.Publisher == "" || ds.License == "" || ds.LicenseURL == "" ||
			ds.SourceURL == "" || ds.UpdatedAt.Before(before) || ds.Count != 4 {
			t.Fatalf("dataset = %+v", ds)
		}
	})

	t.Run("a dataset that is not approved is neither listed nor readable", func(t *testing.T) {
		_, _ = ingestion.Run(t.Context(), db.Pool, testZones(ingestion.Pending,
			zone("a", `{"type":"Point","coordinates":[2.35,48.85]}`, 4326)))
		var body struct {
			Datasets []struct{ ID string } `json:"datasets"`
		}
		getJSON(t, srv.URL+"/api/v1/datasets", &body)
		for _, ds := range body.Datasets {
			if ds.ID == "test-zones" {
				t.Fatal("test-zones listed")
			}
		}
		if _, res := get(t, "test-zones:a"); res.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d", res.StatusCode)
		}
	})
}
