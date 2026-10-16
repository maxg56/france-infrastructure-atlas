package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/georisques"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/ourairports"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/wikidata"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

// serveGeorisques mimics the Géorisques API: one fixture per NAF division and page.
func serveGeorisques(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/v1/installations_classees" || q.Get("ied") != "true" {
			http.Error(w, "unexpected request "+r.URL.String(), http.StatusBadRequest)
			return
		}
		page := q.Get("page")
		if page == "" {
			page = "1"
		}
		b, err := os.ReadFile("testdata/georisques/naf-" + q.Get("activite") + "-page-" + page + ".json")
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func coordinates(t *testing.T, f feature) [2]float64 {
	t.Helper()
	var c [2]float64
	if err := json.Unmarshal(f.Geometry.Coordinates, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestIndustryAndLogistics(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	cat := loadTestCatalog(t)

	sites, err := ingestion.Run(t.Context(), db.Pool, georisques.NewAdapter(serveGeorisques(t)), ingestion.WithCatalog(cat))
	if err != nil {
		t.Fatalf("import sites: %v", err)
	}
	byName := func(t *testing.T, params url.Values) map[string]feature {
		t.Helper()
		fc, res := listInfrastructures(t, srv, params)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status %d", res.StatusCode)
		}
		m := map[string]feature{}
		for _, f := range fc.Features {
			m[f.Properties["name"].(string)] = f
		}
		return m
	}

	t.Run("industrial sites in operation are imported, every page of every sector", func(t *testing.T) {
		// Overseas and closed sites skipped, a repeated site rejected.
		if sites.Imported != 3 || sites.Skipped != 2 || sites.Rejected != 1 {
			t.Fatalf("result = %+v", sites)
		}
	})

	t.Run("a layer with a maximum precision serves generalized coordinates", func(t *testing.T) {
		all := byName(t, url.Values{"layer": {"industrie-sites"}})
		if c := coordinates(t, all["RAFFINERIE DE FEYZIN"]); c != [2]float64{4.85, 45.67} {
			t.Fatalf("Feyzin at %v, want [4.85 45.67]", c)
		}
		if c := coordinates(t, all["ACIERIE DE FLORANGE"]); c != [2]float64{6.12, 49.33} {
			t.Fatalf("Florange at %v, want [6.12 49.33]", c)
		}
		// The territory comes from the exact position.
		if p := all["RAFFINERIE DE FEYZIN"].Properties; p["departement"] != "69" || p["region"] != "84" {
			t.Fatalf("Feyzin territory = %v", p)
		}
		var detail struct {
			Geometry struct {
				Coordinates [2]float64 `json:"coordinates"`
			} `json:"geometry"`
		}
		getJSON(t, srv.URL+"/api/v1/infrastructures/"+url.PathEscape(all["RAFFINERIE DE FEYZIN"].ID), &detail)
		if detail.Geometry.Coordinates != [2]float64{4.85, 45.67} {
			t.Fatalf("detail at %v", detail.Geometry.Coordinates)
		}
	})

	t.Run("sectors filter the sites; only whitelisted attributes are served", func(t *testing.T) {
		for q, want := range map[string][]string{
			"raffinage":          {"RAFFINERIE DE FEYZIN"},
			"chimie,metallurgie": {"ACIERIE DE FLORANGE", "CHIMIE DE ROUSSILLON"},
		} {
			got := byName(t, url.Values{"layer": {"industrie-sites"}, "attr.subcategory": {q}})
			names := slices.Sorted(func(yield func(string) bool) {
				for n := range got {
					if !yield(n) {
						return
					}
				}
			})
			if !slices.Equal(names, want) {
				t.Errorf("%s: %v, want %v", q, names, want)
			}
		}
		p := byName(t, url.Values{"layer": {"industrie-sites"}})["RAFFINERIE DE FEYZIN"].Properties
		if p["activite"] != "Cokéfaction et raffinage" || p["regime"] != "Autorisation" || p["commune"] != "Feyzin" {
			t.Fatalf("properties = %v", p)
		}
		for _, forbidden := range []string{"statutSeveso", "statut_seveso", "seveso", "siret", "inspections", "rubriques", "adresse1", "prioriteNationale"} {
			if _, ok := p[forbidden]; ok {
				t.Fatalf("%q served: %v", forbidden, p)
			}
		}
	})

	t.Run("airports with scheduled flights, by size", func(t *testing.T) {
		res, err := ingestion.Run(t.Context(), db.Pool,
			ourairports.NewAdapter(serveFile(t, "testdata/ourairports/airports.csv")), ingestion.WithCatalog(cat))
		if err != nil || res.Imported != 2 || res.Skipped != 3 {
			t.Fatalf("import airports: %v %+v", err, res)
		}
		all := byName(t, url.Values{"layer": {"aeroports"}})
		lys := all["Lyon Saint-Exupéry Airport"].Properties
		if lys["subcategory"] != "grand-aeroport" || lys["iata"] != "LYS" || lys["icao"] != "LFLL" {
			t.Fatalf("Lyon = %v", lys)
		}
		if all["Rennes-Saint-Jacques Airport"].Properties["subcategory"] != "aeroport-regional" {
			t.Fatalf("Rennes = %v", all["Rennes-Saint-Jacques Airport"].Properties)
		}
		if _, ok := lys["home_link"]; ok {
			t.Fatalf("non-whitelisted attribute served: %v", lys)
		}
	})

	t.Run("commercial, inland ports and LNG terminals; marinas and halts left out", func(t *testing.T) {
		res, err := ingestion.Run(t.Context(), db.Pool,
			wikidata.NewPortsAdapter(serveFile(t, "testdata/wikidata/ports.json")), ingestion.WithCatalog(cat))
		if err != nil || res.Imported != 4 || res.Skipped != 4 {
			t.Fatalf("import ports: %v %+v", err, res)
		}
		all := byName(t, url.Values{"layer": {"ports"}})
		for name, want := range map[string]string{
			"grand port maritime de Marseille": "maritime", "Grand port maritime de Dunkerque": "maritime",
			"port Édouard-Herriot": "fluvial", "terminal méthanier de Fos-Cavaou": "terminal-methanier",
		} {
			if got := all[name].Properties["subcategory"]; got != want {
				t.Errorf("%s: %v, want %s", name, got, want)
			}
		}
		if all["grand port maritime de Marseille"].Properties["locode"] != "FRMRS" {
			t.Fatalf("Marseille = %v", all["grand port maritime de Marseille"].Properties)
		}
	})
}
